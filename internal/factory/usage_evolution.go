package factory

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
	"gopkg.in/yaml.v3"
)

// AnalyticsKPIContract captures funnel events and instrumentation metadata from a repo's `analytics/kpis.yaml`.
type AnalyticsKPIContract struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Meaning      string   `json:"meaning"`
	FunnelEvents []string `json:"funnel_events"`
	NoSource     string   `json:"no_source,omitempty"`
	NeedsEvent   string   `json:"needs_event,omitempty"`
}

// UsageMetricTrend captures longitudinal movement for a single product KPI or usage signal.
type UsageMetricTrend struct {
	MetricID     string    `json:"metric_id"`
	Label        string    `json:"label"`
	Workstream   string    `json:"workstream,omitempty"`
	Current      float64   `json:"current"`
	Previous     *float64  `json:"previous,omitempty"`
	Target       float64   `json:"target"`
	Unit         string    `json:"unit,omitempty"`
	Direction    string    `json:"direction"`
	Delta        float64   `json:"delta"`
	DeltaText    string    `json:"delta_text"`
	Trend        string    `json:"trend"` // improving | regressing | stagnant | uninstrumented | on_target
	History      []float64 `json:"history"`
	SampleCount  int       `json:"sample_count"`
	FunnelEvents []string  `json:"funnel_events,omitempty"`
	Meaning      string    `json:"meaning,omitempty"`
	LatestSource string    `json:"latest_source,omitempty"`
	LatestNote   string    `json:"latest_note,omitempty"`
	UpdatedAt    string    `json:"updated_at,omitempty"`
}

