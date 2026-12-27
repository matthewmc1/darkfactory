package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/broker"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/gitauth"
	"github.com/matthewmc1/darkfactory/internal/notify"
	"github.com/matthewmc1/darkfactory/internal/orca"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
	"github.com/matthewmc1/darkfactory/internal/web"
)

// BrokerResolver returns the Broker bound strictly to the authenticated principal's UID.
type BrokerResolver func(p auth.Principal) (broker.Broker, error)

// Server is the shared darkfactory control plane gateway (`dfd`).
type Server struct {
	Config        config.HostConfig
	Store         *store.Store
	Tasks         *tasks.Engine
	Auth          auth.Authenticator
	ResolveBroker BrokerResolver
	LocalBroker   *broker.LocalBroker
	KeepAwake     *watchdog.KeepAwakeManager
	Factory       *factory.Engine
	Jira          *factory.JiraBridge
	jiraMu        sync.Mutex
	Orca          *orca.Bridge
	Services      *services.Collector
	Notify        *notify.Dispatcher
	GitMinter     *gitauth.TokenMinter
	WebHandler    http.Handler
}

// Handler returns the complete HTTP + WebSocket mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Unauthenticated health probe for systemd/Tailscale monitors (exposes zero secrets/user data).
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		diskGB, _ := sandbox.DiskFreeGB(s.Config.BaseWorkdir)
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "ok",
			"disk_free_gb": int(diskGB),
			"disk_warn_gb": s.Config.Limits.DiskWarnGB,
		})
	})

	// Dynamic Tailscale-authenticated preview reverse proxy (/preview/<run_id>/*).
	mux.Handle("/preview/", services.NewPreviewProxyHandler(s.Store, s.Auth))

	// Authenticated control-plane API v1.
	mux.HandleFunc("GET /api/v1/me", s.withAuth(s.handleMe))
	mux.HandleFunc("GET /api/v1/runs", s.withAuth(s.handleListRuns))
	mux.HandleFunc("POST /api/v1/runs", s.withWriteAuth(s.handleSpawnRun))
	mux.HandleFunc("GET /api/v1/runs/{id}", s.withAuth(s.handleInspectRun))
	mux.HandleFunc("POST /api/v1/runs/{id}/input", s.withWriteAuth(s.handleRunInput))
	mux.HandleFunc("POST /api/v1/runs/{id}/interrupt", s.withWriteAuth(s.handleRunInterrupt))
	mux.HandleFunc("POST /api/v1/runs/{id}/resume", s.withWriteAuth(s.handleRunResume))
	mux.HandleFunc("POST /api/v1/runs/{id}/stop", s.withWriteAuth(s.handleRunStop))
	mux.HandleFunc("DELETE /api/v1/runs/{id}", s.withWriteAuth(s.handleDeleteRun))
	mux.HandleFunc("POST /api/v1/runs/{id}/switch-model", s.withWriteAuth(s.handleSwitchModel))
	mux.HandleFunc("POST /api/v1/runs/{id}/squash", s.withWriteAuth(s.handleSquash))
	mux.HandleFunc("POST /api/v1/runs/{id}/checkpoint", s.withWriteAuth(s.handleRunCheckpoint))
	mux.HandleFunc("POST /api/v1/runs/{id}/teardown", s.withWriteAuth(s.handleRunTeardown))
	mux.HandleFunc("POST /api/v1/runs/{id}/policy-check", s.withWriteAuth(s.handleRunPolicyCheck))
	mux.HandleFunc("POST /api/v1/runs/{id}/drift-check", s.withWriteAuth(s.handleRunDriftCheck))
	mux.HandleFunc("GET /api/v1/runs/{id}/shares", s.withWriteAuth(s.handleListShares))
	mux.HandleFunc("POST /api/v1/runs/{id}/share", s.withWriteAuth(s.handleCreateShare))
	mux.HandleFunc("DELETE /api/v1/runs/{id}/shares/{hash}", s.withWriteAuth(s.handleRevokeShare))
	mux.HandleFunc("GET /api/v1/runs/{id}/pty/ws", s.withWriteAuth(s.handlePTYWS))

	// Approvals (human-in-the-loop inbox).
	mux.HandleFunc("GET /api/v1/approvals", s.withAuth(s.handleListApprovals))
	mux.HandleFunc("POST /api/v1/approvals", s.withWriteAuth(s.handleCreateApproval))
	mux.HandleFunc("POST /api/v1/approvals/{id}/resolve", s.withWriteAuth(s.handleResolveApproval))

	// Shared AI-Native Task & Scope-Lock Board.
	mux.HandleFunc("GET /api/v1/tasks", s.withAuth(s.handleListTasks))
	mux.HandleFunc("GET /api/v1/tasks/ready", s.withAuth(s.handleListReadyTasks))
	mux.HandleFunc("POST /api/v1/tasks", s.withWriteAuth(s.handleCreateTask))
	mux.HandleFunc("GET /api/v1/tasks/{id}", s.withAuth(s.handleGetTask))
	mux.HandleFunc("PATCH /api/v1/tasks/{id}", s.withWriteAuth(s.handleUpdateTask))
	mux.HandleFunc("DELETE /api/v1/tasks/{id}", s.withWriteAuth(s.handleDeleteTask))
	mux.HandleFunc("POST /api/v1/tasks/{id}/claim", s.withWriteAuth(s.handleClaimTask))
	mux.HandleFunc("POST /api/v1/tasks/{id}/transition", s.withWriteAuth(s.handleTransitionTask))
	mux.HandleFunc("POST /api/v1/tasks/{id}/release", s.withWriteAuth(s.handleReleaseTask))
	mux.HandleFunc("GET /api/v1/tasks/{id}/activity", s.withAuth(s.handleTaskActivity))
	mux.HandleFunc("POST /api/v1/tasks/{id}/comments", s.withWriteAuth(s.handleTaskComment))
	mux.HandleFunc("GET /api/v1/tasks/{id}/subtasks", s.withAuth(s.handleTaskSubtasks))
	mux.HandleFunc("GET /api/v1/scope-locks", s.withAuth(s.handleListScopeLocks))

	// Connected Compose Services, Previews & Custom Probes.
	mux.HandleFunc("GET /api/v1/services", s.withAuth(s.handleListServices))
	mux.HandleFunc("POST /api/v1/services/probes", s.withWriteAuth(s.handleCreateServiceProbe))
	mux.HandleFunc("DELETE /api/v1/services/probes/{id}", s.withWriteAuth(s.handleDeleteServiceProbe))
	mux.HandleFunc("GET /api/v1/services/{project}/logs", s.withAuth(s.handleServiceLogs))
	mux.HandleFunc("POST /api/v1/services/{project}/up", s.withWriteAuth(s.handleServiceUp))
	mux.HandleFunc("POST /api/v1/services/{project}/down", s.withWriteAuth(s.handleServiceDown))
	mux.HandleFunc("POST /api/v1/services/{project}/restart", s.withWriteAuth(s.handleServiceRestart))

	// Host-Registered Repositories & Pipeline Scaffolding.
	mux.HandleFunc("GET /api/v1/repos", s.withAuth(s.handleListRepos))
	mux.HandleFunc("POST /api/v1/repos", s.withWriteAuth(s.handleRegisterRepo))
	mux.HandleFunc("DELETE /api/v1/repos/{id}", s.withWriteAuth(s.handleDeleteRepo))
	mux.HandleFunc("POST /api/v1/repos/{id}/init", s.withWriteAuth(s.handleInitRepo))

	// Factory Projects, Architecture Decisions (ADRs), GitHub Sync, Parallel Waves, Rollouts & Insights.
	s.registerProjectRoutes(mux)

	// Factory Ops: Anti-Sleep Shield, License & Auth Guard, Watchdog Telemetry, Autopilot & Integrations.
	s.registerOpsRoutes(mux)

	// Continuous GitHub Factory Loop, Risk-Gated PR Reviews, Per-App Objectives, SRE Plane & Worker Queue.
	s.registerFactoryRoutes(mux)

	// Native Orca Runtime Bridge (per-app workspaces, repo sync & thread-continuing ticket/PR handoffs).
	s.registerOrcaRoutes(mux)

	// Redacted Native PWA Web Push (VAPID).
	mux.HandleFunc("GET /api/v1/push/vapid-key", s.withAuth(s.handleVAPIDKey))
	mux.HandleFunc("POST /api/v1/push/subscribe", s.withWriteAuth(s.handlePushSubscribe))

	// Branch-scoped GitHub App token minting endpoint (for df git-credential).
	mux.HandleFunc("POST /api/v1/git/mint-token", s.withWriteAuth(s.handleMintGitToken))

	// Live WebSocket event stream with ?since_event_id= replay.
	mux.HandleFunc("GET /api/v1/events/ws", s.withAuth(s.handleEventsWS))

	// Embedded Mobile & Desktop PWA (protected by Tailscale WhoIs).
	webH := s.WebHandler
	if webH == nil {
		webH = web.Handler()
	}
	mux.Handle("/", webH)

	return mux
}

