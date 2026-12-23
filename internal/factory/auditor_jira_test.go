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

type mockAuditGitHub struct {
	mu            sync.Mutex
	nextNum       int
	createdTitles []string
	labelSwaps    []int
}

func (m *mockAuditGitHub) EnsureStandardLabels(_ context.Context, _ string) error { return nil }
func (m *mockAuditGitHub) ListOpenIssues(_ context.Context, _ string) ([]GitHubIssue, error) {
	return nil, nil
}
func (m *mockAuditGitHub) CreateIssue(_ context.Context, repo, title, _ string, _ []string) (int, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextNum++
	m.createdTitles = append(m.createdTitles, title)
	return m.nextNum, "https://github.com/" + repo + "/issues/" + string(rune('0'+m.nextNum)), nil
}
func (m *mockAuditGitHub) EditIssueLabels(_ context.Context, _ string, number int, _, _ []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.labelSwaps = append(m.labelSwaps, number)
	return nil
}
func (m *mockAuditGitHub) ListOpenPRs(_ context.Context, _ string) ([]GitHubPR, error) { return nil, nil }
func (m *mockAuditGitHub) GetPRDiff(_ context.Context, _ string, _ int) (string, error) { return "", nil }
func (m *mockAuditGitHub) CommentPR(_ context.Context, _ string, _ int, _ string) error { return nil }
func (m *mockAuditGitHub) EditPRLabels(_ context.Context, _ string, _ int, _, _ []string) error {
	return nil
}
func (m *mockAuditGitHub) SquashMergePR(_ context.Context, _ string, _ int, _ string) error { return nil }
func (m *mockAuditGitHub) CheckProjectV2Scope(_ context.Context) (bool, string)            { return false, "mock" }
func (m *mockAuditGitHub) MirrorToProjectV2(_ context.Context, _ string, _ int, _ string) error {
	return nil
}

