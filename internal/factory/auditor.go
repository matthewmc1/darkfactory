package factory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
)

// AuditRunReport summarizes one periodic Performance, Security & Auth, Cost & Billing, and Goal-Gap audit pass.
type AuditRunReport struct {
	AuditedAt      string                  `json:"audited_at"`
	Audits         []store.WorkstreamAudit `json:"audits"`
	TicketsCreated []string                `json:"tickets_created"`
	SessionID      string                  `json:"session_id,omitempty"`
}

// RunPillarAudits evaluates Performance, Security & Auth, Cost & Billing, and Goal Alignment
// across every real repository and every `apps/<app>` workspace, persists 0-100 card scores,
// optionally creates deduplicated `needs-human` backlog tickets for high/medium gaps, and records
// a reviewable Automation Context Session for desktop & mobile users.
func (e *Engine) RunPillarAudits(ctx context.Context, repoFilter string, createBacklogTickets bool) (AuditRunReport, error) {
	now := store.NowUTC()
	rep := AuditRunReport{
		AuditedAt:      now,
		Audits:         []store.WorkstreamAudit{},
		TicketsCreated: []string{},
	}
	if e.Store == nil {
		return rep, nil
	}

	objs, _ := e.ScanAllObjectives(ctx, repoFilter)
	repos, err := e.Store.ListRepos(ctx)
	if err != nil {
		return rep, err
	}
	licenses, _ := e.Store.ListHarnessLicenses(ctx)
	allPRs, _ := e.Store.ListPRReviews(ctx, "", "", 150)
	allIncidents, _ := e.Store.ListSREIncidents(ctx, "", 100)
	allIssues, _ := e.Store.ListProjectIssues(ctx, "")

	objsByRepo := map[string][]store.AppObjective{}
	for _, o := range objs {
		objsByRepo[o.RepoName] = append(objsByRepo[o.RepoName], o)
	}

	// Check subscription-first cost hygiene across enabled LLM harnesses.
	allSubsProtected := true
	for _, l := range licenses {
		if l.Enabled && l.LicenseMode == "subscription_oauth" && !l.StripAPIKeys {
			allSubsProtected = false
		}
	}

	var sessionLines []string
	var sessionArtifacts []store.DeliveryArtifact

	for _, repo := range repos {
		if repoFilter != "" && repo.Name != repoFilter {
			continue
		}
		if strings.HasPrefix(repo.Name, "org/") || !strings.Contains(repo.Name, "/") {
			continue
		}

		repoObjs := objsByRepo[repo.Name]
		existingTitles := map[string]bool{}
		for _, iss := range allIssues {
			if iss.RepoName == repo.Name && iss.State == "open" {
				existingTitles[strings.ToLower(strings.TrimSpace(iss.Title))] = true
			}
		}

		var appAudits []store.WorkstreamAudit
		for _, obj := range repoObjs {
			a := evaluateScopeAudit(repo, &obj, allPRs, allIncidents, allIssues, allSubsProtected, now)
			if createBacklogTickets {
				a = e.maybeCreateAuditTickets(ctx, repo, a, existingTitles, &rep, &sessionArtifacts)
			}
			saved, err := e.Store.UpsertWorkstreamAudit(ctx, a)
			if err == nil {
				rep.Audits = append(rep.Audits, saved)
				appAudits = append(appAudits, saved)
				sessionLines = append(sessionLines, fmt.Sprintf("- %s / apps/%s: overall=%d (perf=%d · sec=%d · cost=%d · goals=%d) — %d gap(s)",
					repo.Name, obj.AppName, saved.OverallScore, saved.PerformanceScore, saved.SecurityAuthScore, saved.CostBillingScore, saved.GoalAlignmentScore, len(saved.Findings)))
			}
		}

		// Compute or evaluate Repo-level rollup scorecard (app_name = "").
		repoAudit := evaluateScopeAudit(repo, nil, allPRs, allIncidents, allIssues, allSubsProtected, now)
		if len(appAudits) > 0 {
			var sumPerf, sumSec, sumCost, sumGoal int
			for _, aa := range appAudits {
				sumPerf += aa.PerformanceScore
				sumSec += aa.SecurityAuthScore
				sumCost += aa.CostBillingScore
				sumGoal += aa.GoalAlignmentScore
			}
			n := len(appAudits)
			repoAudit.PerformanceScore = (repoAudit.PerformanceScore + sumPerf/n) / 2
			repoAudit.SecurityAuthScore = (repoAudit.SecurityAuthScore + sumSec/n) / 2
			repoAudit.CostBillingScore = (repoAudit.CostBillingScore + sumCost/n) / 2
			repoAudit.GoalAlignmentScore = sumGoal / n
			repoAudit.OverallScore = weightedOverallScore(repoAudit)
		}
		if createBacklogTickets && len(appAudits) == 0 {
			repoAudit = e.maybeCreateAuditTickets(ctx, repo, repoAudit, existingTitles, &rep, &sessionArtifacts)
		}
		if savedRepo, err := e.Store.UpsertWorkstreamAudit(ctx, repoAudit); err == nil {
			rep.Audits = append(rep.Audits, savedRepo)
			sessionLines = append(sessionLines, fmt.Sprintf("- %s (repo rollup): overall=%d (perf=%d · sec=%d · cost=%d · goals=%d)",
				repo.Name, savedRepo.OverallScore, savedRepo.PerformanceScore, savedRepo.SecurityAuthScore, savedRepo.CostBillingScore, savedRepo.GoalAlignmentScore))
		}
	}

	// Record or update today's rolling Automation Context Session so repeated runs don't spam duplicate cards!
	if len(rep.Audits) > 0 {
		targetRepo := repoFilter
		if targetRepo == "" {
			targetRepo = rep.Audits[0].RepoName
		}
		summary := fmt.Sprintf("Scored %d product & repo workspace(s) across Performance, Security, Cost, and Goals", len(rep.Audits))
		if len(rep.TicketsCreated) > 0 {
			summary += fmt.Sprintf(" · opened %d backlog ticket(s)", len(rep.TicketsCreated))
		}
		dayKey := now
		if len(dayKey) >= 10 {
			dayKey = dayKey[:10]
		}
		rollingID := "asess_audit_" + dayKey
		if repoFilter != "" {
			rollingID += "_" + strings.ReplaceAll(strings.ToLower(repoFilter), "/", "_")
		}
		var transcript []store.AutomationSessionEntry
		startedAt := now
		if existing, gErr := e.Store.GetAutomationSession(ctx, rollingID); gErr == nil {
			transcript = existing.Transcript
			if len(transcript) >= 5 {
				transcript = transcript[len(transcript)-4:]
			}
			if existing.StartedAt != "" {
				startedAt = existing.StartedAt
			}
			for _, art := range existing.DeliveryArtifacts {
				sessionArtifacts = store.AppendSessionArtifact(sessionArtifacts, art)
			}
		}
		transcript = append(transcript, store.AutomationSessionEntry{
			TS:      now,
			Stage:   "adversarial_review",
			Actor:   "darkfactory-auditor",
			Summary: summary,
			Detail:  strings.Join(sessionLines, "\n"),
		})
		sess, err := e.Store.UpsertAutomationSession(ctx, store.AutomationSession{
			ID:                rollingID,
			Kind:              "pillar_audit",
			RepoName:          targetRepo,
			Title:             "Portfolio Health Audit · Perf · Security · Cost · Goals",
			TriggerSource:     "pillar_audit",
			Runner:            "darkfactory-auditor",
			ContextPrompt:     "Periodic 4-pillar product review evaluating Performance, Security & Auth, Cost & Billing, and Goal-Gap opportunities across connected products.",
			Transcript:        transcript,
			DeliveryStatus:    "awaiting_review",
			DeliverySummary:   summary,
			DeliveryArtifacts: sessionArtifacts,
			ReviewState:       "pending",
			StartedAt:         startedAt,
			CompletedAt:       now,
		})
		if err == nil {
			rep.SessionID = sess.ID
		}
	}

	return rep, nil
}

