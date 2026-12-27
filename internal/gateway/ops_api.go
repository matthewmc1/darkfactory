package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/broker"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/notify"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
)

// HarnessLicenseStatus pairs persisted license configuration with live host CLI & auth verification.
type HarnessLicenseStatus struct {
	store.HarnessLicense
	Probe harness.HarnessAuthProbe `json:"probe"`
}

// ReadinessCheckItem represents one concrete setup verification item in the Factory Readiness checklist.
type ReadinessCheckItem struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail"`
	Command string `json:"command,omitempty"`
}

// OpsStatusResponse is the unified Monitoring, Licenses, Anti-Sleep & Integrations telemetry payload.
type OpsStatusResponse struct {
	Config         store.FactoryOpsConfig      `json:"config"`
	Host           watchdog.HostTelemetry      `json:"host"`
	KeepAwake      watchdog.KeepAwakeStatus    `json:"keep_awake"`
	Watchdog       *broker.SupervisorReport    `json:"watchdog,omitempty"`
	ActiveRuns     int                         `json:"active_runs"`
	BlockedRuns    int                         `json:"blocked_runs"`
	ReadyTasks     int                         `json:"ready_tasks"`
	Licenses       []HarnessLicenseStatus      `json:"licenses"`
	Integrations   []watchdog.IntegrationStatus `json:"integrations"`
	Events         []store.WatchdogEvent       `json:"events"`
	ReadinessScore int                         `json:"readiness_score"`
	ReadinessItems []ReadinessCheckItem        `json:"readiness_items"`
}

func (s *Server) registerOpsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ops/status", s.withAuth(s.handleOpsStatus))
	mux.HandleFunc("PATCH /api/v1/ops/config", s.withWriteAuth(s.handleUpdateOpsConfig))
	mux.HandleFunc("PATCH /api/v1/ops/licenses/{runner}", s.withWriteAuth(s.handleUpdateHarnessLicense))
	mux.HandleFunc("POST /api/v1/ops/licenses/{runner}/verify", s.withWriteAuth(s.handleVerifyHarnessLicense))
	mux.HandleFunc("POST /api/v1/ops/watchdog/tick", s.withWriteAuth(s.handleTriggerWatchdogTick))
	mux.HandleFunc("POST /api/v1/ops/alerts/test", s.withWriteAuth(s.handleTestAlerts))
	mux.HandleFunc("POST /api/v1/ops/integrations/github/sync-all", s.withWriteAuth(s.handleSyncAllGitHubIssues))
}

const opsProbeCacheTTL = 60 * time.Second

type opsProbeCache struct {
	mu           sync.Mutex
	fetchedAt    time.Time
	hostTel      watchdog.HostTelemetry
	integrations []watchdog.IntegrationStatus
	probes       map[string]harness.HarnessAuthProbe
}

var opsProbeCaches sync.Map // map[*Server]*opsProbeCache

func (s *Server) getOpsProbeCache() *opsProbeCache {
	if v, ok := opsProbeCaches.Load(s); ok {
		return v.(*opsProbeCache)
	}
	c := &opsProbeCache{probes: make(map[string]harness.HarnessAuthProbe)}
	actual, _ := opsProbeCaches.LoadOrStore(s, c)
	return actual.(*opsProbeCache)
}

func (s *Server) invalidateOpsProbeCache() {
	c := s.getOpsProbeCache()
	c.mu.Lock()
	c.fetchedAt = time.Time{}
	c.mu.Unlock()
}

func opsProbeKey(runnerID, customBinary string) string {
	return runnerID + "|" + strings.TrimSpace(customBinary)
}

func (s *Server) updateCachedRunnerProbe(runnerID, customBinary string, probe harness.HarnessAuthProbe) {
	c := s.getOpsProbeCache()
	c.mu.Lock()
	if c.probes == nil {
		c.probes = make(map[string]harness.HarnessAuthProbe)
	}
	c.probes[opsProbeKey(runnerID, customBinary)] = probe
	c.mu.Unlock()
}

