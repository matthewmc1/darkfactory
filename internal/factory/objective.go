package factory

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
	"gopkg.in/yaml.v3"
)

// PortfolioManifest maps `.darkfactory/portfolio.yaml` at the monorepo root.
type PortfolioManifest struct {
	Version          int            `yaml:"version" json:"version"`
	PortfolioGoal    string         `yaml:"portfolio_goal" json:"portfolio_goal"`
	AppWeights       map[string]int `yaml:"app_weights" json:"app_weights"`
	DefaultMaxSlots  int            `yaml:"default_max_slots" json:"default_max_slots"`
	SensitiveGlobs   []string       `yaml:"sensitive_globs" json:"sensitive_globs"`
	GitHubProjectRef string         `yaml:"github_project" json:"github_project"`
}

// AppObjectiveManifest maps `apps/<app>/objective.yaml` inside any standardized monorepo.
type AppObjectiveManifest struct {
	Version     int    `yaml:"version"`
	App         string `yaml:"app"`
	DisplayName string `yaml:"display_name"`
	Owner       string `yaml:"owner"`
	Mission     string `yaml:"mission"`
	NorthStar   struct {
		Metric    string  `yaml:"metric"`
		Target    float64 `yaml:"target"`
		Current   float64 `yaml:"current"`
		Unit      string  `yaml:"unit"`
		Direction string  `yaml:"direction"` // higher_is_better | lower_is_better
		Source    string  `yaml:"source"`    // posthog | bigquery | gcp_monitoring | manual
		Query     string  `yaml:"query"`
	} `yaml:"north_star"`
	KPIs []struct {
		ID         string  `yaml:"id"`
		Label      string  `yaml:"label"`
		Target     float64 `yaml:"target"`
		Current    float64 `yaml:"current"`
		Unit       string  `yaml:"unit"`
		Direction  string  `yaml:"direction"`
		Workstream string  `yaml:"workstream"`
	} `yaml:"kpis"`
	SLOGuardrails struct {
		ErrorRateMaxPct    float64 `yaml:"error_rate_max_pct"`
		P95LatencyMs       int     `yaml:"p95_latency_ms"`
		UptimeMinPct       float64 `yaml:"uptime_min_pct"`
		MonthlySpendCapUSD float64 `yaml:"monthly_spend_cap_usd"`
	} `yaml:"slo_guardrails"`
	Workstreams   []string `yaml:"workstreams"`
	RiskOverrides struct {
		AutoMergeDailyCap   int      `yaml:"auto_merge_daily_cap"`
		ExtraSensitivePaths []string `yaml:"extra_sensitive_paths"`
	} `yaml:"risk_overrides"`
	Observability struct {
		GCPService        string `yaml:"gcp_service"`
		OTelServiceName   string `yaml:"otel_service_name"`
		PostHogProjectTag string `yaml:"posthog_project_tag"`
		HealthURL         string `yaml:"health_url"`
	} `yaml:"observability"`
}