// PromoteAuditFinding turns a concrete Performance, Security & Auth, Cost & Billing, or Goal-Gap finding
// into a tracked GitHub issue (`needs-human` or `ai-ready`) and, when `aiReady` is true, immediately
// queues a scoped `WorkerJob` and opens a reviewable Automation Context Session.
func (e *Engine) PromoteAuditFinding(ctx context.Context, repoName, appName, findingID string, aiReady bool, actor string) (store.AuditFinding, *store.WorkerJob, *store.AutomationSession, error) {
	if e.Store == nil {
		return store.AuditFinding{}, nil, nil, fmt.Errorf("store unavailable")
	}
	repoName = strings.TrimSpace(repoName)
	appName = strings.TrimSpace(appName)
	findingID = strings.TrimSpace(findingID)
	if repoName == "" || findingID == "" {
		return store.AuditFinding{}, nil, nil, fmt.Errorf("repo_name and finding_id are required")
	}

	audits, err := e.Store.ListWorkstreamAudits(ctx, repoName)
	if err != nil {
		return store.AuditFinding{}, nil, nil, err
	}
	var targetAudit *store.WorkstreamAudit
	findingIdx := -1
	for i := range audits {
		if audits[i].AppName == appName {
			for j := range audits[i].Findings {
				if audits[i].Findings[j].ID == findingID {
					targetAudit = &audits[i]
					findingIdx = j
					break
				}
			}
		}
		if targetAudit != nil {
			break
		}
	}
	if targetAudit == nil || findingIdx < 0 {
		return store.AuditFinding{}, nil, nil, fmt.Errorf("audit finding %q not found for %s (%s)", findingID, repoName, nonEmpty(appName, "repo"))
	}

	f := &targetAudit.Findings[findingIdx]
	title := f.RecommendedTicketTitle
	if title == "" {
		title = fmt.Sprintf("[%s][%s] %s", nonEmpty(appName, "platform"), f.Pillar, f.Title)
	}
	stateLabel := LabelNeedsHuman
	if aiReady {
		stateLabel = LabelAIReady
	}
	labels := []string{stateLabel, "workstream:" + nonEmpty(f.Workstream, "platform"), "pillar:" + f.Pillar}
	if appName != "" {
		labels = append(labels, "app:"+appName)
	}
	body := fmt.Sprintf("## Pillar Audit Backlog Ticket (`%s`)\n\n- **Repository:** `%s`\n- **App Workspace:** `%s`\n- **Severity:** `%s`\n- **Scope Paths:** `%s`\n- **Promoted By:** `%s`\n\n### Finding\n%s\n",
		f.Pillar, repoName, nonEmpty(appName, "repo-root"), f.Severity, strings.Join(f.ScopePaths, "`, `"), nonEmpty(actor, "operator"), f.Detail)

	if f.GitHubIssueNumber == 0 && strings.Contains(repoName, "/") && !strings.HasPrefix(repoName, "org/") {
		num, url, cErr := e.gh().CreateIssue(ctx, repoName, title, body, labels)
		if cErr != nil {
			return *f, nil, nil, cErr
		}
		f.TicketCreated = true
		f.GitHubIssueNumber = num
		f.GitHubIssueURL = url
	} else if aiReady && f.GitHubIssueNumber > 0 {
		_ = e.gh().EditIssueLabels(ctx, repoName, f.GitHubIssueNumber, []string{LabelAIReady}, []string{LabelNeedsHuman})
	}

	repoID := ""
	if reg, rErr := e.Store.GetRepoByName(ctx, repoName); rErr == nil {
		repoID = reg.ID
	}
	if f.GitHubIssueNumber > 0 {
		_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
			RepoID:       repoID,
			RepoName:     repoName,
			Source:       "github",
			GitHubNumber: f.GitHubIssueNumber,
			Title:        title,
			BodyMarkdown: body,
			HTMLURL:      f.GitHubIssueURL,
			State:        "open",
			Priority:     1,
			Labels:       labels,
		})
	}
	_, _ = e.Store.UpsertWorkstreamAudit(ctx, *targetAudit)

	if !aiReady {
		return *f, nil, nil, nil
	}

	scopePaths := make([]string, 0, len(f.ScopePaths))
	for _, p := range f.ScopePaths {
		if strings.Contains(p, ":") {
			scopePaths = append(scopePaths, p)
		} else {
			scopePaths = append(scopePaths, repoName+":"+p)
		}
	}
	if len(scopePaths) == 0 {
		if appName != "" {
			scopePaths = []string{fmt.Sprintf("%s:apps/%s/**", repoName, appName)}
		} else {
			scopePaths = []string{repoName + ":**"}
		}
	}
	objSnap := ""
	prompt := body
	if appName != "" {
		if obj, oErr := e.Store.GetAppObjective(ctx, repoName, appName); oErr == nil {
			objSnap = FormatObjectiveContext(obj)
			prompt = objSnap + "\n---\n" + body
		}
	}

	job, err := e.Store.EnqueueWorkerJob(ctx, store.WorkerJob{
		RepoName:          repoName,
		GitHubIssueNumber: f.GitHubIssueNumber,
		AppName:           appName,
		Workstream:        nonEmpty(f.Workstream, "platform"),
		Title:             title,
		Prompt:            prompt,
		ScopePaths:        scopePaths,
		Status:            "queued",
	})
	if err != nil {
		return *f, nil, nil, err
	}
	now := store.NowUTC()
	var artifacts []store.DeliveryArtifact
	if f.GitHubIssueURL != "" {
		artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
			Kind:  "issue",
			Label: fmt.Sprintf("%s#%d", repoName, f.GitHubIssueNumber),
			URL:   f.GitHubIssueURL,
			Ref:   f.Pillar,
		})
	}
	sess, _ := e.Store.UpsertAutomationSession(ctx, store.AutomationSession{
		Kind:              "worker_job",
		RepoName:          repoName,
		AppName:           appName,
		Title:             title,
		TriggerSource:     "pillar_audit",
		JobID:             job.ID,
		IssueNumber:       f.GitHubIssueNumber,
		IssueURL:          f.GitHubIssueURL,
		ContextPrompt:     prompt,
		ObjectiveSnapshot: objSnap,
		Transcript: []store.AutomationSessionEntry{
			{
				TS:      now,
				Stage:   "context_seeded",
				Actor:   nonEmpty(actor, "operator"),
				Summary: fmt.Sprintf("Promoted %s audit gap -> ai-ready (job %s)", f.Pillar, job.ID),
				Detail:  f.Detail,
			},
		},
		DeliveryStatus:    "in_progress",
		DeliverySummary:   fmt.Sprintf("Queued %s fix (%s) for autonomous GitHub PR delivery.", f.Pillar, job.ID),
		DeliveryArtifacts: artifacts,
		ReviewState:       "pending",
		StartedAt:         now,
	})
	return *f, &job, &sess, nil
}