// UsagePatternInsight describes one concrete evolving usage pattern detected for a product.
type UsagePatternInsight struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`     // regression | emerging_traction | instrumentation_gap | activation_dropoff | retention_decay | conversion_friction | operator_observation
	Severity       string   `json:"severity"` // high | medium | opportunity
	MetricID       string   `json:"metric_id,omitempty"`
	Title          string   `json:"title"`
	Summary        string   `json:"summary"`
	TrendLabel     string   `json:"trend_label"`
	FunnelEvents   []string `json:"funnel_events,omitempty"`
	RecommendedAct string   `json:"recommended_action"`
}

// ProductUsageEvolution aggregates longitudinal usage trends, detected patterns, and phased value proposals.
type ProductUsageEvolution struct {
	RepoName              string                  `json:"repo_name"`
	AppName               string                  `json:"app_name"`
	DisplayName           string                  `json:"display_name"`
	AnalyzedAt            string                  `json:"analyzed_at"`
	Summary               string                  `json:"summary"`
	ValueDeliveredCount   int                     `json:"value_delivered_count"`
	ImprovingMetricsCount int                     `json:"improving_metrics_count"`
	RegressingCount       int                     `json:"regressing_count"`
	UninstrumentedCount   int                     `json:"uninstrumented_count"`
	MetricTrends          []UsageMetricTrend      `json:"metric_trends"`
	Patterns              []UsagePatternInsight   `json:"patterns"`
	RecentObservations    []store.UsageMetricSnapshot `json:"recent_observations"`
	Proposals             []PlannedTicketProposal `json:"proposals"`
}

// LoadAnalyticsKPIContracts reads `analytics/kpis.yaml` when present (e.g. Exotherm substrate monorepo)
// and extracts per-app funnel event contracts and instrumentation blind spots.
func LoadAnalyticsKPIContracts(repoPath, appName string) map[string]AnalyticsKPIContract {
	out := map[string]AnalyticsKPIContract{}
	if strings.TrimSpace(repoPath) == "" || strings.TrimSpace(appName) == "" {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(repoPath, "analytics", "kpis.yaml"))
	if err != nil {
		return out
	}
	var doc struct {
		KPIs []struct {
			ID         string `yaml:"id"`
			Name       string `yaml:"name"`
			Meaning    string `yaml:"meaning"`
			Apps       []string `yaml:"apps"`
			Events     any    `yaml:"events"`
			NeedsEvent any    `yaml:"needs_event"`
			NoSource   any    `yaml:"no_source"`
			PostHog    struct {
				Kind   string `yaml:"kind"`
				Series any    `yaml:"series"`
			} `yaml:"posthog"`
		} `yaml:"kpis"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return out
	}
	appLow := strings.ToLower(strings.TrimSpace(appName))
	for _, k := range doc.KPIs {
		if len(k.Apps) > 0 {
			matched := false
			for _, a := range k.Apps {
				if strings.ToLower(strings.TrimSpace(a)) == appLow {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		c := AnalyticsKPIContract{
			ID:      strings.TrimSpace(k.ID),
			Name:    strings.TrimSpace(k.Name),
			Meaning: strings.TrimSpace(k.Meaning),
		}
		if seq := extractYAMLAppStrings(k.PostHog.Series, appLow); len(seq) > 0 {
			c.FunnelEvents = seq
		} else if evs := extractYAMLAppStrings(k.Events, appLow); len(evs) > 0 {
			c.FunnelEvents = evs
		}
		c.NeedsEvent = extractYAMLAppString(k.NeedsEvent, appLow)
		c.NoSource = extractYAMLAppString(k.NoSource, appLow)
		if c.ID != "" {
			out[c.ID] = c
		}
	}
	return out
}

func extractYAMLAppStrings(v any, appLow string) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, el := range t {
			if s, ok := el.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case map[string]any:
		for k, val := range t {
			if strings.ToLower(strings.TrimSpace(k)) == appLow {
				return extractYAMLAppStrings(val, appLow)
			}
		}
	}
	return nil
}

func extractYAMLAppString(v any, appLow string) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		for k, val := range t {
			if strings.ToLower(strings.TrimSpace(k)) == appLow {
				if s, ok := val.(string); ok {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	return ""
}

// GetProductUsageEvolution computes longitudinal usage trends, detected patterns, and phased value proposals for one product.
func (e *Engine) GetProductUsageEvolution(ctx context.Context, repoName, appName string) (ProductUsageEvolution, error) {
	if e.Store == nil {
		return ProductUsageEvolution{}, fmt.Errorf("store unavailable")
	}
	obj, err := e.Store.GetAppObjective(ctx, repoName, appName)
	if err != nil {
		return ProductUsageEvolution{}, err
	}
	repoPath := ""
	portfolioGoal := ""
	if reg, rErr := e.Store.GetRepoByName(ctx, repoName); rErr == nil {
		repoPath = reg.LocalPath
		if pm, ok := LoadPortfolioManifest(repoPath); ok {
			portfolioGoal = pm.PortfolioGoal
		}
	}
	snaps, _ := e.Store.ListUsageSnapshots(ctx, repoName, appName, 300)
	prs, _ := e.Store.ListPRReviews(ctx, repoName, "", 100)
	issues, _ := e.Store.ListProjectIssues(ctx, repoName)
	existingTitles := make([]string, 0, len(issues))
	for _, iss := range issues {
		if iss.State == "open" {
			existingTitles = append(existingTitles, iss.Title)
		}
	}

	ev := AnalyzeProductUsageEvolution(obj, repoPath, snaps, prs)
	ev.Proposals = GenerateObjectiveProposalsWithEvolution(obj, ev, existingTitles, portfolioGoal)
	return ev, nil
}

// RecordUsageSignal logs a real usage/KPI observation over time, updates the product's live objective
// reading and GapScore when the metric matches North Star or a declared KPI, and returns fresh evolution telemetry.
func (e *Engine) RecordUsageSignal(ctx context.Context, snap store.UsageMetricSnapshot) (store.UsageMetricSnapshot, ProductUsageEvolution, error) {
	if e.Store == nil {
		return snap, ProductUsageEvolution{}, fmt.Errorf("store unavailable")
	}
	snap.RepoName = strings.TrimSpace(snap.RepoName)
	snap.AppName = strings.TrimSpace(snap.AppName)
	snap.MetricID = strings.TrimSpace(snap.MetricID)
	if snap.RepoName == "" || snap.AppName == "" || snap.MetricID == "" {
		return snap, ProductUsageEvolution{}, fmt.Errorf("repo_name, app_name, and metric_id are required")
	}
	if snap.Source == "" {
		snap.Source = "operator"
	}

	obj, objErr := e.Store.GetAppObjective(ctx, snap.RepoName, snap.AppName)
	if objErr == nil {
		updated := false
		if strings.EqualFold(obj.NorthStarMetric, snap.MetricID) {
			if snap.MetricLabel == "" {
				snap.MetricLabel = humanizeAuditMetric(obj.NorthStarMetric)
			}
			if snap.Unit == "" {
				snap.Unit = obj.NorthStarUnit
			}
			if snap.Target == 0 {
				snap.Target = obj.NorthStarTarget
			}
			obj.NorthStarCurrent = snap.Value
			updated = true
		}
		for i := range obj.KPIs {
			if strings.EqualFold(obj.KPIs[i].ID, snap.MetricID) {
				if snap.MetricLabel == "" {
					snap.MetricLabel = obj.KPIs[i].Label
				}
				if snap.Unit == "" {
					snap.Unit = obj.KPIs[i].Unit
				}
				if snap.Target == 0 {
					snap.Target = obj.KPIs[i].Target
				}
				if snap.Direction == "" {
					snap.Direction = obj.KPIs[i].Direction
				}
				obj.KPIs[i].Current = snap.Value
				updated = true
			}
		}
		if updated {
			obj.GapScore = ComputeObjectiveGapScore(obj)
			_, _ = e.Store.UpsertAppObjective(ctx, obj)
		}
	}

	saved, err := e.Store.RecordUsageSnapshot(ctx, snap)
	if err != nil {
		return snap, ProductUsageEvolution{}, err
	}
	ev, evErr := e.GetProductUsageEvolution(ctx, snap.RepoName, snap.AppName)
	if evErr != nil {
		return saved, ProductUsageEvolution{}, nil
	}
	return saved, ev, nil
}

// AnalyzeProductUsageEvolution inspects longitudinal metric snapshots, analytics/kpis.yaml funnel contracts,
// and recently shipped PRs to identify how usage patterns are evolving for one product.
func AnalyzeProductUsageEvolution(obj store.AppObjective, repoPath string, snapshots []store.UsageMetricSnapshot, prs []store.PRReview) ProductUsageEvolution {
	now := store.NowUTC()
	contracts := LoadAnalyticsKPIContracts(repoPath, obj.AppName)

	snapsByMetric := map[string][]store.UsageMetricSnapshot{}
	var observations []store.UsageMetricSnapshot
	for _, s := range snapshots {
		snapsByMetric[s.MetricID] = append(snapsByMetric[s.MetricID], s)
		if s.Note != "" || (s.Source != "" && s.Source != "objective_scan") {
			observations = append(observations, s)
		}
	}
	// Keep newest 8 observations first for display.
	for i, j := 0, len(observations)-1; i < j; i, j = i+1, j-1 {
		observations[i], observations[j] = observations[j], observations[i]
	}
	if len(observations) > 8 {
		observations = observations[:8]
	}

	shippedCount := 0
	for _, pr := range prs {
		if pr.RepoName == obj.RepoName && (pr.State == "auto_merged" || pr.State == "approved_merged") {
			if pr.AppName == obj.AppName || pathsTouchApp(pr.TouchedPaths, obj.AppName) {
				shippedCount++
			}
		}
	}

	seenMetric := map[string]bool{}
	var trends []UsageMetricTrend
	buildTrend := func(metricID, label, workstream, unit, direction string, current, target float64) UsageMetricTrend {
		seenMetric[metricID] = true
		if direction == "" {
			direction = "higher_is_better"
		}
		snaps := snapsByMetric[metricID]
		history := make([]float64, 0, len(snaps)+1)
		var latestNote, latestSource, updatedAt string
		for _, s := range snaps {
			history = append(history, s.Value)
			if s.Note != "" {
				latestNote = s.Note
			}
			latestSource = s.Source
			updatedAt = s.CapturedAt
		}
		if len(history) == 0 || math.Abs(history[len(history)-1]-current) > 1e-6 {
			history = append(history, current)
		}
		if len(history) > 12 {
			history = history[len(history)-12:]
		}

		var prevPtr *float64
		var delta float64
		if len(history) >= 2 {
			prev := history[len(history)-2]
			prevPtr = &prev
			delta = current - prev
		}

		contract := contracts[metricID]
		trend := "stagnant"
		deltaText := "baseline"
		onTarget := (direction == "lower_is_better" && target > 0 && current <= target) ||
			(direction != "lower_is_better" && target > 0 && current >= target)

		if onTarget {
			trend = "on_target"
			deltaText = "on target"
		} else if current == 0 && direction != "lower_is_better" && (len(history) <= 1 || prevPtr == nil || *prevPtr == 0) {
			trend = "uninstrumented"
			if contract.NoSource != "" {
				deltaText = "no telemetry source"
			} else if len(contract.FunnelEvents) > 0 {
				deltaText = "awaiting funnel events"
			} else {
				deltaText = "0 baseline — instrument"
			}
		} else if prevPtr != nil && math.Abs(delta) > 1e-6 {
			improved := (direction == "lower_is_better" && delta < 0) || (direction != "lower_is_better" && delta > 0)
			sign := "+"
			if delta < 0 {
				sign = ""
			}
			if improved {
				trend = "improving"
				deltaText = fmt.Sprintf("%s%s vs prior", sign, formatAuditMetricVal(delta, unit))
			} else {
				trend = "regressing"
				deltaText = fmt.Sprintf("%s%s regression", sign, formatAuditMetricVal(delta, unit))
			}
		} else if len(history) >= 2 {
			trend = "stagnant"
			deltaText = fmt.Sprintf("flat across %d snapshots", len(history))
		}

		return UsageMetricTrend{
			MetricID:     metricID,
			Label:        label,
			Workstream:   workstream,
			Current:      current,
			Previous:     prevPtr,
			Target:       target,
			Unit:         unit,
			Direction:    direction,
			Delta:        delta,
			DeltaText:    deltaText,
			Trend:        trend,
			History:      history,
			SampleCount:  len(history),
			FunnelEvents: contract.FunnelEvents,
			Meaning:      contract.Meaning,
			LatestSource: latestSource,
			LatestNote:   latestNote,
			UpdatedAt:    updatedAt,
		}
	}

	if obj.NorthStarMetric != "" {
		trends = append(trends, buildTrend(
			obj.NorthStarMetric, humanizeAuditMetric(obj.NorthStarMetric), "product",
			obj.NorthStarUnit, "higher_is_better", obj.NorthStarCurrent, obj.NorthStarTarget,
		))
	}
	for _, k := range obj.KPIs {
		if k.ID == "" || seenMetric[k.ID] {
			continue
		}
		trends = append(trends, buildTrend(k.ID, k.Label, k.Workstream, k.Unit, k.Direction, k.Current, k.Target))
	}
	// Include any custom usage signals logged directly by operators or telemetry webhooks!
	customKeys := make([]string, 0)
	for k := range snapsByMetric {
		if !seenMetric[k] {
			customKeys = append(customKeys, k)
		}
	}
	sort.Strings(customKeys)
	for _, k := range customKeys {
		snaps := snapsByMetric[k]
		last := snaps[len(snaps)-1]
		label := last.MetricLabel
		if label == "" {
			label = humanizeAuditMetric(k)
		}
		trends = append(trends, buildTrend(k, label, "growth", last.Unit, last.Direction, last.Value, last.Target))
	}

	// Detect concrete evolving usage patterns across all trends.
	var patterns []UsagePatternInsight
	improvingCount, regressingCount, uninstrumentedCount := 0, 0, 0
	for _, tr := range trends {
		switch tr.Trend {
		case "improving":
			improvingCount++
			patterns = append(patterns, UsagePatternInsight{
				ID:             "pat-traction-" + tr.MetricID,
				Kind:           "emerging_traction",
				Severity:       "opportunity",
				MetricID:       tr.MetricID,
				Title:          fmt.Sprintf("Emerging traction in %s (%s)", tr.Label, tr.DeltaText),
				Summary:        fmt.Sprintf("%s moved from %s to %s toward target %s.", tr.Label, formatAuditMetricVal(*tr.Previous, tr.Unit), formatAuditMetricVal(tr.Current, tr.Unit), formatAuditMetricVal(tr.Target, tr.Unit)),
				TrendLabel:     "↑ " + tr.DeltaText,
				FunnelEvents:   tr.FunnelEvents,
				RecommendedAct: fmt.Sprintf("Double down on what is driving %s growth: remove secondary friction, deepen the core loop, and add retention hooks.", tr.Label),
			})
		case "regressing":
			regressingCount++
			patterns = append(patterns, UsagePatternInsight{
				ID:             "pat-regress-" + tr.MetricID,
				Kind:           "regression",
				Severity:       "high",
				MetricID:       tr.MetricID,
				Title:          fmt.Sprintf("Usage regression in %s (%s)", tr.Label, tr.DeltaText),
				Summary:        fmt.Sprintf("%s slipped from %s to %s (target %s).", tr.Label, formatAuditMetricVal(*tr.Previous, tr.Unit), formatAuditMetricVal(tr.Current, tr.Unit), formatAuditMetricVal(tr.Target, tr.Unit)),
				TrendLabel:     "↓ " + tr.DeltaText,
				FunnelEvents:   tr.FunnelEvents,
				RecommendedAct: fmt.Sprintf("Audit recent deploys and user-funnel drop-offs impacting %s and ship a targeted value-protection fix.", tr.Label),
			})
		case "uninstrumented":
			uninstrumentedCount++
			eventHint := "event telemetry"
			if len(tr.FunnelEvents) > 0 {
				eventHint = strings.Join(tr.FunnelEvents, " -> ")
			}
			patterns = append(patterns, UsagePatternInsight{
				ID:             "pat-blindspot-" + tr.MetricID,
				Kind:           "instrumentation_gap",
				Severity:       "medium",
				MetricID:       tr.MetricID,
				Title:          fmt.Sprintf("Blind spot: %s has no live usage signal yet", tr.Label),
				Summary:        fmt.Sprintf("%s is at 0 baseline (%s). Wire %s so darkfactory catches real user behavior shifts.", tr.Label, tr.DeltaText, eventHint),
				TrendLabel:     "○ " + tr.DeltaText,
				FunnelEvents:   tr.FunnelEvents,
				RecommendedAct: fmt.Sprintf("Verify and wire %s in the client/server pipeline, then seed baseline cohorts.", eventHint),
			})
		case "stagnant":
			low := strings.ToLower(tr.MetricID + " " + tr.Label)
			kind := "activation_dropoff"
			sev := "medium"
			act := fmt.Sprintf("Inspect entry-to-value friction for %s and ship an onboarding/UX improvement.", tr.Label)
			if strings.Contains(low, "retention") || strings.Contains(low, "streak") || strings.Contains(low, "return") {
				kind = "retention_decay"
				sev = "high"
				act = fmt.Sprintf("Strengthen repeat-visit habit loop (persistence, next-day cue, or progress continuity) to lift %s.", tr.Label)
			} else if strings.Contains(low, "trial") || strings.Contains(low, "billing") || strings.Contains(low, "merchant") || strings.Contains(low, "paid") {
				kind = "conversion_friction"
				act = fmt.Sprintf("Align value-moment prompts and checkout/signup flow to move %s toward %s.", tr.Label, formatAuditMetricVal(tr.Target, tr.Unit))
			}
			patterns = append(patterns, UsagePatternInsight{
				ID:             "pat-stagnant-" + tr.MetricID,
				Kind:           kind,
				Severity:       sev,
				MetricID:       tr.MetricID,
				Title:          fmt.Sprintf("Stagnant metric: %s (%s / %s)", tr.Label, formatAuditMetricVal(tr.Current, tr.Unit), formatAuditMetricVal(tr.Target, tr.Unit)),
				Summary:        fmt.Sprintf("%s is below target and not yet climbing (%s).", tr.Label, tr.DeltaText),
				TrendLabel:     "→ " + tr.DeltaText,
				FunnelEvents:   tr.FunnelEvents,
				RecommendedAct: act,
			})
		}

		// Surface explicit operator usage observations as high-signal actionable patterns!
		if tr.LatestNote != "" {
			patterns = append(patterns, UsagePatternInsight{
				ID:             "pat-obs-" + tr.MetricID,
				Kind:           "operator_observation",
				Severity:       "high",
				MetricID:       tr.MetricID,
				Title:          fmt.Sprintf("Observed usage pattern on %s", tr.Label),
				Summary:        tr.LatestNote,
				TrendLabel:     "Signal logged",
				FunnelEvents:   tr.FunnelEvents,
				RecommendedAct: fmt.Sprintf("Turn this observed usage pattern into a scoped product solution directly addressing: %s", tr.LatestNote),
			})
		}
	}

	// Prioritize patterns: regressions -> operator observations -> emerging traction -> retention/activation -> blind spots.
	patRank := map[string]int{
		"regression":           0,
		"operator_observation": 1,
		"emerging_traction":    2,
		"retention_decay":      3,
		"activation_dropoff":   4,
		"conversion_friction":  5,
		"instrumentation_gap":  6,
	}
	sort.SliceStable(patterns, func(i, j int) bool {
		return patRank[patterns[i].Kind] < patRank[patterns[j].Kind]
	})

	var summaryParts []string
	if regressingCount > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("%d metric(s) regressing", regressingCount))
	}
	if improvingCount > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("%d showing traction ↑", improvingCount))
	}
	if uninstrumentedCount > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("%d awaiting live usage telemetry", uninstrumentedCount))
	}
	if shippedCount > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("%d PR(s) shipped", shippedCount))
	}
	summary := strings.Join(summaryParts, " · ")
	if summary == "" {
		summary = "Tracking product objectives and longitudinal usage baselines."
	}

	return ProductUsageEvolution{
		RepoName:              obj.RepoName,
		AppName:               obj.AppName,
		DisplayName:           obj.DisplayName,
		AnalyzedAt:            now,
		Summary:               summary,
		ValueDeliveredCount:   shippedCount,
		ImprovingMetricsCount: improvingCount,
		RegressingCount:       regressingCount,
		UninstrumentedCount:   uninstrumentedCount,
		MetricTrends:          trends,
		Patterns:              patterns,
		RecentObservations:    observations,
		Proposals:             []PlannedTicketProposal{},
	}
}

