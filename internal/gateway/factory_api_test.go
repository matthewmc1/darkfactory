package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/orca"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

type stubDiffGitHub struct {
	factory.GHCLIClient
	diffs         map[int]string
	closedIssues  map[int]string
	closeIssueErr error
	removedLabels map[int][]string
}

func (s *stubDiffGitHub) GetPRDiff(_ context.Context, _ string, number int) (string, error) {
	return s.diffs[number], nil
}

func (s *stubDiffGitHub) CloseIssue(_ context.Context, _ string, number int, comment string) error {
	if s.closeIssueErr != nil {
		return s.closeIssueErr
	}
	if s.closedIssues == nil {
		s.closedIssues = map[int]string{}
	}
	s.closedIssues[number] = comment
	return nil
}

func (s *stubDiffGitHub) EditIssueLabels(_ context.Context, _ string, number int, _, remove []string) error {
	if s.removedLabels == nil {
		s.removedLabels = map[int][]string{}
	}
	s.removedLabels[number] = append(s.removedLabels[number], remove...)
	return nil
}

func (s *stubDiffGitHub) CheckProjectV2Scope(_ context.Context) (bool, string) {
	return false, "stub"
}

func TestFactoryStatusConfigSREWebhookAndWorkerQueueAPI(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	fEng := factory.NewEngine(st, eng, nil, 1001)

	srv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   eng,
		Factory: fEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "eng1", TailscaleLogin: "eng1@example.invalid", Role: "admin"},
			Store:     st,
		},
	}
	h := srv.Handler()
	req := func(method, target string, body string) *http.Request {
		var r *http.Request
		if body == "" {
			r = httptest.NewRequest(method, target, nil)
		} else {
			r = httptest.NewRequest(method, target, bytes.NewBufferString(body))
		}
		r.RemoteAddr = "127.0.0.1:44123"
		return r
	}

	// 1. GET /api/v1/factory/status returns clean default config and pipeline funnel.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodGet, "/api/v1/factory/status", ""))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/factory/status => %d: %s", rr.Code, rr.Body.String())
	}
	var stResp FactoryStatusResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &stResp); err != nil {
		t.Fatal(err)
	}
	if !stResp.Config.AutoMergeEnabled || stResp.Config.DailyAutoMergeCap != 8 || stResp.Config.MaxCIRetries != 2 {
		t.Fatalf("unexpected default factory loop config: %+v", stResp.Config)
	}

	// 2. PATCH /api/v1/factory/config persists updates.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPatch, "/api/v1/factory/config", `{"daily_auto_merge_cap":5,"max_ci_retries":3,"github_project_owner":"matthewmc1","github_project_number":4}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/factory/config => %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &stResp); err != nil {
		t.Fatal(err)
	}
	if stResp.Config.DailyAutoMergeCap != 5 || stResp.Config.MaxCIRetries != 3 || stResp.Config.GitHubProjectNumber != 4 {
		t.Fatalf("config patch not saved: %+v", stResp.Config)
	}

	// 3. POST /api/v1/sre/webhooks/gcp ingests & triages a GCP Cloud Monitoring incident.
	gcpBody := `{"incident":{"incident_id":"gcp-1","policy_name":"High 5xx Rate","severity":"CRITICAL","summary":"502 spike on /api","state":"open","resource":{"labels":{"service_name":"exotherm-web"}}}}`
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/sre/webhooks/gcp", gcpBody))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/sre/webhooks/gcp => %d: %s", rr.Code, rr.Body.String())
	}
	var incResp struct {
		OK       bool              `json:"ok"`
		Incident store.SREIncident `json:"incident"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &incResp); err != nil || !incResp.OK || incResp.Incident.Severity != "P0" {
		t.Fatalf("unexpected SRE webhook response: %s", rr.Body.String())
	}

	// 4. POST /api/v1/workers/register + lease + complete proves Stage 2 Hub<->Worker contract.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/workers/register", `{"id":"mac-mini-01","hostname":"mac-mini","os":"darwin","arch":"arm64","capabilities":["claude-max","gemini-ultra"],"max_slots":4}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("register worker => %d: %s", rr.Code, rr.Body.String())
	}
	if _, err := st.EnqueueWorkerJob(t.Context(), store.WorkerJob{
		RepoName:        "matthewmc1/darkfactory",
		Title:           "Queued test job",
		PreferredRunner: "claude-max",
	}); err != nil {
		t.Fatal(err)
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/workers/jobs/lease", `{"worker_id":"mac-mini-01","capabilities":["claude-max"]}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("lease job => %d: %s", rr.Code, rr.Body.String())
	}
	var leaseResp struct {
		OK  bool            `json:"ok"`
		Job store.WorkerJob `json:"job"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &leaseResp); err != nil || leaseResp.Job.ID == "" || leaseResp.Job.Status != "leased" {
		t.Fatalf("unexpected lease response: %s", rr.Body.String())
	}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req(http.MethodPost, "/api/v1/workers/jobs/"+leaseResp.Job.ID+"/complete", `{"status":"completed","pr_number":42,"result_summary":"Opened PR #42"}`))
	if rr.Code != http.StatusOK {
		t.Fatalf("complete job => %d: %s", rr.Code, rr.Body.String())
	}

	// 5. Verify GitHub App webhook HMAC enforcement (401 without valid signature, 200 with valid signature).
	t.Setenv("DARKFACTORY_GITHUB_WEBHOOK_SECRET", "test-secret-xyz")
	whBody := `{"action":"labeled","label":{"name":"bug"},"repository":{"full_name":"matthewmc1/darkfactory"}}`
	badReq := req(http.MethodPost, "/api/v1/webhooks/github", whBody)
	badReq.Header.Set("X-GitHub-Event", "issues")
	badReq.Header.Set("X-Hub-Signature-256", "sha256=0000")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, badReq)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid webhook signature, got %d", rr.Code)
	}
	mac := hmac.New(sha256.New, []byte("test-secret-xyz"))
	mac.Write([]byte(whBody))
	goodReq := req(http.MethodPost, "/api/v1/webhooks/github", whBody)
	goodReq.Header.Set("X-GitHub-Event", "issues")
	goodReq.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, goodReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid webhook signature, got %d: %s", rr.Code, rr.Body.String())
	}

	// 6. Verify strict Engineer vs SRE RBAC isolation (Stage 2 GCP split).
	sreSrv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   eng,
		Factory: fEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 2002, Username: "sre1", TailscaleLogin: "sre1@example.invalid", Role: "sre"},
			Store:     st,
		},
	}
	sh := sreSrv.Handler()
	rr = httptest.NewRecorder()
	sh.ServeHTTP(rr, req(http.MethodGet, "/api/v1/sre/incidents", ""))
	if rr.Code != http.StatusOK {
		t.Fatalf("SRE principal should access /api/v1/sre/incidents, got %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	sh.ServeHTTP(rr, req(http.MethodPatch, "/api/v1/factory/config", `{"auto_merge_enabled":false}`))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("SRE principal MUST be forbidden from mutating Hub config, got %d", rr.Code)
	}
}

func TestPRDiffEndpointAndOrcaDeepLink(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	fEng := factory.NewEngine(st, eng, nil, 1001)
	stubGH := &stubDiffGitHub{
		diffs: map[int]string{
			42: "diff --git a/main.go b/main.go\n@@ -1,2 +1,3 @@\n+fmt.Println(\"hello\")\n",
			99: strings.Repeat("+line\n", 15000), // > 64 KiB to test truncation cap
		},
	}
	fEng.GitHub = stubGH

	if err := st.UpsertRepo(t.Context(), &store.RegisteredRepo{
		Name:      "matthewmc1/darkfactory",
		LocalPath: "/workspace/darkfactory",
	}); err != nil {
		t.Fatal(err)
	}
	prNormal, err := st.UpsertPRReview(t.Context(), store.PRReview{
		RepoName: "matthewmc1/darkfactory",
		PRNumber: 42,
		Title:    "Add Orca deep links",
		Branch:   "feat/orca-links",
		State:    "escalated_human",
	})
	if err != nil {
		t.Fatal(err)
	}
	prLarge, err := st.UpsertPRReview(t.Context(), store.PRReview{
		RepoName: "matthewmc1/darkfactory",
		PRNumber: 99,
		Title:    "Huge generated diff",
		Branch:   "feat/huge",
		State:    "escalated_human",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   eng,
		Factory: fEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "eng1", TailscaleLogin: "eng1@example.invalid", Role: "admin"},
			Store:     st,
		},
	}
	h := srv.Handler()
	doGet := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:44123"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr
	}

	// 1. Normal diff returns unified diff + local repo path inside orca://worktree/create link.
	rr := doGet("/api/v1/factory/prs/" + prNormal.ID + "/diff")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET pr diff => %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Diff            string `json:"diff"`
		Truncated       bool   `json:"truncated"`
		OrcaWorktreeURL string `json:"orca_worktree_url"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Truncated || !strings.Contains(resp.Diff, `+fmt.Println("hello")`) {
		t.Fatalf("unexpected diff payload: %+v", resp)
	}
	if !strings.HasPrefix(resp.OrcaWorktreeURL, "orca://worktree/create?") ||
		!strings.Contains(resp.OrcaWorktreeURL, "branch=feat%2Forca-links") ||
		!strings.Contains(resp.OrcaWorktreeURL, "repo=%2Fworkspace%2Fdarkfactory") {
		t.Fatalf("unexpected orca_worktree_url: %q", resp.OrcaWorktreeURL)
	}

	// 2. Oversized diff is capped at 64 KiB and flagged truncated=true.
	rr = doGet("/api/v1/factory/prs/" + prLarge.ID + "/diff")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET large pr diff => %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Truncated || !strings.Contains(resp.Diff, "diff truncated at 64 KiB") {
		t.Fatalf("expected truncated diff notice, got truncated=%v len=%d", resp.Truncated, len(resp.Diff))
	}

	// 3. Unknown PR review ID returns 404.
	rr = doGet("/api/v1/factory/prs/prr_nonexistent/diff")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown pr review, got %d", rr.Code)
	}
}