func (e *Engine) maybeCreateAuditTickets(
	ctx context.Context,
	repo store.RegisteredRepo,
	a store.WorkstreamAudit,
	existingTitles map[string]bool,
	rep *AuditRunReport,
	artifacts *[]store.DeliveryArtifact,
) store.WorkstreamAudit {
	createdForScope := 0
	for i := range a.Findings {
		f := &a.Findings[i]
		if createdForScope >= 2 || (f.Severity != "high" && f.Severity != "critical" && f.Severity != "medium") {
			continue
		}
		title := f.RecommendedTicketTitle
		if title == "" {
			title = fmt.Sprintf("[%s][%s] %s", nonEmpty(a.AppName, "platform"), f.Pillar, f.Title)
		}
		if existingTitles[strings.ToLower(strings.TrimSpace(title))] {
			continue
		}
		labels := []string{LabelNeedsHuman, "workstream:" + nonEmpty(f.Workstream, "platform"), "pillar:" + f.Pillar}
		if a.AppName != "" {
			labels = append(labels, "app:"+a.AppName)
		}
		body := fmt.Sprintf("## Automated Pillar Audit Finding (`%s`)\n\n- **Repository:** `%s`\n- **App Workspace:** `%s`\n- **Severity:** `%s`\n- **Scope Paths:** `%s`\n\n### Finding\n%s\n\n> Generated by darkfactory periodic auditor. Approve to `ai-ready` to dispatch an autonomous worker PR.",
			f.Pillar, repo.Name, nonEmpty(a.AppName, "repo-root"), f.Severity, strings.Join(f.ScopePaths, "`, `"), f.Detail)
		num, url, err := e.gh().CreateIssue(ctx, repo.Name, title, body, labels)
		if err != nil {
			continue
		}
		f.TicketCreated = true
		f.GitHubIssueNumber = num
		f.GitHubIssueURL = url
		existingTitles[strings.ToLower(strings.TrimSpace(title))] = true
		createdForScope++
		rep.TicketsCreated = append(rep.TicketsCreated, fmt.Sprintf("%s#%d", repo.Name, num))
		*artifacts = store.AppendSessionArtifact(*artifacts, store.DeliveryArtifact{
			Kind:  "issue",
			Label: fmt.Sprintf("%s#%d", repo.Name, num),
			URL:   url,
			Ref:   f.Pillar,
		})
		_ = e.Store.UpsertProjectIssue(ctx, &store.ProjectIssue{
			RepoID:       repo.ID,
			RepoName:     repo.Name,
			Source:       "github",
			GitHubNumber: num,
			Title:        title,
			BodyMarkdown: body,
			HTMLURL:      url,
			State:        "open",
			Priority:     1,
			Labels:       labels,
		})
	}
	return a
}

