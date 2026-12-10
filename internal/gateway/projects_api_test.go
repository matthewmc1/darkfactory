package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/broker"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestProjectsArchitectureWaveRolloutAndInsightsFlow(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "state.db"), filepath.Join(tmp, "audit.jsonl"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 15*time.Minute)

	cfg := config.DefaultHostConfig()
	cfg.BaseWorkdir = tmp
	localBrk := broker.NewLocalBroker(
		1001, "eng@example.invalid", "eng", tmp, "/usr/local/bin/df", "", "http://127.0.0.1:8443",
		st, eng, map[string]mux.SessionBackend{}, nil, false,
	)

	srv := &Server{
		Config: cfg,
		Store:  st,
		Tasks:  eng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "eng", TailscaleLogin: "eng@example.invalid", Role: "admin"},
			Store:     st,
		},
		ResolveBroker: func(_ auth.Principal) (broker.Broker, error) { return localBrk, nil },
		Services:      services.NewCollector(st, nil),
	}
	h := srv.Handler()

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.RemoteAddr = "127.0.0.1:45678"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Bootstrap a brand-new Git-backed project with Go+React blueprint, starter tasks, and initial rollout.
	res := doJSON(http.MethodPost, "/api/v1/projects", map[string]any{
		"create_new":             true,
		"name":                   "exotherm/factory-demo",
		"display_name":           "Factory Demo",
		"github_repo":            "exotherm/factory-demo",
		"blueprint":              "go-react-service",
		"guardrail_profile":      "strict",
		"preferred_backend":      "herdr",
		"max_parallel_runs":      3,
		"direction_markdown":     "Build a resilient distributed control plane with parallel agent execution.",
		"seed_starter_tasks":     true,
		"create_initial_rollout": true,
	})
	if res.Code != http.StatusCreated {
		t.Fatalf("create project status=%d body=%s", res.Code, res.Body.String())
	}
	var created struct {
		Project struct {
			ID               string   `json:"id"`
			Name             string   `json:"name"`
			LocalPath        string   `json:"local_path"`
			ReadyWaveTaskIDs []string `json:"ready_wave_task_ids"`
			ADRAccepted      int      `json:"adr_accepted"`
		} `json:"project"`
		Rollout struct {
			ID string `json:"id"`
		} `json:"rollout"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create project: %v", err)
	}
	if created.Project.ADRAccepted != 1 {
		t.Fatalf("expected ADR-001 accepted, got %d", created.Project.ADRAccepted)
	}
	if len(created.Project.ReadyWaveTaskIDs) < 2 {
		t.Fatalf("expected >=2 conflict-free starter tasks ready for parallel wave, got %v", created.Project.ReadyWaveTaskIDs)
	}

	// 2. Propose & accept ADR-002 with automatic sync to AGENTS.md and .darkfactory/architecture.md.
	adrRes := doJSON(http.MethodPost, "/api/v1/projects/"+created.Project.ID+"/adrs", map[string]any{
		"title":             "Use strict OpenTelemetry trace context across services",
		"status":            "proposed",
		"context_markdown":  "Multi-agent parallel changes must preserve trace propagation.",
		"decision_markdown": "Require W3C traceparent headers on all internal HTTP calls.",
		"guardrails":        []string{"Propagate ctx through all outbound HTTP clients."},
		"design_rules":      []string{"Include request_id in structured JSON error payloads."},
	})
	if adrRes.Code != http.StatusCreated {
		t.Fatalf("create ADR status=%d body=%s", adrRes.Code, adrRes.Body.String())
	}
	var adr store.ProjectADR
	_ = json.Unmarshal(adrRes.Body.Bytes(), &adr)

	patchRes := doJSON(http.MethodPatch, "/api/v1/adrs/"+adr.ID, map[string]any{
		"status":     "accepted",
		"sync_files": true,
	})
	if patchRes.Code != http.StatusOK {
		t.Fatalf("accept ADR status=%d body=%s", patchRes.Code, patchRes.Body.String())
	}
	agentsBytes, err := os.ReadFile(filepath.Join(created.Project.LocalPath, "AGENTS.md"))
	if err != nil || !strings.Contains(string(agentsBytes), "ADR-002: Use strict OpenTelemetry trace context") {
		t.Fatalf("expected AGENTS.md to include synced ADR-002, err=%v", err)
	}

	// 3. Track a key P1 GitHub issue and promote it into a scoped task.
	issRes := doJSON(http.MethodPost, "/api/v1/projects/"+created.Project.ID+"/issues", map[string]any{
		"github_number": 77,
		"title":         "Add graceful drain timeout to HTTP server",
		"priority":      1,
		"labels":        []string{"reliability", "p1"},
	})
	if issRes.Code != http.StatusCreated {
		t.Fatalf("create issue status=%d body=%s", issRes.Code, issRes.Body.String())
	}
	var iss store.ProjectIssue
	_ = json.Unmarshal(issRes.Body.Bytes(), &iss)

	// 4. Verify Actionable Insights highlights parallel wave + untracked P1 issue + rollout promotion.
	insRes := doJSON(http.MethodGet, "/api/v1/insights?repo="+created.Project.Name, nil)
	if insRes.Code != http.StatusOK {
		t.Fatalf("insights status=%d body=%s", insRes.Code, insRes.Body.String())
	}
	if !strings.Contains(insRes.Body.String(), `"launch_wave"`) || !strings.Contains(insRes.Body.String(), `"promote_issue"`) {
		t.Fatalf("expected launch_wave and promote_issue insights, got: %s", insRes.Body.String())
	}

	promRes := doJSON(http.MethodPost, "/api/v1/issues/"+iss.ID+"/promote-task", map[string]any{
		"scope_paths": []string{"internal/server/**"},
	})
	if promRes.Code != http.StatusCreated {
		t.Fatalf("promote issue status=%d body=%s", promRes.Code, promRes.Body.String())
	}

	// 5. Launch a conflict-free Parallel Wave alternating Claude Pro Max and Gemini Ultra!
	waveRes := doJSON(http.MethodPost, "/api/v1/projects/"+created.Project.ID+"/waves/launch", map[string]any{
		"max_tasks":       2,
		"backend":         "herdr",
		"runner_strategy": "balanced",
		"isolate_network": true,
		"simulate_only":   true,
	})
	if waveRes.Code != http.StatusCreated {
		t.Fatalf("wave launch status=%d body=%s", waveRes.Code, waveRes.Body.String())
	}
	var waveOut struct {
		Launched []store.Run `json:"launched"`
	}
	_ = json.Unmarshal(waveRes.Body.Bytes(), &waveOut)
	if len(waveOut.Launched) != 2 {
		t.Fatalf("expected 2 parallel runs launched, got %d (%s)", len(waveOut.Launched), waveRes.Body.String())
	}
	if waveOut.Launched[0].ActiveRunner != "claude-max" || waveOut.Launched[1].ActiveRunner != "gemini-ultra" {
		t.Fatalf("expected balanced claude-max + gemini-ultra allocation, got %s and %s",
			waveOut.Launched[0].ActiveRunner, waveOut.Launched[1].ActiveRunner)
	}
	promptRaw, err := os.ReadFile(filepath.Join(waveOut.Launched[0].WorktreePath, ".darkfactory", "state", waveOut.Launched[0].ID, "prompt.md"))
	if err != nil || !strings.Contains(string(promptRaw), "ADR-002: Use strict OpenTelemetry trace context") {
		t.Fatalf("expected spawned worktree prompt to inject accepted ADRs, err=%v", err)
	}

	// 6. Advance rollout preview -> staging -> production (live) and verify chronological timeline.
	adv1 := doJSON(http.MethodPost, "/api/v1/rollouts/"+created.Rollout.ID+"/advance", map[string]any{"note": "Preview checks green"})
	if adv1.Code != http.StatusOK || !strings.Contains(adv1.Body.String(), `"staging"`) {
		t.Fatalf("advance 1 failed: %d %s", adv1.Code, adv1.Body.String())
	}
	adv2 := doJSON(http.MethodPost, "/api/v1/rollouts/"+created.Rollout.ID+"/advance", map[string]any{"note": "Staging probes healthy"})
	if adv2.Code != http.StatusOK || !strings.Contains(adv2.Body.String(), `"live"`) {
		t.Fatalf("advance 2 failed: %d %s", adv2.Code, adv2.Body.String())
	}
	tl := doJSON(http.MethodGet, "/api/v1/rollouts/timeline?repo="+created.Project.Name, nil)
	if tl.Code != http.StatusOK || !strings.Contains(tl.Body.String(), `"Staging probes healthy"`) {
		t.Fatalf("timeline check failed: %d %s", tl.Code, tl.Body.String())
	}

	// 7. Verify Multi-Harness Discovery Catalog & Speculative Merge Train with Binary Bisect.
	hRes := doJSON(http.MethodGet, "/api/v1/harnesses", nil)
	if hRes.Code != http.StatusOK || !strings.Contains(hRes.Body.String(), `"pi"`) || !strings.Contains(hRes.Body.String(), `"agy"`) {
		t.Fatalf("harnesses catalog check failed: %d %s", hRes.Code, hRes.Body.String())
	}

	ch1 := doJSON(http.MethodPost, "/api/v1/changes", map[string]any{
		"repo_name":      created.Project.Name,
		"title":          "Update architecture README notes",
		"intent_summary": "Clarify setup steps",
		"author_harness": "pi",
		"scope_paths":    []string{"docs/README.md"},
	})
	if ch1.Code != http.StatusCreated || !strings.Contains(ch1.Body.String(), `"tier0_auto"`) {
		t.Fatalf("create tier0 change failed: %d %s", ch1.Code, ch1.Body.String())
	}
	ch2 := doJSON(http.MethodPost, "/api/v1/changes", map[string]any{
		"repo_name":         created.Project.Name,
		"title":             "Conflicting policy tweak",
		"intent_summary":    "Demonstrate non-blocking conflict bisect",
		"author_harness":    "gemini-ultra",
		"scope_paths":       []string{"internal/api/handler.go"},
		"simulate_conflict": true,
	})
	if ch2.Code != http.StatusCreated || !strings.Contains(ch2.Body.String(), `"first_class_conflict"`) {
		t.Fatalf("create conflicted change failed: %d %s", ch2.Code, ch2.Body.String())
	}
	var conflictedCh store.ChangeUnit
	_ = json.Unmarshal(ch2.Body.Bytes(), &conflictedCh)

	trainRes := doJSON(http.MethodPost, "/api/v1/changes/train/run", map[string]any{"repo_name": created.Project.Name})
	if trainRes.Code != http.StatusOK || !strings.Contains(trainRes.Body.String(), `"partial_landed"`) || !strings.Contains(trainRes.Body.String(), conflictedCh.ChangeID) {
		t.Fatalf("speculative merge train bisect failed: %d %s", trainRes.Code, trainRes.Body.String())
	}
}
