package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

type stubAuditGH struct {
	factory.GHCLIClient
	nextNum int
}

func (s *stubAuditGH) CreateIssue(_ context.Context, repo, _, _ string, _ []string) (int, string, error) {
	s.nextNum++
	return s.nextNum, "https://github.com/" + repo + "/issues/1", nil
}
func (s *stubAuditGH) EditIssueLabels(_ context.Context, _ string, _ int, _, _ []string) error {
	return nil
}
func (s *stubAuditGH) CheckProjectV2Scope(_ context.Context) (bool, string) { return false, "stub" }

func TestPillarAuditsAndJiraWorkflowHTTPAPI(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	repoDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(repoDir, "apps", "web"), 0o755)
	_ = os.WriteFile(filepath.Join(repoDir, "apps", "web", "objective.yaml"), []byte("version: 1\napp: web\ndisplay_name: Web\nnorth_star:\n  metric: activation\n  target: 50\n  current: 20\n"), 0o644)
	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/app",
		DisplayName:   "Acme App",
		LocalPath:     repoDir,
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	eng := tasks.NewEngine(st, 0)
	fEng := factory.NewEngine(st, eng, nil, 1001)
	fEng.GitHub = &stubAuditGH{}

	jb := factory.NewJiraBridge()
	jb.ExecOrca = func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(`{"ok":true,"result":{"connected":false}}`), nil
	}

	srv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   eng,
		Factory: fEng,
		Jira:    jb,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "eng1", TailscaleLogin: "eng1@example.invalid", Role: "admin"},
			Store:     st,
		},
	}
	h := srv.Handler()
	req := func(method, target, body string) *http.Request {
		var r *http.Request
		if body == "" {
			r = httptest.NewRequest(method, target, nil)
		} else {
			r = httptest.NewRequest(method, target, bytes.NewBufferString(body))
		}
		r.RemoteAddr = "127.0.0.1:44123"
		return r
	}

	// 1. Run Pillar Audits via HTTP.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/factory/audits/run", `{"repo":"acme/app","create_backlog_tickets":false}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/factory/audits/run => %d: %s", rr.Code, rr.Body.String())
	}
	var auditResp struct {
		OK     bool                   `json:"ok"`
		Report factory.AuditRunReport `json:"report"`
		Status FactoryStatusResponse  `json:"status"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &auditResp); err != nil {
		t.Fatal(err)
	}
	if len(auditResp.Status.Audits) < 2 {
		t.Fatalf("expected repo + app audits in factory status, got %d", len(auditResp.Status.Audits))
	}

	// 2. Promote an audit finding into an ai-ready backlog task.
	var findingID string
	for _, a := range auditResp.Status.Audits {
		if a.AppName == "web" && len(a.Findings) > 0 {
			findingID = a.Findings[0].ID
			break
		}
	}
	if findingID == "" {
		t.Fatalf("expected at least one finding for apps/web")
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/factory/audits/promote-gap", `{"repo_name":"acme/app","app_name":"web","finding_id":"`+findingID+`","ai_ready":true}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/factory/audits/promote-gap => %d: %s", rr.Code, rr.Body.String())
	}

	// 3. Import a Jira ticket directly and move it to ai-ready via HTTP.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/factory/jira/tickets", `{"key":"EXO-202","title":"Enforce auth rate limit","repo_name":"acme/app","app_name":"web"}`))
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/factory/jira/tickets => %d: %s", rr.Code, rr.Body.String())
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/factory/jira/tickets/EXO-202/ai-ready", `{"repo_name":"acme/app","app_name":"web"}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/factory/jira/tickets/EXO-202/ai-ready => %d: %s", rr.Code, rr.Body.String())
	}
	var promoResp struct {
		OK     bool                  `json:"ok"`
		Ticket store.JiraTicket      `json:"ticket"`
		Status FactoryStatusResponse `json:"status"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &promoResp); err != nil {
		t.Fatal(err)
	}
	if promoResp.Ticket.WorkflowState != "ai_ready" || promoResp.Ticket.GitHubIssueNumber == 0 {
		t.Fatalf("expected ai_ready Jira ticket mirrored to GitHub, got %+v", promoResp.Ticket)
	}
	if promoResp.Status.Funnel.JiraAIReady != 1 {
		t.Fatalf("expected funnel jira_ai_ready=1, got %+v", promoResp.Status.Funnel)
	}

	// 4. Verify worker restart orphan recovery (reclaim_orphans) & manual job requeue!
	leasedJob, err := st.LeaseNextWorkerJob(ctx, "darwin-test-worker", nil)
	if err != nil || leasedJob == nil {
		t.Fatalf("expected queued job to lease, got job=%v err=%v", leasedJob, err)
	}
	if _, err := st.CompleteWorkerJob(ctx, leasedJob.ID, "running", "", 0, "", "Preparing worktree"); err != nil {
		t.Fatal(err)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/workers/register", `{"id":"darwin-test-worker","hostname":"test.local","active_slots":0,"reclaim_orphans":true}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/workers/register => %d: %s", rr.Code, rr.Body.String())
	}
	var regResp struct {
		RequeuedOrphans int `json:"requeued_orphans"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &regResp)
	if regResp.RequeuedOrphans != 1 {
		t.Fatalf("expected 1 orphaned running job to be re-queued on worker restart, got %d", regResp.RequeuedOrphans)
	}

	// 5. Verify per-product Goal Breakdown + single-proposal dispatch to ai-ready.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/factory/planner/dispatch", `{"proposal":{"repo_name":"acme/app","app_name":"web","workstream":"growth","title":"[web][growth] Close activation gap","body_markdown":"Plan details","expected_impact":"Move activation 20% -> 50%"},"ai_ready":true}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/factory/planner/dispatch => %d: %s", rr.Code, rr.Body.String())
	}

	// 6. Verify Live Build X-Ray inspection & cancel endpoints.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodGet, "/api/v1/workers/jobs/"+leasedJob.ID+"/live", ""))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/workers/jobs/{id}/live => %d: %s", rr.Code, rr.Body.String())
	}
	var liveResp WorkerJobLiveResp
	if err := json.Unmarshal(rr.Body.Bytes(), &liveResp); err != nil || liveResp.Stage != "queued" {
		t.Fatalf("unexpected live build snapshot: %+v (err=%v)", liveResp, err)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/workers/jobs/"+leasedJob.ID+"/cancel", `{}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/workers/jobs/{id}/cancel => %d: %s", rr.Code, rr.Body.String())
	}
}