func evaluateScopeAudit(
	repo store.RegisteredRepo,
	obj *store.AppObjective,
	allPRs []store.PRReview,
	allIncidents []store.SREIncident,
	allIssues []store.ProjectIssue,
	allSubsProtected bool,
	now string,
) store.WorkstreamAudit {
	appName := ""
	scopeRoot := repo.LocalPath
	scopeGlobs := []string{"**"}
	if obj != nil {
		appName = obj.AppName
		if repo.LocalPath != "" && strings.HasPrefix(obj.ManifestPath, "apps/") {
			scopeRoot = filepath.Join(repo.LocalPath, "apps", obj.AppName)
			scopeGlobs = []string{"apps/" + obj.AppName + "/**"}
		}
	}

	findings := []store.AuditFinding{}
	addFinding := func(pillar, sev, workstream, title, detail string) {
		prefix := appName
		if prefix == "" {
			prefix = "repo"
		}
		findings = append(findings, store.AuditFinding{
			ID:                     fmt.Sprintf("%s-%s-%d", pillar, prefix, len(findings)+1),
			Pillar:                 pillar,
			Severity:               sev,
			Title:                  title,
			Detail:                 detail,
			Workstream:             workstream,
			RecommendedTicketTitle: fmt.Sprintf("[%s][%s] %s", prefix, pillar, title),
			ScopePaths:             scopeGlobs,
		})
	}

	// Count open incidents, failing/open security PRs, and open tickets scoped to this repo/app.
	openIncidents := 0
	openDepOrSecPRs := 0
	failingPRs := 0
	openTickets := 0
	for _, inc := range allIncidents {
		if inc.Status != "resolved" && inc.RepoName == repo.Name && (appName == "" || inc.AppName == appName) {
			openIncidents++
		}
	}
	for _, pr := range allPRs {
		if (pr.State == "escalated_human" || pr.State == "pending_review") && pr.RepoName == repo.Name && (appName == "" || pr.AppName == appName || pathsTouchApp(pr.TouchedPaths, appName)) {
			if pr.CIStatus == "failing" {
				failingPRs++
			}
			lowTitle := strings.ToLower(pr.Title)
			if strings.Contains(lowTitle, "bump") || strings.Contains(lowTitle, "security") || strings.Contains(lowTitle, "auth") || pr.EffectiveRisk == "high" {
				openDepOrSecPRs++
			}
		}
	}
	for _, iss := range allIssues {
		if iss.State == "open" && iss.RepoName == repo.Name {
			if appName == "" || hasLabel(iss.Labels, "app:"+appName) || strings.HasPrefix(strings.ToLower(iss.Title), "["+strings.ToLower(appName)+"]") {
				openTickets++
			}
		}
	}

	// 1. PERFORMANCE PILLAR (0-100)
	perf := 82
	var perfReasons []string
	if obj != nil {
		if obj.SLO.P95LatencyMs > 0 && obj.SLO.P95LatencyMs <= 500 {
			perf += 8
			perfReasons = append(perfReasons, fmt.Sprintf("p95 SLO ≤%dms", obj.SLO.P95LatencyMs))
		} else if obj.SLO.P95LatencyMs == 0 {
			perf -= 14
			addFinding("performance", "medium", "sre", "Define p95 latency SLO guardrail in objective.yaml",
				"No p95 latency SLO target is declared; add slo_guardrails.p95_latency_ms so regression alerts fire automatically.")
		}
		if obj.Observability.HealthURL != "" {
			perf += 4
		} else {
			perf -= 6
			addFinding("performance", "low", "sre", "Add live health_url telemetry probe",
				"No health_url configured in objective.yaml; add a health endpoint for continuous latency & availability tracking.")
		}
	}
	if hasTestsInDir(scopeRoot) {
		perf += 6
		perfReasons = append(perfReasons, "test suite present")
	} else if scopeRoot != "" {
		perf -= 14
		addFinding("performance", "medium", "platform", "Add automated test & latency regression checks",
			fmt.Sprintf("No *_test.go or *.test.ts(x) files found directly under %s.", nonEmpty(appName, "repo")))
	}
	if failingPRs > 0 {
		perf -= failingPRs * 10
		addFinding("performance", "high", "platform", fmt.Sprintf("Resolve %d failing CI PR check(s)", failingPRs),
			"Open pull request(s) currently have failing CI checks blocking clean delivery.")
	}
	if openIncidents > 0 {
		perf -= openIncidents * 15
		addFinding("performance", "high", "sre", fmt.Sprintf("Mitigate %d active SRE reliability incident(s)", openIncidents),
			"Unresolved production/staging SRE incidents are degrading SLO reliability.")
	}
	perf = clampScore(perf)

	// 2. SECURITY & AUTH PILLAR (0-100)
	sec := 78
	var secReasons []string
	if repo.LocalPath != "" {
		if fileExists(filepath.Join(repo.LocalPath, "AGENTS.md")) {
			sec += 6
			secReasons = append(secReasons, "AGENTS.md guardrails")
		}
		if fileExists(filepath.Join(repo.LocalPath, ".gitignore")) {
			sec += 4
		} else {
			sec -= 10
			addFinding("security_auth", "high", "platform", "Add .gitignore secret & env hygiene rules",
				"Repository is missing a root .gitignore; add rules excluding .env, *.tfvars, *.tfstate, and credential files.")
		}
		if hasSecurityWorkflow(repo.LocalPath) {
			sec += 8
			secReasons = append(secReasons, "CI checks active")
		} else {
			sec -= 8
			addFinding("security_auth", "medium", "platform", "Add automated CI secret & auth hygiene workflow",
				"No GitHub Actions workflow with secret/security checks detected under .github/workflows.")
		}
		if hasAuthSurface(scopeRoot, repo.LocalPath) {
			sec += 4
			secReasons = append(secReasons, "auth layer present")
		}
	}
	if obj != nil && len(obj.RiskOverrides.ExtraSensitivePaths) > 0 {
		sec += 4
		secReasons = append(secReasons, "sensitive-path locks")
	} else if obj != nil {
		sec -= 6
		addFinding("security_auth", "medium", "platform", "Declare auth & billing sensitive paths in objective.yaml",
			"Configure risk_overrides.extra_sensitive_paths so auth, IAM, and payment edits always enforce human review.")
	}
	if openDepOrSecPRs > 0 {
		sec -= min(openDepOrSecPRs*8, 24)
		addFinding("security_auth", "medium", "platform", fmt.Sprintf("Review & merge %d pending dependency/high-risk PR(s)", openDepOrSecPRs),
			"Pending dependency updates or high-risk PRs are open; run security/auth verification and land or close them.")
	}
	sec = clampScore(sec)

	// 3. COST & BILLING PILLAR (0-100)
	cost := 80
	var costReasons []string
	if allSubsProtected {
		cost += 8
		costReasons = append(costReasons, "BYOS API-key scrubbing on")
	} else {
		cost -= 15
		addFinding("cost_billing", "high", "platform", "Enable API-key scrubbing on subscription agent harnesses",
			"An enabled subscription harness has strip_api_keys disabled, risking accidental pay-as-you-go API charges.")
	}
	if obj != nil {
		if obj.SLO.MonthlySpendCapUSD > 0 {
			cost += 10
			costReasons = append(costReasons, fmt.Sprintf("cap $%.0f/mo", obj.SLO.MonthlySpendCapUSD))
		} else {
			cost -= 15
			addFinding("cost_billing", "medium", "platform", "Set monthly_spend_cap_usd budget guardrail",
				"Add slo_guardrails.monthly_spend_cap_usd in objective.yaml to bound cloud & LLM spend per app.")
		}
	}
	if repo.LocalPath != "" && hasTerraformOrInfra(repo.LocalPath) {
		cost += 2
		costReasons = append(costReasons, "IaC tracked")
	}
	cost = clampScore(cost)

	// 4. GOAL ALIGNMENT & BACKLOG HEALTH (0-100)
	goal := 75
	var goalReasons []string
	if obj != nil {
		goal = clampScore(100 - obj.GapScore)
		metricLabel := humanizeAuditMetric(nonEmpty(obj.NorthStarMetric, "North Star"))
		curFmt := formatAuditMetricVal(obj.NorthStarCurrent, obj.NorthStarUnit)
		tgtFmt := formatAuditMetricVal(obj.NorthStarTarget, obj.NorthStarUnit)
		if obj.NorthStarMetric != "" {
			goalReasons = append(goalReasons, fmt.Sprintf("%s %s / %s", metricLabel, curFmt, tgtFmt))
		}
		if obj.GapScore >= 40 {
			addFinding("backlog_gap", "high", "growth",
				fmt.Sprintf("Close %s goal gap (%s -> %s)", metricLabel, curFmt, tgtFmt),
				fmt.Sprintf("Move %s from %s toward %s (%d%% achieved).", metricLabel, curFmt, tgtFmt, clampScore(100-obj.GapScore)))
		}
	} else {
		if openTickets > 0 {
			goalReasons = append(goalReasons, fmt.Sprintf("%d tracked ticket(s)", openTickets))
		} else {
			goalReasons = append(goalReasons, "clean backlog")
		}
	}

	audit := store.WorkstreamAudit{
		RepoName:             repo.Name,
		AppName:              appName,
		PerformanceScore:     perf,
		PerformanceSummary:   joinOrDefault(perfReasons, "baseline perf checks"),
		SecurityAuthScore:    sec,
		SecurityAuthSummary:  joinOrDefault(secReasons, "baseline auth/security checks"),
		CostBillingScore:     cost,
		CostBillingSummary:   joinOrDefault(costReasons, "baseline cost guardrails"),
		GoalAlignmentScore:   goal,
		GoalAlignmentSummary: joinOrDefault(goalReasons, "aligned with repo goals"),
		Findings:             findings,
		AuditedAt:            now,
	}
	audit.OverallScore = weightedOverallScore(audit)
	return audit
}

