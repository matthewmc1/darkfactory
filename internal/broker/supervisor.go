package broker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
)

// SupervisorReport summarizes one pass of the autonomous workload supervisor & anti-sleep watchdog.
type SupervisorReport struct {
	TickAt            string                   `json:"tick_at"`
	ActiveRuns        int                      `json:"active_runs"`
	HeartbeatsSent    int                      `json:"heartbeats_sent"`
	DriftDetected     []string                 `json:"drift_detected"`
	StallsNudged      []string                 `json:"stalls_nudged"`
	StallsDetected    []string                 `json:"stalls_detected"`
	AutoFailovers     []string                 `json:"auto_failovers"`
	AutopilotLaunched []string                 `json:"autopilot_launched"`
	ReconciledRuns    []string                 `json:"reconciled_runs"`
	StaleClaimsSwept  int                      `json:"stale_claims_swept"`
	KeepAwake         watchdog.KeepAwakeStatus `json:"keep_awake"`
	Errors            []string                 `json:"errors,omitempty"`
}

type runActivityTracker struct {
	lastSnapHash  string
	lastChangedAt time.Time
	nudgesSent    int
	stallAlerted  bool
}

type supervisorState struct {
	mu                 sync.Mutex
	lastRateSnapHash   map[string]string
	lastDriftSig       map[string]string
	runActivity        map[string]*runActivityTracker
	lastBatteryAlertAt time.Time
	lastAuthWarnAt     time.Time
	lastReport         SupervisorReport
	hasReport          bool
	nowFn              func() time.Time
}

func (s *supervisorState) now() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now().UTC()
}

func (s *supervisorState) seenRateSnap(runID, hash string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastRateSnapHash == nil {
		s.lastRateSnapHash = map[string]string{}
	}
	if s.lastRateSnapHash[runID] == hash {
		return true
	}
	s.lastRateSnapHash[runID] = hash
	return false
}

func (s *supervisorState) seenDrift(runID, sig string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastDriftSig == nil {
		s.lastDriftSig = map[string]string{}
	}
	if s.lastDriftSig[runID] == sig {
		return true
	}
	s.lastDriftSig[runID] = sig
	return false
}

// trackSnapshot updates per-run PTY activity and returns (stalledDuration, nudgesSent, alreadyAlerted).
func (s *supervisorState) trackSnapshot(runID, snapHash string) (time.Duration, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runActivity == nil {
		s.runActivity = map[string]*runActivityTracker{}
	}
	now := s.now()
	tr, ok := s.runActivity[runID]
	if !ok {
		s.runActivity[runID] = &runActivityTracker{
			lastSnapHash:  snapHash,
			lastChangedAt: now,
		}
		return 0, 0, false
	}
	if tr.lastSnapHash != snapHash {
		tr.lastSnapHash = snapHash
		tr.lastChangedAt = now
		tr.nudgesSent = 0
		tr.stallAlerted = false
		return 0, 0, false
	}
	return now.Sub(tr.lastChangedAt), tr.nudgesSent, tr.stallAlerted
}

func (s *supervisorState) markNudged(runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tr, ok := s.runActivity[runID]; ok {
		tr.nudgesSent++
		tr.lastChangedAt = s.now()
	}
}

func (s *supervisorState) markStallAlerted(runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tr, ok := s.runActivity[runID]; ok {
		tr.stallAlerted = true
	}
}

func (s *supervisorState) clearRun(runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.runActivity, runID)
	delete(s.lastRateSnapHash, runID)
	delete(s.lastDriftSig, runID)
}

func (s *supervisorState) setLastReport(rep SupervisorReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastReport = rep
	s.hasReport = true
}

func (s *supervisorState) getLastReport() (SupervisorReport, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastReport, s.hasReport
}

var brokerSupervisorStates sync.Map // *LocalBroker -> *supervisorState

func (b *LocalBroker) supState() *supervisorState {
	if v, ok := brokerSupervisorStates.Load(b); ok {
		return v.(*supervisorState)
	}
	st := &supervisorState{}
	actual, _ := brokerSupervisorStates.LoadOrStore(b, st)
	return actual.(*supervisorState)
}

// LastSupervisorReport returns the most recent watchdog/supervisor telemetry pass.
func (b *LocalBroker) LastSupervisorReport() (SupervisorReport, bool) {
	return b.supState().getLastReport()
}