func (s *Server) loadOpsProbes(ctx context.Context, opsCfg store.FactoryOpsConfig, rawLics []store.HarnessLicense, forceFresh bool) (watchdog.HostTelemetry, []watchdog.IntegrationStatus, map[string]harness.HarnessAuthProbe) {
	c := s.getOpsProbeCache()
	c.mu.Lock()
	defer c.mu.Unlock()

	cacheValid := !forceFresh && !c.fetchedAt.IsZero() && time.Since(c.fetchedAt) < opsProbeCacheTTL
	if cacheValid {
		for _, l := range rawLics {
			if _, ok := c.probes[opsProbeKey(l.RunnerID, l.CustomBinary)]; !ok {
				cacheValid = false
				break
			}
		}
	}
	if cacheValid {
		probesByRunner := make(map[string]harness.HarnessAuthProbe, len(rawLics))
		for _, l := range rawLics {
			probesByRunner[l.RunnerID] = c.probes[opsProbeKey(l.RunnerID, l.CustomBinary)]
		}
		igsCopy := make([]watchdog.IntegrationStatus, len(c.integrations))
		copy(igsCopy, c.integrations)
		// Reflect latest live alert channel config without re-spawning external CLIs.
		for i := range igsCopy {
			if igsCopy[i].ID == "alerts" {
				var activeCh []string
				if strings.TrimSpace(opsCfg.NtfyTopic) != "" {
					activeCh = append(activeCh, "ntfy.sh")
				}
				if strings.TrimSpace(opsCfg.SlackWebhookURL) != "" {
					activeCh = append(activeCh, "Slack")
				}
				if opsCfg.MacOSNotifyEnabled && runtime.GOOS == "darwin" {
					activeCh = append(activeCh, "macOS")
				}
				igsCopy[i].Connected = len(activeCh) > 0
				igsCopy[i].Identity = strings.Join(activeCh, " · ")
			}
		}
		return c.hostTel, igsCopy, probesByRunner
	}

	var hostTel watchdog.HostTelemetry
	var integrations []watchdog.IntegrationStatus
	probes := make([]harness.HarnessAuthProbe, len(rawLics))

	// Detach from caller HTTP cancellation with an explicit bounded timeout so a client disconnect
	// never poisons the 60s cache with empty/failed CLI probe results.
	probeCtx, cancelProbe := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer cancelProbe()

	var probeWG sync.WaitGroup
	probeWG.Add(2)
	go func() {
		defer probeWG.Done()
		hostTel = watchdog.ProbeHostTelemetry(probeCtx, s.Config.BaseWorkdir, s.Config.Limits.DiskWarnGB)
	}()
	go func() {
		defer probeWG.Done()
		integrations = watchdog.ProbeIntegrations(
			probeCtx,
			s.Config.ListenAddr,
			opsCfg.NtfyTopic,
			opsCfg.SlackWebhookURL,
			opsCfg.MacOSNotifyEnabled,
		)
	}()
	for i, l := range rawLics {
		probeWG.Add(1)
		go func(idx int, lic store.HarnessLicense) {
			defer probeWG.Done()
			probes[idx] = harness.ProbeHarnessAuth(probeCtx, lic.RunnerID, lic.CustomBinary)
		}(i, l)
	}
	probeWG.Wait()

	probesByRunner := make(map[string]harness.HarnessAuthProbe, len(rawLics))
	probesByKey := make(map[string]harness.HarnessAuthProbe, len(rawLics))
	for i, l := range rawLics {
		probesByRunner[l.RunnerID] = probes[i]
		probesByKey[opsProbeKey(l.RunnerID, l.CustomBinary)] = probes[i]
	}
	if probeCtx.Err() == nil {
		c.hostTel = hostTel
		c.integrations = make([]watchdog.IntegrationStatus, len(integrations))
		copy(c.integrations, integrations)
		c.probes = probesByKey
		c.fetchedAt = time.Now()
	}
	return hostTel, integrations, probesByRunner
}

func (s *Server) buildOpsStatus(ctx context.Context) OpsStatusResponse {
	return s.buildOpsStatusFresh(ctx, false)
}

