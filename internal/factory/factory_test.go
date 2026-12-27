package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

type fakeGitHub struct {
	mu             sync.Mutex
	issues         []GitHubIssue
	prs            []GitHubPR
	diffs          map[int]string
	comments       map[int][]string
	mergedPRs      []int
	addedPRLabels  map[int][]string
	addedIssLabels map[int][]string
	createdIssues  []GitHubIssue
	nextIssueNum   int
}

func newFakeGitHub() *fakeGitHub {
	return &fakeGitHub{
		diffs:          map[int]string{},
		comments:       map[int][]string{},
		addedPRLabels:  map[int][]string{},
		addedIssLabels: map[int][]string{},
		nextIssueNum:   500,
	}
}

func (f *fakeGitHub) EnsureStandardLabels(_ context.Context, _ string) error { return nil }
func (f *fakeGitHub) ListOpenIssues(_ context.Context, _ string) ([]GitHubIssue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]GitHubIssue{}, f.issues...), nil
}
func (f *fakeGitHub) CreateIssue(_ context.Context, repo, title, body string, labels []string) (int, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextIssueNum++
	num := f.nextIssueNum
	url := "https://github.com/" + repo + "/issues/" + string(rune('0'+num%10))
	iss := GitHubIssue{Number: num, Title: title, Body: body, URL: url, State: "open", Labels: labels}
	f.createdIssues = append(f.createdIssues, iss)
	f.issues = append(f.issues, iss)
	return num, url, nil
}
func (f *fakeGitHub) EditIssueLabels(_ context.Context, _ string, number int, add, remove []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addedIssLabels[number] = append(f.addedIssLabels[number], add...)
	for i := range f.issues {
		if f.issues[i].Number == number {
			var next []string
			rem := map[string]bool{}
			for _, r := range remove {
				rem[r] = true
			}
			for _, l := range f.issues[i].Labels {
				if !rem[l] {
					next = append(next, l)
				}
			}
			next = append(next, add...)
			f.issues[i].Labels = next
		}
	}
	return nil
}
func (f *fakeGitHub) ListOpenPRs(_ context.Context, _ string) ([]GitHubPR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]GitHubPR{}, f.prs...), nil
}
func (f *fakeGitHub) GetPRDiff(_ context.Context, _ string, number int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.diffs[number], nil
}
func (f *fakeGitHub) CommentPR(_ context.Context, _ string, number int, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comments[number] = append(f.comments[number], body)
	return nil
}
func (f *fakeGitHub) EditPRLabels(_ context.Context, _ string, number int, add, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addedPRLabels[number] = append(f.addedPRLabels[number], add...)
	return nil
}
func (f *fakeGitHub) SquashMergePR(_ context.Context, _ string, number int, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mergedPRs = append(f.mergedPRs, number)
	return nil
}
func (f *fakeGitHub) CheckProjectV2Scope(_ context.Context) (bool, string) {
	return true, "mock project scope ok"
}
func (f *fakeGitHub) MirrorToProjectV2(_ context.Context, _ string, _ int, _ string) error {
	return nil
}

type fakeAdversarialReviewer struct {
	results map[int]AdversarialReviewResult
}

func (r *fakeAdversarialReviewer) ReviewPR(_ context.Context, req AdversarialReviewRequest) (AdversarialReviewResult, error) {
	if res, ok := r.results[req.PRNumber]; ok {
		return res, nil
	}
	return AdversarialReviewResult{
		ReviewerRunner: PickAdversarialRunner(req.BuilderRunner),
		Verdict:        "approve",
		RiskLevel:      RiskLow,
		ObjectiveScore: 92,
		Summary:        "Clean focused diff with tests and strong objective fit.",
		Findings:       []store.PRReviewFinding{},
	}, nil
}

