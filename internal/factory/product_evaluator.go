package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
)

// ProductToolAudit captures codebase-grounded signals about a product's actual surface area,
// distribution readiness (demo/video/SEO/outreach), documented gaps, and bloat/pruning candidates.
type ProductToolAudit struct {
	Framework          string   `json:"framework"`
	AudienceKind       string   `json:"audience_kind"` // b2b_merchant | b2c_consumer | studio_storefront | developer_tool
	RouteCount         int      `json:"route_count"`
	ComponentCount     int      `json:"component_count"`
	SourceFileCount    int      `json:"source_file_count"`
	TestFileCount      int      `json:"test_file_count"`
	HasDemoOrVideo     bool     `json:"has_demo_or_video"`
	HasGrowthPlaybook  bool     `json:"has_growth_playbook"`
	HasSocialMeta      bool     `json:"has_social_meta"`
	HasSitemapOrRobots bool     `json:"has_sitemap_or_robots"`
	KnownGaps          []string `json:"known_gaps,omitempty"`
	UnusedModules      []string `json:"unused_modules,omitempty"`
	UnusedDependencies []string `json:"unused_dependencies,omitempty"`
	OversizedFiles     []string `json:"oversized_files,omitempty"`
	DeprecatedFiles    []string `json:"deprecated_files,omitempty"`
	TodoCount          int      `json:"todo_count"`
}

var (
	importStringRe = regexp.MustCompile(`(?m)(?:from\s+['"]([^'"]+)['"]|import\s*\(\s*['"]([^'"]+)['"]\s*\)|require\s*\(\s*['"]([^'"]+)['"]\s*\)|import\s+['"]([^'"]+)['"])`)
	mdBoldLinkRe   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
)

// InferProductAudience classifies a product's primary go-to-market audience from its mission, KPIs, and name.
func InferProductAudience(obj store.AppObjective) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(obj.DisplayName + " " + obj.AppName + " " + obj.Mission + " " + obj.NorthStarMetric + " " + obj.NorthStarUnit))
	for _, k := range obj.KPIs {
		b.WriteString(" " + strings.ToLower(k.ID+" "+k.Label))
	}
	text := b.String()
	switch {
	case containsAnySubstr(text, "merchant", "shopify", "e-commerce", "ecommerce", "b2b", "refund", "fraud", "tenant", "saas", "billing", "invoice", "checkout"):
		return "b2b_merchant"
	case containsAnySubstr(text, "storefront", "technical blog", "portfolio", "venture", "organic_share"):
		return "studio_storefront"
	case containsAnySubstr(text, "player", "puzzle", "game", "constellation", "ritual", "streak", "daily_puzzle", "subscriber", "consumer"):
		return "b2c_consumer"
	default:
		return "developer_tool"
	}
}

func containsAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// InspectProductToolSurface scans a product workspace (bounded & fast) to evaluate its real tool surface,
// distribution readiness, documented gaps, and concrete simplification/pruning candidates.
func InspectProductToolSurface(repoPath string, obj store.AppObjective, contracts map[string]AnalyticsKPIContract) ProductToolAudit {
	audit := ProductToolAudit{
		Framework:    "generic",
		AudienceKind: InferProductAudience(obj),
	}

	// Collect known telemetry/source gaps from analytics/kpis.yaml (skipping "the same as ..." cross-refs)
	// and README.md Known gaps so the highest-signal root gaps always appear first.
	seenGap := map[string]bool{}
	addGap := func(g string) {
		g = strings.TrimSpace(g)
		if g == "" || len(audit.KnownGaps) >= 5 {
			return
		}
		key := strings.ToLower(g)
		if seenGap[key] {
			return
		}
		seenGap[key] = true
		audit.KnownGaps = append(audit.KnownGaps, g)
	}

	if strings.TrimSpace(repoPath) == "" {
		contractKeys := make([]string, 0, len(contracts))
		for k := range contracts {
			contractKeys = append(contractKeys, k)
		}
		sort.Strings(contractKeys)
		for _, k := range contractKeys {
			c := contracts[k]
			if c.NoSource != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.NoSource)), "the same as ") {
				addGap(fmt.Sprintf("KPI `%s` has no live data source: %s", c.ID, truncateTitle(c.NoSource, 160)))
			}
		}
		return audit
	}
	scopeRoot := repoPath
	relPrefix := ""
	if obj.AppName != "" && strings.HasPrefix(obj.ManifestPath, "apps/") {
		candidate := filepath.Join(repoPath, "apps", obj.AppName)
		if fileExists(candidate) {
			scopeRoot = candidate
			relPrefix = "apps/" + obj.AppName + "/"
		}
	}

	// Parse README.md first for documented Known gaps / Mocks to replace / [verify] items.
	if rawReadme, err := os.ReadFile(filepath.Join(scopeRoot, "README.md")); err == nil {
		for _, line := range strings.Split(string(rawReadme), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			low := strings.ToLower(trimmed)
			if strings.Contains(low, "known gap") ||
				strings.Contains(low, "mocks to replace") ||
				strings.Contains(low, "does not exist yet") ||
				strings.Contains(low, "not behind plus yet") ||
				(strings.Contains(low, "[verify]") && len(trimmed) > 30) {
				clean := strings.TrimLeft(trimmed, "- ")
				clean = mdBoldLinkRe.ReplaceAllString(clean, "$1")
				clean = strings.TrimSpace(strings.TrimLeft(clean, "* "))
				addGap(truncateTitle(clean, 180))
			}
		}
	}

	// Append substantive analytics/kpis.yaml no_source gaps (skipping "the same as ..." pointer lines).
	contractKeys := make([]string, 0, len(contracts))
	for k := range contracts {
		contractKeys = append(contractKeys, k)
	}
	sort.Strings(contractKeys)
	for _, k := range contractKeys {
		c := contracts[k]
		if c.NoSource != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(c.NoSource)), "the same as ") {
			addGap(fmt.Sprintf("KPI `%s` has no live data source: %s", c.ID, truncateTitle(c.NoSource, 160)))
		}
	}

	// Locate web root (either scopeRoot itself or scopeRoot/web).
	webRoot := ""
	if fileExists(filepath.Join(scopeRoot, "package.json")) {
		webRoot = scopeRoot
	} else if fileExists(filepath.Join(scopeRoot, "web", "package.json")) {
		webRoot = filepath.Join(scopeRoot, "web")
	}

	// Detect framework + dependencies from package.json / go.mod / pyproject.toml.
	var declaredDeps []string
	if webRoot != "" {
		if rawPkg, err := os.ReadFile(filepath.Join(webRoot, "package.json")); err == nil {
			var pkg struct {
				Dependencies    map[string]string `json:"dependencies"`
				DevDependencies map[string]string `json:"devDependencies"`
			}
			if json.Unmarshal(rawPkg, &pkg) == nil {
				if _, ok := pkg.Dependencies["next"]; ok {
					audit.Framework = "nextjs"
				} else if _, ok := pkg.DevDependencies["vite"]; ok {
					audit.Framework = "vite-react"
				} else if _, ok := pkg.Dependencies["vite"]; ok {
					audit.Framework = "vite-react"
				} else if _, ok := pkg.Dependencies["react"]; ok {
					audit.Framework = "react"
				} else {
					audit.Framework = "node"
				}
				for dep := range pkg.Dependencies {
					declaredDeps = append(declaredDeps, dep)
				}
				sort.Strings(declaredDeps)
			}
		}
	} else if fileExists(filepath.Join(scopeRoot, "go.mod")) {
		audit.Framework = "go"
	} else if fileExists(filepath.Join(scopeRoot, "pyproject.toml")) {
		audit.Framework = "python"
	}

	// Check for growth / outreach / launch playbooks in repo docs/growth or app docs/marketing.
	for _, dir := range []string{
		filepath.Join(scopeRoot, "docs", "growth"),
		filepath.Join(scopeRoot, "marketing"),
		filepath.Join(repoPath, "docs", "growth"),
	} {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, ent := range entries {
				low := strings.ToLower(ent.Name())
				if strings.Contains(low, strings.ToLower(obj.AppName)) ||
					strings.Contains(low, "outreach") ||
					strings.Contains(low, "launch") ||
					strings.Contains(low, "youtube") {
					audit.HasGrowthPlaybook = true
				}
			}
		}
	}

	// Walk product workspace files (bounded to 400 files for sub-15ms execution).
	type scannedFile struct {
		relPath string
		content string
		lines   int
		isTest  bool
	}
	var scanned []scannedFile
	var candidateModules []scannedFile
	importedSpecs := make([]string, 0, 256)

	visited := 0
	_ = filepath.WalkDir(scopeRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || visited >= 400 {
			return filepath.SkipDir
		}
		name := d.Name()
		if d.IsDir() {
			switch name {
			case "node_modules", ".git", "dist", "out", ".next", "vendor", ".turbo", "coverage", ".darkfactory-dev", "playwright-report", "test-results":
				return filepath.SkipDir
			}
			return nil
		}

		rel, _ := filepath.Rel(scopeRoot, path)
		relSlash := filepath.ToSlash(rel)
		lowRel := strings.ToLower(relSlash)
		lowName := strings.ToLower(name)

		if lowName == "robots.txt" || strings.Contains(lowName, "sitemap") {
			audit.HasSitemapOrRobots = true
		}

		ext := strings.ToLower(filepath.Ext(name))
		isCode := ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx" || ext == ".mjs" || ext == ".go" || ext == ".py" || ext == ".html"
		if !isCode {
			return nil
		}
		visited++

		isTest := strings.HasSuffix(lowName, "_test.go") ||
			strings.Contains(lowName, ".test.") ||
			strings.Contains(lowName, ".spec.") ||
			strings.HasPrefix(lowName, "test_") ||
			strings.HasPrefix(lowRel, "e2e/") ||
			strings.Contains(lowRel, "/__tests__/") ||
			strings.Contains(lowRel, "/e2e-")

		if isTest {
			audit.TestFileCount++
		} else {
			audit.SourceFileCount++
		}

		// Count routes/pages & UI components.
		if !isTest {
			if lowName == "page.tsx" || lowName == "page.ts" || lowName == "page.jsx" ||
				strings.Contains(lowRel, "/pages/") || strings.Contains(lowRel, "/views/") {
				audit.RouteCount++
			}
			if (ext == ".tsx" || ext == ".jsx") &&
				(strings.Contains(lowRel, "/components/") || strings.Contains(lowRel, "/views/") || strings.Contains(lowRel, "/app/")) {
				audit.ComponentCount++
			}
		}

		info, iErr := d.Info()
		if iErr != nil || info.Size() > 256*1024 {
			return nil
		}
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			return nil
		}
		txt := string(raw)
		lowTxt := strings.ToLower(txt)
		lineCount := strings.Count(txt, "\n") + 1

		sf := scannedFile{relPath: relSlash, content: txt, lines: lineCount, isTest: isTest}
		scanned = append(scanned, sf)

		// Extract JS/TS imports for dead-module & unused-dependency analysis.
		if ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx" || ext == ".mjs" {
			for _, m := range importStringRe.FindAllStringSubmatch(txt, -1) {
				for _, g := range m[1:] {
					if g != "" {
						importedSpecs = append(importedSpecs, g)
					}
				}
			}
		}

		if !isTest {
			// Check social/OG sharing metadata & demo/video presence.
			if strings.Contains(lowTxt, "og:title") || strings.Contains(lowTxt, "og:image") ||
				strings.Contains(lowTxt, "opengraph") || strings.Contains(lowTxt, "twitter:card") {
				audit.HasSocialMeta = true
			}
			if strings.Contains(lowTxt, "youtube.com") || strings.Contains(lowTxt, "youtu.be") ||
				strings.Contains(lowTxt, "loom.com") || strings.Contains(lowTxt, "<video") ||
				strings.Contains(lowRel, "demo") || strings.Contains(lowRel, "sandbox") ||
				strings.Contains(lowRel, "walkthrough") {
				audit.HasDemoOrVideo = true
			}

			// Count TODOs and detect deprecated/legacy/oversized pruning candidates.
			audit.TodoCount += strings.Count(txt, "TODO") + strings.Count(txt, "FIXME")
			if (strings.Contains(lowTxt, "@deprecated") || strings.Contains(lowTxt, "todo(remove)") ||
				strings.Contains(lowTxt, "fixme(remove)") || strings.Contains(lowTxt, "legacy fallback")) &&
				len(audit.DeprecatedFiles) < 4 {
				audit.DeprecatedFiles = append(audit.DeprecatedFiles, relPrefix+relSlash)
			}
			if lineCount > 600 && ext != ".html" && len(audit.OversizedFiles) < 5 {
				audit.OversizedFiles = append(audit.OversizedFiles, fmt.Sprintf("%s%s (%d lines)", relPrefix, relSlash, lineCount))
			}

			// Flag archived source files inside `archive/` or `deprecated/` directories as direct removal candidates!
			if (strings.HasPrefix(lowRel, "archive/") || strings.Contains(lowRel, "/archive/") || strings.HasPrefix(lowRel, "deprecated/")) &&
				len(audit.UnusedModules) < 6 {
				audit.UnusedModules = append(audit.UnusedModules, relPrefix+relSlash)
			}

			// Collect candidate non-entry JS/TS modules for unused-module check.
			if (ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx") &&
				(strings.Contains(lowRel, "components/") || strings.Contains(lowRel, "views/") ||
					strings.Contains(lowRel, "lib/") || strings.Contains(lowRel, "utils/")) &&
				!isFrameworkEntryFile(lowName) {
				candidateModules = append(candidateModules, sf)
			}
		}
		return nil
	})

	// Detect unused internal modules (zero import references across the product workspace).
	if len(candidateModules) > 0 && len(importedSpecs) > 0 {
		allImportsJoined := "\n" + strings.ToLower(strings.Join(importedSpecs, "\n")) + "\n"
		for _, cand := range candidateModules {
			stem := strings.TrimSuffix(filepath.Base(cand.relPath), filepath.Ext(cand.relPath))
			lowStem := strings.ToLower(stem)
			if lowStem == "" {
				continue
			}
			// Check for `/stem` or `/stem.` or exact `stem` import specifiers.
			referenced := strings.Contains(allImportsJoined, "/"+lowStem+"\n") ||
				strings.Contains(allImportsJoined, "/"+lowStem+".") ||
				strings.Contains(allImportsJoined, "/"+lowStem+"/")
			if !referenced {
				// Double-check literal stem reference in any other scanned file (handles re-exports / route strings).
				for _, other := range scanned {
					if other.relPath == cand.relPath {
						continue
					}
					if strings.Contains(other.content, stem) {
						referenced = true
						break
					}
				}
			}
			if !referenced && len(audit.UnusedModules) < 6 {
				audit.UnusedModules = append(audit.UnusedModules, relPrefix+cand.relPath)
			}
		}
	}

	// Detect unused runtime npm dependencies in package.json (skipping core/framework/peer deps).
	if len(declaredDeps) > 0 && len(scanned) > 0 {
		allImportsJoined := strings.Join(importedSpecs, "\n")
		skipDeps := map[string]bool{
			"react": true, "react-dom": true, "next": true, "vite": true,
			"tailwindcss": true, "postcss": true, "autoprefixer": true,
			"typescript": true, "firebase": true,
		}
		for _, dep := range declaredDeps {
			if skipDeps[dep] || strings.HasPrefix(dep, "@types/") || strings.HasPrefix(dep, "@tailwindcss/") {
				continue
			}
			used := strings.Contains(allImportsJoined, dep)
			if !used {
				for _, f := range scanned {
					if strings.Contains(f.content, dep) {
						used = true
						break
					}
				}
			}
			if !used && len(audit.UnusedDependencies) < 5 {
				audit.UnusedDependencies = append(audit.UnusedDependencies, dep)
			}
		}
	}

	return audit
}