// PlannedTicketProposal is a structured ticket pitched by the Objective Planner (always starts as `needs-human`).
type PlannedTicketProposal struct {
	RepoName        string   `json:"repo_name"`
	AppName         string   `json:"app_name"`
	Workstream      string   `json:"workstream"`
	Category        string   `json:"category,omitempty"`         // growth_marketing | product_improve | product_prune | engineering_ops
	EvolutionAction string   `json:"evolution_action,omitempty"` // distribute | add | improve | simplify | remove
	ExecutionMode   string   `json:"execution_mode,omitempty"`   // autonomous | co_pilot
	Evidence        string   `json:"evidence,omitempty"`         // concrete codebase / README / telemetry evidence
	Phase           string   `json:"phase,omitempty"`            // 1 · Grow & Distribute | 1 · Protect Value | 2 · Build Product | 2 · Simplify & Prune | 3 · Compound Value
	PatternKind     string   `json:"pattern_kind,omitempty"`     // growth_outreach | launch_video | seo_distribution | tool_known_gap | dead_code_bloat | surface_complexity | pre_pmf_focus | regression | emerging_traction | instrumentation_gap | activation_dropoff | retention_decay | conversion_friction | operator_observation
	TrendLabel      string   `json:"trend_label,omitempty"`      // e.g. "↑ +8% vs prior" | "↓ -3% regression" | "○ awaiting funnel events"
	ValueHypothesis string   `json:"value_hypothesis,omitempty"` // explicit product-value hypothesis
	FunnelEvents    []string `json:"funnel_events,omitempty"`    // real event funnel from analytics/kpis.yaml
	ActionSteps     []string `json:"action_steps,omitempty"`     // concrete implementation steps
	Title           string   `json:"title"`
	BodyMarkdown    string   `json:"body_markdown"`
	ExpectedImpact  string   `json:"expected_impact"`
	ScopePaths      []string `json:"scope_paths"`
	PredictedRisk   string   `json:"predicted_risk"`
	Labels          []string `json:"labels"`
	GitHubNumber    int      `json:"github_number,omitempty"`
	GitHubURL       string   `json:"github_url,omitempty"`
	Created         bool     `json:"created"`
}

// LoadPortfolioManifest reads `.darkfactory/portfolio.yaml` if present.
func LoadPortfolioManifest(repoPath string) (PortfolioManifest, bool) {
	var pm PortfolioManifest
	if strings.TrimSpace(repoPath) == "" {
		return pm, false
	}
	raw, err := os.ReadFile(filepath.Join(repoPath, ".darkfactory", "portfolio.yaml"))
	if err != nil {
		return pm, false
	}
	if err := yaml.Unmarshal(raw, &pm); err != nil {
		return pm, false
	}
	return pm, true
}

// ScanRepoObjectives discovers every `apps/*/objective.yaml` (and fallback `.darkfactory/objective.yaml`)
// in a local repository checkout and converts them into store.AppObjective records.
func ScanRepoObjectives(repoName, repoPath string) ([]store.AppObjective, error) {
	if strings.TrimSpace(repoPath) == "" {
		return nil, nil
	}
	portfolio, hasPortfolio := LoadPortfolioManifest(repoPath)

	var manifestPaths []string
	appsDir := filepath.Join(repoPath, "apps")
	if entries, err := os.ReadDir(appsDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			for _, candidate := range []string{"objective.yaml", "objective.yml", "factory.yaml"} {
				p := filepath.Join(appsDir, ent.Name(), candidate)
				if _, err := os.Stat(p); err == nil {
					manifestPaths = append(manifestPaths, p)
					break
				}
			}
		}
	}
	// Allow root-level `.darkfactory/objective.yaml` for single-service repositories.
	rootObj := filepath.Join(repoPath, ".darkfactory", "objective.yaml")
	if _, err := os.Stat(rootObj); err == nil {
		manifestPaths = append(manifestPaths, rootObj)
	}
	sort.Strings(manifestPaths)

	out := make([]store.AppObjective, 0, len(manifestPaths))
	for _, fullPath := range manifestPaths {
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		var m AppObjectiveManifest
		if err := yaml.Unmarshal(raw, &m); err != nil {
			continue
		}
		rel, _ := filepath.Rel(repoPath, fullPath)
		rel = filepath.ToSlash(rel)

		appName := strings.TrimSpace(m.App)
		if appName == "" {
			if strings.HasPrefix(rel, "apps/") {
				parts := strings.Split(rel, "/")
				if len(parts) >= 2 {
					appName = parts[1]
				}
			} else {
				appName = filepath.Base(repoPath)
			}
		}
		displayName := strings.TrimSpace(m.DisplayName)
		if displayName == "" {
			displayName = appName
		}
		weight := 25
		if hasPortfolio && portfolio.AppWeights != nil {
			if w, ok := portfolio.AppWeights[appName]; ok && w > 0 {
				weight = w
			}
		}

		kpis := make([]store.AppKPI, 0, len(m.KPIs))
		for _, k := range m.KPIs {
			dir := strings.TrimSpace(k.Direction)
			if dir == "" {
				dir = "higher_is_better"
			}
			ws := strings.TrimSpace(k.Workstream)
			if ws == "" {
				ws = "product"
			}
			kpis = append(kpis, store.AppKPI{
				ID:         k.ID,
				Label:      k.Label,
				Target:     k.Target,
				Current:    k.Current,
				Unit:       k.Unit,
				Direction:  dir,
				Workstream: ws,
			})
		}

		workstreams := m.Workstreams
		if len(workstreams) == 0 {
			workstreams = []string{"product", "platform", "sre", "growth"}
		}

		obj := store.AppObjective{
			RepoName:         repoName,
			AppName:          appName,
			DisplayName:      displayName,
			Owner:            strings.TrimSpace(m.Owner),
			Mission:          strings.TrimSpace(m.Mission),
			ManifestPath:     rel,
			PortfolioWeight:  weight,
			NorthStarMetric:  strings.TrimSpace(m.NorthStar.Metric),
			NorthStarTarget:  m.NorthStar.Target,
			NorthStarCurrent: m.NorthStar.Current,
			NorthStarUnit:    strings.TrimSpace(m.NorthStar.Unit),
			NorthStarSource:  strings.TrimSpace(m.NorthStar.Source),
			KPIs:             kpis,
			SLO: store.AppSLOGuardrails{
				ErrorRateMaxPct:    m.SLOGuardrails.ErrorRateMaxPct,
				P95LatencyMs:       m.SLOGuardrails.P95LatencyMs,
				UptimeMinPct:       m.SLOGuardrails.UptimeMinPct,
				MonthlySpendCapUSD: m.SLOGuardrails.MonthlySpendCapUSD,
			},
			Workstreams: workstreams,
			RiskOverrides: store.AppRiskOverrides{
				AutoMergeDailyCap:   m.RiskOverrides.AutoMergeDailyCap,
				ExtraSensitivePaths: m.RiskOverrides.ExtraSensitivePaths,
			},
			Observability: store.AppObservabilityConfig{
				GCPService:        m.Observability.GCPService,
				OTelServiceName:   m.Observability.OTelServiceName,
				PostHogProjectTag: m.Observability.PostHogProjectTag,
				HealthURL:         m.Observability.HealthURL,
			},
		}
		obj.GapScore = ComputeObjectiveGapScore(obj)
		out = append(out, obj)
	}
	return out, nil
}