func TestStaticRiskFloorAndDefenseInDepth(t *testing.T) {
	low := EvaluateStaticRiskFloor([]string{"apps/exotherm/src/pages/HomePage.tsx", "apps/exotherm/src/pages/HomePage.test.tsx"}, 2, 48, nil)
	if low.Floor != RiskLow {
		t.Fatalf("expected low static floor for single-app UI diff, got %s (%v)", low.Floor, low.Reasons)
	}

	multiApp := EvaluateStaticRiskFloor([]string{"apps/exotherm/src/a.ts", "apps/constellation/src/b.ts"}, 2, 20, nil)
	if multiApp.Floor != RiskMedium {
		t.Fatalf("expected medium static floor for cross-app diff, got %s", multiApp.Floor)
	}

	highAuth := EvaluateStaticRiskFloor([]string{"apps/constellation/src/auth/login.ts"}, 1, 15, nil)
	if highAuth.Floor != RiskHigh {
		t.Fatalf("expected high static floor for auth diff, got %s", highAuth.Floor)
	}

	highInfra := EvaluateStaticRiskFloor([]string{"infra/terraform/main.tf"}, 1, 5, nil)
	if highInfra.Floor != RiskHigh {
		t.Fatalf("expected high static floor for terraform diff, got %s", highInfra.Floor)
	}

	extraRule := EvaluateStaticRiskFloor([]string{"apps/constellation/src/deck/pricing.ts"}, 1, 10, []string{"apps/constellation/src/deck/**"})
	if extraRule.Floor != RiskHigh {
		t.Fatalf("expected high static floor for app extra sensitive path, got %s", extraRule.Floor)
	}

	// Defense-in-depth: even if AI reviewer says "low" + "approve", high static floor MUST escalate!
	cfg := store.DefaultFactoryLoopConfig()
	pr := store.PRReview{
		StaticRiskFloor: RiskHigh,
		StaticReasons:   highInfra.Reasons,
		AIRiskLevel:     RiskLow,
		AIVerdict:       "approve",
		ReviewerRunner:  "gemini-ultra",
		CIStatus:        "passing",
	}
	disp := DecidePRDisposition(pr, cfg, 0, 0)
	if disp.Action != "escalate_human" || disp.EffectiveRisk != RiskHigh || !disp.RequiresHuman {
		t.Fatalf("defense-in-depth failed! expected escalate_human/high, got %+v", disp)
	}

	// Daily cap guard: low risk PR must escalate when cap reached.
	prLow := store.PRReview{
		StaticRiskFloor: RiskLow,
		AIRiskLevel:     RiskLow,
		AIVerdict:       "approve",
		ReviewerRunner:  "gemini-ultra",
		CIStatus:        "passing",
	}
	if d := DecidePRDisposition(prLow, cfg, 0, 5); d.Action != "auto_merge" {
		t.Fatalf("expected auto_merge under cap, got %+v", d)
	}
	if d := DecidePRDisposition(prLow, cfg, 5, 5); d.Action != "escalate_human" {
		t.Fatalf("expected escalate_human at app cap, got %+v", d)
	}

	// CI failure retries: attempt 1 retries, attempt 2 escalates.
	prCI := prLow
	prCI.CIStatus = "failing"
	prCI.CIRetryCount = 1
	if d := DecidePRDisposition(prCI, cfg, 0, 0); d.Action != "retry_ci" {
		t.Fatalf("expected retry_ci on attempt 1/2, got %+v", d)
	}
	prCI.CIRetryCount = 2
	if d := DecidePRDisposition(prCI, cfg, 0, 0); d.Action != "escalate_human" {
		t.Fatalf("expected escalate_human when max CI retries reached, got %+v", d)
	}
}