// GenerateObjectiveProposalsWithEvolution breaks down a product's objectives using real longitudinal
// usage trends, funnel contracts (`analytics/kpis.yaml`), and observed usage patterns into phased solutions
// (`1 · Protect / Measure` -> `2 · Build Value` -> `3 · Compound`).
func GenerateObjectiveProposalsWithEvolution(obj store.AppObjective, ev ProductUsageEvolution, existingTitles []string, portfolioGoal ...string) []PlannedTicketProposal {
	seen := map[string]bool{}
	for _, t := range existingTitles {
		seen[strings.ToLower(strings.TrimSpace(t))] = true
	}
	studioGoal := ""
	if len(portfolioGoal) > 0 {
		studioGoal = strings.TrimSpace(portfolioGoal[0])
	}

	appScope := fmt.Sprintf("apps/%s/**", obj.AppName)
	if !strings.HasPrefix(obj.ManifestPath, "apps/") {
		appScope = "**"
	}
	nsName := humanizeAuditMetric(nonEmpty(obj.NorthStarMetric, "North Star"))
	nsCur := formatAuditMetricVal(obj.NorthStarCurrent, obj.NorthStarUnit)
	nsTgt := formatAuditMetricVal(obj.NorthStarTarget, obj.NorthStarUnit)

	trendByMetric := map[string]UsageMetricTrend{}
	for _, tr := range ev.MetricTrends {
		trendByMetric[tr.MetricID] = tr
	}

	var proposals []PlannedTicketProposal
	emitProposal := func(phase, patternKind, trendLabel, ws, title, valueHypothesis, expectedImpact, predictedRisk string, funnelEvents, steps []string) {
		if seen[strings.ToLower(strings.TrimSpace(title))] {
			return
		}
		seen[strings.ToLower(strings.TrimSpace(title))] = true
		portfolioSection := ""
		if studioGoal != "" {
			portfolioSection = fmt.Sprintf("- **Studio Portfolio Goal:** %s\n", studioGoal)
		}
		funnelSection := ""
		if len(funnelEvents) > 0 {
			funnelSection = fmt.Sprintf("- **Usage Funnel Events:** `%s`\n", strings.Join(funnelEvents, "` -> `"))
		}
		var stepLines strings.Builder
		for i, s := range steps {
			fmt.Fprintf(&stepLines, "%d. %s\n", i+1, s)
		}

		body := fmt.Sprintf(`### Objective & Usage-Evolution Task Breakdown — %s

%s- **Product:** %s (`+"`%s`"+`)
- **Phase:** **%s** · **Detected Pattern:** `+"`%s`"+` (%s)
- **Workstream:** `+"`%s`"+` · **Predicted Risk:** `+"`%s`"+` · **Scope Lock:** `+"`%s`"+`
%s- **North Star:** **%s** (%s / %s)
- **Value Hypothesis:** %s

#### Concrete Engineering Breakdown
%s
#### Acceptance & Value Verification Criteria
- [ ] Implementation stays strictly within `+"`%s`"+` and passes all repository verification checks.
- [ ] Telemetry / usage events verify measurable movement on **%s** (%s / %s).
- [ ] Respects SLO & spend guardrails (error ≤ %.2f%%, p95 ≤ %dms, budget ≤ $%.0f/mo).
- [ ] Cross-harness adversarial review confirms zero security, auth, consent, or billing regressions.

> **Autonomous Lifecycle:** Review hypothesis & breakdown, then label `+"`ai-ready`"+` (or click **Pick Up Now** in darkfactory) to dispatch an autonomous worker PR.`,
			obj.DisplayName, portfolioSection, obj.DisplayName, obj.ManifestPath,
			phase, patternKind, trendLabel, ws, predictedRisk, appScope,
			funnelSection, nsName, nsCur, nsTgt, valueHypothesis,
			stepLines.String(), appScope, expectedImpact,
			nonEmpty(obj.Observability.PostHogProjectTag, obj.AppName), nonEmpty(obj.Observability.OTelServiceName, obj.AppName),
			obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs, obj.SLO.MonthlySpendCapUSD)

		labels := []string{
			LabelNeedsHuman,
			"workstream:" + ws,
			"risk:" + predictedRisk,
			"pattern:" + patternKind,
		}
		if strings.HasPrefix(obj.ManifestPath, "apps/") {
			labels = append(labels, "app:"+obj.AppName)
		}
		proposals = append(proposals, PlannedTicketProposal{
			RepoName:        obj.RepoName,
			AppName:         obj.AppName,
			Workstream:      ws,
			Phase:           phase,
			PatternKind:     patternKind,
			TrendLabel:      trendLabel,
			ValueHypothesis: valueHypothesis,
			FunnelEvents:    funnelEvents,
			ActionSteps:     steps,
			Title:           title,
			BodyMarkdown:    body,
			ExpectedImpact:  expectedImpact,
			ScopePaths:      []string{fmt.Sprintf("%s:%s", obj.RepoName, appScope)},
			PredictedRisk:   predictedRisk,
			Labels:          labels,
		})
	}

	// 1. First surface any high-priority regressions, operator usage observations, or emerging traction patterns!
	for _, pat := range ev.Patterns {
		tr := trendByMetric[pat.MetricID]
		switch pat.Kind {
		case "regression":
			emitProposal(
				"1 · Protect Value",
				"regression",
				pat.TrendLabel,
				nonEmpty(tr.Workstream, "sre"),
				fmt.Sprintf("[%s][%s] Recover %s regression (%s)", obj.AppName, nonEmpty(tr.Workstream, "sre"), tr.Label, tr.DeltaText),
				fmt.Sprintf("If we isolate and fix the root cause behind the %s drop (%s), user value recovers back toward %s.", tr.Label, tr.DeltaText, formatAuditMetricVal(tr.Target, tr.Unit)),
				fmt.Sprintf("Reverses %s regression (%s) and protects %s.", tr.Label, tr.DeltaText, nsName),
				RiskMedium,
				tr.FunnelEvents,
				[]string{
					fmt.Sprintf("Diff recent changes in `%s` and inspect failure/drop-off signals affecting %s.", appScope, tr.Label),
					"Ship a targeted fix restoring the broken user flow or latency/error path.",
					"Add a regression test & verify funnel/telemetry output before merge.",
				},
			)
		case "operator_observation":
			emitProposal(
				"1 · Catch Usage Shift",
				"operator_observation",
				"Usage signal logged",
				nonEmpty(tr.Workstream, "product"),
				fmt.Sprintf("[%s][%s] Act on observed usage pattern: %s", obj.AppName, nonEmpty(tr.Workstream, "product"), truncateTitle(pat.Summary, 68)),
				fmt.Sprintf("Addressing the observed usage shift (%q) directly removes user friction and compounds %s.", pat.Summary, nsName),
				fmt.Sprintf("Turns real observed user behavior on %s into a shipped product improvement.", tr.Label),
				RiskMedium,
				tr.FunnelEvents,
				[]string{
					fmt.Sprintf("Reproduce and trace the observed behavior inside `%s`: %s", appScope, pat.Summary),
					"Implement the highest-leverage UX/flow improvement solving the observed drop-off or user demand.",
					"Verify telemetry events and add mobile + desktop regression tests.",
				},
			)
		case "emerging_traction":
			emitProposal(
				"3 · Compound Value",
				"emerging_traction",
				pat.TrendLabel,
				nonEmpty(tr.Workstream, "growth"),
				fmt.Sprintf("[%s][%s] Double down on %s traction (%s)", obj.AppName, nonEmpty(tr.Workstream, "growth"), tr.Label, tr.DeltaText),
				fmt.Sprintf("%s is already climbing (%s); removing remaining friction and adding repeat-value hooks compounds momentum toward %s.", tr.Label, tr.DeltaText, formatAuditMetricVal(tr.Target, tr.Unit)),
				fmt.Sprintf("Accelerates rising %s momentum (%s -> %s).", tr.Label, formatAuditMetricVal(tr.Current, tr.Unit), formatAuditMetricVal(tr.Target, tr.Unit)),
				RiskLow,
				tr.FunnelEvents,
				[]string{
					fmt.Sprintf("Audit the winning user path driving %s (%s) inside `%s`.", tr.Label, tr.DeltaText, appScope),
					"Polish speed, shareability, or follow-on engagement hooks on that path so traction compounds.",
					"Add experiment instrumentation confirming sustained week-over-week lift.",
				},
			)
		}
	}

	// 2. Break down every declared KPI gap with real trend context & funnel events!
	for _, k := range obj.KPIs {
		if k.Target <= 0 {
			continue
		}
		var missing float64
		if k.Direction == "lower_is_better" {
			missing = k.Current - k.Target
		} else {
			missing = k.Target - k.Current
		}
		if missing <= 0 {
			continue
		}
		ws := strings.TrimSpace(k.Workstream)
		if ws == "" {
			ws = "product"
		}
		tr := trendByMetric[k.ID]
		curFmt := formatAuditMetricVal(k.Current, k.Unit)
		tgtFmt := formatAuditMetricVal(k.Target, k.Unit)

		phase := "2 · Build Value"
		patKind := "activation_dropoff"
		trendLabel := tr.DeltaText
		if trendLabel == "" {
			trendLabel = fmt.Sprintf("%s -> %s", curFmt, tgtFmt)
		}
		low := strings.ToLower(k.ID + " " + k.Label)
		switch {
		case tr.Trend == "uninstrumented" && len(tr.FunnelEvents) > 0:
			phase = "1 · Measure & Activate"
			patKind = "instrumentation_gap"
		case strings.Contains(low, "retention") || strings.Contains(low, "streak"):
			patKind = "retention_decay"
		case strings.Contains(low, "trial") || strings.Contains(low, "billing") || strings.Contains(low, "merchant"):
			patKind = "conversion_friction"
		case ws == "sre":
			patKind = "reliability_slo"
		}

		predictedRisk := RiskLow
		if ws == "growth" || ws == "sre" {
			predictedRisk = RiskMedium
		}
		expectedImpact := fmt.Sprintf("Move %s from %s toward %s to drive %s (%s -> %s)",
			k.Label, curFmt, tgtFmt, nsName, nsCur, nsTgt)
		valueHyp := fmt.Sprintf("By shipping scoped improvements for %s inside `%s`%s, %s moves from %s toward %s.",
			k.Label, appScope, formatFunnelClause(tr.FunnelEvents), k.Label, curFmt, tgtFmt)

		steps := buildUsageAwareSteps(ws, obj, k.Label, appScope, tr.FunnelEvents, patKind)
		title := fmt.Sprintf("[%s][%s] Architect & close %s (%s -> %s)", obj.AppName, ws, k.Label, curFmt, tgtFmt)
		emitProposal(phase, patKind, trendLabel, ws, title, valueHyp, expectedImpact, predictedRisk, tr.FunnelEvents, steps)
	}

	return proposals
}

