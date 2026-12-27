package factory

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/store"
)

type loopRuntime struct {
	mu          sync.RWMutex
	lastReport  *LoopTickReport
	lastTickAt  time.Time
	lastAuditAt time.Time
	staleSweeps int
}

var (
	loopStatesMu sync.Mutex
	loopStates   = map[*Engine]*loopRuntime{}
)

func (e *Engine) runtimeState() *loopRuntime {
	loopStatesMu.Lock()
	defer loopStatesMu.Unlock()
	st, ok := loopStates[e]
	if !ok {
		st = &loopRuntime{}
		loopStates[e] = st
	}
	return st
}

// LastTickReport returns the most recent loop pass summary, if any.
func (e *Engine) LastTickReport() *LoopTickReport {
	rt := e.runtimeState()
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	if rt.lastReport == nil {
		return nil
	}
	cp := *rt.lastReport
	return &cp
}

func (e *Engine) recordTickReport(rep LoopTickReport) {
	rt := e.runtimeState()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	cp := rep
	rt.lastReport = &cp
	rt.lastTickAt = time.Now().UTC()
}

// StartLoop launches the continuous background GitHub sync, PR review, and stale worker lease recovery loop.
// Respects `FactoryLoopConfig.Enabled` and `PollIntervalSec` dynamically without restarting the daemon.
func (e *Engine) StartLoop(ctx context.Context) {
	// Seed lastTickAt on boot so starting the server doesn't immediately stampede GitHub/LLM CLIs;
	// the first automatic pass runs after PollIntervalSec (users can still click Run Loop Tick anytime).
	rt := e.runtimeState()
	rt.mu.Lock()
	if rt.lastTickAt.IsZero() {
		rt.lastTickAt = time.Now().UTC()
	}
	if rt.lastAuditAt.IsZero() {
		rt.lastAuditAt = time.Now().UTC()
	}
	rt.mu.Unlock()

	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if e.Store == nil {
					continue
				}
				cfg, err := e.Store.GetFactoryLoopConfig(ctx)
				if err != nil {
					continue
				}

				// Always sweep stale worker job leases (45m) so disconnected remote workers never wedge the queue.
				if swept, err := e.Store.SweepStaleWorkerJobs(ctx, 45*time.Minute); err == nil && swept > 0 {
					_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
						Kind:     "worker_lease_swept",
						Severity: "warn",
						Summary:  fmt.Sprintf("Re-queued %d stale worker job(s) after worker heartbeat expired", swept),
					})
				}

				if !cfg.Enabled {
					continue
				}
				interval := time.Duration(cfg.PollIntervalSec) * time.Second
				if interval < 15*time.Second {
					interval = 15 * time.Second
				}
				rt := e.runtimeState()
				rt.mu.RLock()
				due := rt.lastTickAt.IsZero() || time.Since(rt.lastTickAt) >= interval
				auditInterval := time.Duration(cfg.PlannerIntervalMin) * time.Minute
				if auditInterval < 15*time.Minute {
					auditInterval = 60 * time.Minute
				}
				auditDue := rt.lastAuditAt.IsZero() || time.Since(rt.lastAuditAt) >= auditInterval
				rt.mu.RUnlock()

				if auditDue {
					aCtx, aCancel := context.WithTimeout(ctx, 20*time.Second)
					_, _ = e.RunPillarAudits(aCtx, "", false)
					aCancel()
					rt.mu.Lock()
					rt.lastAuditAt = time.Now().UTC()
					rt.mu.Unlock()
				}
				if !due {
					continue
				}

				tCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
				rep := e.Tick(tCtx, "")
				cancel()
				e.recordTickReport(rep)
			}
		}
	}()
}

// IngestObjectiveMetrics updates live KPI/North Star measurements (from BigQuery/PostHog/Prefect/OTel),
// recalculates GapScore, and opens an SRE incident automatically if an SLO guardrail is breached.
type ObjectiveMetricsUpdate struct {
	NorthStarCurrent *float64           `json:"north_star_current,omitempty"`
	KPIValues        map[string]float64 `json:"kpi_values,omitempty"`
	ObservedErrorPct *float64           `json:"observed_error_pct,omitempty"`
	ObservedP95Ms    *int               `json:"observed_p95_ms,omitempty"`
	Source           string             `json:"source,omitempty"`
}

func (e *Engine) IngestObjectiveMetrics(ctx context.Context, objectiveID string, upd ObjectiveMetricsUpdate) (store.AppObjective, *store.SREIncident, error) {
	if e.Store == nil {
		return store.AppObjective{}, nil, fmt.Errorf("store unavailable")
	}
	obj, err := e.Store.GetAppObjectiveByID(ctx, objectiveID)
	if err != nil {
		return store.AppObjective{}, nil, err
	}
	if upd.NorthStarCurrent != nil {
		obj.NorthStarCurrent = *upd.NorthStarCurrent
	}
	if len(upd.KPIValues) > 0 {
		for i := range obj.KPIs {
			if val, ok := upd.KPIValues[obj.KPIs[i].ID]; ok {
				obj.KPIs[i].Current = val
			}
		}
	}
	obj.GapScore = ComputeObjectiveGapScore(obj)
	saved, err := e.Store.UpsertAppObjective(ctx, obj)
	if err != nil {
		return store.AppObjective{}, nil, err
	}

	// Automatic SLO breach detection -> create & triage SRE incident!
	var breachReasons []string
	if upd.ObservedErrorPct != nil && saved.SLO.ErrorRateMaxPct > 0 && *upd.ObservedErrorPct > saved.SLO.ErrorRateMaxPct {
		breachReasons = append(breachReasons, fmt.Sprintf("error rate %.2f%% > SLO max %.2f%%", *upd.ObservedErrorPct, saved.SLO.ErrorRateMaxPct))
	}
	if upd.ObservedP95Ms != nil && saved.SLO.P95LatencyMs > 0 && *upd.ObservedP95Ms > saved.SLO.P95LatencyMs {
		breachReasons = append(breachReasons, fmt.Sprintf("p95 latency %dms > SLO max %dms", *upd.ObservedP95Ms, saved.SLO.P95LatencyMs))
	}
	var inc *store.SREIncident
	if len(breachReasons) > 0 {
		src := nonEmpty(upd.Source, "otel")
		created, err := e.Store.CreateSREIncident(ctx, store.SREIncident{
			RepoName:    saved.RepoName,
			AppName:     saved.AppName,
			ServiceName: nonEmpty(saved.Observability.GCPService, saved.AppName),
			Source:      src,
			Severity:    "P1",
			Title:       fmt.Sprintf("SLO Breach on %s (%s)", saved.DisplayName, saved.AppName),
			Summary:     fmt.Sprintf("Automated KPI/SLO ingest detected breach: %s", fmt.Sprintf("%v", breachReasons)),
		})
		if err == nil {
			if triaged, tErr := e.TriageIncident(ctx, created.ID, false); tErr == nil {
				inc = &triaged
			} else {
				inc = &created
			}
		}
	}
	return saved, inc, nil
}