func TestReadGitHeadInfoSupportsLinkedWorktreeAndBlocksTraversal(t *testing.T) {
	// 1. Linked worktree with commondir resolves branch & SHA from main .git/refs/heads!
	root := t.TempDir()
	mainGit := filepath.Join(root, "main", ".git")
	wtGit := filepath.Join(mainGit, "worktrees", "wt1")
	wtDir := filepath.Join(root, "wt1")
	_ = os.MkdirAll(filepath.Join(mainGit, "refs", "heads"), 0o755)
	_ = os.MkdirAll(wtGit, 0o755)
	_ = os.MkdirAll(wtDir, 0o755)
	_ = os.WriteFile(filepath.Join(mainGit, "refs", "heads", "feat-x"), []byte("abcdef1234567890abcdef1234567890abcdef12\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtGit, "commondir"), []byte("../..\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtGit, "HEAD"), []byte("ref: refs/heads/feat-x\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+wtGit+"\n"), 0o644)

	br, sha := readGitHeadInfo(wtDir)
	if br != "feat-x" || sha != "abcdef1" {
		t.Fatalf("expected linked worktree (feat-x, abcdef1), got (%q, %q)", br, sha)
	}

	// 2. Crafted path traversal ref is rejected cleanly.
	badDir := filepath.Join(root, "bad")
	_ = os.MkdirAll(filepath.Join(badDir, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "secret.txt"), []byte("deadbeef1234567890\n"), 0o644)
	_ = os.WriteFile(filepath.Join(badDir, ".git", "HEAD"), []byte("ref: refs/heads/../../../secret.txt\n"), 0o644)
	_, badSHA := readGitHeadInfo(badDir)
	if badSHA != "" {
		t.Fatalf("expected empty SHA for traversal ref, got %q", badSHA)
	}
}

func TestOrcaStatusSyncAndHandoffAPI(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	fEng := factory.NewEngine(st, eng, nil, 1001)
	stubGH := &stubDiffGitHub{}
	fEng.GitHub = stubGH
	repoDir := t.TempDir()
	if err := st.UpsertRepo(t.Context(), &store.RegisteredRepo{
		Name:      "acme/monorepo",
		LocalPath: repoDir,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertAppObjective(t.Context(), store.AppObjective{
		RepoName:     "acme/monorepo",
		AppName:      "constellation",
		DisplayName:  "AstraSign",
		Mission:      "Nightly puzzle",
		ManifestPath: "apps/constellation/objective.yaml",
	}); err != nil {
		t.Fatal(err)
	}

	mockOrca := &orca.Bridge{
		RunExec: func(_ context.Context, args ...string) ([]byte, error) {
			cmd := strings.Join(args[:min(len(args), 2)], " ")
			switch cmd {
			case "status":
				return []byte("appRunning: true\nruntimeState: ready\ngraphState: ready\nruntimeId: rt-test\n"), nil
			case "repo list":
				return []byte(`{"ok":true,"result":{"repos":[{"id":"r1","path":"` + repoDir + `","displayName":"monorepo","kind":"git"}]}}`), nil
			case "agent installed":
				return []byte(`{"ok":true,"result":{"agents":[{"id":"claude","name":"Claude","default":true}]}}`), nil
			case "worktree list":
				return []byte(`{"ok":true,"result":{"worktrees":[{"id":"r1::/wt/app-constellation","repoId":"r1","path":"/wt/app-constellation","branch":"app-constellation","displayName":"AstraSign · apps/constellation","isMainWorktree":false,"isArchived":false}]}}`), nil
			case "agent list":
				return []byte(`{"ok":true,"result":{"agents":[{"orcaSessionId":"orca_session_id:s1","surface":"chat"}]}}`), nil
			default:
				return []byte(`{"ok":true,"result":{}}`), nil
			}
		},
	}

	srv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   eng,
		Factory: fEng,
		Orca:    mockOrca,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "eng1", TailscaleLogin: "eng1@example.invalid", Role: "admin"},
			Store:     st,
		},
	}
	h := srv.Handler()
	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.RemoteAddr = "127.0.0.1:44123"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr
	}

	rr := doReq(http.MethodPost, "/api/v1/orca/sync", `{}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"acme/monorepo"`) {
		t.Fatalf("POST /api/v1/orca/sync => %d: %s", rr.Code, rr.Body.String())
	}
	rr = doReq(http.MethodPost, "/api/v1/orca/handoff", `{"kind":"app","repo_name":"acme/monorepo","app_name":"constellation"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"continued_thread"`) {
		t.Fatalf("POST /api/v1/orca/handoff => %d: %s", rr.Code, rr.Body.String())
	}

	// Verify handoff automatically recorded an AutomationSession linked to the Orca workspace/session!
	rr = doReq(http.MethodGet, "/api/v1/factory/sessions?repo=acme/monorepo&app=constellation", "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"orca_handoff"`) || !strings.Contains(rr.Body.String(), `"orca_session_id:s1"`) {
		t.Fatalf("expected Orca handoff context session recorded, got %d: %s", rr.Code, rr.Body.String())
	}

	// Verify full Worker Job -> Context Session -> Delivery Review flow (mobile + desktop).
	job, err := st.EnqueueWorkerJob(t.Context(), store.WorkerJob{
		RepoName:          "acme/monorepo",
		AppName:           "constellation",
		GitHubIssueNumber: 77,
		Title:             "Add streak reminder banner",
		Prompt:            "Implement nightly streak banner inside apps/constellation",
		PreferredRunner:   "claude-max",
		ScopePaths:        []string{"apps/constellation/**"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rr = doReq(http.MethodPost, "/api/v1/workers/jobs/lease", `{"worker_id":"mac-1","capabilities":["claude-max"]}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("lease => %d: %s", rr.Code, rr.Body.String())
	}
	rr = doReq(http.MethodPost, "/api/v1/workers/jobs/"+job.ID+"/complete", `{"status":"completed","runner":"claude-max","branch":"agent/gh-77-banner","pr_number":88,"pr_url":"https://github.com/acme/monorepo/pull/88","result_summary":"Opened PR #88","execution_output":"Edited StreakBanner.tsx","verify_output":"vitest: 12 passed"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("complete => %d: %s", rr.Code, rr.Body.String())
	}

	rr = doReq(http.MethodGet, "/api/v1/factory/sessions?delivery_status=awaiting_review", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("list sessions => %d: %s", rr.Code, rr.Body.String())
	}
	var listResp struct {
		Sessions []store.AutomationSession `json:"sessions"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil || len(listResp.Sessions) == 0 {
		t.Fatalf("expected awaiting_review worker context session, got %s", rr.Body.String())
	}
	wsess := listResp.Sessions[0]
	if wsess.JobID != job.ID || wsess.PRNumber != 88 || len(wsess.Transcript) < 3 {
		t.Fatalf("unexpected worker session transcript/delivery: %+v", wsess)
	}

	// Mobile/desktop reviewer reviews and marks the automation session delivered (closing linked issue #77).
	rr = doReq(http.MethodPost, "/api/v1/factory/sessions/"+wsess.ID+"/review", `{"decision":"delivered","note":"Reviewed diff and tests on mobile"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"delivery_status":"delivered"`) || !strings.Contains(rr.Body.String(), `"review_state":"approved"`) || !strings.Contains(rr.Body.String(), `"closed_issue_number":77`) {
		t.Fatalf("review session => %d: %s", rr.Code, rr.Body.String())
	}
	if _, closed := stubGH.closedIssues[77]; !closed {
		t.Fatalf("expected linked GitHub issue #77 closed on session delivery, got %+v", stubGH.closedIssues)
	}
}

func TestReviewAutomationSessionClosesLinkedGitHubIssue(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	fEng := factory.NewEngine(st, eng, nil, 1001)
	stubGH := &stubDiffGitHub{}
	fEng.GitHub = stubGH

	if err := st.UpsertRepo(t.Context(), &store.RegisteredRepo{
		Name:      "hello-d-lee/substrate",
		LocalPath: t.TempDir(),
	}); err != nil {
		t.Fatal(err)
	}
	repo, err := st.GetRepoByName(t.Context(), "hello-d-lee/substrate")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjectIssue(t.Context(), &store.ProjectIssue{
		RepoID:       repo.ID,
		RepoName:     "hello-d-lee/substrate",
		Source:       "github",
		GitHubNumber: 614,
		Title:        "Mochi Pals scrolling",
		State:        "open",
		Labels:       []string{factory.LabelAIInProgress},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.CreateTask(t.Context(), tasks.Caller{UID: 1001, Login: "github-loop"}, tasks.CreateTaskReq{
		ID:                "GH-614",
		Repo:              "hello-d-lee/substrate",
		Title:             "Mochi Pals scrolling",
		GitHubIssueNumber: 614,
	}); err != nil {
		t.Fatal(err)
	}
	sess, err := st.UpsertAutomationSession(t.Context(), store.AutomationSession{
		Kind:            "worker_job",
		RepoName:        "hello-d-lee/substrate",
		Title:           "Mochi Pals scrolling",
		IssueNumber:     614,
		DeliveryStatus:  "awaiting_review",
		DeliverySummary: "Completed cleanly (no repository changes needed — already fixed in PR #615).",
		ReviewState:     "pending",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   eng,
		Factory: fEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "matthew", TailscaleLogin: "matthew@local.dev", Role: "admin"},
			Store:     st,
		},
	}
	h := srv.Handler()
	postReview := func(sessID, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/factory/sessions/"+sessID+"/review", bytes.NewBufferString(body))
		r.RemoteAddr = "127.0.0.1:44123"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		return rr
	}

	// 1. If GitHub close fails, endpoint returns 502 and leaves session awaiting_review so user can retry.
	stubGH.closeIssueErr = os.ErrPermission
	rr := postReview(sess.ID, `{"decision":"delivered"}`)
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when GitHub close fails, got %d: %s", rr.Code, rr.Body.String())
	}
	stillPending, err := st.GetAutomationSession(t.Context(), sess.ID)
	if err != nil || stillPending.DeliveryStatus != "awaiting_review" {
		t.Fatalf("session should stay awaiting_review on GitHub close error, got %+v err=%v", stillPending, err)
	}

	// 2. When GitHub close succeeds, issue #614 is closed, local ProjectIssue + GH-614 task updated, and transcript records closure.
	stubGH.closeIssueErr = nil
	rr = postReview(sess.ID, `{"decision":"delivered"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on session delivery review, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		OK                bool                    `json:"ok"`
		ClosedIssueNumber int                     `json:"closed_issue_number"`
		Session           store.AutomationSession `json:"session"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK || resp.ClosedIssueNumber != 614 || resp.Session.DeliveryStatus != "delivered" {
		t.Fatalf("unexpected delivery review response: %+v", resp)
	}
	if comment, ok := stubGH.closedIssues[614]; !ok || !strings.Contains(comment, "PR #615") {
		t.Fatalf("expected GitHub issue #614 closed with delivery summary comment, got %q (ok=%v)", comment, ok)
	}
	hasClosedStep := false
	for _, entry := range resp.Session.Transcript {
		if strings.Contains(entry.Summary, "Closed GitHub issue hello-d-lee/substrate#614 as completed") {
			hasClosedStep = true
			break
		}
	}
	if !hasClosedStep {
		t.Fatalf("expected closed-issue transcript entry, got %+v", resp.Session.Transcript)
	}
	issues, _ := st.ListProjectIssues(t.Context(), "hello-d-lee/substrate")
	if len(issues) != 1 || issues[0].State != "closed" {
		t.Fatalf("expected local ProjectIssue #614 closed, got %+v", issues)
	}
	tk, err := eng.GetTask(t.Context(), "GH-614")
	if err != nil || tk.Status != tasks.StatusDone {
		t.Fatalf("expected GH-614 task done, got %+v err=%v", tk, err)
	}
}