// ComputeObjectiveGapScore returns a deterministic 0-100 urgency score measuring how far an app's KPIs are from target.
func ComputeObjectiveGapScore(obj store.AppObjective) int {
	var ratios []float64
	if obj.NorthStarTarget > 0 {
		gap := (obj.NorthStarTarget - obj.NorthStarCurrent) / obj.NorthStarTarget
		if gap < 0 {
			gap = 0
		}
		if gap > 1 {
			gap = 1
		}
		ratios = append(ratios, gap, gap) // North Star carries 2x weight
	}
	for _, k := range obj.KPIs {
		if k.Target <= 0 {
			continue
		}
		var gap float64
		if k.Direction == "lower_is_better" {
			if k.Current > k.Target {
				gap = (k.Current - k.Target) / k.Target
			}
		} else {
			if k.Current < k.Target {
				gap = (k.Target - k.Current) / k.Target
			}
		}
		if gap < 0 {
			gap = 0
		}
		if gap > 1 {
			gap = 1
		}
		ratios = append(ratios, gap)
	}
	if len(ratios) == 0 {
		return 15
	}
	sum := 0.0
	for _, r := range ratios {
		sum += r
	}
	score := int(math.Round((sum / float64(len(ratios))) * 100))
	if score > 100 {
		return 100
	}
	if score < 0 {
		return 0
	}
	return score
}