func formatFunnelClause(events []string) string {
	if len(events) == 0 {
		return ""
	}
	return fmt.Sprintf(" tracked via `%s`", strings.Join(events, " -> "))
}

func truncateTitle(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return strings.TrimSpace(s[:max-1]) + "…"
}

func buildUsageAwareSteps(ws string, obj store.AppObjective, kpiLabel, appScope string, funnelEvents []string, patKind string) []string {
	eventStr := ""
	if len(funnelEvents) > 0 {
		eventStr = fmt.Sprintf(" (`%s`)", strings.Join(funnelEvents, " -> "))
	}
	if patKind == "instrumentation_gap" && len(funnelEvents) > 0 {
		return []string{
			fmt.Sprintf("Verify & instrument funnel events%s in `%s` (respecting GDPR consent gates) so usage patterns are observable.", eventStr, appScope),
			fmt.Sprintf("Remove the top first-session friction blocking users from completing `%s`.", funnelEvents[len(funnelEvents)-1]),
			"Add unit + E2E tests asserting funnel event payloads and clean fallback when analytics is declined.",
		}
	}
	switch ws {
	case "growth":
		return []string{
			fmt.Sprintf("Audit the entry-to-value funnel%s in `%s` for **%s** under tag `%s`.", eventStr, appScope, kpiLabel, nonEmpty(obj.Observability.PostHogProjectTag, obj.AppName)),
			fmt.Sprintf("Ship the highest-leverage UX/conversion fix directly serving %s's mission without adding bloat.", obj.DisplayName),
			"Add automated tests verifying funnel emission, mobile layout cleanliness, and zero regressions.",
		}
	case "sre":
		return []string{
			fmt.Sprintf("Profile error paths, state persistence, and latency bottlenecks in `%s` impacting **%s**.", appScope, kpiLabel),
			fmt.Sprintf("Ensure OTel traces & structured logs propagate cleanly under `%s`.", nonEmpty(obj.Observability.OTelServiceName, obj.AppName)),
			fmt.Sprintf("Add deterministic failure-mode tests keeping error rate <= %.2f%% and p95 <= %dms.", obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs),
		}
	case "platform":
		return []string{
			fmt.Sprintf("Audit shared contracts, bundle/build budgets, or warehouse parity in `%s` for **%s**.", appScope, kpiLabel),
			"Implement a clean, zero-drift improvement that scales across all portfolio apps.",
			"Add automated CI/unit assertions preventing future drift.",
		}
	default:
		return []string{
			fmt.Sprintf("Inspect the core repeat-usage loop%s inside `%s` driving **%s**.", eventStr, appScope, kpiLabel),
			fmt.Sprintf("Deliver a focused product improvement advancing %s's mission and user retention.", obj.DisplayName),
			"Verify behavior end-to-end across desktop and mobile viewports.",
		}
	}
}
