package broker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

// SupervisorReport summarizes one pass of the autonomous workload supervisor.
type SupervisorReport struct {
	HeartbeatsSent   int      `json:"heartbeats_sent"`
	DriftDetected    []string `json:"drift_detected"`
	AutoFailovers    []string `json:"auto_failovers"`
	ReconciledRuns   []string `json:"reconciled_runs"`
	StaleClaimsSwept int      `json:"stale_claims_swept"`
	Errors           []string `json:"errors,omitempty"`
}

type supervisorState struct {
	mu               sync.Mutex
	lastRateSnapHash map[string]string
	lastDriftSig     map[string]string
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

var brokerSupervisorStates sync.Map // *LocalBroker -> *supervisorState

func (b *LocalBroker) supState() *supervisorState {
	if v, ok := brokerSupervisorStates.Load(b); ok {
		return v.(*supervisorState)
	}
	st := &supervisorState{}
	actual, _ := brokerSupervisorStates.LoadOrStore(b, st)
	return actual.(*supervisorState)
}

// StartSupervisor launches the continuous workload supervision loop until ctx is canceled.
func (b *LocalBroker) StartSupervisor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				_ = b.SupervisorTick(tCtx)
				cancel()
			}
		}
	}()
}

// SupervisorTick executes one deterministic pass across this engineer's isolated workloads:
// 1. Renews active task TTL leases (and enforces approval holds when paused for human review)
// 2. Checks isolated worktrees for live scope-drift against peer task locks
// 3. Watches multiplexer snapshots for rate-limit signals -> automatic unattended model failover
// 4. Reconciles vanished backend sessions and sweeps stale expired claims.
func (b *LocalBroker) SupervisorTick(ctx context.Context) SupervisorReport {
	var rep SupervisorReport
	if b.Store == nil {
		return rep
	}
	runs, err := b.Store.ListRunsByOwner(ctx, b.OwnerUID)
	if err != nil {
		return rep
	}

	// Build a quick lookup of live sessions per multiplexer backend for crash reconciliation.
	liveByBackend := make(map[string]map[string]struct{})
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

	ss := b.supState()
	for _, run := range runs {
		switch run.State {
		case "blocked_approval", "blocked_input", "rate_limited_all":
			if b.TaskEngine != nil && run.TaskID != "" {
				_ = b.TaskEngine.SetApprovalHold(ctx, run.ID, true)
			}
			continue
		case "working":
			// 1. Renew task TTL lease while working.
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

			// 2. Runtime scope-drift detection across isolated worktree edits.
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

			// 3. Reconcile vanished multiplexer session (skip headless mode).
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
					rep.ReconciledRuns = append(rep.ReconciledRuns, run.ID)
					continue
				}
			}

			// 4. Unattended rate-limit detection -> automatic model failover with WIP checkpoint + handoff.
			if be, ok := b.Backends[run.Backend]; ok && be != nil && b.Failover != nil {
				if ad, ok := b.Adapters[run.ActiveRunner]; ok {
					snap, err := be.CaptureSnapshot(ctx, run.BackendSessionID, 80)
					if err == nil && strings.TrimSpace(snap) != "" {
						if limited, _, reason := ad.DetectRateLimit(snap, 0); limited {
							sum := sha256.Sum256([]byte(snap))
							snapHash := hex.EncodeToString(sum[:8])
							if !ss.seenRateSnap(run.ID, snapHash) {
								baseBranch := "main"
								if m, err := sandbox.ReadIsolationManifest(run.WorktreePath, run.ID); err == nil && m.BaseBranch != "" {
									baseBranch = m.BaseBranch
								}
								if _, foErr := b.Failover.SwitchModel(ctx, be, run.ID, "", baseBranch, reason, true); foErr == nil {
									rep.AutoFailovers = append(rep.AutoFailovers, run.ID)
								} else {
									rep.Errors = append(rep.Errors, fmt.Sprintf("failover %s: %v", run.ID, foErr))
								}
							}
						}
					}
				}
			}
		}
	}

	if b.TaskEngine != nil {
		if swept, err := b.TaskEngine.SweepStaleLeases(ctx); err == nil {
			rep.StaleClaimsSwept = len(swept)
		}
	}
	return rep
}
