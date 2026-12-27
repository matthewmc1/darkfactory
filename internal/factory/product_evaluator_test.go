package factory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/store"
)

func TestGHCLIClient_AutoCreatesMissingLabelsOnCreateAndEdit(t *testing.T) {
	existingLabels := map[string]bool{
		"bug": true,
	}
	labelCreateCount := 0
	issueCreateCalls := 0
	var editCalls [][]string

	client := &GHCLIClient{
		execRunner: func(_ context.Context, args ...string) ([]byte, error) {
			if len(args) < 2 {
				return nil, fmt.Errorf("unexpected args: %v", args)
			}
			switch args[0] + " " + args[1] {
			case "label list":
				var rows []map[string]string
				for name := range existingLabels {
					rows = append(rows, map[string]string{"name": name})
				}
				return json.Marshal(rows)

			case "label create":
				labelCreateCount++
				existingLabels[args[2]] = true
				return []byte("ok"), nil

			case "issue create":
				issueCreateCalls++
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--label" {
						if !existingLabels[args[i+1]] {
							return nil, fmt.Errorf("gh issue create --repo failed: exit status 1: could not add label: '%s' not found", args[i+1])
						}
					}
				}
				return []byte(fmt.Sprintf("https://github.com/hello-d-lee/substrate/issues/%d\n", 700+issueCreateCalls)), nil

			case "issue edit":
				editCalls = append(editCalls, append([]string{}, args...))
				for i := 0; i < len(args)-1; i++ {
					if args[i] == "--add-label" && !existingLabels[args[i+1]] {
						return nil, fmt.Errorf("could not add label: '%s' not found", args[i+1])
					}
					if args[i] == "--remove-label" && !existingLabels[args[i+1]] {
						return nil, fmt.Errorf("could not remove label: '%s' not found", args[i+1])
					}
				}
				return []byte("ok"), nil
			}
			return nil, fmt.Errorf("unhandled gh cmd: %v", args)
		},
	}

	ctx := context.Background()
	// 1. Create issue with labels that do NOT exist yet on the repo (exact repro of `workstream:sre not found`).
	num, url, err := client.CreateIssue(ctx, "hello-d-lee/substrate", "[verifund][performance] Add Lighthouse check", "body", []string{
		LabelAIReady, "workstream:sre", "pillar:performance", "app:verifund",
	})
	if err != nil {
		t.Fatalf("CreateIssue failed: %v", err)
	}
	if num != 701 || !strings.HasSuffix(url, "/issues/701") {
		t.Fatalf("unexpected issue num=%d url=%q", num, url)
	}
	if labelCreateCount != 4 {
		t.Fatalf("expected 4 auto-created labels, got %d", labelCreateCount)
	}

	// 2. Second CreateIssue with same labels must hit per-repo cache (0 additional `gh label create` calls).
	num2, _, err := client.CreateIssue(ctx, "hello-d-lee/substrate", "Second issue", "body", []string{
		LabelAIReady, "workstream:sre", "pillar:performance", "app:verifund",
	})
	if err != nil || num2 != 702 {
		t.Fatalf("second CreateIssue failed: num=%d err=%v", num2, err)
	}
	if labelCreateCount != 4 {
		t.Fatalf("expected cached labels (still 4 creates), got %d", labelCreateCount)
	}

	// 3. EditIssueLabels removing a label (`needs-human`) that does NOT exist on the repo must skip it cleanly!
	if err := client.EditIssueLabels(ctx, "hello-d-lee/substrate", 701, []string{"track:growth_marketing"}, []string{LabelNeedsHuman}); err != nil {
		t.Fatalf("EditIssueLabels failed when removing non-existent label: %v", err)
	}
	if len(editCalls) != 1 {
		t.Fatalf("expected 1 edit call, got %d", len(editCalls))
	}
	joinedEdit := strings.Join(editCalls[0], " ")
	if strings.Contains(joinedEdit, "--remove-label") {
		t.Fatalf("expected non-existent remove label to be filtered out, got %q", joinedEdit)
	}
	if !strings.Contains(joinedEdit, "--add-label track:growth_marketing") {
		t.Fatalf("expected auto-created add label in edit args, got %q", joinedEdit)
	}

	// 4. Stale cache recovery: simulate remote deletion of `workstream:sre` and confirm CreateIssue recovers automatically.
	delete(existingLabels, "workstream:sre")
	num3, _, err := client.CreateIssue(ctx, "hello-d-lee/substrate", "Stale cache recovery", "body", []string{"workstream:sre"})
	if err != nil || num3 != 704 { // attempt 1 fails with label not found, retry creates issue #704
		t.Fatalf("expected stale cache recovery to succeed, got num=%d err=%v", num3, err)
	}
}