func (s *Server) buildOpsStatusFresh(ctx context.Context, forceFresh bool) OpsStatusResponse {
	opsCfg, err := s.Store.GetFactoryOpsConfig(ctx)
	if err != nil {
		opsCfg = store.DefaultFactoryOpsConfig()
	}

	rawLics, _ := s.Store.ListHarnessLicenses(ctx)
	hostTel, integrations, probeMap := s.loadOpsProbes(ctx, opsCfg, rawLics, forceFresh)
	licStatuses := make([]HarnessLicenseStatus, len(rawLics))
	for i, l := range rawLics {
		licStatuses[i] = HarnessLicenseStatus{
			HarnessLicense: l,
			Probe:          probeMap[l.RunnerID],
		}
	}

	activeRuns := 0
	blockedRuns := 0
	if runs, err := s.Store.ListAllActiveRuns(ctx); err == nil {
		for _, r := range runs {
			switch r.State {
			case "working", "starting", "failing_over":
				activeRuns++
			case "blocked_approval", "blocked_input", "rate_limited_all":
				blockedRuns++
			}
		}
	}
	readyTasks := 0
	if s.Tasks != nil {
		if ready, err := s.Tasks.ListReadyTasks(ctx, "", nil); err == nil {
			readyTasks = len(ready)
		}
	}

	var keepAwake watchdog.KeepAwakeStatus
	var lastRep *broker.SupervisorReport
	if s.LocalBroker != nil {
		if s.LocalBroker.KeepAwake != nil {
			keepAwake = s.LocalBroker.KeepAwake.Snapshot()
		}
		if rep, ok := s.LocalBroker.LastSupervisorReport(); ok {
			cp := rep
			lastRep = &cp
		}
	} else if s.KeepAwake != nil {
		keepAwake = s.KeepAwake.Snapshot()
	} else {
		keepAwake = watchdog.NewKeepAwakeManager().Snapshot()
		keepAwake.Mode = opsCfg.KeepAwakeMode
	}

	readyHarnessCount := 0
	claudeReady := false
	agyReady := false
	for _, ls := range licStatuses {
		if ls.Enabled && ls.Probe.Installed && ls.Probe.Authenticated {
			readyHarnessCount++
			if ls.RunnerID == harness.RunnerClaudeMax {
				claudeReady = true
			}
			if ls.RunnerID == harness.RunnerGeminiUltra {
				agyReady = true
			}
		}
	}

	events, _ := s.Store.ListWatchdogEvents(ctx, 40)
	if events == nil {
		events = []store.WatchdogEvent{}
	}

	// Deterministic 0-100 Factory Readiness Score + concrete action checklist.
	items := []ReadinessCheckItem{}
	score := 0

	// 1. Primary Claude Pro/Max or AGY license ready (30 pts)
	primaryReady := claudeReady || agyReady
	primaryDetail := "Sign in to Claude Code (`claude auth login`) or install Antigravity CLI (`agy`) so agents execute using your subscriptions."
	primaryCmd := "claude auth login"
	if claudeReady && agyReady {
		primaryDetail = "Both Claude Pro Max and Antigravity (AGY · Google AI Ultra) are ready with automatic cross-license failover."
		primaryCmd = ""
		score += 30
	} else if claudeReady {
		primaryDetail = "Claude Pro Max is ready; install Antigravity CLI (`agy`) to unlock automatic cross-license failover."
		primaryCmd = "curl -fsSL https://antigravity.google/cli/install.sh | bash"
		score += 22
	} else if agyReady {
		primaryDetail = "Antigravity (AGY · Google AI Ultra) is ready; sign in to Claude Code to unlock automatic cross-license failover."
		primaryCmd = "claude auth login"
		score += 22
	} else if readyHarnessCount > 0 {
		primaryDetail = "Secondary CLI harness is available, but neither Claude Pro Max (`claude auth login`) nor Antigravity CLI (`agy`) is active yet."
		primaryCmd = "claude auth login"
		score += 10
	}
	items = append(items, ReadinessCheckItem{
		ID:      "primary_license",
		Label:   "Licensed Agent CLI Authenticated (Claude / AGY)",
		OK:      primaryReady,
		Detail:  primaryDetail,
		Command: primaryCmd,
	})

	// 2. Anti-sleep protection enabled (20 pts)
	awakeOK := opsCfg.KeepAwakeMode != "off" && keepAwake.Supported
	if awakeOK {
		score += 20
	}
	awakeDetail := fmt.Sprintf("Awake shield on (%s mode) · %dm stall guard", opsCfg.KeepAwakeMode, opsCfg.StallTimeoutMin)
	if opsCfg.AutoNudgeOnStall {
		awakeDetail += " with automatic wake nudge."
	} else {
		awakeDetail += "."
	}
	if !awakeOK {
		awakeDetail = "Host sleep protection is paused — long autonomous runs may stall when the lid closes."
	}
	items = append(items, ReadinessCheckItem{
		ID:     "anti_sleep",
		Label:  "Anti-Sleep Shield & Stall Watchdog Armed",
		OK:     awakeOK,
		Detail: awakeDetail,
	})

	// 3. Session isolation (`tmux` or `herdr`) (20 pts)
	isoOK := false
	for _, ig := range integrations {
		if ig.ID == "session_mux" && ig.Connected {
			isoOK = true
		}
	}
	if isoOK {
		score += 20
	}
	isoCmd := ""
	if !isoOK {
		isoCmd = "brew install tmux"
	}
	items = append(items, ReadinessCheckItem{
		ID:      "session_mux",
		Label:   "Isolated Workspace Sessions (tmux / herdr)",
		OK:      isoOK,
		Detail:  "Persistent agent worktree sessions survive disconnects and support live terminal attach.",
		Command: isoCmd,
	})

	// 4. GitHub CLI authenticated (15 pts)
	ghOK := false
	ghDetail := "Sign in with GitHub CLI to enable live issue sync and autonomous pull request delivery."
	for _, ig := range integrations {
		if ig.ID == "github" {
			ghOK = ig.Connected
			if ghOK {
				ghDetail = ig.StatusDetail
			}
		}
	}
	if ghOK {
		score += 15
	}
	ghCmd := ""
	if !ghOK {
		ghCmd = "gh auth login"
	}
	items = append(items, ReadinessCheckItem{
		ID:      "github",
		Label:   "GitHub Integration",
		OK:      ghOK,
		Detail:  ghDetail,
		Command: ghCmd,
	})

	// 5. Remote access / alerts configured (15 pts)
	tsOK := false
	alertOK := false
	tsCmd := fmt.Sprintf("open -a Tailscale && tailscale serve --bg http://%s", s.Config.ListenAddr)
	for _, ig := range integrations {
		if ig.ID == "tailscale" && ig.Connected {
			tsOK = true
			tsCmd = ig.SetupCommand
		}
		if ig.ID == "alerts" && ig.Connected {
			alertOK = true
		}
	}
	if tsOK && alertOK {
		score += 15
		tsCmd = ""
	} else if tsOK || alertOK {
		score += 8
	}
	remoteParts := []string{}
	if tsOK {
		remoteParts = append(remoteParts, "Tailscale remote access connected")
	} else {
		remoteParts = append(remoteParts, "Connect Tailscale for remote mobile access outside LAN")
	}
	if alertOK {
		remoteParts = append(remoteParts, "Alerts ready")
	} else {
		remoteParts = append(remoteParts, "Configure mobile/desktop notifications")
	}
	items = append(items, ReadinessCheckItem{
		ID:      "remote_alerts",
		Label:   "Remote Access & Mobile Alerts",
		OK:      tsOK && alertOK,
		Detail:  strings.Join(remoteParts, " · ") + ".",
		Command: tsCmd,
	})

	if score > 100 {
		score = 100
	}

	return OpsStatusResponse{
		Config:         opsCfg,
		Host:           hostTel,
		KeepAwake:      keepAwake,
		Watchdog:       lastRep,
		ActiveRuns:     activeRuns,
		BlockedRuns:    blockedRuns,
		ReadyTasks:     readyTasks,
		Licenses:       licStatuses,
		Integrations:   integrations,
		Events:         events,
		ReadinessScore: score,
		ReadinessItems: items,
	}
}

