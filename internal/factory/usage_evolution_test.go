package factory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestUsageEvolution_TrendsFunnelsAndPhasedObjectiveBreakdown(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	repoDir := t.TempDir()
	appDir := filepath.Join(repoDir, "apps", "constellation")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, "analytics"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(appDir, "objective.yaml"), []byte(`version: 1
app: constellation
display_name: AstraSign
owner: matthewmc1
mission: Deliver a 2-minute nightly constellation puzzle ritual.
north_star:
  metric: d7_retention
  target: 15.0
  current: 6.0
  unit: "%"
  direction: higher_is_better
  source: bigquery
kpis:
  - id: activation_rate
    label: "24h Puzzle Activation"
    target: 40.0
    current: 0.0
    unit: "%"
    direction: higher_is_better
    workstream: growth
  - id: d1_retention
    label: "Day 1 Retention"
    target: 35.0
    current: 22.0
    unit: "%"
    direction: higher_is_better
    workstream: product
slo_guardrails:
  error_rate_max_pct: 0.5
  p95_latency_ms: 400
  monthly_spend_cap_usd: 150
`), 0o644)

	_ = os.WriteFile(filepath.Join(repoDir, "analytics", "kpis.yaml"), []byte(`kpis:
  - id: activation_rate
    name: Activation
    meaning: Share of new people who solved a puzzle within 24h.
    apps: [constellation]
    posthog:
      kind: funnel
      series:
        constellation: [app_first_opened, daily_puzzle_solved]
  - id: d1_retention
    name: Day 1 return
    meaning: Returned 1 day after first visit.
    apps: [constellation]
    events: [app_session_started]
`), 0o644)

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/substrate",
		DisplayName:   "Substrate",
		LocalPath:     repoDir,
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(st, tasks.NewEngine(st, 0), nil, 1001)
	if _, err := eng.ScanAllObjectives(ctx, "acme/substrate"); err != nil {
		t.Fatal(err)
	}

	// Simulate usage evolving over time:
	// 1. d7_retention improves from 6% -> 10.5% (emerging traction!)
	if _, _, err := eng.RecordUsageSignal(ctx, store.UsageMetricSnapshot{
		RepoName: "acme/substrate",
		AppName:  "constellation",
		MetricID: "d7_retention",
		Value:    10.5,
		Source:   "bigquery",
	}); err != nil {
		t.Fatal(err)
	}
	// 2. d1_retention slips from 22% -> 16% with a real operator usage observation!
	_, ev, err := eng.RecordUsageSignal(ctx, store.UsageMetricSnapshot{
		RepoName: "acme/substrate",
		AppName:  "constellation",
		MetricID: "d1_retention",
		Value:    16.0,
		Source:   "operator",
		Note:     "Mobile users lose streak state after browser tab clears overnight",
	})
	if err != nil {
		t.Fatal(err)
	}

	if ev.ImprovingMetricsCount < 1 || ev.RegressingCount < 1 || ev.UninstrumentedCount < 1 {
		t.Fatalf("expected improving>=1, regressing>=1, uninstrumented>=1; got %+v", ev)
	}

	// Confirm analytics/kpis.yaml funnel events were attached to activation_rate!
	foundFunnel := false
	for _, tr := range ev.MetricTrends {
		if tr.MetricID == "activation_rate" && len(tr.FunnelEvents) == 2 && tr.FunnelEvents[1] == "daily_puzzle_solved" {
			foundFunnel = true
		}
	}
	if !foundFunnel {
		t.Fatalf("expected analytics/kpis.yaml funnel events on activation_rate, got %+v", ev.MetricTrends)
	}

	// Confirm phased proposals cover regression, operator observation, instrumentation gap, and emerging traction!
	kinds := map[string]bool{}
	for _, p := range ev.Proposals {
		kinds[p.PatternKind] = true
		if p.ValueHypothesis == "" || p.Phase == "" {
			t.Fatalf("expected phase & value_hypothesis on every proposal, got %+v", p)
		}
	}
	for _, want := range []string{"regression", "operator_observation", "emerging_traction", "instrumentation_gap"} {
		if !kinds[want] {
			t.Fatalf("expected proposal for pattern %q, got kinds=%+v proposals=%+v", want, kinds, ev.Proposals)
		}
	}

	// Confirm ScanAllObjectives preserves fresher live telemetry values instead of clobbering back to YAML defaults!
	objs, err := eng.ScanAllObjectives(ctx, "acme/substrate")
	if err != nil || len(objs) == 0 {
		t.Fatalf("ScanAllObjectives failed: %v", err)
	}
	if objs[0].NorthStarCurrent != 10.5 {
		t.Fatalf("expected ScanAllObjectives to preserve live d7_retention=10.5, got %v", objs[0].NorthStarCurrent)
	}
	if !strings.Contains(ev.Summary, "regressing") || !strings.Contains(ev.Summary, "traction") {
		t.Fatalf("unexpected evolution summary: %q", ev.Summary)
	}
}