type authedHandler func(w http.ResponseWriter, r *http.Request, p auth.Principal)

func (s *Server) withAuth(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.Auth.Authenticate(r.Context(), r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
			return
		}
		h(w, r, p)
	}
}

func (s *Server) withWriteAuth(h authedHandler) http.HandlerFunc {
	return s.withAuth(func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if p.IsReadOnlyShare() {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "read-only share links cannot perform mutating or PTY actions"})
			return
		}
		if strings.EqualFold(strings.TrimSpace(p.Role), "sre") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "sre role is scoped to /api/v1/sre/* observability and incident endpoints"})
			return
		}
		h(w, r, p)
	})
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, p auth.Principal) {
	diskGB, _ := sandbox.DiskFreeGB(s.Config.BaseWorkdir)
	writeJSON(w, http.StatusOK, map[string]any{
		"principal":    p,
		"disk_free_gb": int(diskGB),
		"disk_warn_gb": s.Config.Limits.DiskWarnGB,
		"vapid_enabled": s.Notify != nil && s.Notify.PublicKey() != "",
	})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.IsReadOnlyShare() {
		run, err := s.Store.GetRun(r.Context(), p.ShareRunID)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "shared run not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"runs": []store.Run{run}})
		return
	}
	runs, err := s.Store.ListRunsByOwner(r.Context(), p.UID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if runs == nil {
		runs = []store.Run{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleSpawnRun(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req broker.SpawnRunReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	// Enforce host and per-user concurrency caps.
	active, _ := s.Store.ListAllActiveRuns(r.Context())
	userActive := 0
	for _, r := range active {
		if r.OwnerUID == p.UID {
			userActive++
		}
	}
	if s.Config.Limits.MaxParallelHost > 0 && len(active) >= s.Config.Limits.MaxParallelHost {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "host concurrency limit reached"})
		return
	}
	if s.Config.Limits.MaxParallelPerUser > 0 && userActive >= s.Config.Limits.MaxParallelPerUser {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "per-engineer concurrency limit reached"})
		return
	}

	req.OwnerUID = p.UID
	req.OwnerLogin = p.TailscaleLogin
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	run, err := brk.SpawnRun(r.Context(), req)
	if err != nil {
		var conflict *tasks.ClaimConflict
		if errors.As(err, &conflict) {
			writeJSON(w, http.StatusConflict, conflict)
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *Server) handleInspectRun(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "run not found"})
		return
	}
	if !canViewRun(p, run) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
		return
	}
	ownerP := auth.Principal{UID: run.OwnerUID, TailscaleLogin: run.OwnerLogin, BrokerSocket: p.BrokerSocket}
	if p.UID == run.OwnerUID {
		ownerP = p
	}
	brk, err := s.ResolveBroker(ownerP)
	if err != nil {
		// Return stored run metadata cleanly even if broker is offline.
		writeJSON(w, http.StatusOK, broker.SessionInspectResp{Run: run})
		return
	}
	resp, err := brk.InspectRun(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusOK, broker.SessionInspectResp{Run: run})
		return
	}
	if p.IsReadOnlyShare() {
		// Strip raw terminal buffer for read-only shares to prevent accidental env/secret exposure.
		resp.Snapshot = ""
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRunInput(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	var body struct{ Text string `json:"text"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if err := brk.SendInput(r.Context(), id, body.Text); err != nil {
		if strings.HasPrefix(err.Error(), "approval_required:") {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":             err.Error(),
				"approval_required": true,
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRunInterrupt(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if err := brk.InterruptRun(r.Context(), id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRunStop(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if err := brk.StopRun(r.Context(), id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRunResume(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	if err := brk.ResumeRun(r.Context(), id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteRun(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	if brk, err := s.ResolveBroker(p); err == nil {
		_ = brk.StopRun(r.Context(), id)
	}
	if err := s.Store.DeleteRun(r.Context(), id, p.UID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "run.archived",
		TargetID: id,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	list, err := s.Store.ListShareLinksByRun(r.Context(), id, p.UID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if list == nil {
		list = []store.ShareLink{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"shares": list})
}

func (s *Server) handleRevokeShare(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	hash := r.PathValue("hash")
	if err := s.Store.RevokeShareLink(r.Context(), hash, p.UID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSwitchModel(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	var req broker.SwitchModelReq
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.RunID = id
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	res, err := brk.SwitchModel(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunPolicyCheck(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	var req struct {
		Command     string `json:"command"`
		EnforceGate bool   `json:"enforce_gate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command is required"})
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	res, err := brk.EvaluateCommand(r.Context(), id, req.Command, req.EnforceGate)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunDriftCheck(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	res, err := brk.CheckRunDrift(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunCheckpoint(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	res, err := brk.CreateCheckpoint(r.Context(), id, body.Note)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRunTeardown(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	var body struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	res, err := brk.TeardownRun(r.Context(), id, body.Force)
	if err != nil {
		if strings.Contains(err.Error(), "worktree_dirty:") {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": err.Error(),
				"dirty": true,
			})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSquash(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	var req broker.SquashReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	req.RunID = id
	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	sha, err := brk.SquashWIP(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sha": sha})
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	rawTok, hash, err := auth.GenerateShareToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	hours := s.Config.Limits.DefaultShareExpiryHour
	if hours <= 0 {
		hours = 24
	}
	exp := time.Now().UTC().Add(time.Duration(hours) * time.Hour).Format(time.RFC3339Nano)
	if err := s.Store.CreateShareLink(r.Context(), store.ShareLink{
		TokenHash:    hash,
		RunID:        run.ID,
		CreatedByUID: p.UID,
		ExpiresAt:    exp,
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	base := strings.TrimRight(s.Config.Notify.PublicBaseURL, "/")
	writeJSON(w, http.StatusCreated, map[string]string{
		"share_url":  fmt.Sprintf("%s/runs/%s?share=%s", base, run.ID, rawTok),
		"expires_at": exp,
		"mode":       "read_only",
	})
}

func (s *Server) handlePTYWS(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if err != nil || run.OwnerUID != p.UID {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	brk, err := s.ResolveBroker(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	pt, err := brk.AttachPTY(r.Context(), id, 100, 32)
	if err != nil {
		_ = conn.Write(r.Context(), websocket.MessageText, []byte("Terminal unavailable: "+err.Error()+"\r\n"))
		return
	}
	defer pt.Close()
	broker.BridgePTYWebSocket(r.Context(), pt, conn)
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.IsReadOnlyShare() {
		writeJSON(w, http.StatusOK, map[string]any{"approvals": []store.Approval{}})
		return
	}
	pendingOnly := r.URL.Query().Get("pending") == "true"
	list, err := s.Store.ListApprovalsByOwner(r.Context(), p.UID, pendingOnly)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if list == nil {
		list = []store.Approval{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": list})
}

func (s *Server) handleCreateApproval(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var ap store.Approval
	if err := json.NewDecoder(r.Body).Decode(&ap); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	run, err := s.Store.GetRun(r.Context(), ap.RunID)
	if err != nil || run.OwnerUID != p.UID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "run not found or forbidden"})
		return
	}
	ap.OwnerUID = p.UID
	if ap.Kind == "" {
		ap.Kind = "destructive_cmd"
	}
	if err := s.Store.CreateApproval(r.Context(), &ap); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	run.State = "blocked_approval"
	_ = s.Store.UpdateRun(r.Context(), &run, "state_changed")
	if s.Tasks != nil {
		_ = s.Tasks.SetApprovalHold(r.Context(), run.ID, true)
	}
	if s.Notify != nil {
		// Strictly redacted: NEVER send command_preview or diff_stat through APNs/FCM.
		_ = s.Notify.NotifyUser(r.Context(), p.UID,
			fmt.Sprintf("Approval needed · %s", run.Repo),
			fmt.Sprintf("Run %s is paused waiting for review", run.ID),
			"apr-"+ap.ID,
			fmt.Sprintf("/runs/%s?tab=triage", run.ID),
		)
	}
	writeJSON(w, http.StatusCreated, ap)
}

func (s *Server) handleResolveApproval(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	var body struct {
		Decision string `json:"decision"` // approved | denied
		Note     string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	ap, err := s.Store.ResolveApproval(r.Context(), id, p.UID, body.Decision, body.Note)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if run, err := s.Store.GetRun(r.Context(), ap.RunID); err == nil {
		if body.Decision == "approved" {
			run.State = "working"
		} else {
			run.State = "paused"
		}
		_ = s.Store.UpdateRun(r.Context(), &run, "state_changed")
		if s.Tasks != nil && body.Decision == "approved" {
			_ = s.Tasks.SetApprovalHold(r.Context(), run.ID, false)
		}
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "approval." + body.Decision,
		TargetID: ap.ID,
		Metadata: map[string]any{"run_id": ap.RunID, "note": body.Note},
	})
	writeJSON(w, http.StatusOK, ap)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	list, err := s.Tasks.ListTasks(r.Context(), r.URL.Query().Get("repo"), r.URL.Query().Get("status"), r.URL.Query().Get("label"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if list == nil {
		list = []tasks.Task{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": list})
}

func (s *Server) handleListReadyTasks(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	var labels []string
	if raw := strings.TrimSpace(r.URL.Query().Get("labels")); raw != "" {
		labels = strings.Split(raw, ",")
	}
	list, err := s.Tasks.ListReadyTasks(r.Context(), r.URL.Query().Get("repo"), labels)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if list == nil {
		list = []tasks.Task{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": list})
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req tasks.CreateTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	t, err := s.Tasks.CreateTask(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	t, err := s.Tasks.GetTask(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleClaimTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		RunID  string `json:"run_id"`
		Runner string `json:"runner"`
		Branch string `json:"branch"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.RunID == "" {
		body.RunID = store.NewID("run")
	}
	t, err := s.Tasks.ClaimTask(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		RunID:   body.RunID,
		Runner:  body.Runner,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, r.PathValue("id"), 0, body.Branch)
	if err != nil {
		var conflict *tasks.ClaimConflict
		if errors.As(err, &conflict) {
			writeJSON(w, http.StatusConflict, conflict)
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleTransitionTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req tasks.TransitionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	t, err := s.Tasks.Transition(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, r.PathValue("id"), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleReleaseTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Reason     string `json:"reason"`
		NeedsHuman bool   `json:"needs_human"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Reason == "" {
		body.Reason = "released via control plane"
	}
	t, err := s.Tasks.ReleaseTask(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, r.PathValue("id"), body.Reason, body.NeedsHuman)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleTaskActivity(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	items, err := s.Tasks.ListActivity(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []tasks.ActivityEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": items})
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req tasks.UpdateTaskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	t, err := s.Tasks.UpdateTask(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, r.PathValue("id"), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if err := s.Tasks.DeleteTask(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTaskComment(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct{ Body string `json:"body"` }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	entry, err := s.Tasks.AddComment(r.Context(), tasks.Caller{
		UID:     p.UID,
		Login:   p.TailscaleLogin,
		IsHuman: true,
		IsAdmin: p.Role == "admin",
	}, r.PathValue("id"), body.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

func (s *Server) handleTaskSubtasks(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	items, err := s.Tasks.ListSubtasks(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []tasks.Task{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subtasks": items})
}

func (s *Server) handleListScopeLocks(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	locks, err := s.Tasks.ListActiveScopeLocks(r.Context(), r.URL.Query().Get("repo"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if locks == nil {
		locks = []tasks.ScopeLock{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"locks": locks})
}

func (s *Server) handleListServices(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	record := r.URL.Query().Get("probe") != "false"
	list, err := s.Services.ListServices(r.Context(), p.UID, p.Role == "admin", record)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if list == nil {
		list = []services.ServiceStatus{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": list})
}

func (s *Server) handleCreateServiceProbe(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var probe store.ServiceProbeConfig
	if err := json.NewDecoder(r.Body).Decode(&probe); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	if strings.TrimSpace(probe.Name) == "" || strings.TrimSpace(probe.HealthURL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and health_url are required"})
		return
	}
	probe.OwnerUID = p.UID
	if err := s.Store.CreateServiceProbe(r.Context(), &probe); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, probe)
}

func (s *Server) handleDeleteServiceProbe(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	if err := s.Store.DeleteServiceProbe(r.Context(), r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleServiceUp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	project := r.PathValue("project")
	dockerHost := fmt.Sprintf("unix:///run/user/%d/docker.sock", p.UID)
	composeFile := ""
	for _, stg := range s.Config.StagingServices {
		if stg.ComposeProject == project {
			if p.Role != "admin" {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin role required to start staging service"})
				return
			}
			dockerHost = stg.DockerHost
			composeFile = stg.ComposeFile
			break
		}
	}
	if err := services.UpComposeProject(r.Context(), project, composeFile, dockerHost); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleServiceDown(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	project := r.PathValue("project")
	dockerHost := fmt.Sprintf("unix:///run/user/%d/docker.sock", p.UID)
	for _, stg := range s.Config.StagingServices {
		if stg.ComposeProject == project {
			if p.Role != "admin" {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin role required to stop staging service"})
				return
			}
			dockerHost = stg.DockerHost
			break
		}
	}
	if err := services.DownComposeProject(r.Context(), project, dockerHost); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleServiceLogs(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	project := r.PathValue("project")
	dockerHost := fmt.Sprintf("unix:///run/user/%d/docker.sock", p.UID)
	for _, stg := range s.Config.StagingServices {
		if stg.ComposeProject == project {
			dockerHost = stg.DockerHost
			break
		}
	}
	logs, err := services.TailComposeLogs(r.Context(), project, dockerHost, 120)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"project": project, "logs": logs})
}

func (s *Server) handleServiceRestart(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	project := r.PathValue("project")
	dockerHost := fmt.Sprintf("unix:///run/user/%d/docker.sock", p.UID)
	for _, stg := range s.Config.StagingServices {
		if stg.ComposeProject == project {
			if p.Role != "admin" {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin role required to restart staging service"})
				return
			}
			dockerHost = stg.DockerHost
			break
		}
	}
	if err := services.RestartComposeProject(r.Context(), project, dockerHost); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "service.restarted",
		TargetID: project,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleVAPIDKey(w http.ResponseWriter, _ *http.Request, _ auth.Principal) {
	pub := ""
	if s.Notify != nil {
		pub = s.Notify.PublicKey()
	}
	writeJSON(w, http.StatusOK, map[string]string{"public_key": pub})
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Endpoint    string `json:"endpoint"`
		DeviceLabel string `json:"device_label"`
		Keys        struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Endpoint == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid push subscription"})
		return
	}
	if err := s.Store.UpsertPushSubscription(r.Context(), store.PushSubscription{
		OwnerUID:    p.UID,
		Endpoint:    body.Endpoint,
		P256dh:      body.Keys.P256dh,
		Auth:        body.Keys.Auth,
		DeviceLabel: body.DeviceLabel,
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (s *Server) handleMintGitToken(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if s.GitMinter == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "github app token minter not configured"})
		return
	}
	var body struct {
		Repo   string `json:"repo"`
		Branch string `json:"branch"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	tok, err := s.GitMinter.MintForBranch(r.Context(), p.UID, p.TailscaleLogin, body.Repo, body.Branch)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	sinceID, _ := strconv.ParseInt(r.URL.Query().Get("since_event_id"), 10, 64)
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	ctx := r.Context()
	// 1. Replay missed events since last_event_id (seamless mobile cellular handoff recovery).
	if replay, err := s.Store.ListEventsSince(ctx, p.UID, sinceID, 200); err == nil {
		for _, ev := range replay {
			if p.IsReadOnlyShare() && ev.RunID != p.ShareRunID {
				continue
			}
			raw, _ := json.Marshal(ev)
			if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
				return
			}
		}
	}

	// 2. Stream live events matching caller's strict visibility boundary.
	ch, unsub := s.Store.Subscribe()
	defer unsub()

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if p.IsReadOnlyShare() {
				if ev.RunID != p.ShareRunID {
					continue
				}
			} else if ev.OwnerUID != -1 && ev.OwnerUID != p.UID {
				continue
			}
			raw, _ := json.Marshal(ev)
			if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
				return
			}
		}
	}
}

func canViewRun(p auth.Principal, run store.Run) bool {
	if p.Role == "admin" {
		return true
	}
	if p.IsReadOnlyShare() {
		return p.ShareRunID == run.ID
	}
	return run.OwnerUID == p.UID
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type repoStatusDTO struct {
	store.RegisteredRepo
	GitValid       bool     `json:"git_valid"`
	HasPipeline    bool     `json:"has_pipeline"`
	HeadSHA        string   `json:"head_sha,omitempty"`
	CurrentBranch  string   `json:"current_branch,omitempty"`
	ActiveRuns     int      `json:"active_runs"`
	LinkedRepos    []string `json:"linked_repos"`
	GuardrailCount int      `json:"guardrail_count"`
	ComposeFile    string   `json:"compose_file,omitempty"`
}

func (s *Server) enrichRepo(r store.RegisteredRepo, runs []store.Run) repoStatusDTO {
	dto := repoStatusDTO{
		RegisteredRepo: r,
		LinkedRepos:    []string{},
	}
	if st, err := os.Stat(filepath.Join(r.LocalPath, ".git")); err == nil && (st.IsDir() || st.Mode().IsRegular()) {
		dto.GitValid = true
		dto.CurrentBranch, dto.HeadSHA = readGitHeadInfo(r.LocalPath)
	}
	if _, err := os.Stat(filepath.Join(r.LocalPath, ".darkfactory", "pipeline.yaml")); err == nil {
		dto.HasPipeline = true
	}
	if pCfg, err := config.LoadPipelineConfig(r.LocalPath, r.Name); err == nil {
		dto.ComposeFile = pCfg.Compose.File
		dto.GuardrailCount = len(pCfg.Guardrails.RequireApprovalPatterns)
		for _, lr := range pCfg.Worktree.LinkedRepos {
			dto.LinkedRepos = append(dto.LinkedRepos, lr.Repo)
		}
	}
	for _, run := range runs {
		if run.Repo == r.Name && run.State != "completed" && run.State != "stopped" && run.State != "failed" {
			dto.ActiveRuns++
		}
	}
	return dto
}

// readGitHeadInfo parses .git/HEAD directly in pure Go (zero subprocess forks per poll),
// handling regular checkouts, linked worktrees (via commondir), packed-refs, and detached HEADs.
func readGitHeadInfo(repoPath string) (branch string, shortSHA string) {
	gitDir := filepath.Join(repoPath, ".git")
	if info, err := os.Stat(gitDir); err == nil && !info.IsDir() {
		// Linked git worktree: `.git` is a file containing `gitdir: <path>`.
		if raw, err := os.ReadFile(gitDir); err == nil {
			line := strings.TrimSpace(string(raw))
			if strings.HasPrefix(line, "gitdir:") {
				target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
				if !filepath.IsAbs(target) {
					target = filepath.Join(repoPath, target)
				}
				gitDir = filepath.Clean(target)
			}
		}
	}
	commonDir := gitDir
	if rawCommon, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		cd := strings.TrimSpace(string(rawCommon))
		if cd != "" {
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(gitDir, cd)
			}
			commonDir = filepath.Clean(cd)
		}
	}

	headRaw, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", ""
	}
	head := strings.TrimSpace(string(headRaw))
	if strings.HasPrefix(head, "ref:") {
		refName := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))
		branch = strings.TrimPrefix(refName, "refs/heads/")
		if strings.HasPrefix(refName, "refs/") {
			// Check both gitDir and commonDir while strictly preventing path traversal outside them.
			for _, baseDir := range []string{gitDir, commonDir} {
				refPath := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(refName)))
				rel, relErr := filepath.Rel(baseDir, refPath)
				if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
					continue
				}
				if shaRaw, err := os.ReadFile(refPath); err == nil {
					if sha := validShortHexSHA(string(shaRaw)); sha != "" {
						return branch, sha
					}
				}
			}
			// Fallback to packed-refs in commonDir (or gitDir).
			for _, baseDir := range []string{commonDir, gitDir} {
				if packed, err := os.ReadFile(filepath.Join(baseDir, "packed-refs")); err == nil {
					for _, line := range strings.Split(string(packed), "\n") {
						if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
							continue
						}
						fields := strings.Fields(line)
						if len(fields) >= 2 && fields[1] == refName {
							if sha := validShortHexSHA(fields[0]); sha != "" {
								return branch, sha
							}
						}
					}
				}
			}
		}
		return branch, ""
	}
	if sha := validShortHexSHA(head); sha != "" {
		return "HEAD", sha
	}
	return "HEAD", ""
}

func validShortHexSHA(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 7 || len(s) > 64 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return ""
		}
	}
	return s[:7]
}

func (s *Server) handleListRepos(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	repos, err := s.Store.ListRepos(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	runs, _ := s.Store.ListAllActiveRuns(r.Context())
	out := make([]repoStatusDTO, 0, len(repos))
	for _, repo := range repos {
		out = append(out, s.enrichRepo(repo, runs))
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": out})
}

func (s *Server) handleRegisterRepo(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Name          string `json:"name"`
		LocalPath     string `json:"local_path"`
		DefaultBranch string `json:"default_branch"`
		DefaultRunner string `json:"default_runner"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	absPath, err := filepath.Abs(strings.TrimSpace(body.LocalPath))
	if err != nil || strings.TrimSpace(body.LocalPath) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "local_path is required"})
		return
	}
	if _, err := os.Stat(filepath.Join(absPath, ".git")); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("path %q is not a Git repository (.git not found)", absPath)})
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = filepath.Base(absPath)
	}
	pCfg, _ := config.LoadPipelineConfig(absPath, name)
	branch := strings.TrimSpace(body.DefaultBranch)
	if branch == "" {
		branch = pCfg.Worktree.DefaultBaseBranch
	}
	runner := strings.TrimSpace(body.DefaultRunner)
	if runner == "" {
		runner = pCfg.Models.Default
	}
	rec := &store.RegisteredRepo{
		Name:          name,
		LocalPath:     absPath,
		DefaultBranch: branch,
		DefaultRunner: runner,
		OwnerUID:      p.UID,
	}
	if err := s.Store.UpsertRepo(r.Context(), rec); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "repo.registered",
		TargetID: rec.ID,
		Metadata: map[string]any{"name": rec.Name, "local_path": rec.LocalPath},
	})
	runs, _ := s.Store.ListAllActiveRuns(r.Context())
	writeJSON(w, http.StatusCreated, s.enrichRepo(*rec, runs))
}

func (s *Server) handleDeleteRepo(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	if err := s.Store.DeleteRepo(r.Context(), id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "repo.removed",
		TargetID: id,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleInitRepo(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "repository not found"})
		return
	}
	var body struct {
		Force bool `json:"force"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := config.ScaffoldRepo(config.ScaffoldOptions{
		Dir:           rec.LocalPath,
		ServiceName:   filepath.Base(rec.Name),
		BaseBranch:    rec.DefaultBranch,
		DefaultRunner: rec.DefaultRunner,
		Force:         body.Force,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "repo.initialized",
		TargetID: rec.ID,
		Metadata: map[string]any{"created": res.Created, "skipped": res.Skipped},
	})
	runs, _ := s.Store.ListAllActiveRuns(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"scaffold": res,
		"repo":     s.enrichRepo(rec, runs),
	})
}