func (s *Server) handleOpsStatus(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	fresh := !p.IsReadOnlyShare() && (r.URL.Query().Get("fresh") == "1" || r.URL.Query().Get("fresh") == "true")
	writeJSON(w, http.StatusOK, s.buildOpsStatusFresh(r.Context(), fresh))
}

func (s *Server) handleUpdateOpsConfig(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	cur, err := s.Store.GetFactoryOpsConfig(r.Context())
	if err != nil {
		cur = store.DefaultFactoryOpsConfig()
	}
	var body struct {
		KeepAwakeMode         *string `json:"keep_awake_mode"`
		KeepAwakeTTLSec       *int    `json:"keep_awake_ttl_sec"`
		StallTimeoutMin       *int    `json:"stall_timeout_min"`
		AutoNudgeOnStall      *bool   `json:"auto_nudge_on_stall"`
		AutoFailoverOnQuota   *bool   `json:"auto_failover_on_quota"`
		AutoFailoverOnStall   *bool   `json:"auto_failover_on_stall"`
		BatteryWarnPct        *int    `json:"battery_warn_pct"`
		AutopilotEnabled      *bool   `json:"autopilot_enabled"`
		AutopilotMaxParallel  *int    `json:"autopilot_max_parallel"`
		NtfyTopic             *string `json:"ntfy_topic"`
		SlackWebhookURL       *string `json:"slack_webhook_url"`
		MacOSNotifyEnabled    *bool   `json:"macos_notify_enabled"`
		GitHubSyncIntervalMin *int    `json:"github_sync_interval_min"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if body.KeepAwakeMode != nil {
		cur.KeepAwakeMode = strings.TrimSpace(*body.KeepAwakeMode)
	}
	if body.KeepAwakeTTLSec != nil {
		cur.KeepAwakeTTLSec = *body.KeepAwakeTTLSec
	}
	if body.StallTimeoutMin != nil {
		cur.StallTimeoutMin = *body.StallTimeoutMin
	}
	if body.AutoNudgeOnStall != nil {
		cur.AutoNudgeOnStall = *body.AutoNudgeOnStall
	}
	if body.AutoFailoverOnQuota != nil {
		cur.AutoFailoverOnQuota = *body.AutoFailoverOnQuota
	}
	if body.AutoFailoverOnStall != nil {
		cur.AutoFailoverOnStall = *body.AutoFailoverOnStall
	}
	if body.BatteryWarnPct != nil {
		cur.BatteryWarnPct = *body.BatteryWarnPct
	}
	if body.AutopilotEnabled != nil {
		cur.AutopilotEnabled = *body.AutopilotEnabled
	}
	if body.AutopilotMaxParallel != nil {
		cur.AutopilotMaxParallel = *body.AutopilotMaxParallel
	}
	if body.NtfyTopic != nil {
		cur.NtfyTopic = *body.NtfyTopic
	}
	if body.SlackWebhookURL != nil {
		cur.SlackWebhookURL = *body.SlackWebhookURL
	}
	if body.MacOSNotifyEnabled != nil {
		cur.MacOSNotifyEnabled = *body.MacOSNotifyEnabled
	}
	if body.GitHubSyncIntervalMin != nil {
		cur.GitHubSyncIntervalMin = *body.GitHubSyncIntervalMin
	}

	if err := s.Store.SaveFactoryOpsConfig(r.Context(), &cur); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Immediately apply keep-awake policy change so the user sees live caffeinate/inhibit PID right away.
	if s.LocalBroker != nil {
		_ = s.LocalBroker.SyncKeepAwake(r.Context())
	} else if s.KeepAwake != nil {
		runs, _ := s.Store.ListAllActiveRuns(r.Context())
		active := 0
		for _, rn := range runs {
			if rn.State == "working" || rn.State == "starting" || rn.State == "failing_over" {
				active++
			}
		}
		_, _ = s.KeepAwake.Sync(cur.KeepAwakeMode, active, cur.KeepAwakeTTLSec)
	}

	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "ops.config_updated",
		Metadata: map[string]any{
			"keep_awake_mode":   cur.KeepAwakeMode,
			"autopilot_enabled": cur.AutopilotEnabled,
			"stall_timeout_min": cur.StallTimeoutMin,
		},
	})
	writeJSON(w, http.StatusOK, s.buildOpsStatus(r.Context()))
}

func (s *Server) handleUpdateHarnessLicense(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	runnerID := strings.TrimSpace(r.PathValue("runner"))
	cur, err := s.Store.GetHarnessLicense(r.Context(), runnerID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown harness runner"})
		return
	}
	var body struct {
		LicenseMode        *string `json:"license_mode"`
		PlanLabel          *string `json:"plan_label"`
		ModelOverride      *string `json:"model_override"`
		Priority           *int    `json:"priority"`
		Enabled            *bool   `json:"enabled"`
		StripAPIKeys       *bool   `json:"strip_api_keys"`
		AutoFailoverTarget *string `json:"auto_failover_target"`
		CustomBinary       *string `json:"custom_binary"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if body.LicenseMode != nil {
		cur.LicenseMode = strings.TrimSpace(*body.LicenseMode)
		if cur.LicenseMode == "subscription_oauth" && body.StripAPIKeys == nil {
			cur.StripAPIKeys = true
		}
	}
	if body.PlanLabel != nil {
		cur.PlanLabel = strings.TrimSpace(*body.PlanLabel)
	}
	if body.ModelOverride != nil {
		cur.ModelOverride = strings.TrimSpace(*body.ModelOverride)
	}
	if body.Priority != nil {
		cur.Priority = *body.Priority
	}
	if body.Enabled != nil {
		cur.Enabled = *body.Enabled
	}
	if body.StripAPIKeys != nil {
		cur.StripAPIKeys = *body.StripAPIKeys
	}
	if body.AutoFailoverTarget != nil {
		cur.AutoFailoverTarget = strings.TrimSpace(*body.AutoFailoverTarget)
	}
	if body.CustomBinary != nil {
		cur.CustomBinary = strings.TrimSpace(*body.CustomBinary)
	}

	if err := s.Store.UpsertHarnessLicense(r.Context(), &cur); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	probe := harness.ProbeHarnessAuth(r.Context(), cur.RunnerID, cur.CustomBinary)
	s.updateCachedRunnerProbe(cur.RunnerID, cur.CustomBinary, probe)
	_, _ = s.Store.RecordWatchdogEvent(r.Context(), store.WatchdogEvent{
		Kind:     "license_check",
		Severity: "info",
		Summary:  fmt.Sprintf("Updated %s license: mode=%s model=%q strip_api_keys=%v (status=%s)", cur.RunnerID, cur.LicenseMode, cur.ModelOverride, cur.StripAPIKeys, probe.Status),
	})
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "ops.license_updated",
		TargetID: cur.RunnerID,
		Metadata: map[string]any{"license_mode": cur.LicenseMode, "strip_api_keys": cur.StripAPIKeys, "enabled": cur.Enabled},
	})
	writeJSON(w, http.StatusOK, HarnessLicenseStatus{HarnessLicense: cur, Probe: probe})
}

