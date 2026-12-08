package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoreLifecyclePortSlotsEventsAndApprovals(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "state.db")
	auditPath := filepath.Join(dir, "audit.jsonl")

	st, err := Open(dbPath, auditPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	subCh, unsub := st.Subscribe()
	defer unsub()

	r1 := &Run{
		OwnerUID:         1001,
		OwnerLogin:       "eng1@example.invalid",
		Repo:             "org/billing-api",
		Branch:           "df/add-idempotency-1",
		WorktreePath:     filepath.Join(dir, "wt1"),
		Title:            "Add idempotency keys",
		Prompt:           "Implement idempotency keys on checkout",
		Backend:          "herdr",
		BackendSessionID: "t1",
		ActiveRunner:     "claude-max",
		ActiveModel:      "claude-opus",
		State:            "working",
		ComposeProject:   "df-eng1-1",
	}
	if err := st.CreateRun(ctx, r1); err != nil {
		t.Fatalf("CreateRun r1: %v", err)
	}
	if r1.PortBase != PortBaseStart {
		t.Fatalf("expected first port base %d, got %d", PortBaseStart, r1.PortBase)
	}

	r2 := &Run{
		OwnerUID:         1002,
		OwnerLogin:       "eng2@example.invalid",
		Repo:             "org/billing-api",
		Branch:           "df/fix-webhook-2",
		WorktreePath:     filepath.Join(dir, "wt2"),
		Title:            "Fix webhook retry",
		Prompt:           "Retry failed webhooks with backoff",
		Backend:          "tmux",
		BackendSessionID: "df_sess_2",
		ActiveRunner:     "gemini-ultra",
		ActiveModel:      "gemini-pro",
		State:            "working",
		ComposeProject:   "df-eng2-2",
	}
	if err := st.CreateRun(ctx, r2); err != nil {
		t.Fatalf("CreateRun r2: %v", err)
	}
	if r2.PortBase != PortBaseStart+PortBlockSize {
		t.Fatalf("expected second port base %d, got %d", PortBaseStart+PortBlockSize, r2.PortBase)
	}

	// Verify live event broadcast arrived.
	select {
	case ev := <-subCh:
		if ev.Kind != "run_created" {
			t.Fatalf("expected run_created event, got %s", ev.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}

	// Owner isolation on ListRunsByOwner.
	runs1, err := st.ListRunsByOwner(ctx, 1001)
	if err != nil || len(runs1) != 1 || runs1[0].ID != r1.ID {
		t.Fatalf("unexpected runs1: %+v, err=%v", runs1, err)
	}

	// Approval workflow + owner authorization check.
	ap := &Approval{
		RunID:          r1.ID,
		OwnerUID:       1001,
		Kind:           "destructive_cmd",
		Summary:        "Run database migration",
		CommandPreview: "prisma migrate deploy",
	}
	if err := st.CreateApproval(ctx, ap); err != nil {
		t.Fatalf("CreateApproval: %v", err)
	}
	// Wrong UID cannot resolve another engineer's approval.
	if _, err := st.ResolveApproval(ctx, ap.ID, 1002, "approved", "hijack"); err == nil {
		t.Fatal("expected error when wrong owner resolves approval")
	}
	resolved, err := st.ResolveApproval(ctx, ap.ID, 1001, "approved", "looks safe")
	if err != nil || resolved.Status != "approved" {
		t.Fatalf("ResolveApproval failed: %+v, err=%v", resolved, err)
	}

	// Event replay for owner 1001 should not include owner 1002's private events.
	evs, err := st.ListEventsSince(ctx, 1001, 0, 100)
	if err != nil {
		t.Fatalf("ListEventsSince: %v", err)
	}
	for _, ev := range evs {
		if ev.OwnerUID == 1002 {
			t.Fatalf("owner 1001 saw owner 1002 event: %+v", ev)
		}
	}

	// Share links (active + expired + revoked).
	if err := st.CreateShareLink(ctx, ShareLink{
		TokenHash:    "hash-valid",
		RunID:        r1.ID,
		CreatedByUID: 1001,
		ExpiresAt:    time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
	}); err != nil {
		t.Fatalf("CreateShareLink: %v", err)
	}
	if _, err := st.LookupActiveShareLink(ctx, "hash-valid"); err != nil {
		t.Fatalf("LookupActiveShareLink failed: %v", err)
	}
	if err := st.RevokeShareLink(ctx, "hash-valid", 1001); err != nil {
		t.Fatalf("RevokeShareLink: %v", err)
	}
	if _, err := st.LookupActiveShareLink(ctx, "hash-valid"); err == nil {
		t.Fatal("expected revoked share link to fail lookup")
	}

	// Audit JSONL persistence.
	if err := st.WriteAudit(AuditEntry{
		ActorUID: 1001,
		Actor:    "eng1@example.invalid",
		Action:   "approval.approved",
		TargetID: ap.ID,
	}); err != nil {
		t.Fatalf("WriteAudit: %v", err)
	}
	rawAudit, err := os.ReadFile(auditPath)
	if err != nil || !strings.Contains(string(rawAudit), "approval.approved") {
		t.Fatalf("unexpected audit log: %q, err=%v", string(rawAudit), err)
	}
}
