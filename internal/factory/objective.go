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
	RepoName       string   `json:"repo_name"`
	AppName        string   `json:"app_name"`
	Workstream     string   `json:"workstream"`
	Title          string   `json:"title"`
	BodyMarkdown   string   `json:"body_markdown"`
	ExpectedImpact string   `json:"expected_impact"`
	ScopePaths     []string `json:"scope_paths"`
	PredictedRisk  string   `json:"predicted_risk"`
	Labels         []string `json:"labels"`
	GitHubNumber   int      `json:"github_number,omitempty"`
	GitHubURL      string   `json:"github_url,omitempty"`
	Created        bool     `json:"created"`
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

// GenerateObjectiveProposals inspects an app's KPI gaps and emits structured `needs-human` ticket proposals.
// Per design policy, ALL planner-generated proposals start with `needs-human` (never directly `ai-ready`).
func GenerateObjectiveProposals(obj store.AppObjective, existingTitles []string) []PlannedTicketProposal {
	seen := map[string]bool{}
	for _, t := range existingTitles {
		seen[strings.ToLower(strings.TrimSpace(t))] = true
	}

	var proposals []PlannedTicketProposal
	appScope := fmt.Sprintf("apps/%s/**", obj.AppName)
	if !strings.HasPrefix(obj.ManifestPath, "apps/") {
		appScope = "**"
	}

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
		title := fmt.Sprintf("[%s][%s] Close %s gap (%.1f%s -> %.1f%s)",
			obj.AppName, ws, k.Label, k.Current, k.Unit, k.Target, k.Unit)
		if seen[strings.ToLower(title)] {
			continue
		}

		predictedRisk := RiskLow
		if ws == "growth" || ws == "sre" {
			predictedRisk = RiskMedium
		}
		expectedImpact := fmt.Sprintf("Move `%s` from %.1f%s toward target %.1f%s (North Star: `%s`)",
			k.ID, k.Current, k.Unit, k.Target, k.Unit, obj.NorthStarMetric)

		body := fmt.Sprintf(`### Objective-Driven Proposal (%s)

- **App:** %s (%s)
- **Workstream:** %s
- **Target KPI:** %s — current **%.1f%s** vs target **%.1f%s**
- **North Star:** %s (%.1f%s / %.1f%s)
- **Predicted Risk:** %s
- **Declared Scope:** %s

#### Proposed Execution Plan
1. Audit current implementation and telemetry/funnel signals in %s related to **%s**.
2. Implement the smallest measurable improvement aligned with %s's mission: *"%s"*.
3. Add or update automated tests and PostHog/OTel instrumentation to verify KPI movement without violating SLO guardrails (error <= %.2f%%, p95 <= %dms).

> **Human Gate:** This ticket was proposed by the continuous Objective Planner. Review scope & expected impact, then replace `+"`needs-human`"+` with `+"`ai-ready`"+` to queue autonomous execution on the next loop.`,
			obj.DisplayName, obj.DisplayName, obj.ManifestPath, ws, k.Label, k.Current, k.Unit, k.Target, k.Unit,
			obj.NorthStarMetric, obj.NorthStarCurrent, obj.NorthStarUnit, obj.NorthStarTarget, obj.NorthStarUnit,
			predictedRisk, appScope, appScope, k.Label, obj.DisplayName, obj.Mission, obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs)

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