func (s *Server) handleVerifyHarnessLicense(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	runnerID := strings.TrimSpace(r.PathValue("runner"))
	cur, err := s.Store.GetHarnessLicense(r.Context(), runnerID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown harness runner"})
		return
	}
	probe := harness.ProbeHarnessAuth(r.Context(), cur.RunnerID, cur.CustomBinary)
	s.updateCachedRunnerProbe(cur.RunnerID, cur.CustomBinary, probe)
	sev := "info"
	if !probe.Installed || !probe.Authenticated {
		sev = "warn"
	}
	_, _ = s.Store.RecordWatchdogEvent(r.Context(), store.WatchdogEvent{
		Kind:     "license_check",
		Severity: sev,
		Summary:  fmt.Sprintf("Verified %s (%s): %s", cur.DisplayName, probe.Status, probe.StatusDetail),
	})
	writeJSON(w, http.StatusOK, HarnessLicenseStatus{HarnessLicense: cur, Probe: probe})
}

func (s *Server) handleTriggerWatchdogTick(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	s.invalidateOpsProbeCache()
	if s.LocalBroker == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "Remote broker runs its own per-UID supervisor loop every 15s.",
			"status":  s.buildOpsStatusFresh(r.Context(), true),
		})
		return
	}
	rep := s.LocalBroker.SupervisorTick(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"report": rep,
		"status": s.buildOpsStatusFresh(r.Context(), true),
	})
}