// SyncKeepAwake immediately reconciles the OS sleep assertion after a config change.
func (b *LocalBroker) SyncKeepAwake(ctx context.Context) watchdog.KeepAwakeStatus {
	if b.KeepAwake == nil {
		b.KeepAwake = watchdog.NewKeepAwakeManager()
	}
	opsCfg := store.DefaultFactoryOpsConfig()
	if b.Store != nil {
		if loaded, err := b.Store.GetFactoryOpsConfig(ctx); err == nil {
			opsCfg = loaded
		}
	}
	active := 0
	if b.Store != nil {
		if runs, err := b.Store.ListRunsByOwner(ctx, b.OwnerUID); err == nil {
			for _, r := range runs {
				if isActiveWorkloadState(r.State) {
					active++
				}
			}
		}
	}
	changed, st := b.KeepAwake.Sync(opsCfg.KeepAwakeMode, active, opsCfg.KeepAwakeTTLSec)
	if changed && b.Store != nil {
		_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "keep_awake",
			Severity: "info",
			Summary:  fmt.Sprintf("Host keep-awake (%s): active=%v — %s", st.Tool, st.Active, st.Reason),
		})
	}
	return st
}

// StartSupervisor launches the continuous workload supervision, anti-sleep, stall-recovery & autopilot loop.
func (b *LocalBroker) StartSupervisor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	if b.KeepAwake == nil {
		b.KeepAwake = watchdog.NewKeepAwakeManager()
	}
	go func() {
		// Immediate initial pass so keep-awake & telemetry populate without waiting for the first interval.
		initCtx, cancelInit := context.WithTimeout(ctx, 30*time.Second)
		_ = b.SupervisorTick(initCtx)
		cancelInit()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer b.KeepAwake.Release()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				_ = b.SupervisorTick(tCtx)
				cancel()
			}
		}
	}()
}

func isActiveWorkloadState(state string) bool {
	return state == "working" || state == "starting" || state == "failing_over"
}

