package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestPerformanceAudit_CodebaseRecommendationsAndTwoStepPromotion(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Create a realistic product workspace with an oversized JS chunk and missing Lighthouse gate.
	repoDir := t.TempDir()
	appDir := filepath.Join(repoDir, "apps", "verifund")
	if err := os.MkdirAll(filepath.Join(appDir, "dist", "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(appDir, "package.json"), []byte(`{"name":"verifund","dependencies":{"vite":"^6.0.0"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(appDir, "vite.config.ts"), []byte(`export default {}`), 0o644)
	_ = os.WriteFile(filepath.Join(appDir, "dist", "assets", "index-abc123.js"), make([]byte, 620*1024), 0o644)
	_ = os.WriteFile(filepath.Join(appDir, "objective.yaml"), []byte(`version: 1
app: verifund
display_name: Verifund
owner: product
mission: Protect merchants from payment disputes
north_star:
  metric: weekly_active_merchants
  current: 5
  target: 25
  unit: merchants
slo_guardrails:
  p95_latency_ms: 250
  monthly_spend_cap_usd: 100
observability:
  health_url: https://verifund.example.com/healthz
`), 0o644)

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/monorepo",
		DisplayName:   "Acme Monorepo",
		LocalPath:     repoDir,
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	gh := &mockAuditGitHub{}
	eng := NewEngine(st, tasks.NewEngine(st, 0), nil, 1001)
	eng.GitHub = gh

	// 1. Run audit pass and confirm concrete codebase-grounded Performance Recommendations exist.
	rep, err := eng.RunPillarAudits(ctx, "acme/monorepo", false)
	if err != nil {
		t.Fatal(err)
	}
	var appAudit *store.WorkstreamAudit
	for i := range rep.Audits {
		if rep.Audits[i].AppName == "verifund" {
			appAudit = &rep.Audits[i]
			break
		}
	}
	if appAudit == nil {
		t.Fatalf("expected verifund audit in report: %+v", rep.Audits)
	}

	var bundleFinding *store.AuditFinding
	var lighthouseFinding *store.AuditFinding
	for i := range appAudit.Findings {
		f := &appAudit.Findings[i]
		if f.Pillar == "performance" && strings.Contains(f.Title, "Split oversized JS bundle") {
			bundleFinding = f
		}
		if f.Pillar == "performance" && strings.Contains(f.Title, "Lighthouse") {
			lighthouseFinding = f
		}
	}
	if bundleFinding == nil {
		t.Fatalf("expected oversized JS bundle performance finding, got: %+v", appAudit.Findings)
	}
	if bundleFinding.Evidence == "" || bundleFinding.Recommendation == "" || bundleFinding.ExpectedImpact == "" || len(bundleFinding.ActionSteps) == 0 {
		t.Fatalf("expected rich actionable fields on bundle finding, got: %+v", bundleFinding)
	}
	if lighthouseFinding == nil {
		t.Fatalf("expected missing Lighthouse budget recommendation, got: %+v", appAudit.Findings)
	}

	// 2. Step 1: Create GH Issue (`needs-human`) first.
	f1, job1, _, err := eng.PromoteAuditFinding(ctx, "acme/monorepo", "verifund", bundleFinding.ID, false, "matthew")
	if err != nil {
		t.Fatalf("PromoteAuditFinding(needs-human): %v", err)
	}
	if job1 != nil || !f1.TicketCreated || f1.GitHubIssueNumber != 1 || f1.WorkflowState != "needs_human" {
		t.Fatalf("unexpected needs-human promotion state: finding=%+v job=%+v", f1, job1)
	}

	// 3. Step 2: Re-run audit and verify the existing GH ticket link & state are preserved (no amnesia / duplicates!).
	rep2, err := eng.RunPillarAudits(ctx, "acme/monorepo", false)
	if err != nil {
		t.Fatal(err)
	}
	var refreshed *store.AuditFinding
	for _, a := range rep2.Audits {
		if a.AppName == "verifund" {
			for i := range a.Findings {
				if strings.Contains(a.Findings[i].Title, "Split oversized JS bundle") {
					cp := a.Findings[i]
					refreshed = &cp
				}
			}
		}
	}
	if refreshed == nil || refreshed.GitHubIssueNumber != 1 || refreshed.WorkflowState != "needs_human" {
		t.Fatalf("expected audit refresh to preserve GH #1 needs_human state, got: %+v", refreshed)
	}

	// 4. Step 3: Click "Mark ai-ready & Pick Up" on that EXISTING GH #1 ticket -> flips label + queues worker job!
	f2, job2, sess2, err := eng.PromoteAuditFinding(ctx, "acme/monorepo", "verifund", refreshed.ID, true, "matthew")
	if err != nil {
		t.Fatalf("PromoteAuditFinding(ai-ready on existing ticket): %v", err)
	}
	if len(gh.createdTitles) != 1 {
		t.Fatalf("expected existing GH #1 to be reused rather than creating duplicate issue, created=%d", len(gh.createdTitles))
	}
	if len(gh.labelSwaps) != 1 || gh.labelSwaps[0] != 1 {
		t.Fatalf("expected GH #1 labels to flip to ai-ready, swapped=%+v", gh.labelSwaps)
	}
	if job2 == nil || sess2 == nil || f2.WorkflowState != "ai_ready" || f2.WorkerJobID != job2.ID {
		t.Fatalf("expected queued WorkerJob + AutomationSession + ai_ready state, got f=%+v job=%+v", f2, job2)
	}

	// 5. Step 4: Direct 1-click "Pick Up Now" shortcut on an un-ticketed finding creates GH #2 as ai-ready AND queues WorkerJob.
	f3, job3, _, err := eng.PromoteAuditFinding(ctx, "acme/monorepo", "verifund", lighthouseFinding.ID, true, "matthew")
	if err != nil {
		t.Fatalf("PromoteAuditFinding(direct ai-ready shortcut): %v", err)
	}
	if f3.GitHubIssueNumber != 2 || job3 == nil || f3.WorkflowState != "ai_ready" {
		t.Fatalf("expected direct ai-ready shortcut to create GH #2 and queue job, got f=%+v job=%+v", f3, job3)
	}
}