// FormatObjectiveContext renders a concise Markdown brief injected into builder and adversarial reviewer prompts.
func FormatObjectiveContext(obj store.AppObjective) string {
	var b strings.Builder
	fmt.Fprintf(&b, "App Objective: %s (`apps/%s` · weight %d%% · gap %d/100)\n", obj.DisplayName, obj.AppName, obj.PortfolioWeight, obj.GapScore)
	if obj.Mission != "" {
		fmt.Fprintf(&b, "Mission: %s\n", obj.Mission)
	}
	if obj.NorthStarMetric != "" {
		fmt.Fprintf(&b, "North Star: %s = %.1f%s (target %.1f%s via %s)\n",
			obj.NorthStarMetric, obj.NorthStarCurrent, obj.NorthStarUnit, obj.NorthStarTarget, obj.NorthStarUnit, obj.NorthStarSource)
	}
	for _, k := range obj.KPIs {
		fmt.Fprintf(&b, "- KPI [%s/%s]: %.1f%s -> target %.1f%s (%s)\n", k.Workstream, k.Label, k.Current, k.Unit, k.Target, k.Unit, k.Direction)
	}
	if obj.SLO.ErrorRateMaxPct > 0 || obj.SLO.P95LatencyMs > 0 {
		fmt.Fprintf(&b, "SLO Guardrails: max_error=%.2f%% · p95<=%dms · uptime>=%.2f%%\n",
			obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs, obj.SLO.UptimeMinPct)
	}
	return b.String()
}

// GenerateObjectiveProposals inspects an app's KPI gaps and emits structured, architecturally-grounded
// `needs-human` ticket proposals aligned to the repository's portfolio mission (e.g. Exotherm Labs Studio Gates).
func GenerateObjectiveProposals(obj store.AppObjective, existingTitles []string, portfolioGoal ...string) []PlannedTicketProposal {
	seen := map[string]bool{}
	for _, t := range existingTitles {
		seen[strings.ToLower(strings.TrimSpace(t))] = true
	}
	studioGoal := ""
	if len(portfolioGoal) > 0 {
		studioGoal = strings.TrimSpace(portfolioGoal[0])
	}

	var proposals []PlannedTicketProposal
	appScope := fmt.Sprintf("apps/%s/**", obj.AppName)
	if !strings.HasPrefix(obj.ManifestPath, "apps/") {
		appScope = "**"
	}
	nsName := humanizeAuditMetric(nonEmpty(obj.NorthStarMetric, "North Star"))
	nsCur := formatAuditMetricVal(obj.NorthStarCurrent, obj.NorthStarUnit)
	nsTgt := formatAuditMetricVal(obj.NorthStarTarget, obj.NorthStarUnit)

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
		curFmt := formatAuditMetricVal(k.Current, k.Unit)
		tgtFmt := formatAuditMetricVal(k.Target, k.Unit)
		title := fmt.Sprintf("[%s][%s] Architect & close %s (%s -> %s)",
			obj.AppName, ws, k.Label, curFmt, tgtFmt)
		if seen[strings.ToLower(title)] {
			continue
		}

		predictedRisk := RiskLow
		if ws == "growth" || ws == "sre" {
			predictedRisk = RiskMedium
		}
		expectedImpact := fmt.Sprintf("Move %s from %s toward %s to drive %s (%s -> %s)",
			k.Label, curFmt, tgtFmt, nsName, nsCur, nsTgt)

		archPlan := workstreamArchitectureSteps(ws, obj, k.Label, appScope)
		portfolioSection := ""
		if studioGoal != "" {
			portfolioSection = fmt.Sprintf("- **Studio Portfolio Goal:** %s\n", studioGoal)
		}

		body := fmt.Sprintf(`### Architectural Goal Breakdown — %s

%s- **Product:** %s (`+"`%s`"+`)
- **Product Mission:** %s
- **Workstream:** `+"`%s`"+`
- **Target KPI:** **%s** (%s → **%s**)
- **North Star:** **%s** (%s / %s)
- **Predicted Risk:** `+"`%s`"+` · **Scope Lock:** `+"`%s`"+`

#### Architectural & Engineering Breakdown
%s

#### Acceptance Criteria
- [ ] Implementation stays strictly within `+"`%s`"+` and passes repository verification tests.
- [ ] Instrumentation emits verifiable telemetry for **%s** (%s / %s).
- [ ] Respects SLO & spend guardrails (error ≤ %.2f%%, p95 ≤ %dms, budget ≤ $%.0f/mo).
- [ ] Cross-harness adversarial review confirms zero security, auth, or billing regressions.

> **Autonomous Lifecycle:** Review architecture & acceptance criteria, then promote to `+"`ai-ready`"+` (or click **Approve & Build** in darkfactory) to dispatch an autonomous worker PR.`,
			obj.DisplayName, portfolioSection, obj.DisplayName, obj.ManifestPath, obj.Mission, ws,
			k.Label, curFmt, tgtFmt, nsName, nsCur, nsTgt, predictedRisk, appScope,
			archPlan, appScope, k.Label, nonEmpty(obj.Observability.PostHogProjectTag, obj.AppName), nonEmpty(obj.Observability.OTelServiceName, obj.AppName),
			obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs, obj.SLO.MonthlySpendCapUSD)

		labels := []string{
			LabelNeedsHuman,
			"workstream:" + ws,
			"risk:" + predictedRisk,
		}
		if strings.HasPrefix(obj.ManifestPath, "apps/") {
			labels = append(labels, "app:"+obj.AppName)
		}

		proposals = append(proposals, PlannedTicketProposal{
			RepoName:       obj.RepoName,
			AppName:        obj.AppName,
			Workstream:     ws,
			Title:          title,
			BodyMarkdown:   body,
			ExpectedImpact: expectedImpact,
			ScopePaths:     []string{fmt.Sprintf("%s:%s", obj.RepoName, appScope)},
			PredictedRisk:  predictedRisk,
			Labels:         labels,
		})
	}
	return proposals
}