// SupervisorTick executes one deterministic pass across this engineer's isolated workloads:
// 1. Holds/releases OS sleep prevention (caffeinate / systemd-inhibit) based on mode & active runs
// 2. Renews active task TTL leases (and enforces approval holds when paused for human review)
// 3. Checks isolated worktrees for live scope-drift against peer task locks
// 4. Detects rate limits AND sleeping/stalled PTYs -> auto-nudge or unattended model failover
// 5. Reconciles vanished backend sessions, monitors battery/disk safety, sweeps stale expired claims
// 6. Runs Factory Autopilot when enabled to claim & launch conflict-free ready tasks on verified licensed harnesses.
func (b *LocalBroker) SupervisorTick(ctx context.Context) SupervisorReport {
	ss := b.supState()
	rep := SupervisorReport{
		TickAt:            ss.now().Format(time.RFC3339),
		DriftDetected:     []string{},
		StallsNudged:      []string{},
		StallsDetected:    []string{},
		AutoFailovers:     []string{},
		AutopilotLaunched: []string{},
		ReconciledRuns:    []string{},
	}
	if b.Store == nil {
		return rep
	}
	if b.KeepAwake == nil {
		b.KeepAwake = watchdog.NewKeepAwakeManager()
	}

	opsCfg, err := b.Store.GetFactoryOpsConfig(ctx)
	if err != nil {
		opsCfg = store.DefaultFactoryOpsConfig()
	}

	runs, err := b.Store.ListRunsByOwner(ctx, b.OwnerUID)
	if err != nil {
		return rep
	}

	activeCount := 0
	for _, r := range runs {
		if r.Backend == "github" {
			continue // GitHub PR approval-anchor rows are not local tmux/herdr agent sessions
		}
		if isActiveWorkloadState(r.State) {
			activeCount++
		}
	}
	rep.ActiveRuns = activeCount

	// 1. Sync host keep-awake assertion so agents never sleep mid-task.
	changed, kaStatus := b.KeepAwake.Sync(opsCfg.KeepAwakeMode, activeCount, opsCfg.KeepAwakeTTLSec)
	rep.KeepAwake = kaStatus
	if changed {
		_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "keep_awake",
			Severity: "info",
			Summary:  fmt.Sprintf("Keep-awake (%s): active=%v — %s", kaStatus.Tool, kaStatus.Active, kaStatus.Reason),
		})
	}

	// Build a quick lookup of live sessions per multiplexer backend only when active runs exist
	// (avoids spawning `tmux list-sessions` every 20-30s while the host is completely idle).
	liveByBackend := make(map[string]map[string]struct{})
	if activeCount > 0 {
		for name, be := range b.Backends {
			if be == nil {
				continue
			}
			if sessions, err := be.ListSessions(ctx); err == nil {
				set := make(map[string]struct{}, len(sessions))
				for _, s := range sessions {
					set[s.SessionID] = struct{}{}
				}
				liveByBackend[name] = set
			}
		}
	}

	stallThreshold := time.Duration(opsCfg.StallTimeoutMin) * time.Minute
	if stallThreshold <= 0 {
		stallThreshold = 15 * time.Minute
	}

	for _, run := range runs {
		if run.Backend == "github" {
			continue
		}
		switch run.State {
		case "blocked_approval", "blocked_input", "rate_limited_all":
			if b.TaskEngine != nil && run.TaskID != "" {
				_ = b.TaskEngine.SetApprovalHold(ctx, run.ID, true)
			}
			continue
		case "completed", "stopped", "failed", "paused":
			ss.clearRun(run.ID)
			continue
		case "starting":
			// Reconcile orphaned runs stuck in `starting` (e.g. setup killed or daemon restarted mid-spawn)
			// so they never wedge keep-awake or hold task scope locks forever.
			updatedAt, parseErr := time.Parse(time.RFC3339Nano, run.UpdatedAt)
			if parseErr != nil {
				updatedAt, parseErr = time.Parse(time.RFC3339, run.UpdatedAt)
			}
			staleStart := parseErr == nil && ss.now().Sub(updatedAt) >= 3*time.Minute
			sessionAlive := false
			if run.BackendSessionID != "" {
				if liveSet, known := liveByBackend[run.Backend]; known {
					_, sessionAlive = liveSet[run.BackendSessionID]
				}
			}
			if staleStart && !sessionAlive {
				run.State = "failed"
				_ = b.Store.UpdateRun(ctx, &run, "state_changed")
				_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
					TS:       store.NowUTC(),
					Role:     "system",
					Runner:   run.ActiveRunner,
					ToolName: "startup_reconcile",
					Summary:  "Run remained in starting state without a live backend session (>3m); marked failed and released task claim.",
				})
				if b.TaskEngine != nil && run.TaskID != "" {
					_, _ = b.TaskEngine.ReleaseTask(ctx, tasks.Caller{
						UID:    b.OwnerUID,
						Login:  b.OwnerLogin,
						RunID:  run.ID,
						Runner: run.ActiveRunner,
					}, run.TaskID, "run startup timed out without active session", true)
				}
				_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
					Kind:     "startup_reconciled",
					Severity: "warn",
					RunID:    run.ID,
					Repo:     run.Repo,
					Summary:  fmt.Sprintf("Reconciled orphaned starting run %s (%s) to failed and released task %s", run.ID, run.Title, run.TaskID),
				})
				ss.clearRun(run.ID)
				rep.ReconciledRuns = append(rep.ReconciledRuns, run.ID)
				if activeCount > 0 {
					activeCount--
					rep.ActiveRuns = activeCount
				}
			}
			continue
		case "working":
			// 2. Renew task TTL lease while working.
			if b.TaskEngine != nil && run.TaskID != "" {
				caller := tasks.Caller{
					UID:    b.OwnerUID,
					Login:  b.OwnerLogin,
					RunID:  run.ID,
					Runner: run.ActiveRunner,
				}
				if _, err := b.TaskEngine.Heartbeat(ctx, caller, run.TaskID, "", ""); err == nil {
					rep.HeartbeatsSent++
				}
			}

			// 3. Runtime scope-drift detection across isolated worktree edits.
			if driftResp, err := b.CheckRunDrift(ctx, run.ID); err == nil && len(driftResp.ScopeDriftFiles) > 0 {
				rep.DriftDetected = append(rep.DriftDetected, run.ID)
				sig := strings.Join(driftResp.ScopeDriftFiles, ",")
				if !ss.seenDrift(run.ID, sig) {
					_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
						TS:       store.NowUTC(),
						Role:     "system",
						Runner:   run.ActiveRunner,
						ToolName: "scope_guard",
						Summary:  fmt.Sprintf("Scope-drift detected on peer-locked path(s): %s", sig),
					})
					if b.OnRedactedAlert != nil {
						b.OnRedactedAlert(ctx, run.OwnerUID, run.ID,
							fmt.Sprintf("Scope drift · %s", run.Repo),
							fmt.Sprintf("Run %s edited files outside its declared scope lock.", run.ID),
							"/runs/"+run.ID,
						)
					}
				}
			}

			// 4. Reconcile vanished multiplexer session (skip headless mode).
			if liveSet, known := liveByBackend[run.Backend]; known && run.BackendSessionID != "" {
				if _, alive := liveSet[run.BackendSessionID]; !alive {
					run.State = "paused"
					_ = b.Store.UpdateRun(ctx, &run, "state_changed")
					_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
						TS:      store.NowUTC(),
						Role:    "system",
						Runner:  run.ActiveRunner,
						Summary: fmt.Sprintf("Backend session %s (%s) exited; marked paused for safe recovery", run.BackendSessionID, run.Backend),
					})
					ss.clearRun(run.ID)
					rep.ReconciledRuns = append(rep.ReconciledRuns, run.ID)
					continue
				}
			}

			// 5. Inspect live PTY snapshot for quota rate-limits AND sleeping/stalled agents.
			if be, ok := b.Backends[run.Backend]; ok && be != nil {
				snap, err := be.CaptureSnapshot(ctx, run.BackendSessionID, 80)
				if err == nil && strings.TrimSpace(snap) != "" {
					sum := sha256.Sum256([]byte(snap))
					snapHash := hex.EncodeToString(sum[:8])

					// 5a-pre. Detect interactive terminal prompt blockers (e.g. repository trust modal).
					lowSnap := strings.ToLower(snap)
					if strings.Contains(lowSnap, "trust this repository?") || strings.Contains(lowSnap, "yes, i trust this repository") {
						if !ss.seenRateSnap(run.ID, "trust_prompt_"+snapHash) {
							run.State = "blocked_input"
							_ = b.Store.UpdateRun(ctx, &run, "state_changed")
							_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
								TS:       store.NowUTC(),
								Role:     "system",
								Runner:   run.ActiveRunner,
								ToolName: "interactive_prompt",
								Summary:  "Session is waiting on an interactive repository trust confirmation in the terminal.",
							})
							_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
								Kind:     "blocked_input",
								Severity: "warn",
								RunID:    run.ID,
								Repo:     run.Repo,
								Summary:  fmt.Sprintf("Run %s is blocked on an interactive workspace trust prompt", run.ID),
							})
						}
						continue
					}

					// 5a. Quota / Rate-limit detection -> unattended model failover.
					if opsCfg.AutoFailoverOnQuota && b.Failover != nil {
						if ad, ok := b.Adapters[run.ActiveRunner]; ok {
							if limited, _, reason := ad.DetectRateLimit(snap, 0); limited {
								if !ss.seenRateSnap(run.ID, snapHash) {
									target := b.resolveFailoverTarget(ctx, run.ActiveRunner)
									baseBranch := b.runBaseBranch(run)
									if _, foErr := b.Failover.SwitchModel(ctx, be, run.ID, target, baseBranch, reason, true); foErr == nil {
										rep.AutoFailovers = append(rep.AutoFailovers, run.ID)
										_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
											Kind:     "auto_failover",
											Severity: "warn",
											RunID:    run.ID,
											Repo:     run.Repo,
											Summary:  fmt.Sprintf("Auto-failed over %s (%s -> %s): %s", run.ID, run.ActiveRunner, target, reason),
										})
										ss.clearRun(run.ID)
										continue
									} else {
										rep.Errors = append(rep.Errors, fmt.Sprintf("failover %s: %v", run.ID, foErr))
									}
								}
							}
						}
					}

					// 5b. Sleeping / Stalled agent detection -> wake nudge first, then failover or redacted alert.
					idleDur, nudges, alreadyAlerted := ss.trackSnapshot(run.ID, snapHash)
					if idleDur >= stallThreshold {
						if nudges == 0 && opsCfg.AutoNudgeOnStall {
							nudgeMsg := "\nContinue executing your assigned task or report any blocker via darkfactory-tasks.\n"
							if nErr := be.SendInput(ctx, run.BackendSessionID, nudgeMsg); nErr == nil {
								ss.markNudged(run.ID)
								rep.StallsNudged = append(rep.StallsNudged, run.ID)
								_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
									TS:       store.NowUTC(),
									Role:     "system",
									Runner:   run.ActiveRunner,
									ToolName: "watchdog_nudge",
									Summary:  fmt.Sprintf("Watchdog detected %dm of terminal inactivity; sent wake nudge.", int(idleDur.Minutes())),
								})
								_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
									Kind:     "stall_nudge",
									Severity: "warn",
									RunID:    run.ID,
									Repo:     run.Repo,
									Summary:  fmt.Sprintf("Run %s idle for %dm; sent automatic wake nudge", run.ID, int(idleDur.Minutes())),
								})
							}
						} else if !alreadyAlerted {
							ss.markStallAlerted(run.ID)
							rep.StallsDetected = append(rep.StallsDetected, run.ID)
							failoverDone := false
							if opsCfg.AutoFailoverOnStall && b.Failover != nil {
								target := b.resolveFailoverTarget(ctx, run.ActiveRunner)
								if target != "" && target != run.ActiveRunner {
									reason := fmt.Sprintf("watchdog stall after %dm idle + wake nudge", int(idleDur.Minutes()))
									if _, foErr := b.Failover.SwitchModel(ctx, be, run.ID, target, b.runBaseBranch(run), reason, true); foErr == nil {
										failoverDone = true
										rep.AutoFailovers = append(rep.AutoFailovers, run.ID)
										_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
											Kind:     "auto_failover",
											Severity: "warn",
											RunID:    run.ID,
											Repo:     run.Repo,
											Summary:  fmt.Sprintf("Stalled run %s auto-failed over %s -> %s", run.ID, run.ActiveRunner, target),
										})
										ss.clearRun(run.ID)
									}
								}
							}
							if !failoverDone {
								_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
									Kind:     "stall_detected",
									Severity: "critical",
									RunID:    run.ID,
									Repo:     run.Repo,
									Summary:  fmt.Sprintf("Run %s stalled (%dm without output); operator attention needed", run.ID, int(idleDur.Minutes())),
								})
								if b.OnRedactedAlert != nil {
									b.OnRedactedAlert(ctx, run.OwnerUID, run.ID,
										fmt.Sprintf("Agent stalled · %s", filepath.Base(run.Repo)),
										fmt.Sprintf("Run %s has been idle for %dm and needs review", run.ID, int(idleDur.Minutes())),
										"/runs/"+run.ID,
									)
								}
							}
						}
					}
				}
			}
		}
	}

	// 6. Battery safety alert while active runs exist (30m cooldown).
	if activeCount > 0 {
		hostTel := watchdog.ProbeHostTelemetry(ctx, b.BaseWorkdir, 15)
		if hostTel.OnBattery && hostTel.BatteryPercent >= 0 && hostTel.BatteryPercent <= opsCfg.BatteryWarnPct {
			ss.mu.Lock()
			due := time.Since(ss.lastBatteryAlertAt) > 30*time.Minute
			if due {
				ss.lastBatteryAlertAt = ss.now()
			}
			ss.mu.Unlock()
			if due {
				msg := fmt.Sprintf("Host running on battery (%d%%) with %d active agent(s); plug in AC power to avoid sleep", hostTel.BatteryPercent, activeCount)
				_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
					Kind:     "battery_warn",
					Severity: "warn",
					Summary:  msg,
				})
				if b.OnRedactedAlert != nil {
					b.OnRedactedAlert(ctx, b.OwnerUID, "", "Host on battery", msg, "/ops")
				}
			}
		}
	}

	// 7. Sweep stale expired task leases (respecting approval holds).
	if b.TaskEngine != nil {
		if swept, err := b.TaskEngine.SweepStaleLeases(ctx); err == nil {
			rep.StaleClaimsSwept = len(swept)
		}
	}

	// 8. Factory Autopilot: automatically claim & launch conflict-free ready tasks on verified licensed harnesses.
	if opsCfg.AutopilotEnabled && b.TaskEngine != nil && activeCount < opsCfg.AutopilotMaxParallel {
		launched := b.runAutopilotPass(ctx, opsCfg.AutopilotMaxParallel-activeCount)
		rep.AutopilotLaunched = append(rep.AutopilotLaunched, launched...)
		if len(launched) > 0 {
			rep.ActiveRuns += len(launched)
			_, rep.KeepAwake = b.KeepAwake.Sync(opsCfg.KeepAwakeMode, rep.ActiveRuns, opsCfg.KeepAwakeTTLSec)
		}
	}

	ss.setLastReport(rep)
	return rep
}