func weightedOverallScore(a store.WorkstreamAudit) int {
	return clampScore((a.PerformanceScore*25 + a.SecurityAuthScore*30 + a.CostBillingScore*20 + a.GoalAlignmentScore*25) / 100)
}

func clampScore(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func joinOrDefault(items []string, fallback string) string {
	if len(items) == 0 {
		return fallback
	}
	return strings.Join(items, " · ")
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func hasTestsInDir(dir string) bool {
	if dir == "" {
		return false
	}
	found := false
	visited := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || found || visited > 250 {
			return filepath.SkipDir
		}
		if d.IsDir() {
			name := d.Name()
			if name == "node_modules" || name == ".git" || name == "dist" || name == ".next" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		visited++
		low := strings.ToLower(d.Name())
		if strings.HasSuffix(low, "_test.go") || strings.Contains(low, ".test.") || strings.Contains(low, ".spec.") || strings.HasPrefix(low, "test_") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func hasSecurityWorkflow(repoPath string) bool {
	entries, err := os.ReadDir(filepath.Join(repoPath, ".github", "workflows"))
	return err == nil && len(entries) > 0
}

func hasAuthSurface(scopeRoot, repoRoot string) bool {
	for _, base := range []string{scopeRoot, repoRoot} {
		if base == "" {
			continue
		}
		for _, rel := range []string{"internal/auth", "src/auth", "app/auth", "middleware.ts", "firestore.rules", "infra/tailscale"} {
			if fileExists(filepath.Join(base, rel)) {
				return true
			}
		}
	}
	return false
}

func hasTerraformOrInfra(repoPath string) bool {
	return fileExists(filepath.Join(repoPath, "infra")) || fileExists(filepath.Join(repoPath, "terraform")) || fileExists(filepath.Join(repoPath, "cloudbuild"))
}

func pathsTouchApp(paths []string, appName string) bool {
	prefix := "apps/" + appName + "/"
	for _, p := range paths {
		if strings.HasPrefix(strings.TrimPrefix(p, "./"), prefix) {
			return true
		}
	}
	return false
}

func humanizeAuditMetric(raw string) string {
	clean := strings.TrimSpace(raw)
	clean = strings.TrimSuffix(clean, "_pct")
	clean = strings.TrimSuffix(clean, "_usd")
	clean = strings.TrimSuffix(clean, "_ms")
	if clean == "" {
		return "North Star"
	}
	acronyms := map[string]bool{
		"d1": true, "d7": true, "d30": true, "pr": true, "prs": true, "kpi": true, "slo": true, "api": true, "ai": true,
	}
	parts := strings.FieldsFunc(clean, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range parts {
		low := strings.ToLower(w)
		if acronyms[low] {
			parts[i] = strings.ToUpper(low)
		} else if len(low) > 0 {
			parts[i] = strings.ToUpper(low[:1]) + low[1:]
		}
	}
	return strings.Join(parts, " ")
}

func formatAuditMetricVal(v float64, unit string) string {
	num := fmt.Sprintf("%.1f", v)
	num = strings.TrimSuffix(num, ".0")
	u := strings.TrimSpace(unit)
	switch u {
	case "":
		return num
	case "$", "£", "€":
		return u + num
	case "%", "ms", "s", "x":
		return num + u
	default:
		return num + " " + u
	}
}