func TestRunPillarAuditsAndPromoteFinding(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	repoDir := t.TempDir()
	appDir := filepath.Join(repoDir, "apps", "billing")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, "AGENTS.md"), []byte("# rules\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte(".env\n"), 0o644)
	manifest := `version: 1
app: billing
display_name: Billing Core
owner: ops
mission: Keep billing reliable and bounded.
north_star:
  metric: checkout_success_pct
  target: 99.5
  current: 40.0
  unit: "%"
slo_guardrails:
  error_rate_max_pct: 0.5
  p95_latency_ms: 0
  monthly_spend_cap_usd: 0
`
	if err := os.WriteFile(filepath.Join(appDir, "objective.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/platform",
		DisplayName:   "Acme Platform",
		LocalPath:     repoDir,
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	gh := &mockAuditGitHub{}
	eng := NewEngine(st, tasks.NewEngine(st, 0), nil, 1001)
	eng.GitHub = gh

	rep, err := eng.RunPillarAudits(ctx, "acme/platform", false)
	if err != nil {
		t.Fatalf("RunPillarAudits failed: %v", err)
	}
	if len(rep.Audits) != 2 {
		t.Fatalf("expected app + repo rollup audits (2), got %d", len(rep.Audits))
	}
	if rep.SessionID == "" {
		t.Fatalf("expected pillar_audit automation context session to be created")
	}

	var appAudit store.WorkstreamAudit
	for _, a := range rep.Audits {
		if a.AppName == "billing" {
			appAudit = a
		}
	}
	if appAudit.OverallScore <= 0 || len(appAudit.Findings) < 3 {
		t.Fatalf("expected scores & findings for missing SLO/spend cap/goal gap, got %+v", appAudit)
	}

	// Promote first finding directly to ai-ready -> creates GitHub issue, queues WorkerJob, records Context Session.
	finding, job, sess, err := eng.PromoteAuditFinding(ctx, "acme/platform", "billing", appAudit.Findings[0].ID, true, "eng1@local")
	if err != nil {
		t.Fatalf("PromoteAuditFinding failed: %v", err)
	}
	if !finding.TicketCreated || finding.GitHubIssueNumber == 0 {
		t.Fatalf("expected GitHub issue to be created, got %+v", finding)
	}
	if job == nil || job.Status != "queued" {
		t.Fatalf("expected queued WorkerJob, got %+v", job)
	}
	if sess == nil || sess.TriggerSource != "pillar_audit" {
		t.Fatalf("expected pillar_audit Context Session, got %+v", sess)
	}
}

func TestJiraBridgePromoteToAIReadyAndSync(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/platform",
		DisplayName:   "Acme Platform",
		LocalPath:     t.TempDir(),
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var orcaCalls []string
	jb := NewJiraBridge()
	jb.ExecOrca = func(_ context.Context, args ...string) ([]byte, error) {
		mu.Lock()
		orcaCalls = append(orcaCalls, strings.Join(args, " "))
		mu.Unlock()
		if len(args) > 0 && args[0] == "connection" {
			return []byte(`{"ok":true,"result":{"connected":true,"sites":[{"url":"https://acme.atlassian.net","name":"Acme"}]}}`), nil
		}
		if len(args) > 0 && args[0] == "list" {
			return []byte(`{"ok":true,"result":{"issues":[{"key":"EXO-101","summary":"Rotate JWT signing keys","status":"To Do","priority":"High","labels":["needs-human","app:auth"]}]}}`), nil
		}
		return []byte(`{"ok":true}`), nil
	}

	cfg, _ := st.SaveJiraConfig(ctx, store.JiraConfig{
		Enabled:        true,
		Mode:           "auto",
		DefaultRepo:    "acme/platform",
		AIReadyLabel:   "ai-ready",
		AIReadyStatus:  "In Progress",
		MirrorToGitHub: true,
	})

	fetched, mode, err := jb.FetchTickets(ctx, cfg)
	if err != nil || mode != "orca_jira" || len(fetched) != 1 {
		t.Fatalf("FetchTickets failed: mode=%s len=%d err=%v", mode, len(fetched), err)
	}
	if _, err := st.UpsertJiraTicket(ctx, fetched[0]); err != nil {
		t.Fatal(err)
	}

	gh := &mockAuditGitHub{}
	eng := NewEngine(st, tasks.NewEngine(st, 0), nil, 1001)
	eng.GitHub = gh

	tk, job, sess, err := eng.PromoteJiraTicketAIReady(ctx, jb, "EXO-101", "acme/platform", "auth", "eng1@local")
	if err != nil {
		t.Fatalf("PromoteJiraTicketAIReady failed: %v", err)
	}
	if tk.WorkflowState != "ai_ready" || tk.GitHubIssueNumber == 0 || job.TaskID != "EXO-101" {
		t.Fatalf("unexpected promoted Jira ticket/job: tk=%+v job=%+v", tk, job)
	}
	if sess.TriggerSource != "jira" || sess.JobID != job.ID {
		t.Fatalf("expected jira automation session, got %+v", sess)
	}

	// Verify remote Orca Jira label add + status transition were invoked.
	mu.Lock()
	joined := strings.Join(orcaCalls, " | ")
	mu.Unlock()
	if !strings.Contains(joined, "label add EXO-101 --label ai-ready") {
		t.Fatalf("expected orca jira label add call, got: %s", joined)
	}

	// Merging the linked GitHub PR automatically transitions the Jira ticket to delivered.
	eng.RecordPRDeliveredSession(ctx, store.PRReview{
		RepoName: "acme/platform",
		PRNumber: 77,
		PRURL:    "https://github.com/acme/platform/pull/77",
		Title:    "[EXO-101] Rotate JWT signing keys",
		State:    "approved_merged",
	}, "eng1@local", "merged")
	updatedTk, err := st.GetJiraTicket(ctx, "EXO-101")
	if err != nil || updatedTk.WorkflowState != "delivered" || updatedTk.PRNumber != 77 {
		t.Fatalf("expected Jira ticket delivered with PR #77, got %+v (err=%v)", updatedTk, err)
	}
}