func (b *LocalBroker) runBaseBranch(run store.Run) string {
	if m, err := sandbox.ReadIsolationManifest(run.WorktreePath, run.ID); err == nil && m.BaseBranch != "" {
		return m.BaseBranch
	}
	return "main"
}

func (b *LocalBroker) resolveFailoverTarget(ctx context.Context, currentRunner string) string {
	if b.Store != nil {
		if lic, err := b.Store.GetHarnessLicense(ctx, currentRunner); err == nil && strings.TrimSpace(lic.AutoFailoverTarget) != "" {
			return strings.TrimSpace(lic.AutoFailoverTarget)
		}
	}
	return harness.AlternateRunner(currentRunner)
}

func (b *LocalBroker) runAutopilotPass(ctx context.Context, slots int) []string {
	if slots <= 0 || b.Store == nil || b.TaskEngine == nil {
		return nil
	}
	licenses, err := b.Store.ListHarnessLicenses(ctx)
	if err != nil {
		return nil
	}
	readyRunners := make(map[string]bool)
	var orderedReady []string
	for _, lic := range licenses {
		if !lic.Enabled {
			continue
		}
		probe := harness.ProbeHarnessAuth(ctx, lic.RunnerID, lic.CustomBinary)
		if probe.Installed && probe.Authenticated {
			readyRunners[lic.RunnerID] = true
			orderedReady = append(orderedReady, lic.RunnerID)
		}
	}
	if len(orderedReady) == 0 {
		ss := b.supState()
		ss.mu.Lock()
		warnDue := time.Since(ss.lastAuthWarnAt) > 15*time.Minute
		if warnDue {
			ss.lastAuthWarnAt = ss.now()
		}
		ss.mu.Unlock()
		if warnDue {
			_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
				Kind:     "license_check",
				Severity: "warn",
				Summary:  "Autopilot paused: no licensed harness CLI is currently installed and signed in (run `claude auth login` or install `agy`).",
			})
		}
		return nil
	}

	repos, err := b.Store.ListRepos(ctx)
	if err != nil {
		return nil
	}
	var launched []string
	for _, repo := range repos {
		if len(launched) >= slots {
			break
		}
		if repo.LocalPath == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(repo.LocalPath, ".git")); err != nil {
			continue
		}
		wave, err := b.TaskEngine.ComputeParallelWave(ctx, repo.Name, slots-len(launched))
		if err != nil || len(wave) == 0 {
			continue
		}
		for _, tk := range wave {
			if len(launched) >= slots {
				break
			}
			chosen := orderedReady[0]
			if tk.PreferredHarness != "" && readyRunners[tk.PreferredHarness] {
				chosen = tk.PreferredHarness
			}
			// Decouple SpawnRun from the short supervisor tick deadline so pipeline setup commands
			// (e.g. `npm --prefix web ci`) are never SIGKILL'd mid-install.
			spawnCtx, cancelSpawn := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Minute)
			run, err := b.SpawnRun(spawnCtx, SpawnRunReq{
				OwnerUID:   b.OwnerUID,
				OwnerLogin: b.OwnerLogin,
				TaskID:     tk.ID,
				Repo:       repo.Name,
				RepoPath:   repo.LocalPath,
				BaseBranch: repo.DefaultBranch,
				Title:      tk.Title,
				Prompt:     tk.SpecMarkdown,
				Runner:     chosen,
				Backend:    repo.PreferredBackend,
			})
			cancelSpawn()
			if err != nil {
				continue
			}
			launched = append(launched, run.ID)
			_, _ = b.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
				Kind:     "autopilot_launch",
				Severity: "info",
				RunID:    run.ID,
				Repo:     repo.Name,
				Summary:  fmt.Sprintf("Autopilot claimed %s and launched %s on %s", tk.ID, run.ID, chosen),
			})
		}
	}
	return launched
}