func (s *Server) handleTestAlerts(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	opsCfg, _ := s.Store.GetFactoryOpsConfig(r.Context())
	opts := notify.ChannelOptions{
		NtfyTopic:       opsCfg.NtfyTopic,
		SlackWebhookURL: opsCfg.SlackWebhookURL,
		PublicBaseURL:   s.Config.Notify.PublicBaseURL,
		MacOSNotify:     opsCfg.MacOSNotifyEnabled,
	}
	var results map[string]string
	if s.Notify != nil {
		results = s.Notify.NotifyChannels(
			r.Context(),
			p.UID,
			"Watchdog test alert",
			"Factory monitoring & anti-sleep alerts are active and verified.",
			"test-alert",
			"/ops",
			opts,
		)
	} else {
		results = (&notify.Dispatcher{}).NotifyChannels(
			r.Context(),
			p.UID,
			"Watchdog test alert",
			"Factory monitoring & anti-sleep alerts are active and verified.",
			"test-alert",
			"/ops",
			opts,
		)
	}
	parts := make([]string, 0, len(results))
	for ch, st := range results {
		parts = append(parts, fmt.Sprintf("%s: %s", ch, st))
	}
	_, _ = s.Store.RecordWatchdogEvent(r.Context(), store.WatchdogEvent{
		Kind:     "alert_test",
		Severity: "info",
		Summary:  "Test alert dispatched (" + strings.Join(parts, " · ") + ")",
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"channels": results,
	})
}

