package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
)

func TestOpsStatusConfigLicensesAndTestAlertsAPI(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	ka := watchdog.NewKeepAwakeManager()
	defer ka.Release()

	srv := &Server{
		Config:    config.DefaultHostConfig(),
		Store:     st,
		Tasks:     eng,
		KeepAwake: ka,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "eng1", TailscaleLogin: "eng1@example.invalid", Role: "admin"},
			Store:     st,
		},
	}
	h := srv.Handler()
	loopbackReq := func(method, target string, body *bytes.Buffer) *http.Request {
		var req *http.Request
		if body == nil {
			req = httptest.NewRequest(method, target, nil)
		} else {
			req = httptest.NewRequest(method, target, body)
		}
		req.RemoteAddr = "127.0.0.1:41234"
		return req
	}

	// 1. GET /api/v1/ops/status returns seeded Claude Pro Max & AGY licenses and default anti-sleep config.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, loopbackReq(http.MethodGet, "/api/v1/ops/status", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/ops/status => %d: %s", rr.Code, rr.Body.String())
	}
	var status OpsStatusResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode ops status: %v", err)
	}
	if status.Config.KeepAwakeMode != "auto" || status.Config.StallTimeoutMin != 15 {
		t.Fatalf("unexpected default ops config: %+v", status.Config)
	}
	if len(status.Licenses) < 5 {
		t.Fatalf("expected 5 default harness licenses, got %d", len(status.Licenses))
	}
	if len(status.ReadinessItems) < 5 {
		t.Fatalf("expected readiness checklist items, got %d", len(status.ReadinessItems))
	}

	// 2. PATCH /api/v1/ops/config updates anti-sleep mode, stall timeout, ntfy topic, and autopilot.
	patchBody := bytes.NewBufferString(`{"keep_awake_mode":"off","stall_timeout_min":10,"ntfy_topic":"exotherm-test-topic","autopilot_enabled":true,"autopilot_max_parallel":3}`)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, loopbackReq(http.MethodPatch, "/api/v1/ops/config", patchBody))
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/ops/config => %d: %s", rr.Code, rr.Body.String())
	}
	var updated OpsStatusResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Config.KeepAwakeMode != "off" || updated.Config.StallTimeoutMin != 10 || updated.Config.NtfyTopic != "exotherm-test-topic" || !updated.Config.AutopilotEnabled || updated.Config.AutopilotMaxParallel != 3 {
		t.Fatalf("ops config not persisted: %+v", updated.Config)
	}

	// 3. PATCH /api/v1/ops/licenses/claude-max updates model override & subscription protection.
	licPatch := bytes.NewBufferString(`{"license_mode":"subscription_oauth","model_override":"sonnet","strip_api_keys":true}`)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, loopbackReq(http.MethodPatch, "/api/v1/ops/licenses/claude-max", licPatch))
	if rr.Code != http.StatusOK {
		t.Fatalf("PATCH /api/v1/ops/licenses/claude-max => %d: %s", rr.Code, rr.Body.String())
	}
	var licResp HarnessLicenseStatus
	if err := json.Unmarshal(rr.Body.Bytes(), &licResp); err != nil {
		t.Fatal(err)
	}
	if licResp.ModelOverride != "sonnet" || !licResp.StripAPIKeys || licResp.LicenseMode != "subscription_oauth" {
		t.Fatalf("license update not applied: %+v", licResp)
	}

	// 4. POST /api/v1/ops/licenses/gemini-ultra/verify logs a watchdog event and returns fresh probe.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, loopbackReq(http.MethodPost, "/api/v1/ops/licenses/gemini-ultra/verify", bytes.NewBufferString(`{}`)))
	if rr.Code != http.StatusOK {
		t.Fatalf("POST verify => %d: %s", rr.Code, rr.Body.String())
	}
	events, err := st.ListWatchdogEvents(context.Background(), 10)
	if err != nil || len(events) == 0 {
		t.Fatalf("expected watchdog events recorded, got len=%d err=%v", len(events), err)
	}
}
