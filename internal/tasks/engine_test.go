package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/store"
)

func TestGlobOverlapAndMatch(t *testing.T) {
	cases := []struct {
		a, b    string
		overlap bool
	}{
		{"internal/payments/**", "internal/payments/stripe.go", true},
		{"internal/payments/stripe.go", "internal/payments/**", true},
		{"internal/**", "internal/payments/**", true},
		{"internal/payments/*.go", "internal/payments/stripe.go", true},
		{"internal/payments/**", "internal/auth/**", false},
		{"internal/payments/a.go", "internal/payments/b.go", false},
		{"web/src/**/*.tsx", "web/src/views/InboxView.tsx", true},
		{"web/src/*.ts", "web/src/*.css", false},
	}
	for _, tc := range cases {
		if got := GlobsOverlap(tc.a, tc.b); got != tc.overlap {
			t.Errorf("GlobsOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.overlap)
		}
	}
}

func TestAtomicClaimScopeLockDAGApprovalHoldFailoverAndMCP(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"), filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC)
	eng := NewEngine(st, 15*time.Minute)
	eng.nowFn = func() time.Time { return now }

	ctx := context.Background()
	humanA := Caller{UID: 1001, Login: "eng1@example.invalid", IsHuman: true}
	agentA := Caller{UID: 1001, Login: "eng1@example.invalid", RunID: "run_a", Runner: "claude-max"}
	agentB := Caller{UID: 1002, Login: "eng2@example.invalid", RunID: "run_b", Runner: "gemini-ultra"}

	// Create 3 tasks: T1 & T2 share overlapping scope; T3 depends on T1.
	t1, err := eng.CreateTask(ctx, humanA, CreateTaskReq{
		ID:           "DF-1",
		Repo:         "org/billing-api",
		Title:        "Add idempotency key middleware",
		SpecMarkdown: "Enforce Idempotency-Key header",
		Priority:     1,
		ScopePaths:   []string{"internal/payments/**"},
		Labels:       []string{"backend"},
	})
	if err != nil {
		t.Fatalf("CreateTask DF-1: %v", err)
	}
	t2, err := eng.CreateTask(ctx, humanA, CreateTaskReq{
		ID:           "DF-2",
		Repo:         "org/billing-api",
		Title:        "Refactor Stripe retry handler",
		SpecMarkdown: "Backoff on 429",
		Priority:     1,
		ScopePaths:   []string{"internal/payments/stripe.go"},
	})
	if err != nil {
		t.Fatalf("CreateTask DF-2: %v", err)
	}
	t3, err := eng.CreateTask(ctx, humanA, CreateTaskReq{
		ID:           "DF-3",
		Repo:         "org/billing-api",
		Title:        "Add end-to-end checkout tests",
		SpecMarkdown: "Verify idempotency E2E",
		Priority:     2,
		ScopePaths:   []string{"tests/e2e/**"},
		DependsOn:    []string{t1.ID},
	})
	if err != nil {
		t.Fatalf("CreateTask DF-3: %v", err)
	}

	// Concurrent claim race on DF-1: exactly one winner.
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			c := agentA
			if idx%2 == 1 {
				c = agentB
			}
			_, err := eng.ClaimTask(ctx, c, t1.ID, 15*time.Minute, "df/df-1")
			if err == nil {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("expected exactly 1 atomic claim winner, got %d", winners)
	}

	// Ensure agentA holds DF-1 for subsequent assertions.
	claimedT1, _ := eng.GetTask(ctx, t1.ID)
	ownerAgent := agentA
	otherAgent := agentB
	if claimedT1.ClaimedByRunID == agentB.RunID {
		ownerAgent = agentB
		otherAgent = agentA
	}

	// Overlapping DF-2 must be rejected with scope_lock_overlap.
	_, err = eng.ClaimTask(ctx, otherAgent, t2.ID, 15*time.Minute, "df/df-2")
	var conflict *ClaimConflict
	if !errors.As(err, &conflict) || conflict.Type != "scope_lock_overlap" || conflict.HeldByTaskID != t1.ID {
		t.Fatalf("expected scope_lock_overlap held by DF-1, got err=%v", err)
	}

	// Dependent DF-3 must be rejected with unmet_dependency.
	_, err = eng.ClaimTask(ctx, otherAgent, t3.ID, 15*time.Minute, "df/df-3")
	if !errors.As(err, &conflict) || conflict.Type != "unmet_dependency" {
		t.Fatalf("expected unmet_dependency on DF-3, got err=%v", err)
	}

	// Unauthorized cross-user mutation must fail.
	if _, err := eng.ReleaseTask(ctx, otherAgent, t1.ID, "steal", false); err == nil {
		t.Fatal("expected unauthorized error when non-owner tries to release DF-1")
	}

	// Approval hold must pause lease expiration during stale sweep.
	if err := eng.SetApprovalHold(ctx, ownerAgent.RunID, true); err != nil {
		t.Fatalf("SetApprovalHold: %v", err)
	}
	now = now.Add(2 * time.Hour)
	stale, err := eng.SweepStaleLeases(ctx)
	if err != nil || len(stale) != 0 {
		t.Fatalf("expected 0 stale leases while in approval_hold, got %d (err=%v)", len(stale), err)
	}

	// Resuming from approval hold + model failover preserves locks and updates runner label.
	if err := eng.SetApprovalHold(ctx, ownerAgent.RunID, false); err != nil {
		t.Fatalf("clear SetApprovalHold: %v", err)
	}
	if err := eng.OnModelFailover(ctx, ownerAgent.RunID, ownerAgent.Runner, "gemini-ultra"); err != nil {
		t.Fatalf("OnModelFailover: %v", err)
	}
	afterFailover, _ := eng.GetTask(ctx, t1.ID)
	if !slices.Contains(afterFailover.Labels, "runner:gemini-ultra") || len(afterFailover.ActiveLocks) != 1 {
		t.Fatalf("expected preserved lock & runner:gemini-ultra label, got labels=%v locks=%v", afterFailover.Labels, afterFailover.ActiveLocks)
	}

	// Runtime scope-drift detection on otherAgent editing locked path.
	drifts, err := eng.CheckScopeDrift(ctx, otherAgent.RunID, "org/billing-api", []string{"internal/payments/stripe.go"})
	if err != nil || len(drifts) != 1 || drifts[0].HeldByTaskID != t1.ID {
		t.Fatalf("expected 1 drift conflict against DF-1, got %+v (err=%v)", drifts, err)
	}

	// Complete DF-1 via MCP server stdio -> releases lock and unblocks DF-2 and DF-3.
	mcpSrv := NewMCPServer(&LocalMCPBackend{Engine: eng, Caller: ownerAgent})
	var inBuf, outBuf bytes.Buffer
	inBuf.WriteString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n")
	inBuf.WriteString(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tasks_transition","arguments":{"task_id":"DF-1","status":"done","summary":"All tests pass"}}}` + "\n")
	inBuf.WriteString(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tasks_list_ready","arguments":{"repo":"org/billing-api"}}}` + "\n")

	if err := mcpSrv.Serve(ctx, &inBuf, &outBuf); err != nil {
		t.Fatalf("MCP Serve: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON-RPC responses, got %d: %s", len(lines), outBuf.String())
	}
	var readyResp map[string]any
	if err := json.Unmarshal([]byte(lines[2]), &readyResp); err != nil {
		t.Fatalf("unmarshal MCP response: %v", err)
	}
	// Both DF-2 and DF-3 must now be ready!
	readyTasks, err := eng.ListReadyTasks(ctx, "org/billing-api", nil)
	if err != nil || len(readyTasks) != 2 {
		t.Fatalf("expected DF-2 and DF-3 ready after DF-1 done, got %d: %+v", len(readyTasks), readyTasks)
	}
}

func TestComputeParallelWaveExcludesNeedsHumanTasks(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := NewEngine(st, 0)
	ctx := context.Background()
	caller := Caller{UID: 1001, Login: "architect"}

	if _, err := eng.CreateTask(ctx, caller, CreateTaskReq{
		ID:         "DF-NH",
		Repo:       "matthewmc1/darkfactory",
		Title:      "Awaiting human triage",
		Priority:   1,
		Labels:     []string{"needs-human", "workstream:platform"},
		ScopePaths: []string{"internal/broker/**"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.CreateTask(ctx, caller, CreateTaskReq{
		ID:         "DF-OK",
		Repo:       "matthewmc1/darkfactory",
		Title:      "Approved autonomous task",
		Priority:   1,
		Labels:     []string{"ai-ready", "workstream:platform"},
		ScopePaths: []string{"internal/worker/**"},
	}); err != nil {
		t.Fatal(err)
	}

	wave, err := eng.ComputeParallelWave(ctx, "matthewmc1/darkfactory", 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(wave) != 1 || wave[0].ID != "DF-OK" {
		t.Fatalf("expected only DF-OK in parallel wave (excluding needs-human), got %+v", wave)
	}
}