func (s *Server) handleSyncAllGitHubIssues(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	ghBin := harness.ResolveBinary("gh", "")
	if ghBin == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "GitHub CLI (gh) not found on host"})
		return
	}
	repos, err := s.Store.ListRepos(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	type repoSyncResult struct {
		Repo   string `json:"repo"`
		Synced int    `json:"synced"`
		Error  string `json:"error,omitempty"`
	}
	results := make([]repoSyncResult, 0, len(repos))
	totalSynced := 0
	for _, rec := range repos {
		ghRepo := strings.TrimSpace(rec.GitHubRepo)
		if ghRepo == "" {
			continue
		}
		tCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		cmd := exec.CommandContext(tCtx, ghBin, "issue", "list", "--repo", ghRepo, "--state", "open", "--limit", "25", "--json", "number,title,body,state,labels,url")
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			results = append(results, repoSyncResult{Repo: ghRepo, Error: strings.TrimSpace(string(out))})
			continue
		}
		var ghIssues []struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
			Body   string `json:"body"`
			State  string `json:"state"`
			URL    string `json:"url"`
			Labels []struct {
				Name string `json:"name"`
			} `json:"labels"`
		}
		if err := json.Unmarshal(out, &ghIssues); err != nil {
			results = append(results, repoSyncResult{Repo: ghRepo, Error: "failed to parse gh JSON"})
			continue
		}
		synced := 0
		for _, gi := range ghIssues {
			labels := make([]string, 0, len(gi.Labels))
			prio := 2
			for _, l := range gi.Labels {
				labels = append(labels, l.Name)
				low := strings.ToLower(l.Name)
				if strings.Contains(low, "p0") || strings.Contains(low, "critical") || strings.Contains(low, "security") {
					prio = 0
				} else if strings.Contains(low, "p1") || strings.Contains(low, "bug") || strings.Contains(low, "high") {
					if prio > 1 {
						prio = 1
					}
				}
			}
			iss := &store.ProjectIssue{
				RepoID:       rec.ID,
				RepoName:     rec.Name,
				GitHubNumber: gi.Number,
				Title:        gi.Title,
				BodyMarkdown: gi.Body,
				State:        strings.ToLower(gi.State),
				Priority:     prio,
				Labels:       labels,
				HTMLURL:      gi.URL,
				Source:       "github",
			}
			if err := s.Store.UpsertProjectIssue(r.Context(), iss); err == nil {
				synced++
			}
		}
		totalSynced += synced
		results = append(results, repoSyncResult{Repo: ghRepo, Synced: synced})
	}
	_, _ = s.Store.RecordWatchdogEvent(r.Context(), store.WatchdogEvent{
		Kind:     "github_sync",
		Severity: "info",
		Summary:  fmt.Sprintf("Synced %d open GitHub issues across %d repository(s)", totalSynced, len(results)),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"total_synced": totalSynced,
		"results":      results,
	})
}