func TestProductEvaluator_MultiTrackOutreachYouTubeKnownGapsAndPruning(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "apps", "verifund")
	mustWriteFile(t, filepath.Join(appDir, "objective.yaml"), `version: 1
app: verifund
display_name: Verifund
owner: matthewmc1
mission: Protect e-commerce merchants from refund fraud with frictionless live-capture verification and Shopify integration.
north_star:
  metric: weekly_active_merchants
  target: 25
  current: 0
  unit: merchants
  direction: higher_is_better
  source: bigquery
kpis:
  - id: activation_rate
    label: "24h Merchant Activation (verification_result)"
    target: 40
    current: 0
    unit: "%"
    direction: higher_is_better
    workstream: growth
  - id: server_errors_per_check
    label: "Server Errors per Verification Check"
    target: 0.5
    current: 1.0
    unit: "%"
    direction: lower_is_better
    workstream: sre
slo_guardrails:
  error_rate_max_pct: 0.5
  p95_latency_ms: 500
  uptime_min_pct: 99.9
  monthly_spend_cap_usd: 150
`)
	mustWriteFile(t, filepath.Join(appDir, "package.json"), `{
  "name": "@substrate/verifund",
  "scripts": {
    "build": "next build && node scripts/check-bundle.mjs",
    "check:bundle": "node scripts/check-bundle.mjs",
    "test": "vitest run"
  },
  "dependencies": {
    "next": "^15.5.0",
    "react": "^19.0.0",
    "react-dom": "^19.0.0",
    "left-pad-bloat": "^1.0.0"
  }
}`)
	mustWriteFile(t, filepath.Join(appDir, "README.md"), `# Verifund
- **Known gap**: Verifund sign-in is its own API session, not bff, so a signed-in merchant is not attributed in analytics.
`)
	mustWriteFile(t, filepath.Join(appDir, "src", "app", "page.tsx"), `import { ActiveCard } from '../components/ActiveCard';
export default function Page() { return <ActiveCard />; }
`)
	mustWriteFile(t, filepath.Join(appDir, "src", "components", "ActiveCard.tsx"), `export function ActiveCard() { return <div>Live</div>; }`)
	mustWriteFile(t, filepath.Join(appDir, "src", "components", "LegacyUnusedModal.tsx"), `// @deprecated legacy fallback
export function LegacyUnusedModal() { return <div>Dead UI</div>; }`)
	var bigLines strings.Builder
	bigLines.WriteString("export function MegaForm() {\n")
	for i := 0; i < 620; i++ {
		bigLines.WriteString("  // line padding\n")
	}
	bigLines.WriteString("  return null;\n}\n")
	mustWriteFile(t, filepath.Join(appDir, "src", "components", "MegaForm.tsx"), bigLines.String())

	objs, err := ScanRepoObjectives("hello-d-lee/substrate", root)
	if err != nil || len(objs) != 1 {
		t.Fatalf("ScanRepoObjectives failed: len=%d err=%v", len(objs), err)
	}
	obj := objs[0]

	ev := AnalyzeProductUsageEvolution(obj, root, nil, nil)
	if ev.ToolAudit == nil {
		t.Fatalf("expected ToolAudit to be populated")
	}
	if ev.ToolAudit.Framework != "nextjs" {
		t.Fatalf("expected nextjs framework, got %q", ev.ToolAudit.Framework)
	}
	if ev.ToolAudit.AudienceKind != "b2b_merchant" {
		t.Fatalf("expected b2b_merchant audience, got %q", ev.ToolAudit.AudienceKind)
	}
	if len(ev.ToolAudit.KnownGaps) == 0 || !strings.Contains(ev.ToolAudit.KnownGaps[0], "sign-in is its own API session") {
		t.Fatalf("expected README Known gap to be extracted, got %v", ev.ToolAudit.KnownGaps)
	}
	if !sliceContainsSubstr(ev.ToolAudit.UnusedModules, "LegacyUnusedModal.tsx") {
		t.Fatalf("expected LegacyUnusedModal.tsx in UnusedModules, got %v", ev.ToolAudit.UnusedModules)
	}
	if !sliceContainsSubstr(ev.ToolAudit.UnusedDependencies, "left-pad-bloat") {
		t.Fatalf("expected left-pad-bloat in UnusedDependencies, got %v", ev.ToolAudit.UnusedDependencies)
	}
	if !sliceContainsSubstr(ev.ToolAudit.OversizedFiles, "MegaForm.tsx") {
		t.Fatalf("expected MegaForm.tsx in OversizedFiles, got %v", ev.ToolAudit.OversizedFiles)
	}

	proposals := GenerateObjectiveProposalsWithEvolution(obj, ev, nil, "Reach 25 active merchants across Exotherm ventures")
	var hasOutreach, hasYouTube, hasKnownGap, hasPruneDead, hasPruneSimplify bool
	for _, p := range proposals {
		switch p.PatternKind {
		case "growth_outreach":
			hasOutreach = p.Category == "growth_marketing" && p.EvolutionAction == "distribute" && p.ExecutionMode == "co_pilot"
		case "launch_video":
			hasYouTube = p.Category == "growth_marketing" && strings.Contains(strings.ToLower(p.Title), "youtube")
		case "tool_known_gap":
			hasKnownGap = p.Category == "product_improve" && strings.Contains(p.Evidence, "sign-in")
		case "dead_code_bloat":
			hasPruneDead = p.Category == "product_prune" && p.EvolutionAction == "remove" && strings.Contains(p.Evidence, "LegacyUnusedModal.tsx")
		case "surface_complexity":
			hasPruneSimplify = p.Category == "product_prune" && p.EvolutionAction == "simplify" && strings.Contains(p.Evidence, "MegaForm.tsx")
		}
	}
	if !hasOutreach || !hasYouTube || !hasKnownGap || !hasPruneDead || !hasPruneSimplify {
		t.Fatalf("expected all multi-track proposals: outreach=%v youtube=%v knownGap=%v pruneDead=%v pruneSimplify=%v",
			hasOutreach, hasYouTube, hasKnownGap, hasPruneDead, hasPruneSimplify)
	}

	// Verify RunPillarAudits + PromoteAuditFinding works end-to-end for BOTH Create GH Issue AND Pick Up Now (ai-ready).
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), "")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	if err := st.UpsertRepo(context.Background(), &store.RegisteredRepo{
		ID: "repo_sub", Name: "hello-d-lee/substrate", LocalPath: root, DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("upsert repo: %v", err)
	}
	mockGH := &mockAuditGitHub{}
	eng := &Engine{Store: st, GitHub: mockGH}
	rep, err := eng.RunPillarAudits(context.Background(), "hello-d-lee/substrate", false)
	if err != nil || len(rep.Audits) == 0 {
		t.Fatalf("RunPillarAudits failed: %v", err)
	}
	var vfAudit store.WorkstreamAudit
	for _, a := range rep.Audits {
		if a.AppName == "verifund" {
			vfAudit = a
		}
	}
	var perfFinding, goalOutreachFinding store.AuditFinding
	for _, f := range vfAudit.Findings {
		if f.Pillar == "performance" && strings.Contains(f.Title, "Lighthouse") {
			perfFinding = f
		}
		if f.Pillar == "backlog_gap" && strings.Contains(strings.ToLower(f.Title), "outreach") {
			goalOutreachFinding = f
		}
	}
	if perfFinding.ID == "" || !strings.Contains(perfFinding.Evidence, "check:bundle") {
		t.Fatalf("expected accurate Lighthouse finding acknowledging check:bundle, got %+v", perfFinding)
	}
	if goalOutreachFinding.ID == "" {
		t.Fatalf("expected outreach finding in backlog_gap pillar, got findings=%+v", vfAudit.Findings)
	}

	// Flow 1: Pick Up Now (ai-ready) directly on perfFinding (including stale-ID fallback via title!).
	promoted, job, sess, err := eng.PromoteAuditFinding(context.Background(), "hello-d-lee/substrate", "verifund", "stale-id-999", true, "matthew", perfFinding.Title)
	if err != nil {
		t.Fatalf("PromoteAuditFinding(ai_ready=true) failed: %v", err)
	}
	if promoted.GitHubIssueNumber == 0 || job == nil || job.Status != "queued" || sess == nil {
		t.Fatalf("expected GH issue + queued worker job + session, got issue=%d job=%+v sess=%+v", promoted.GitHubIssueNumber, job, sess)
	}
	if promoted.WorkflowState != "ai_ready" || promoted.WorkerJobID != job.ID {
		t.Fatalf("expected workflow_state=ai_ready and worker_job_id=%s, got %+v", job.ID, promoted)
	}

	// Flow 2: Create GH Issue first (needs-human), then Mark ai-ready & Pick Up on goalOutreachFinding.
	createdNH, jobNH, _, err := eng.PromoteAuditFinding(context.Background(), "hello-d-lee/substrate", "verifund", goalOutreachFinding.ID, false, "matthew")
	if err != nil {
		t.Fatalf("PromoteAuditFinding(ai_ready=false) failed: %v", err)
	}
	if createdNH.GitHubIssueNumber == 0 || jobNH != nil || createdNH.WorkflowState != "needs_human" {
		t.Fatalf("expected GH issue with needs_human and no job yet, got %+v job=%+v", createdNH, jobNH)
	}
	pickedUp, job2, _, err := eng.PromoteAuditFinding(context.Background(), "hello-d-lee/substrate", "verifund", goalOutreachFinding.ID, true, "matthew")
	if err != nil {
		t.Fatalf("2-step promote to ai-ready failed: %v", err)
	}
	if pickedUp.GitHubIssueNumber != createdNH.GitHubIssueNumber || job2 == nil || job2.Status != "queued" {
		t.Fatalf("expected 2-step promote to reuse issue #%d and queue job, got issue=%d job=%+v", createdNH.GitHubIssueNumber, pickedUp.GitHubIssueNumber, job2)
	}
}

func mustWriteFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sliceContainsSubstr(items []string, sub string) bool {
	for _, it := range items {
		if strings.Contains(it, sub) {
			return true
		}
	}
	return false
}