func workstreamArchitectureSteps(ws string, obj store.AppObjective, kpiLabel, appScope string) string {
	switch ws {
	case "growth":
		return fmt.Sprintf(`1. **Funnel & Event Contract:** Audit entry-to-activation flow in `+"`%s`"+` and confirm PostHog/BigQuery events fire cleanly for **%s** under tag `+"`%s`"+`.
2. **Conversion / Retention UX:** Remove friction in the primary user journey (first-value moment, share/trial CTA, or onboarding state) directly serving %s's mission.
3. **Experiment Verification:** Add unit + mobile-viewport tests verifying event emission, zero layout shift, and clean fallback when analytics is blocked.`, appScope, kpiLabel, nonEmpty(obj.Observability.PostHogProjectTag, obj.AppName), obj.DisplayName)
	case "sre":
		return fmt.Sprintf(`1. **Reliability & Persistence Audit:** Inspect error paths, retries, persistence boundaries, and health checks in `+"`%s`"+` impacting **%s**.
2. **Observability Wiring:** Ensure OTel spans/structured error logs propagate cleanly under `+"`%s`"+` and expose actionable failure diagnostics.
3. **Regression Guard:** Add deterministic failure-mode tests verifying error rate stays ≤ %.2f%% and p95 latency stays ≤ %dms.`, appScope, kpiLabel, nonEmpty(obj.Observability.OTelServiceName, obj.AppName), obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs)
	case "platform":
		return fmt.Sprintf(`1. **Shared Contract & Isolation:** Review shared skeleton, schema/warehouse parity, or build pipeline contracts in `+"`%s`"+` for **%s**.
2. **Zero-Drift Implementation:** Refactor cleanly with strict module boundaries so changes scale across all Exotherm apps without brand coupling or CI cost spikes.
3. **Automated Contract Check:** Add CI/test assertions preventing drift or regression on future PRs.`, appScope, kpiLabel)
	default:
		return fmt.Sprintf(`1. **Core Product Loop Audit:** Review the core user experience and state persistence inside `+"`%s`"+` driving **%s**.
2. **Scoped Delivery:** Implement the highest-leverage product improvement toward %s's mission without touching out-of-scope services.
3. **Verification:** Add unit/UI tests confirming the behavior end-to-end across desktop and mobile.`, appScope, kpiLabel, obj.DisplayName)
	}
}