func TestEndToEndFactoryLoopAutoMergeEscalationPlannerAndSRE(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	// Create temp monorepo with .darkfactory/portfolio.yaml and apps/demo/objective.yaml.
	tmpRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmpRepo, ".darkfactory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmpRepo, "apps", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	portfolioYAML := `version: 1
portfolio_goal: "Ship continuous high-retention apps"
app_weights:
  demo: 60
sensitive_globs:
  - "apps/demo/src/secrets/**"
`
	objectiveYAML := `version: 1
app: demo
display_name: Demo App
owner: eng1
mission: "Convert 75% of visitors through onboarding."
north_star:
  metric: activation_pct
  target: 75
  current: 45
  unit: "%"
  source: posthog
kpis:
  - id: onboarding_completion
    label: Onboarding Completion
    target: 80
    current: 52
    unit: "%"
    workstream: growth
slo_guardrails:
  error_rate_max_pct: 0.5
  p95_latency_ms: 350
  uptime_min_pct: 99.9
workstreams: [product, platform, sre, growth]
observability:
  gcp_service: demo-web
  otel_service_name: apps-demo
`
	if err := os.WriteFile(filepath.Join(tmpRepo, ".darkfactory", "portfolio.yaml"), []byte(portfolioYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRepo, "apps", "demo", "objective.yaml"), []byte(objectiveYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/monorepo",
		DisplayName:   "Acme Monorepo",
		LocalPath:     tmpRepo,
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	gh := newFakeGitHub()
	gh.issues = []GitHubIssue{
		{Number: 10, Title: "Polish demo onboarding copy", Body: "Tighten step 1 CTA", URL: "https://github.com/acme/monorepo/issues/10", State: "open", Labels: []string{"ai-ready", "app:demo", "workstream:growth"}},
		{Number: 11, Title: "Launch paid social campaign", Body: "External spend", URL: "https://github.com/acme/monorepo/issues/11", State: "open", Labels: []string{"needs-human", "app:demo", "workstream:growth"}},
	}
	gh.prs = []GitHubPR{
		{
			Number: 21, Title: "Fix typo in demo hero", URL: "https://github.com/acme/monorepo/pull/21",
			Branch: "agent/claude-hero-copy", HeadSHA: "sha_low_1", Labels: []string{"app:demo", "runner:claude-max"},
			FilesChanged: 1, LinesChanged: 12, TouchedPaths: []string{"apps/demo/src/Hero.tsx"}, CIStatus: "passing",
		},
		{
			Number: 22, Title: "Update terraform IAM policy", URL: "https://github.com/acme/monorepo/pull/22",
			Branch: "agent/claude-tf", HeadSHA: "sha_high_1", Labels: []string{"runner:claude-max"},
			FilesChanged: 1, LinesChanged: 20, TouchedPaths: []string{"infra/terraform/main.tf"}, CIStatus: "passing",
		},
	}

	taskEng := tasks.NewEngine(st, 0)
	eng := &Engine{
		Store:    st,
		Tasks:    taskEng,
		GitHub:   gh,
		Reviewer: &fakeAdversarialReviewer{results: map[int]AdversarialReviewResult{}},
		OwnerUID: 501,
	}

	// 1. Run one full loop tick.
	rep := eng.Tick(ctx, "")
	if rep.ObjectivesScanned != 1 {
		t.Fatalf("expected 1 objective scanned, got %d", rep.ObjectivesScanned)
	}
	if len(rep.AIReadyQueued) != 1 || !strings.Contains(rep.AIReadyQueued[0], "#10") {
		t.Fatalf("expected only ai-ready #10 queued (not needs-human #11), got %v", rep.AIReadyQueued)
	}
	if len(rep.PRsAutoMerged) != 1 || !strings.Contains(rep.PRsAutoMerged[0], "#21") {
		t.Fatalf("expected low-risk PR #21 auto-merged, got %v", rep.PRsAutoMerged)
	}
	if len(rep.PRsEscalated) != 1 || !strings.Contains(rep.PRsEscalated[0], "#22") {
		t.Fatalf("expected high-risk PR #22 escalated despite AI approve, got %v", rep.PRsEscalated)
	}

	// Verify pending human approval was created for escalated PR #22.
	approvals, err := st.ListApprovalsByOwner(ctx, 501, true)
	if err != nil || len(approvals) != 1 {
		t.Fatalf("expected 1 pending human approval for PR #22, got len=%d err=%v", len(approvals), err)
	}

	// 2. Human 1-tap approves needs-human issue #11 -> ai-ready -> queued as worker job.
	job, err := eng.ApproveIssueAIReady(ctx, "acme/monorepo", 11)
	if err != nil || job.GitHubIssueNumber != 11 {
		t.Fatalf("ApproveIssueAIReady failed: job=%+v err=%v", job, err)
	}
	// Verify Worker pull lease works cleanly for Stage 2 split!
	leased, err := st.LeaseNextWorkerJob(ctx, "mac-worker-01", []string{"claude-max", "gemini-ultra"})
	if err != nil || leased == nil || leased.WorkerID != "mac-worker-01" {
		t.Fatalf("LeaseNextWorkerJob failed: %+v err=%v", leased, err)
	}

	// 3. Human 1-tap approves & merges escalated PR #22.
	pr22, err := st.GetPRReviewByNumber(ctx, "acme/monorepo", 22)
	if err != nil {
		t.Fatal(err)
	}
	merged22, err := eng.ApproveAndMergePR(ctx, pr22.ID, "matthew")
	if err != nil || merged22.State != "approved_merged" {
		t.Fatalf("ApproveAndMergePR failed: %+v err=%v", merged22, err)
	}

	// 4. Run Objective Planner -> MUST create `needs-human` ticket (NEVER `ai-ready`!).
	proposals, err := eng.RunPlanner(ctx, "acme/monorepo", true)
	if err != nil || len(proposals) == 0 || !proposals[0].Created {
		t.Fatalf("RunPlanner failed: proposals=%+v err=%v", proposals, err)
	}
	if !hasLabel(proposals[0].Labels, LabelNeedsHuman) || hasLabel(proposals[0].Labels, LabelAIReady) {
		t.Fatalf("planner proposal MUST be labeled needs-human only, got %v", proposals[0].Labels)
	}

	// 5. Parse GCP Cloud Monitoring webhook & run AI SRE Triage -> raises `incident` + `needs-human` GitHub ticket!
	gcpPayload := []byte(`{
		"incident": {
			"incident_id": "gcp-inc-991",
			"policy_name": "Cloud Run 5xx Spike",
			"condition_name": "5xx > 2% for 3m",
			"severity": "CRITICAL",
			"summary": "demo-web returning 502 responses on /api/onboarding",
			"state": "open",
			"resource": {"labels": {"service_name": "demo-web"}}
		}
	}`)
	parsedInc, err := ParseObservabilityWebhook("gcp_monitoring", gcpPayload)
	if err != nil || parsedInc.Severity != "P0" || parsedInc.ServiceName != "demo-web" {
		t.Fatalf("ParseObservabilityWebhook failed: %+v err=%v", parsedInc, err)
	}
	savedInc, err := st.CreateSREIncident(ctx, parsedInc)
	if err != nil {
		t.Fatal(err)
	}
	triaged, err := eng.TriageIncident(ctx, savedInc.ID, true)
	if err != nil || triaged.AppName != "demo" || triaged.Status != "ticket_raised" || triaged.GitHubIssueNumber == 0 {
		t.Fatalf("TriageIncident failed: %+v err=%v", triaged, err)
	}
}

type fakePRStateGitHub struct {
	*fakeGitHub
	prStates map[int]string
}

func (f *fakePRStateGitHub) GetPRState(_ context.Context, _ string, number int) (string, bool, error) {
	st := f.prStates[number]
	return st, st == "MERGED", nil
}

func TestTickReconcilesMergedPRsAndClosedGitHubIssues(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	taskEng := tasks.NewEngine(st, 0)
	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{Name: "acme/demo", LocalPath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	repo, err := st.GetRepoByName(ctx, "acme/demo")
	if err != nil {
		t.Fatal(err)
	}

	// Seed an escalated PR #8 with a backing run + pending approval AND an open needs-human GitHub issue #19.
	if err := st.CreateRun(ctx, &store.Run{
		ID:           "run_pr_8",
		OwnerUID:     1001,
		OwnerLogin:   "eng1@example.invalid",
		Repo:         "acme/demo",
		Branch:       "feat/perf",
		Title:        "PR #8",
		Backend:      "github",
		ActiveRunner: "gemini-ultra",
		State:        "blocked_approval",
	}); err != nil {
		t.Fatal(err)
	}
	ap := &store.Approval{
		RunID:    "run_pr_8",
		OwnerUID: 1001,
		Kind:     "pr_merge",
		Summary:  "Review PR #8",
		Status:   "pending",
	}
	if err := st.CreateApproval(ctx, ap); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertPRReview(ctx, store.PRReview{
		RepoName:   "acme/demo",
		PRNumber:   8,
		Title:      "Perf fixes",
		State:      "escalated_human",
		ApprovalID: ap.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjectIssue(ctx, &store.ProjectIssue{
		RepoID:       repo.ID,
		RepoName:     "acme/demo",
		Source:       "github",
		GitHubNumber: 19,
		Title:        "Stale ticket",
		State:        "open",
		Labels:       []string{LabelNeedsHuman},
	}); err != nil {
		t.Fatal(err)
	}

	// GitHub now reports 0 open PRs (#8 was merged externally) and 0 open issues (#19 was closed).
	fgh := &fakePRStateGitHub{
		fakeGitHub: newFakeGitHub(),
		prStates:   map[int]string{8: "MERGED"},
	}
	eng := NewEngine(st, taskEng, nil, 1001)
	eng.GitHub = fgh

	rep := eng.Tick(ctx, "acme/demo")
	if len(rep.PRsReconciled) != 1 || rep.PRsReconciled[0] != "acme/demo#8->approved_merged" {
		t.Fatalf("expected PR #8 reconciled to approved_merged, got %+v", rep.PRsReconciled)
	}
	if rep.IssuesReconciled != 1 {
		t.Fatalf("expected 1 closed GitHub issue reconciled, got %d", rep.IssuesReconciled)
	}

	pr8, err := st.GetPRReviewByNumber(ctx, "acme/demo", 8)
	if err != nil || pr8.State != "approved_merged" {
		t.Fatalf("PR #8 state should be approved_merged, got %+v err=%v", pr8, err)
	}
	issues, err := st.ListProjectIssues(ctx, "acme/demo")
	if err != nil || len(issues) != 1 || issues[0].State != "closed" {
		t.Fatalf("issue #19 should be reconciled to closed, got %+v err=%v", issues, err)
	}
	pendingAps, _ := st.ListApprovalsByOwner(ctx, 1001, true)
	if len(pendingAps) != 0 {
		t.Fatalf("expected linked pending approval resolved on PR merge reconcile, got %+v", pendingAps)
	}
}

type fakeIssueCloserGitHub struct {
	*fakeGitHub
	closed map[int]string
}

func (f *fakeIssueCloserGitHub) CloseIssue(_ context.Context, _ string, number int, comment string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed == nil {
		f.closed = map[int]string{}
	}
	f.closed[number] = comment
	return nil
}

func TestGHCLIClientCloseIssueAndEngineCloseIssueWithDelivery(t *testing.T) {
	// 1. Verify GHCLIClient.CloseIssue invokes `gh issue close <n> --repo <repo> --reason completed --comment ...`.
	var gotArgs []string
	cli := &GHCLIClient{
		execRunner: func(_ context.Context, args ...string) ([]byte, error) {
			gotArgs = append([]string{}, args...)
			return []byte("✓ Closed issue\n"), nil
		},
	}
	if err := cli.CloseIssue(context.Background(), "hello-d-lee/substrate", 614, "Already merged in PR #615"); err != nil {
		t.Fatalf("CloseIssue returned error: %v", err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"issue close 614", "--repo hello-d-lee/substrate", "--reason completed", "--comment Already merged in PR #615"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in gh args %v", want, gotArgs)
		}
	}

	// 2. Verify Engine.CloseIssueWithDelivery closes on GitHub, strips workflow labels, closes ProjectIssue,
	// updates matching audit findings, and transitions linked GH-614 task to done.
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	taskEng := tasks.NewEngine(st, 0)

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{Name: "hello-d-lee/substrate", LocalPath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	repo, err := st.GetRepoByName(ctx, "hello-d-lee/substrate")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjectIssue(ctx, &store.ProjectIssue{
		RepoID:       repo.ID,
		RepoName:     "hello-d-lee/substrate",
		Source:       "github",
		GitHubNumber: 614,
		Title:        "Mochi Pals scrolling",
		State:        "open",
		Labels:       []string{LabelAIInProgress, LabelAIReady, "app:mochi"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertWorkstreamAudit(ctx, store.WorkstreamAudit{
		RepoName: "hello-d-lee/substrate",
		AppName:  "mochi",
		Findings: []store.AuditFinding{
			{ID: "f-614", Title: "Scrolling", GitHubIssueNumber: 614, WorkflowState: "in_progress"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := taskEng.CreateTask(ctx, tasks.Caller{UID: 1001, Login: "github-loop"}, tasks.CreateTaskReq{
		ID:                "GH-614",
		Repo:              "hello-d-lee/substrate",
		Title:             "Mochi Pals scrolling",
		GitHubIssueNumber: 614,
	}); err != nil {
		t.Fatal(err)
	}

	fgh := &fakeIssueCloserGitHub{
		fakeGitHub: newFakeGitHub(),
		closed:     map[int]string{},
	}
	fgh.issues = []GitHubIssue{
		{Number: 614, Title: "Mochi Pals scrolling", State: "open", Labels: []string{LabelAIInProgress, LabelAIReady, "app:mochi"}},
	}
	eng := NewEngine(st, taskEng, nil, 1001)
	eng.GitHub = fgh

	if err := eng.CloseIssueWithDelivery(ctx, "hello-d-lee/substrate", 614, "matthew", "Fix already merged in PR #615"); err != nil {
		t.Fatalf("CloseIssueWithDelivery failed: %v", err)
	}
	if got := fgh.closed[614]; !strings.Contains(got, "PR #615") {
		t.Fatalf("expected GitHub CloseIssue called for #614, got %q", got)
	}
	if hasLabel(fgh.issues[0].Labels, LabelAIInProgress) || hasLabel(fgh.issues[0].Labels, LabelAIReady) || !hasLabel(fgh.issues[0].Labels, "app:mochi") {
		t.Fatalf("expected workflow labels removed while keeping app:mochi, got %v", fgh.issues[0].Labels)
	}
	issues, err := st.ListProjectIssues(ctx, "hello-d-lee/substrate")
	if err != nil || len(issues) != 1 || issues[0].State != "closed" || hasLabel(issues[0].Labels, LabelAIInProgress) {
		t.Fatalf("expected local ProjectIssue closed with workflow labels stripped, got %+v err=%v", issues, err)
	}
	audits, err := st.ListWorkstreamAudits(ctx, "hello-d-lee/substrate")
	if err != nil || len(audits) != 1 || audits[0].Findings[0].WorkflowState != "delivered" {
		t.Fatalf("expected linked audit finding updated to delivered, got %+v err=%v", audits, err)
	}
	tk, err := taskEng.GetTask(ctx, "GH-614")
	if err != nil || tk.Status != tasks.StatusDone {
		t.Fatalf("expected linked GH-614 task transitioned to done, got %+v err=%v", tk, err)
	}
}

func TestSyncRepoIssuesRequeuesAIReadyAfterCancelledJob(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	taskEng := tasks.NewEngine(st, 0)
	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{Name: "acme/monorepo", LocalPath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	// Seed a previously cancelled job for issue #598 (must NOT block re-queuing!).
	oldJob, err := st.EnqueueWorkerJob(ctx, store.WorkerJob{
		RepoName:          "acme/monorepo",
		GitHubIssueNumber: 598,
		Title:             "Dev costs: Prefect runs all day",
		Status:            "queued",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CancelWorkerJob(ctx, oldJob.ID, "Cancelled earlier"); err != nil {
		t.Fatal(err)
	}

	fgh := newFakeGitHub()
	fgh.issues = []GitHubIssue{
		{Number: 598, Title: "Dev costs: Prefect runs all day", State: "open", Labels: []string{LabelAIReady}},
	}
	eng := NewEngine(st, taskEng, nil, 1001)
	eng.GitHub = fgh

	rep := eng.Tick(ctx, "acme/monorepo")
	if len(rep.AIReadyQueued) != 1 || !strings.HasPrefix(rep.AIReadyQueued[0], "acme/monorepo#598") {
		t.Fatalf("expected ai-ready issue #598 queued despite prior cancelled job, got %+v", rep.AIReadyQueued)
	}
}

func TestTickSyncsCIStatusEvenWhenReviewCappedAndRefreshPRChecks(t *testing.T) {
	// 1. Verify parseRollupChecks extracts per-check details and computes aggregate status accurately.
	stFail, checksFail := parseRollupChecks([]rawRollupCheck{
		{Name: "services", WorkflowName: "pr-checks", Status: "COMPLETED", Conclusion: "FAILURE", DetailsURL: "https://github.com/acme/repo/actions/runs/1/job/1"},
		{Name: "infra", WorkflowName: "pr-checks", Status: "COMPLETED", Conclusion: "SUCCESS"},
		{Name: "pins", WorkflowName: "pr-checks", Status: "COMPLETED", Conclusion: "SKIPPED"},
	})
	if stFail != "failing" || len(checksFail) != 3 || checksFail[0].Name != "services" || checksFail[0].Conclusion != "failure" {
		t.Fatalf("unexpected failing rollup parse: status=%q checks=%+v", stFail, checksFail)
	}
	stPass, checksPass := parseRollupChecks([]rawRollupCheck{
		{Name: "services", WorkflowName: "pr-checks", Status: "COMPLETED", Conclusion: "SUCCESS"},
		{Name: "pins", WorkflowName: "pr-checks", Status: "COMPLETED", Conclusion: "SKIPPED"},
	})
	if stPass != "passing" || len(checksPass) != 2 {
		t.Fatalf("unexpected passing rollup parse: status=%q checks=%+v", stPass, checksPass)
	}

	// 2. Verify Tick Pass 1 updates CIStatus/CIChecks/FilesChanged even on PR #3 when maxFreshReviewsPerRepo=2 caps LLM reviews.
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	taskEng := tasks.NewEngine(st, 0)
	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{Name: "acme/substrate", LocalPath: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	// Seed PR #623 previously stored as failing on old SHA with 34 files.
	seeded623, err := st.UpsertPRReview(ctx, store.PRReview{
		RepoName:     "acme/substrate",
		PRNumber:     623,
		Title:        "AstraSign daily store",
		HeadSHA:      "oldsha111",
		FilesChanged: 34,
		LinesChanged: 884,
		CIStatus:     "failing",
		AIVerdict:    "needs_human",
		State:        "escalated_human",
	})
	if err != nil {
		t.Fatal(err)
	}

	fgh := newFakeGitHub()
	fgh.prs = []GitHubPR{
		{Number: 625, Title: "PR 1", HeadSHA: "sha625", FilesChanged: 1, LinesChanged: 5, TouchedPaths: []string{"README.md"}, CIStatus: "passing"},
		{Number: 626, Title: "PR 2", HeadSHA: "sha626", FilesChanged: 1, LinesChanged: 5, TouchedPaths: []string{"README.md"}, CIStatus: "passing"},
		{
			Number:       623,
			Title:        "AstraSign daily store",
			HeadSHA:      "newsha222",
			FilesChanged: 35,
			LinesChanged: 911,
			TouchedPaths: []string{"services/game/src/store/postgres.ts"},
			CIStatus:     "passing",
			CIChecks: []store.PRCheckItem{
				{Name: "services", Workflow: "pr-checks", Status: "completed", Conclusion: "success"},
				{Name: "all-checks", Workflow: "pr-checks", Status: "completed", Conclusion: "success"},
			},
		},
	}
	eng := NewEngine(st, taskEng, nil, 1001)
	eng.GitHub = fgh
	eng.Reviewer = &fakeAdversarialReviewer{}

	_ = eng.Tick(ctx, "acme/substrate")
	got623, err := st.GetPRReviewByNumber(ctx, "acme/substrate", 623)
	if err != nil {
		t.Fatal(err)
	}
	if got623.CIStatus != "passing" || got623.FilesChanged != 35 || got623.LinesChanged != 911 || len(got623.CIChecks) != 2 {
		t.Fatalf("expected PR #623 CIStatus/CIChecks/diff stats refreshed despite review cap, got %+v", got623)
	}
	if got623.HeadSHA != "oldsha111" {
		t.Fatalf("expected capped PR #623 to keep old HeadSHA so next tick still triggers fresh LLM review, got %q", got623.HeadSHA)
	}

	// 3. Verify RefreshPRChecks updates HeadSHA + CIChecks immediately without invoking an LLM review.
	refreshed, err := eng.RefreshPRChecks(ctx, seeded623.ID)
	if err != nil {
		t.Fatalf("RefreshPRChecks failed: %v", err)
	}
	if refreshed.CIStatus != "passing" || refreshed.HeadSHA != "newsha222" || len(refreshed.CIChecks) != 2 {
		t.Fatalf("unexpected RefreshPRChecks result: %+v", refreshed)
	}
}