func isFrameworkEntryFile(lowName string) bool {
	if strings.HasSuffix(lowName, ".d.ts") || strings.Contains(lowName, ".config.") {
		return true
	}
	stem := strings.TrimSuffix(lowName, filepath.Ext(lowName))
	switch stem {
	case "index", "main", "app", "page", "layout", "loading", "error", "not-found", "route",
		"template", "default", "global-error", "middleware", "types", "theme", "words", "constants":
		return true
	}
	return false
}

// GenerateMultiTrackProductProposals creates a balanced, product-builder breakdown across ALL 4 tracks:
//  1. Growth, Outreach & Distribution (marketing campaigns, YouTube launch videos, demo flows, SEO/OG)
//  2. Product Capability & UX (tool-grounded known gaps, README/kpis.yaml blind spots, core-loop friction)
//  3. Simplify & Prune Bloat (unused modules/deps, oversized/deprecated surfaces, pre-PMF flow pruning)
//  4. Reliability, Telemetry & Performance (usage regressions, operator observations, traction compounding, SLOs)
func GenerateMultiTrackProductProposals(
	obj store.AppObjective,
	ev ProductUsageEvolution,
	audit ProductToolAudit,
	existingTitles []string,
	portfolioGoal string,
) []PlannedTicketProposal {
	seen := map[string]bool{}
	for _, t := range existingTitles {
		seen[strings.ToLower(strings.TrimSpace(t))] = true
	}

	appScope := fmt.Sprintf("apps/%s/**", obj.AppName)
	appRelPrefix := fmt.Sprintf("apps/%s/", obj.AppName)
	if !strings.HasPrefix(obj.ManifestPath, "apps/") {
		appScope = "**"
		appRelPrefix = ""
	}
	nsName := humanizeAuditMetric(nonEmpty(obj.NorthStarMetric, "North Star"))
	nsCur := formatAuditMetricVal(obj.NorthStarCurrent, obj.NorthStarUnit)
	nsTgt := formatAuditMetricVal(obj.NorthStarTarget, obj.NorthStarUnit)
	nsGapActive := obj.NorthStarTarget > 0 && obj.NorthStarCurrent < obj.NorthStarTarget*0.5

	trendByMetric := map[string]UsageMetricTrend{}
	for _, tr := range ev.MetricTrends {
		trendByMetric[tr.MetricID] = tr
	}

	var proposals []PlannedTicketProposal
	emit := func(
		category, evolutionAction, executionMode, phase, patternKind, trendLabel, ws,
		title, valueHypothesis, expectedImpact, evidence, predictedRisk string,
		funnelEvents, steps []string,
	) {
		if seen[strings.ToLower(strings.TrimSpace(title))] {
			return
		}
		seen[strings.ToLower(strings.TrimSpace(title))] = true
		portfolioSection := ""
		if strings.TrimSpace(portfolioGoal) != "" {
			portfolioSection = fmt.Sprintf("- **Studio Portfolio Goal:** %s\n", strings.TrimSpace(portfolioGoal))
		}
		funnelSection := ""
		if len(funnelEvents) > 0 {
			funnelSection = fmt.Sprintf("- **Usage Funnel Events:** `%s`\n", strings.Join(funnelEvents, "` -> `"))
		}
		evidenceSection := ""
		if strings.TrimSpace(evidence) != "" {
			evidenceSection = fmt.Sprintf("- **Tool / Codebase Evidence:** %s\n", strings.TrimSpace(evidence))
		}
		modeNote := "Autonomous Worker PR — agent builds, verifies, and opens a scoped PR."
		if executionMode == "co_pilot" {
			modeNote = "Co-Pilot Delivery — agent ships the ready-to-use code, demo mode, landing/UTM hooks, and launch/outreach playbook in a PR so the founder can publish & run outreach immediately."
		}
		var stepLines strings.Builder
		for i, s := range steps {
			fmt.Fprintf(&stepLines, "%d. %s\n", i+1, s)
		}

		body := fmt.Sprintf(`### Product Evolution Breakdown — %s

%s- **Product:** %s (`+"`%s`"+`)
- **Track:** `+"`%s`"+` · **Action:** `+"`%s`"+` · **Execution Mode:** `+"`%s`"+` (%s)
- **Phase:** **%s** · **Signal:** `+"`%s`"+` (%s)
- **Workstream:** `+"`%s`"+` · **Predicted Risk:** `+"`%s`"+` · **Scope Lock:** `+"`%s`"+`
%s%s- **North Star:** **%s** (%s / %s)
- **Value Hypothesis:** %s

#### Concrete Execution Steps
%s
#### Acceptance & Value Verification Criteria
- [ ] Changes stay strictly within `+"`%s`"+` (and `+"`docs/growth/**`"+` if generating outreach/launch assets) and pass repository verification checks.
- [ ] Measurable progress toward **%s** (%s -> %s).
- [ ] Respects SLO & spend guardrails (error <= %.2f%%, p95 <= %dms, budget <= $%.0f/mo).
- [ ] Cross-harness adversarial review confirms zero security, auth, consent, or billing regressions.

> **Autonomous Lifecycle:** Review hypothesis & execution steps, then label `+"`ai-ready`"+` (or click **Pick Up Now (ai-ready)** in darkfactory) to dispatch a scoped PR immediately.`,
			obj.DisplayName, portfolioSection, obj.DisplayName, obj.ManifestPath,
			category, evolutionAction, executionMode, modeNote,
			phase, patternKind, trendLabel, ws, predictedRisk, appScope,
			evidenceSection, funnelSection, nsName, nsCur, nsTgt, valueHypothesis,
			stepLines.String(), appScope, nsName, nsCur, nsTgt,
			obj.SLO.ErrorRateMaxPct, obj.SLO.P95LatencyMs, obj.SLO.MonthlySpendCapUSD)

		labels := []string{
			LabelNeedsHuman,
			"workstream:" + ws,
			"risk:" + predictedRisk,
			"track:" + category,
			"action:" + evolutionAction,
		}
		if strings.HasPrefix(obj.ManifestPath, "apps/") {
			labels = append(labels, "app:"+obj.AppName)
		}
		scopePaths := []string{fmt.Sprintf("%s:%s", obj.RepoName, appScope)}
		if category == "growth_marketing" && strings.HasPrefix(obj.ManifestPath, "apps/") {
			scopePaths = append(scopePaths, fmt.Sprintf("%s:docs/growth/**", obj.RepoName))
		}
		proposals = append(proposals, PlannedTicketProposal{
			RepoName:        obj.RepoName,
			AppName:         obj.AppName,
			Workstream:      ws,
			Category:        category,
			EvolutionAction: evolutionAction,
			ExecutionMode:   executionMode,
			Evidence:        evidence,
			Phase:           phase,
			PatternKind:     patternKind,
			TrendLabel:      trendLabel,
			ValueHypothesis: valueHypothesis,
			FunnelEvents:    funnelEvents,
			ActionSteps:     steps,
			Title:           title,
			BodyMarkdown:    body,
			ExpectedImpact:  expectedImpact,
			ScopePaths:      scopePaths,
			PredictedRisk:   predictedRisk,
			Labels:          labels,
		})
	}

	// -------------------------------------------------------------------------
	// 1. URGENT LIVE USAGE SIGNALS (Regressions, Operator Observations, Traction)
	// -------------------------------------------------------------------------
	for _, pat := range ev.Patterns {
		tr := trendByMetric[pat.MetricID]
		switch pat.Kind {
		case "regression":
			emit(
				"engineering_ops", "improve", "autonomous",
				"1 · Protect Value", "regression", pat.TrendLabel, nonEmpty(tr.Workstream, "sre"),
				fmt.Sprintf("[%s][ops] Recover %s regression (%s)", obj.AppName, tr.Label, tr.DeltaText),
				fmt.Sprintf("Isolating and fixing the regression in %s (%s) protects active users and restores trajectory toward %s.", tr.Label, tr.DeltaText, formatAuditMetricVal(tr.Target, tr.Unit)),
				fmt.Sprintf("Reverses %s regression (%s) and protects %s.", tr.Label, tr.DeltaText, nsName),
				fmt.Sprintf("Usage telemetry dropped %s across recent snapshots", tr.DeltaText),
				RiskMedium, tr.FunnelEvents,
				[]string{
					fmt.Sprintf("Diff recent changes inside `%s` affecting %s.", appScope, tr.Label),
					"Ship a targeted fix restoring the degraded user flow or error/latency path.",
					"Add a regression test and confirm telemetry rebounds.",
				},
			)
		case "operator_observation":
			emit(
				"product_improve", "improve", "autonomous",
				"1 · Catch Usage Shift", "operator_observation", "Observed shift", nonEmpty(tr.Workstream, "product"),
				fmt.Sprintf("[%s][product] Act on observed usage shift: %s", obj.AppName, truncateTitle(pat.Summary, 64)),
				fmt.Sprintf("Directly addressing the observed user behavior (%q) removes real friction and lifts %s.", pat.Summary, nsName),
				fmt.Sprintf("Turns real observed behavior on %s into a shipped product improvement.", tr.Label),
				pat.Summary,
				RiskMedium, tr.FunnelEvents,
				[]string{
					fmt.Sprintf("Reproduce and trace the observed usage pattern inside `%s`: %s", appScope, pat.Summary),
					"Implement the focused UX/capability change — adding clarity or removing friction steps.",
					"Verify analytics events and mobile/desktop responsiveness before merge.",
				},
			)
		case "emerging_traction":
			emit(
				"growth_marketing", "distribute", "autonomous",
				"3 · Compound Value", "emerging_traction", pat.TrendLabel, nonEmpty(tr.Workstream, "growth"),
				fmt.Sprintf("[%s][growth] Double down on %s traction (%s)", obj.AppName, tr.Label, tr.DeltaText),
				fmt.Sprintf("%s is already climbing (%s); amplifying the winning user path and adding share/referral hooks compounds growth toward %s.", tr.Label, tr.DeltaText, formatAuditMetricVal(tr.Target, tr.Unit)),
				fmt.Sprintf("Compounds rising %s momentum (%s -> %s).", tr.Label, formatAuditMetricVal(tr.Current, tr.Unit), formatAuditMetricVal(tr.Target, tr.Unit)),
				fmt.Sprintf("Positive trend detected (%s)", tr.DeltaText),
				RiskLow, tr.FunnelEvents,
				[]string{
					fmt.Sprintf("Identify the top acquisition/activation path driving %s (%s) inside `%s`.", tr.Label, tr.DeltaText, appScope),
					"Add lightweight shareability, social proof, or follow-on engagement hooks on that winning path.",
					"Verify sustained week-over-week lift via funnel events.",
				},
			)
		}
	}

	// -------------------------------------------------------------------------
	// 2. MARKETING, OUTREACH & YOUTUBE LAUNCH DISTRIBUTION TRACK (Global across all products!)
	// -------------------------------------------------------------------------
	if nsGapActive || !audit.HasGrowthPlaybook || !audit.HasDemoOrVideo {
		outreachTitle, outreachHyp, outreachSteps := buildAudienceOutreachPlan(obj, audit, appRelPrefix, nsName, nsCur, nsTgt)
		emit(
			"growth_marketing", "distribute", "co_pilot",
			"1 · Grow & Distribute", "growth_outreach", fmt.Sprintf("%s -> %s", nsCur, nsTgt), "growth",
			outreachTitle,
			outreachHyp,
			fmt.Sprintf("Opens top-of-funnel acquisition to move %s from %s toward %s (code alone cannot solve 0-traffic distribution).", nsName, nsCur, nsTgt),
			fmt.Sprintf("North Star %s at %s / %s; growth_playbook=%v (%s audience)", nsName, nsCur, nsTgt, audit.HasGrowthPlaybook, audit.AudienceKind),
			RiskLow, nil, outreachSteps,
		)
	}

	if !audit.HasDemoOrVideo || obj.NorthStarCurrent == 0 {
		ytTitle, ytHyp, ytSteps := buildYouTubeLaunchPlan(obj, audit, appRelPrefix, nsName, nsCur, nsTgt)
		emit(
			"growth_marketing", "distribute", "co_pilot",
			"1 · Grow & Distribute", "launch_video", "Launch video & demo", "growth",
			ytTitle,
			ytHyp,
			fmt.Sprintf("Gives prospective users a 90-second visual proof of %s on YouTube and embeds a live demo directly on the landing page.", obj.DisplayName),
			fmt.Sprintf("has_demo_or_video=%v in %s (%s stack)", audit.HasDemoOrVideo, nonEmpty(appRelPrefix, "repo"), audit.Framework),
			RiskLow, nil, ytSteps,
		)
	}

	if (audit.Framework == "nextjs" || audit.Framework == "vite-react" || audit.Framework == "react") && (!audit.HasSocialMeta || !audit.HasSitemapOrRobots) {
		missingSEO := []string{}
		if !audit.HasSocialMeta {
			missingSEO = append(missingSEO, "OpenGraph / Twitter social preview tags")
		}
		if !audit.HasSitemapOrRobots {
			missingSEO = append(missingSEO, "sitemap.xml / robots.txt")
		}
		emit(
			"growth_marketing", "add", "autonomous",
			"2 · Organic Discovery", "seo_distribution", "Missing "+strings.Join(missingSEO, " + "), "growth",
			fmt.Sprintf("[%s][growth] Add SEO, OpenGraph social cards & crawlable sitemap", obj.AppName),
			fmt.Sprintf("Every link shared via outreach, YouTube descriptions, or social posts renders a crisp preview card and indexes cleanly, lifting organic signups for %s.", obj.DisplayName),
			fmt.Sprintf("Adds %s so outreach & YouTube links convert cleanly.", strings.Join(missingSEO, " and ")),
			fmt.Sprintf("Codebase scan of %s found missing %s", nonEmpty(appRelPrefix, "repo"), strings.Join(missingSEO, ", ")),
			RiskLow, nil,
			[]string{
				fmt.Sprintf("Add canonical title, meta description, OpenGraph (`og:title`, `og:description`, `og:image`), and `twitter:card` tags in `%s`.", nonEmpty(appRelPrefix, "./")),
				fmt.Sprintf("Add static `robots.txt` and `sitemap.xml` covering public landing/docs routes (excluding private or live-session tokens)."),
				"Verify meta tags render cleanly in the production build output with an automated test.",
			},
		)
	}

	// -------------------------------------------------------------------------
	// 3. PRODUCT CAPABILITY & TOOL-GROUNDED GAPS (Real README / kpis.yaml / Funnel inspection)
	// -------------------------------------------------------------------------
	for i, gap := range audit.KnownGaps {
		if i >= 2 {
			break
		}
		emit(
			"product_improve", "improve", "autonomous",
			"2 · Build Product", "tool_known_gap", "Documented tool gap", "product",
			fmt.Sprintf("[%s][product] Close tool gap: %s", obj.AppName, truncateTitle(gap, 68)),
			fmt.Sprintf("Resolving this documented gap in %s removes a structural product blocker preventing accurate attribution, conversion, or smooth user onboarding.", obj.DisplayName),
			fmt.Sprintf("Closes documented gap in %s so end-to-end user journeys work reliably.", obj.DisplayName),
			gap,
			RiskMedium, nil,
			[]string{
				fmt.Sprintf("Inspect the affected code path inside `%s` referenced by: %s", appScope, gap),
				"Design and implement the minimal, clean fix aligned with repository architecture and privacy/consent rules.",
				"Add unit/E2E coverage verifying the gap is closed and update README/docs so docs stay accurate.",
			},
		)
	}

	// -------------------------------------------------------------------------
	// 4. SIMPLIFY & PRUNE BLOAT TRACK ("adds functionality OR removes it when needed")
	// -------------------------------------------------------------------------
	if len(audit.UnusedModules) > 0 || len(audit.UnusedDependencies) > 0 {
		var parts []string
		var steps []string
		if len(audit.UnusedModules) > 0 {
			parts = append(parts, fmt.Sprintf("%d unreferenced module(s): %s", len(audit.UnusedModules), strings.Join(audit.UnusedModules, ", ")))
			steps = append(steps, fmt.Sprintf("Verify and delete unreferenced module(s) (%s) or wire them cleanly if intentionally kept.", strings.Join(audit.UnusedModules, ", ")))
		}
		if len(audit.UnusedDependencies) > 0 {
			parts = append(parts, fmt.Sprintf("%d unused package(s): %s", len(audit.UnusedDependencies), strings.Join(audit.UnusedDependencies, ", ")))
			steps = append(steps, fmt.Sprintf("Remove unused package.json dependencies (%s) and refresh lockfile/tests.", strings.Join(audit.UnusedDependencies, ", ")))
		}
		steps = append(steps, "Run typecheck, unit tests, and bundle-size check to confirm smaller footprint and zero regressions.")
		emit(
			"product_prune", "remove", "autonomous",
			"2 · Simplify & Prune", "dead_code_bloat", fmt.Sprintf("%d unused artifact(s)", len(audit.UnusedModules)+len(audit.UnusedDependencies)), "product",
			fmt.Sprintf("[%s][prune] Remove unused modules & dependencies to keep %s lean", obj.AppName, obj.DisplayName),
			fmt.Sprintf("Pruning dead modules and unused dependencies shrinks %s's bundle, speeds up autonomous iteration, and removes maintenance drag.", obj.DisplayName),
			"Reduces codebase complexity and JS/dependency footprint without losing any live user capability.",
			strings.Join(parts, "; "),
			RiskLow, nil, steps,
		)
	}

	if len(audit.OversizedFiles) > 0 || len(audit.DeprecatedFiles) > 0 {
		var evParts []string
		if len(audit.OversizedFiles) > 0 {
			evParts = append(evParts, "oversized files: "+strings.Join(audit.OversizedFiles, ", "))
		}
		if len(audit.DeprecatedFiles) > 0 {
			evParts = append(evParts, "deprecated/legacy paths: "+strings.Join(audit.DeprecatedFiles, ", "))
		}
		emit(
			"product_prune", "simplify", "autonomous",
			"2 · Simplify & Prune", "surface_complexity", fmt.Sprintf("%d file(s) to simplify", len(audit.OversizedFiles)+len(audit.DeprecatedFiles)), "product",
			fmt.Sprintf("[%s][prune] Simplify monolithic & legacy flows in %s", obj.AppName, obj.DisplayName),
			fmt.Sprintf("Cutting deprecated branches and decomposing oversized screens makes %s faster to use and safer for autonomous agents to evolve.", obj.DisplayName),
			"Removes legacy UI/code paths and improves clarity and maintainability across core flows.",
			strings.Join(evParts, "; "),
			RiskLow, nil,
			[]string{
				fmt.Sprintf("Audit the flagged files (%s) for obsolete UI controls, unused branches, or legacy fallbacks that can be deleted.", strings.Join(evParts, "; ")),
				"Remove dead options and extract focused sub-components so primary user flows stay crisp.",
				"Run full test suite and verify zero behavior regressions on core user journeys.",
			},
		)
	}

	if nsGapActive && (audit.RouteCount >= 3 || audit.ComponentCount >= 8 || (len(audit.UnusedModules) == 0 && len(audit.OversizedFiles) == 0)) {
		emit(
			"product_prune", "simplify", "autonomous",
			"2 · Simplify & Prune", "pre_pmf_focus", fmt.Sprintf("%d routes · %d components · %s active", audit.RouteCount, audit.ComponentCount, nsCur), "product",
			fmt.Sprintf("[%s][prune] Trim pre-PMF friction & remove non-essential UI from first-run path", obj.AppName),
			fmt.Sprintf("With %s currently at %s (target %s), stripping secondary navigation, optional setup steps, and low-value controls gets first-time visitors to %s's aha-moment in under 60 seconds.", nsName, nsCur, nsTgt, obj.DisplayName),
			fmt.Sprintf("Removes distracting UI surface and accelerates first-session conversion toward %s.", nsTgt),
			fmt.Sprintf("Workspace has %d route(s), %d UI component(s), %d source file(s) while %s is %s / %s", audit.RouteCount, audit.ComponentCount, audit.SourceFileCount, nsName, nsCur, nsTgt),
			RiskLow, nil,
			[]string{
				fmt.Sprintf("Walk the landing -> first core action path inside `%s` and list every form field, nav link, or secondary screen not required for first-run value.", appScope),
				"Remove or fold non-essential controls and dead-end screens behind progressive disclosure (or delete if unused).",
				"Verify time-to-first-value improves and all Playwright/unit tests stay green.",
			},
		)
	}

	// -------------------------------------------------------------------------
	// 5. KPI-DRIVEN PRODUCT & RELIABILITY IMPROVEMENTS (Grounded with funnel events!)
	// -------------------------------------------------------------------------
	kpiEmitted := 0
	for _, k := range obj.KPIs {
		if k.Target <= 0 || kpiEmitted >= 3 {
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
		ws := nonEmpty(strings.TrimSpace(k.Workstream), "product")
		tr := trendByMetric[k.ID]
		curFmt := formatAuditMetricVal(k.Current, k.Unit)
		tgtFmt := formatAuditMetricVal(k.Target, k.Unit)

		category := "product_improve"
		action := "improve"
		phase := "2 · Build Product"
		patKind := "activation_dropoff"
		if ws == "sre" || ws == "platform" {
			category = "engineering_ops"
			patKind = "reliability_slo"
		}
		if tr.Trend == "uninstrumented" && len(tr.FunnelEvents) > 0 {
			phase = "1 · Measure & Activate"
			patKind = "instrumentation_gap"
			action = "add"
		}
		low := strings.ToLower(k.ID + " " + k.Label)
		if strings.Contains(low, "retention") || strings.Contains(low, "streak") {
			patKind = "retention_decay"
		} else if strings.Contains(low, "trial") || strings.Contains(low, "billing") || strings.Contains(low, "merchant") {
			patKind = "conversion_friction"
		}

		trendLabel := tr.DeltaText
		if trendLabel == "" {
			trendLabel = fmt.Sprintf("%s -> %s", curFmt, tgtFmt)
		}
		predictedRisk := RiskLow
		if ws == "growth" || ws == "sre" {
			predictedRisk = RiskMedium
		}
		expectedImpact := fmt.Sprintf("Move %s from %s toward %s to advance %s (%s -> %s)", k.Label, curFmt, tgtFmt, nsName, nsCur, nsTgt)
		valueHyp := fmt.Sprintf("Improving %s inside `%s`%s directly removes funnel drop-off and advances %s (%s -> %s).",
			k.Label, appScope, formatFunnelClause(tr.FunnelEvents), nsName, nsCur, nsTgt)
		evidence := fmt.Sprintf("KPI `%s` is %s vs target %s in %s", k.ID, curFmt, tgtFmt, nonEmpty(obj.ManifestPath, "objective.yaml"))
		steps := buildUsageAwareSteps(ws, obj, k.Label, appScope, tr.FunnelEvents, patKind)
		title := fmt.Sprintf("[%s][%s] Improve %s (%s -> %s)", obj.AppName, ws, k.Label, curFmt, tgtFmt)

		emit(category, action, "autonomous", phase, patKind, trendLabel, ws, title, valueHyp, expectedImpact, evidence, predictedRisk, tr.FunnelEvents, steps)
		kpiEmitted++
	}

	return proposals
}

func buildAudienceOutreachPlan(obj store.AppObjective, audit ProductToolAudit, appRelPrefix, nsName, nsCur, nsTgt string) (title, hyp string, steps []string) {
	growthDoc := fmt.Sprintf("docs/growth/%s-outreach-playbook.md", obj.AppName)
	switch audit.AudienceKind {
	case "b2b_merchant":
		title = fmt.Sprintf("[%s][growth] Launch merchant outreach campaign, cold DM/email kit & ROI landing proof (%s -> %s)", obj.AppName, nsCur, nsTgt)
		hyp = fmt.Sprintf("Engineering features alone will not move %s from %s to %s; pairing a crisp merchant ROI proof block with a ready-to-send Shopify/e-commerce outreach kit unlocks the first active merchants.", nsName, nsCur, nsTgt)
		steps = []string{
			fmt.Sprintf("Create `%s` with ideal merchant profile (Shopify stores facing refund abuse), 3 tailored cold email + LinkedIn/X DM templates, a 1-page pilot offer, and UTM tracking links.", growthDoc),
			fmt.Sprintf("Add a clear 'Book a 5-min pilot / Try Live Sandbox' CTA with UTM attribution and quantified fraud-savings proof on `%s`'s landing page.", nonEmpty(appRelPrefix, "the product")),
			"Include a founder launch checklist (first 50 target merchants, Shopify Community/Reddit threads, weekly outreach tracker) so human execution takes <30 min/day.",
		}
	case "b2c_consumer":
		title = fmt.Sprintf("[%s][growth] Launch player acquisition outreach, creator seeding kit & viral share CTA (%s -> %s)", obj.AppName, nsCur, nsTgt)
		hyp = fmt.Sprintf("Early consumer retention (%s: %s -> %s) needs real daily traffic; equipping %s with a shareable result card, creator seeding kit, and community launch playbook drives organic player cohorts.", nsName, nsCur, nsTgt, obj.DisplayName)
		steps = []string{
			fmt.Sprintf("Create `%s` with target communities (Reddit, Discord, indie gaming/astrology creators), launch post copy, and creator outreach DM scripts with UTM links.", growthDoc),
			fmt.Sprintf("Ensure `%s` makes sharing a daily result/card a 1-tap flow with an inviting landing preview for friends.", nonEmpty(appRelPrefix, "the app")),
			"Add a weekly cohort tracking checklist to log outreach-driven traffic directly into darkfactory Usage Signals.",
		}
	case "studio_storefront":
		title = fmt.Sprintf("[%s][growth] Distribute technical build-in-public content & venture cross-links (%s -> %s)", obj.AppName, nsCur, nsTgt)
		hyp = fmt.Sprintf("Growing %s from %s to %s requires active syndication of technical write-ups across HN, Dev.to, X, and LinkedIn with direct CTAs into active studio ventures.", nsName, nsCur, nsTgt)
		steps = []string{
			fmt.Sprintf("Create `%s` with syndication templates (Hacker News, LinkedIn, X thread, Dev.to) for flagship engineering posts and UTM-tagged venture links.", growthDoc),
			fmt.Sprintf("Add clear above-the-fold venture cards and newsletter/RSS capture inside `%s`.", nonEmpty(appRelPrefix, "the storefront")),
			"Verify UTM referral events flow cleanly into PostHog/analytics without violating consent gates.",
		}
	default:
		title = fmt.Sprintf("[%s][growth] Launch developer outreach kit, Show-HN/community posts & quickstart CTA (%s -> %s)", obj.AppName, nsCur, nsTgt)
		hyp = fmt.Sprintf("Closing %s (%s -> %s) requires putting %s directly in front of target builders via Show HN, GitHub discussions, and a 60-second quickstart showcase.", nsName, nsCur, nsTgt, obj.DisplayName)
		steps = []string{
			fmt.Sprintf("Create `%s` with Show HN / Reddit / Discord launch copy, direct outreach templates, and UTM links.", growthDoc),
			fmt.Sprintf("Polish `%s`'s top-of-page value proposition and 1-command quickstart copy.", nonEmpty(appRelPrefix, "the repo")),
			"Add a founder distribution checklist to track first-wave adoption signals.",
		}
	}
	return title, hyp, steps
}

func buildYouTubeLaunchPlan(obj store.AppObjective, audit ProductToolAudit, appRelPrefix, nsName, nsCur, nsTgt string) (title, hyp string, steps []string) {
	ytDoc := fmt.Sprintf("docs/growth/%s-youtube-launch.md", obj.AppName)
	title = fmt.Sprintf("[%s][growth] Produce YouTube launch video script, interactive demo mode & embed slot", obj.AppName)
	hyp = fmt.Sprintf("A crisp 90-second YouTube walkthrough showing %s solving the real user problem builds instant trust and converts viewers into %s (%s -> %s).", obj.DisplayName, nsName, nsCur, nsTgt)
	demoStep := fmt.Sprintf("Ensure `%s` has a zero-PII deterministic demo/sandbox view (or sample-data toggle) so recording a 90-second walkthrough requires zero manual setup.", nonEmpty(appRelPrefix, "the product"))
	if audit.HasDemoOrVideo {
		demoStep = fmt.Sprintf("Polish the existing demo/sandbox path in `%s` so the recorded walkthrough highlights the core value moment within the first 20 seconds.", nonEmpty(appRelPrefix, "the product"))
	}
	steps = []string{
		fmt.Sprintf("Create `%s` containing a beat-by-beat 90-second YouTube launch script (hook, problem, live tool demo, CTA), screen-recording shot list, thumbnail copy, and SEO title/description/tags.", ytDoc),
		demoStep,
		fmt.Sprintf("Add a clean configurable launch-video embed section (or YouTube link CTA) on `%s`'s landing page ready to flip live as soon as the video is uploaded.", nonEmpty(appRelPrefix, "the landing page")),
	}
	return title, hyp, steps
}
