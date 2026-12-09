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
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/broker"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/notify"
	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestGatewayEndToEndTasksRunsApprovalsAndOwnerIsolation(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"), filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	taskEng := tasks.NewEngine(st, 15*time.Minute)
	vapid, err := notify.LoadOrCreateVAPIDKeys(filepath.Join(dir, "vapid.json"), "mailto:ops@darkfactory.invalid")
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultHostConfig()
	cfg.BaseWorkdir = dir
	cfg.Notify.PublicBaseURL = "https://df.tailnet.ts.net"

	localBrk := broker.NewLocalBroker(
		1001, "eng1@example.invalid", "eng-one", dir, "df", "", cfg.Notify.PublicBaseURL,
		st, taskEng, map[string]mux.SessionBackend{}, nil, false,
	)

	devAuth := &auth.DevLoopbackAuth{
		Principal: auth.Principal{UID: 1001, Username: "eng-one", TailscaleLogin: "eng1@example.invalid", Role: "admin"},
		Store:     st,
	}

	srv := &Server{
		Config: cfg,
		Store:  st,
		Tasks:  taskEng,
		Auth:   devAuth,
		ResolveBroker: func(_ auth.Principal) (broker.Broker, error) {
			return localBrk, nil
		},
		Services: services.NewCollector(st, nil),
		Notify:   &notify.Dispatcher{Store: st, VAPID: vapid},
	}
	h := srv.Handler()

	doReq := func(method, target string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, target, &buf)
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Health check works without auth.
	if rec := doReq(http.MethodGet, "/healthz", nil); rec.Code != http.StatusOK {
		t.Fatalf("/healthz returned %d", rec.Code)
	}

	// 2. Create two overlapping tasks via API.
	rec1 := doReq(http.MethodPost, "/api/v1/tasks", map[string]any{
		"id":            "DF-101",
		"repo":          "org/payments",
		"title":         "Add retry middleware",
		"spec_markdown": "Add exponential backoff",
		"scope_paths":   []string{"internal/retry/**"},
	})
	if rec1.Code != http.StatusCreated {
		t.Fatalf("create task 1 failed: %d %s", rec1.Code, rec1.Body.String())
	}
	rec2 := doReq(http.MethodPost, "/api/v1/tasks", map[string]any{
		"id":            "DF-102",
		"repo":          "org/payments",
		"title":         "Tune retry jitter",
		"spec_markdown": "Add jitter",
		"scope_paths":   []string{"internal/retry/backoff.go"},
	})
	if rec2.Code != http.StatusCreated {
		t.Fatalf("create task 2 failed: %d", rec2.Code)
	}

	// 3. Spawn a run bound to DF-101 -> claims DF-101 atomically.
	spawnRec := doReq(http.MethodPost, "/api/v1/runs", map[string]any{
		"task_id":       "DF-101",
		"repo":          "org/payments",
		"title":         "Add retry middleware",
		"runner":        "claude-max",
		"simulate_only": true,
	})
	if spawnRec.Code != http.StatusCreated {
		t.Fatalf("spawn run failed: %d %s", spawnRec.Code, spawnRec.Body.String())
	}
	var spawned store.Run
	_ = json.Unmarshal(spawnRec.Body.Bytes(), &spawned)

	// 4. Attempting to spawn a run bound to overlapping DF-102 MUST return 409 Conflict!
	conflictRec := doReq(http.MethodPost, "/api/v1/runs", map[string]any{
		"task_id":       "DF-102",
		"repo":          "org/payments",
		"title":         "Tune retry jitter",
		"runner":        "gemini-ultra",
		"simulate_only": true,
	})
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for overlapping scope task, got %d %s", conflictRec.Code, conflictRec.Body.String())
	}

	// 5. Create & resolve approval -> task enters approval_hold then resumes active.
	aprRec := doReq(http.MethodPost, "/api/v1/approvals", map[string]any{
		"run_id":          spawned.ID,
		"kind":            "destructive_cmd",
		"summary":         "Run DB migration",
		"command_preview": "migrate up",
	})
	if aprRec.Code != http.StatusCreated {
		t.Fatalf("create approval failed: %d %s", aprRec.Code, aprRec.Body.String())
	}
	var ap store.Approval
	_ = json.Unmarshal(aprRec.Body.Bytes(), &ap)

	tkBlocked, _ := taskEng.GetTask(context.Background(), "DF-101")
	if tkBlocked.LeaseMode != tasks.LeaseApprovalHold {
		t.Fatalf("expected task lease_mode=approval_hold, got %s", tkBlocked.LeaseMode)
	}

	resRec := doReq(http.MethodPost, "/api/v1/approvals/"+ap.ID+"/resolve", map[string]any{
		"decision": "approved",
		"note":     "looks good from phone",
	})
	if resRec.Code != http.StatusOK {
		t.Fatalf("resolve approval failed: %d %s", resRec.Code, resRec.Body.String())
	}

	// 6. Mint read-only share link and verify read-only viewer CANNOT call mutating endpoints.
	shareRec := doReq(http.MethodPost, "/api/v1/runs/"+spawned.ID+"/share", nil)
	if shareRec.Code != http.StatusCreated {
		t.Fatalf("create share failed: %d", shareRec.Code)
	}
	var shareBody struct{ ShareURL string `json:"share_url"` }
	_ = json.Unmarshal(shareRec.Body.Bytes(), &shareBody)
	tokIdx := bytes.Index([]byte(shareBody.ShareURL), []byte("share="))
	shareTok := shareBody.ShareURL[tokIdx+6:]

	readRec := doReq(http.MethodGet, "/api/v1/runs/"+spawned.ID+"?share="+shareTok, nil)
	if readRec.Code != http.StatusOK {
		t.Fatalf("read-only share view failed: %d %s", readRec.Code, readRec.Body.String())
	}
	mutRec := doReq(http.MethodPost, "/api/v1/runs/"+spawned.ID+"/stop?share="+shareTok, nil)
	if mutRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for read-only share mutation, got %d", mutRec.Code)
	}

	// 7. Task edit, comment, and subtask endpoints.
	newTitle := "Add idempotent retry middleware"
	patchRec := doReq(http.MethodPatch, "/api/v1/tasks/DF-101", map[string]any{
		"title":         newTitle,
		"priority":      0,
		"labels":        []string{"backend", "critical"},
		"update_labels": true,
	})
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH task failed: %d %s", patchRec.Code, patchRec.Body.String())
	}
	commentRec := doReq(http.MethodPost, "/api/v1/tasks/DF-101/comments", map[string]string{
		"body": "Keep max retry attempts capped at 5.",
	})
	if commentRec.Code != http.StatusCreated {
		t.Fatalf("POST task comment failed: %d %s", commentRec.Code, commentRec.Body.String())
	}
	subRec := doReq(http.MethodPost, "/api/v1/tasks", map[string]any{
		"id":            "DF-101A",
		"parent_id":     "DF-101",
		"repo":          "org/payments",
		"title":         "Add retry metrics",
		"spec_markdown": "Emit prometheus counter",
	})
	if subRec.Code != http.StatusCreated {
		t.Fatalf("create subtask failed: %d %s", subRec.Code, subRec.Body.String())
	}
	subListRec := doReq(http.MethodGet, "/api/v1/tasks/DF-101/subtasks", nil)
	if subListRec.Code != http.StatusOK || !bytes.Contains(subListRec.Body.Bytes(), []byte("DF-101A")) {
		t.Fatalf("list subtasks failed: %d %s", subListRec.Code, subListRec.Body.String())
	}

	// 8. Custom service probe registration + sparkline history.
	probeRec := doReq(http.MethodPost, "/api/v1/services/probes", map[string]any{
		"name":       "checkout-api (staging)",
		"kind":       "staging",
		"health_url": "internal://healthz",
		"repo":       "org/payments",
	})
	if probeRec.Code != http.StatusCreated {
		t.Fatalf("create service probe failed: %d %s", probeRec.Code, probeRec.Body.String())
	}
	svcListRec := doReq(http.MethodGet, "/api/v1/services", nil)
	if svcListRec.Code != http.StatusOK || !bytes.Contains(svcListRec.Body.Bytes(), []byte("checkout-api (staging)")) {
		t.Fatalf("list services missing custom probe: %d %s", svcListRec.Code, svcListRec.Body.String())
	}

	// 9. Isolation manifest, policy-check dry-run, and drift-check endpoints on active run.
	inspectRec := doReq(http.MethodGet, "/api/v1/runs/"+spawned.ID, nil)
	if inspectRec.Code != http.StatusOK || !bytes.Contains(inspectRec.Body.Bytes(), []byte(`"isolation"`)) {
		t.Fatalf("expected isolation manifest in run inspect: %d %s", inspectRec.Code, inspectRec.Body.String())
	}
	safePolicy := doReq(http.MethodPost, "/api/v1/runs/"+spawned.ID+"/policy-check", map[string]any{
		"command":      "go test -race ./...",
		"enforce_gate": false,
	})
	if safePolicy.Code != http.StatusOK || !bytes.Contains(safePolicy.Body.Bytes(), []byte(`"allowed":true`)) {
		t.Fatalf("expected safe policy check allowed: %d %s", safePolicy.Code, safePolicy.Body.String())
	}
	blockedPolicy := doReq(http.MethodPost, "/api/v1/runs/"+spawned.ID+"/policy-check", map[string]any{
		"command":      "git push --force origin main",
		"enforce_gate": false,
	})
	if blockedPolicy.Code != http.StatusOK || !bytes.Contains(blockedPolicy.Body.Bytes(), []byte(`"requires_approval":true`)) {
		t.Fatalf("expected force push policy check blocked: %d %s", blockedPolicy.Code, blockedPolicy.Body.String())
	}
	driftRec := doReq(http.MethodPost, "/api/v1/runs/"+spawned.ID+"/drift-check", map[string]any{})
	if driftRec.Code != http.StatusOK || !bytes.Contains(driftRec.Body.Bytes(), []byte(`"scope_drift_files"`)) {
		t.Fatalf("expected drift check response: %d %s", driftRec.Code, driftRec.Body.String())
	}

	// 10. Repository registry endpoints (register temp git repo -> list -> init -> delete).
	tempRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tempRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	regRec := doReq(http.MethodPost, "/api/v1/repos", map[string]any{
		"name":       "org/demo-service",
		"local_path": tempRepo,
	})
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register repo failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var regResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &regResp)
	listRepoRec := doReq(http.MethodGet, "/api/v1/repos", nil)
	if listRepoRec.Code != http.StatusOK || !bytes.Contains(listRepoRec.Body.Bytes(), []byte("org/demo-service")) {
		t.Fatalf("list repos failed: %d %s", listRepoRec.Code, listRepoRec.Body.String())
	}
	initRepoRec := doReq(http.MethodPost, "/api/v1/repos/"+regResp.ID+"/init", map[string]any{})
	if initRepoRec.Code != http.StatusOK || !bytes.Contains(initRepoRec.Body.Bytes(), []byte("pipeline.yaml")) {
		t.Fatalf("init repo failed: %d %s", initRepoRec.Code, initRepoRec.Body.String())
	}
	delRepoRec := doReq(http.MethodDelete, "/api/v1/repos/"+regResp.ID, nil)
	if delRepoRec.Code != http.StatusOK {
		t.Fatalf("delete repo failed: %d %s", delRepoRec.Code, delRepoRec.Body.String())
	}
}
