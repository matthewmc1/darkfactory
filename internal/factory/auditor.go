package factory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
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
	allJobs, _ := e.Store.ListWorkerJobs(ctx, "", 200)
	prevAudits, _ := e.Store.ListWorkstreamAudits(ctx, repoFilter)
	prevAuditByKey := map[string]store.WorkstreamAudit{}
	for _, pa := range prevAudits {
		prevAuditByKey[store.AuditKey(pa.RepoName, pa.AppName)] = pa
	}

	objsByRepo := map[string][]store.AppObjective{}
	for _, o := range objs {
		objsByRepo[o.RepoName] = append(objsByRepo[o.RepoName], o)
	}

	// Only check API-key scrubbing on installed primary subscription harnesses (Claude / AGY),
	// and apply this check strictly to the darkfactory control-plane repo — NEVER to external product repos!
	primarySubsProtected := true
	for _, l := range licenses {
		if !l.Enabled || l.LicenseMode != "subscription_oauth" {
			continue
		}
		if l.RunnerID != "claude-max" && l.RunnerID != "gemini-ultra" {
			continue
		}
		if !l.StripAPIKeys {
			primarySubsProtected = false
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
			a := evaluateScopeAudit(repo, &obj, allPRs, allIncidents, allIssues, primarySubsProtected, now)
			prev := prevAuditByKey[store.AuditKey(repo.Name, obj.AppName)]
			a = reconcileAuditFindingsWithLiveState(a, &prev, allIssues, allJobs, allPRs)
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
		repoAudit := evaluateScopeAudit(repo, nil, allPRs, allIncidents, allIssues, primarySubsProtected, now)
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
		prevRepo := prevAuditByKey[store.AuditKey(repo.Name, "")]
		repoAudit = reconcileAuditFindingsWithLiveState(repoAudit, &prevRepo, allIssues, allJobs, allPRs)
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
func (e *Engine) PromoteAuditFinding(ctx context.Context, repoName, appName, findingID string, aiReady bool, actor string, findingTitleFallback ...string) (store.AuditFinding, *store.WorkerJob, *store.AutomationSession, error) {
	if e.Store == nil {
		return store.AuditFinding{}, nil, nil, fmt.Errorf("store unavailable")
	}
	repoName = strings.TrimSpace(repoName)
	appName = strings.TrimSpace(appName)
	findingID = strings.TrimSpace(findingID)
	fallbackTitle := ""
	if len(findingTitleFallback) > 0 {
		fallbackTitle = strings.TrimSpace(findingTitleFallback[0])
	}
	if repoName == "" || (findingID == "" && fallbackTitle == "") {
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
				if findingID != "" && audits[i].Findings[j].ID == findingID {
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
	// Fallback match by title if a background audit refreshed positional IDs since the UI loaded.
	if targetAudit == nil && fallbackTitle != "" {
		for i := range audits {
			if audits[i].AppName == appName {
				for j := range audits[i].Findings {
					if strings.EqualFold(strings.TrimSpace(audits[i].Findings[j].Title), fallbackTitle) ||
						strings.EqualFold(strings.TrimSpace(audits[i].Findings[j].RecommendedTicketTitle), fallbackTitle) {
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
	}
	if targetAudit == nil || findingIdx < 0 {
		return store.AuditFinding{}, nil, nil, fmt.Errorf("audit finding %q not found for %s (%s) — click Refresh Health and retry", nonEmpty(findingID, fallbackTitle), repoName, nonEmpty(appName, "repo"))
	}

	f := &targetAudit.Findings[findingIdx]
	title := f.RecommendedTicketTitle
	if title == "" {
		title = fmt.Sprintf("[%s][%s] %s", nonEmpty(appName, "platform"), f.Pillar, f.Title)
	}
	var matchedObj *store.AppObjective
	if appName != "" {
		if obj, oErr := e.Store.GetAppObjective(ctx, repoName, appName); oErr == nil {
			matchedObj = &obj
		}
	}
	isMonorepoApp := appName != "" && (matchedObj == nil || strings.HasPrefix(matchedObj.ManifestPath, "apps/"))

	stateLabel := LabelNeedsHuman
	if aiReady {
		stateLabel = LabelAIReady
	}
	labels := []string{stateLabel, "workstream:" + nonEmpty(f.Workstream, "platform"), "pillar:" + f.Pillar}
	if isMonorepoApp {
		labels = append(labels, "app:"+appName)
	}
	body := formatAuditFindingIssueBody(repoName, appName, *f, actor)

	// Re-link any existing open GitHub issue with the exact same title so we never duplicate issues.
	if f.GitHubIssueNumber == 0 {
		if existingIssues, iErr := e.Store.ListProjectIssues(ctx, repoName); iErr == nil {
			for _, iss := range existingIssues {
				if iss.State == "open" && iss.GitHubNumber > 0 && strings.EqualFold(strings.TrimSpace(iss.Title), strings.TrimSpace(title)) {
					f.TicketCreated = true
					f.GitHubIssueNumber = iss.GitHubNumber
					f.GitHubIssueURL = iss.HTMLURL
					break
				}
			}
		}
	}

	if f.GitHubIssueNumber == 0 && strings.Contains(repoName, "/") && !strings.HasPrefix(repoName, "org/") {
		num, url, cErr := e.gh().CreateIssue(ctx, repoName, title, body, labels)
		if cErr != nil {
			return *f, nil, nil, cErr
		}
		f.TicketCreated = true
		f.GitHubIssueNumber = num
		f.GitHubIssueURL = url
	} else if aiReady && f.GitHubIssueNumber > 0 {
		if lErr := e.gh().EditIssueLabels(ctx, repoName, f.GitHubIssueNumber, []string{LabelAIReady}, []string{LabelNeedsHuman}); lErr != nil {
			return *f, nil, nil, lErr
		}
	}
	if f.GitHubIssueNumber > 0 || f.TicketCreated {
		f.TicketCreated = true
		if aiReady {
			f.WorkflowState = "ai_ready"
		} else if f.WorkflowState == "" || f.WorkflowState == "open" {
			f.WorkflowState = "needs_human"
		}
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
		if cfg, cErr := e.Store.GetFactoryLoopConfig(ctx); cErr == nil && f.GitHubIssueURL != "" {
			_ = e.gh().MirrorToProjectV2(ctx, cfg.GitHubProjectOwner, cfg.GitHubProjectNumber, f.GitHubIssueURL)
		}
	}

	if !aiReady {
		_, _ = e.Store.UpsertWorkstreamAudit(ctx, *targetAudit)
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
		if isMonorepoApp {
			scopePaths = []string{fmt.Sprintf("%s:apps/%s/**", repoName, appName)}
		} else {
			scopePaths = []string{repoName + ":**"}
		}
	}
	objSnap := ""
	prompt := body
	if matchedObj != nil {
		objSnap = FormatObjectiveContext(*matchedObj)
		prompt = objSnap + "\n---\n" + body
	}

	taskID := ""
	if f.GitHubIssueNumber > 0 {
		taskID = fmt.Sprintf("GH-%d", f.GitHubIssueNumber)
		if e.Tasks != nil {
			if _, tErr := e.Tasks.GetTask(ctx, taskID); tErr != nil {
				_, _ = e.Tasks.CreateTask(ctx, tasks.Caller{UID: e.OwnerUID, Login: nonEmpty(actor, "operator")}, tasks.CreateTaskReq{
					ID:                taskID,
					Repo:              repoName,
					Title:             title,
					SpecMarkdown:      prompt,
					Priority:          1,
					Labels:            labels,
					ScopePaths:        scopePaths,
					GitHubIssueNumber: f.GitHubIssueNumber,
					GitHubIssueURL:    f.GitHubIssueURL,
				})
			}
		}
	}

	// Idempotent pickup: reuse any already-queued/running job for this exact issue instead of duplicating.
	var job store.WorkerJob
	existingJobs, _ := e.Store.ListWorkerJobs(ctx, "", 120)
	for _, ej := range existingJobs {
		if ej.RepoName != repoName {
			continue
		}
		if ej.Status != "queued" && ej.Status != "leased" && ej.Status != "running" {
			continue
		}
		if (f.GitHubIssueNumber > 0 && ej.GitHubIssueNumber == f.GitHubIssueNumber) ||
			strings.EqualFold(strings.TrimSpace(ej.Title), strings.TrimSpace(title)) {
			job = ej
			break
		}
	}
	if job.ID == "" {
		var enqErr error
		job, enqErr = e.Store.EnqueueWorkerJob(ctx, store.WorkerJob{
			RepoName:          repoName,
			TaskID:            taskID,
			GitHubIssueNumber: f.GitHubIssueNumber,
			AppName:           appName,
			Workstream:        nonEmpty(f.Workstream, "platform"),
			Title:             title,
			Prompt:            prompt,
			ScopePaths:        scopePaths,
			Status:            "queued",
		})
		if enqErr != nil {
			return *f, nil, nil, enqErr
		}
		_, _ = e.Store.RecordWatchdogEvent(ctx, store.WatchdogEvent{
			Kind:     "factory_audit_promoted",
			Severity: "info",
			Repo:     repoName,
			Summary:  fmt.Sprintf("Promoted %s %s recommendation -> ai-ready (GH #%d, job %s): %s", nonEmpty(appName, repoName), f.Pillar, f.GitHubIssueNumber, job.ID, f.Title),
		})
	}
	f.WorkerJobID = job.ID
	if job.Status == "running" || job.Status == "leased" {
		f.WorkflowState = "building"
	} else {
		f.WorkflowState = "ai_ready"
	}
	_, _ = e.Store.UpsertWorkstreamAudit(ctx, *targetAudit)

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
				Summary: fmt.Sprintf("Promoted %s audit recommendation -> ai-ready (job %s)", f.Pillar, job.ID),
				Detail:  nonEmpty(f.Recommendation, f.Detail),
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

func formatAuditFindingIssueBody(repoName, appName string, f store.AuditFinding, actor string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Actionable %s Audit Recommendation\n\n", humanizePillarName(f.Pillar))
	fmt.Fprintf(&b, "- **Repository:** `%s`\n", repoName)
	fmt.Fprintf(&b, "- **Product Workspace:** `%s`\n", nonEmpty(appName, "repo-root"))
	fmt.Fprintf(&b, "- **Severity:** `%s`\n", f.Severity)
	fmt.Fprintf(&b, "- **Workstream:** `%s`\n", nonEmpty(f.Workstream, "platform"))
	if len(f.ScopePaths) > 0 {
		fmt.Fprintf(&b, "- **Scope Paths:** `%s`\n", strings.Join(f.ScopePaths, "`, `"))
	}
	if actor != "" {
		fmt.Fprintf(&b, "- **Created By:** `%s`\n", actor)
	}
	b.WriteString("\n### Summary\n")
	b.WriteString(f.Detail + "\n")
	if f.Evidence != "" {
		b.WriteString("\n### Observed Evidence\n")
		b.WriteString(f.Evidence + "\n")
	}
	if f.Recommendation != "" {
		b.WriteString("\n### Recommended Fix\n")
		b.WriteString(f.Recommendation + "\n")
	}
	if f.ExpectedImpact != "" {
		b.WriteString("\n### Expected Impact\n")
		b.WriteString(f.ExpectedImpact + "\n")
	}
	if len(f.ActionSteps) > 0 {
		b.WriteString("\n### Implementation Checklist\n")
		for _, step := range f.ActionSteps {
			fmt.Fprintf(&b, "- [ ] %s\n", step)
		}
	}
	b.WriteString("\n> Generated by darkfactory Product Audit Review. Label `ai-ready` (or click **Pick Up Now** in darkfactory) to dispatch an autonomous worker PR inside the declared scope paths.\n")
	return b.String()
}

func humanizePillarName(p string) string {
	switch p {
	case "performance":
		return "Performance"
	case "security_auth":
		return "Security & Auth"
	case "cost_billing":
		return "Cost & Billing"
	case "backlog_gap":
		return "Goal Alignment"
	default:
		return p
	}
}

func reconcileAuditFindingsWithLiveState(
	a store.WorkstreamAudit,
	prev *store.WorkstreamAudit,
	allIssues []store.ProjectIssue,
	allJobs []store.WorkerJob,
	allPRs []store.PRReview,
) store.WorkstreamAudit {
	prevByTitle := map[string]store.AuditFinding{}
	prevByID := map[string]store.AuditFinding{}
	if prev != nil {
		for _, pf := range prev.Findings {
			prevByID[pf.ID] = pf
			if pf.RecommendedTicketTitle != "" {
				prevByTitle[strings.ToLower(strings.TrimSpace(pf.RecommendedTicketTitle))] = pf
			}
			prevByTitle[strings.ToLower(strings.TrimSpace(pf.Title))] = pf
		}
	}

	issueByNum := map[int]store.ProjectIssue{}
	issueByTitle := map[string]store.ProjectIssue{}
	for _, iss := range allIssues {
		if iss.RepoName != a.RepoName {
			continue
		}
		if iss.GitHubNumber > 0 {
			issueByNum[iss.GitHubNumber] = iss
		}
		issueByTitle[strings.ToLower(strings.TrimSpace(iss.Title))] = iss
	}

	jobByIssue := map[int]store.WorkerJob{}
	jobByTitle := map[string]store.WorkerJob{}
	jobRank := func(s string) int {
		switch s {
		case "running":
			return 5
		case "leased":
			return 4
		case "queued":
			return 3
		case "completed":
			return 2
		default:
			return 1
		}
	}
	for _, j := range allJobs {
		if j.RepoName != a.RepoName {
			continue
		}
		if j.GitHubIssueNumber > 0 {
			if cur, ok := jobByIssue[j.GitHubIssueNumber]; !ok || jobRank(j.Status) >= jobRank(cur.Status) {
				jobByIssue[j.GitHubIssueNumber] = j
			}
		}
		tk := strings.ToLower(strings.TrimSpace(j.Title))
		if cur, ok := jobByTitle[tk]; !ok || jobRank(j.Status) >= jobRank(cur.Status) {
			jobByTitle[tk] = j
		}
	}

	mergedIssueNums := map[int]bool{}
	for _, pr := range allPRs {
		if pr.RepoName == a.RepoName && (pr.State == "auto_merged" || pr.State == "approved_merged") && pr.IssueNumber > 0 {
			mergedIssueNums[pr.IssueNumber] = true
		}
	}

	for i := range a.Findings {
		f := &a.Findings[i]
		if f.WorkflowState == "" {
			f.WorkflowState = "open"
		}
		recKey := strings.ToLower(strings.TrimSpace(f.RecommendedTicketTitle))
		titleKey := strings.ToLower(strings.TrimSpace(f.Title))

		// Preserve earlier linked issue / worker job from previous audit snapshot.
		if pf, ok := prevByTitle[recKey]; ok {
			if pf.GitHubIssueNumber > 0 {
				f.TicketCreated = true
				f.GitHubIssueNumber = pf.GitHubIssueNumber
				f.GitHubIssueURL = pf.GitHubIssueURL
			}
			if pf.WorkerJobID != "" {
				f.WorkerJobID = pf.WorkerJobID
			}
		} else if pf, ok := prevByTitle[titleKey]; ok {
			if pf.GitHubIssueNumber > 0 {
				f.TicketCreated = true
				f.GitHubIssueNumber = pf.GitHubIssueNumber
				f.GitHubIssueURL = pf.GitHubIssueURL
			}
			if pf.WorkerJobID != "" {
				f.WorkerJobID = pf.WorkerJobID
			}
		} else if pf, ok := prevByID[f.ID]; ok && strings.EqualFold(pf.Title, f.Title) {
			if pf.GitHubIssueNumber > 0 {
				f.TicketCreated = true
				f.GitHubIssueNumber = pf.GitHubIssueNumber
				f.GitHubIssueURL = pf.GitHubIssueURL
			}
			if pf.WorkerJobID != "" {
				f.WorkerJobID = pf.WorkerJobID
			}
		}

		// Match live GitHub issue by number or title.
		var matchedIssue *store.ProjectIssue
		if f.GitHubIssueNumber > 0 {
			if iss, ok := issueByNum[f.GitHubIssueNumber]; ok {
				matchedIssue = &iss
			}
		}
		if matchedIssue == nil {
			if iss, ok := issueByTitle[recKey]; ok {
				matchedIssue = &iss
			} else if iss, ok := issueByTitle[titleKey]; ok {
				matchedIssue = &iss
			}
		}
		if matchedIssue != nil {
			f.TicketCreated = true
			f.GitHubIssueNumber = matchedIssue.GitHubNumber
			f.GitHubIssueURL = matchedIssue.HTMLURL
			if matchedIssue.State != "open" {
				f.WorkflowState = "delivered"
			} else if hasLabel(matchedIssue.Labels, LabelAIReady) || hasLabel(matchedIssue.Labels, "ai-in-progress") {
				f.WorkflowState = "ai_ready"
			} else {
				f.WorkflowState = "needs_human"
			}
		} else if f.GitHubIssueNumber > 0 {
			if f.WorkflowState == "open" {
				f.WorkflowState = "needs_human"
			}
		}

		// Match active/completed WorkerJob so the UI shows live Queued / Building Now state!
		var matchedJob *store.WorkerJob
		if f.GitHubIssueNumber > 0 {
			if j, ok := jobByIssue[f.GitHubIssueNumber]; ok {
				matchedJob = &j
			}
		}
		if matchedJob == nil {
			if j, ok := jobByTitle[recKey]; ok {
				matchedJob = &j
			}
		}
		if matchedJob != nil {
			f.WorkerJobID = matchedJob.ID
			switch matchedJob.Status {
			case "running", "leased":
				f.WorkflowState = "building"
			case "queued":
				f.WorkflowState = "ai_ready"
			case "completed":
				if matchedJob.PRNumber > 0 {
					f.WorkflowState = "delivered"
				}
			}
		}
		if f.GitHubIssueNumber > 0 && mergedIssueNums[f.GitHubIssueNumber] {
			f.WorkflowState = "delivered"
		}
	}
	return a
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
		body := formatAuditFindingIssueBody(repo.Name, a.AppName, *f, "darkfactory-auditor")
		num, url, err := e.gh().CreateIssue(ctx, repo.Name, title, body, labels)
		if err != nil {
			continue
		}
		f.TicketCreated = true
		f.GitHubIssueNumber = num
		f.GitHubIssueURL = url
		f.WorkflowState = "needs_human"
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
	addRichFinding := func(pillar, sev, workstream, title, detail, evidence, recommendation, expectedImpact string, steps []string) {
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
			Evidence:               evidence,
			Recommendation:         recommendation,
			ExpectedImpact:         expectedImpact,
			ActionSteps:            steps,
			Workstream:             workstream,
			RecommendedTicketTitle: fmt.Sprintf("[%s][%s] %s", prefix, pillar, title),
			ScopePaths:             scopeGlobs,
			WorkflowState:          "open",
		})
	}
	addFinding := func(pillar, sev, workstream, title, detail string) {
		addRichFinding(pillar, sev, workstream, title, detail, "", detail, "", nil)
	}

	// Count open incidents, failing/open security PRs, open drift/SRE report signals, and open tickets scoped to this repo/app.
	openIncidents := 0
	openDepOrSecPRs := 0
	failingPRs := 0
	openTickets := 0
	openDriftIssues := 0
	ciCostAlert := ""
	iamMonitorGap := false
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
		if iss.State != "open" || iss.RepoName != repo.Name {
			continue
		}
		if appName == "" || hasLabel(iss.Labels, "app:"+appName) || strings.HasPrefix(strings.ToLower(iss.Title), "["+strings.ToLower(appName)+"]") {
			openTickets++
		}
		if appName == "" {
			lowT := strings.ToLower(iss.Title)
			if strings.Contains(lowT, "terraform drift") {
				openDriftIssues++
			}
			if hasLabel(iss.Labels, "sre-report") || strings.Contains(lowT, "sre report") {
				lowBody := strings.ToLower(iss.BodyMarkdown)
				if strings.Contains(lowBody, "github actions minutes | attention") || strings.Contains(lowBody, "attention above 500") {
					ciCostAlert = fmt.Sprintf("Open SRE report #%d flags GitHub Actions runner minutes above weekly budget — optimize pr-checks matrix & caching.", iss.GitHubNumber)
				}
				if strings.Contains(lowBody, "monitoring | limited") {
					iamMonitorGap = true
				}
			}
		}
	}

	// 1. PERFORMANCE PILLAR (0-100) — grounded in real codebase bundles, perf budgets, nginx caching, SLOs, KPIs, tests & CI
	perf := 82
	var perfReasons []string
	if obj != nil {
		if obj.SLO.P95LatencyMs > 0 && obj.SLO.P95LatencyMs <= 500 {
			perf += 8
			perfReasons = append(perfReasons, fmt.Sprintf("p95 SLO ≤%dms", obj.SLO.P95LatencyMs))
		} else if obj.SLO.P95LatencyMs == 0 {
			perf -= 14
			addRichFinding(
				"performance", "medium", "sre",
				"Define p95 latency SLO guardrail in objective.yaml",
				"No p95 latency SLO target is declared for this product.",
				fmt.Sprintf("Manifest %s has slo_guardrails.p95_latency_ms = 0", nonEmpty(obj.ManifestPath, "objective.yaml")),
				"Declare an explicit p95 latency budget (e.g. 250-400ms) in objective.yaml so regression checks and SRE alerts fire before users feel slowdowns.",
				"Establishes an automated latency ceiling enforced on every PR and SRE report.",
				[]string{
					fmt.Sprintf("Add slo_guardrails.p95_latency_ms to %s.", nonEmpty(obj.ManifestPath, "objective.yaml")),
					"Wire the same p95 threshold into the product's Lighthouse/API smoke check.",
					"Verify darkfactory scans the updated SLO target cleanly.",
				},
			)
		}
		if obj.Observability.HealthURL != "" {
			perf += 4
			perfReasons = append(perfReasons, "live health probe")
		} else {
			perf -= 6
			addRichFinding(
				"performance", "low", "sre",
				"Add live health_url telemetry probe",
				"No live health endpoint URL is wired in objective.yaml for latency & availability tracking.",
				fmt.Sprintf("Manifest %s has observability.health_url unset", nonEmpty(obj.ManifestPath, "objective.yaml")),
				"Expose a lightweight /healthz endpoint (returning 200 OK with <50ms p95) and register its URL under observability.health_url.",
				"Enables continuous uptime and p95 response latency monitoring in darkfactory.",
				[]string{
					"Confirm or add a fast /healthz route with zero heavy DB/network calls.",
					fmt.Sprintf("Set observability.health_url in %s.", nonEmpty(obj.ManifestPath, "objective.yaml")),
					"Verify probe returns HTTP 200 and records latency samples.",
				},
			)
		}
		// Inspect real Performance / Reliability KPIs declared for this specific product.
		for _, k := range obj.KPIs {
			if k.Target <= 0 {
				continue
			}
			lowLabel := strings.ToLower(k.Label + " " + k.ID)
			isPerfOrRel := k.Workstream == "sre" || strings.Contains(lowLabel, "error") || strings.Contains(lowLabel, "bundle") || strings.Contains(lowLabel, "latency") || strings.Contains(lowLabel, "otel") || strings.Contains(lowLabel, "telemetry") || strings.Contains(lowLabel, "streak")
			if !isPerfOrRel {
				continue
			}
			curFmt := formatAuditMetricVal(k.Current, k.Unit)
			tgtFmt := formatAuditMetricVal(k.Target, k.Unit)
			if k.Direction == "lower_is_better" && k.Current > k.Target {
				perf -= 12
				addRichFinding(
					"performance", "high", "sre",
					fmt.Sprintf("Reduce %s (%s -> %s)", k.Label, curFmt, tgtFmt),
					fmt.Sprintf("Current %s exceeds the product's declared target (%s > %s).", k.Label, curFmt, tgtFmt),
					fmt.Sprintf("KPI %q measured at %s vs target <= %s in %s", k.ID, curFmt, tgtFmt, nonEmpty(obj.ManifestPath, "objective.yaml")),
					fmt.Sprintf("Profile the hot path driving %s, add structured error/latency instrumentation, and ship targeted fixes with regression tests until %s stays below %s.", k.Label, k.Label, tgtFmt),
					fmt.Sprintf("Brings %s within SLO target (%s -> %s) and improves product reliability.", k.Label, curFmt, tgtFmt),
					[]string{
						fmt.Sprintf("Identify the top root causes contributing to %s inside %s.", k.Label, strings.Join(scopeGlobs, ", ")),
						"Implement the fix with defensive timeouts/retries or validation guards.",
						"Add an automated regression test covering the failure/latency scenario and verify all checks pass.",
					},
				)
			} else if k.Direction != "lower_is_better" && k.Current < k.Target*0.5 {
				perf -= 8
				addRichFinding(
					"performance", "medium", nonEmpty(k.Workstream, "sre"),
					fmt.Sprintf("Deliver %s (%s -> %s)", k.Label, curFmt, tgtFmt),
					fmt.Sprintf("Reliability/observability KPI is currently at %s vs target %s.", curFmt, tgtFmt),
					fmt.Sprintf("KPI %q is at %s / %s in %s", k.ID, curFmt, tgtFmt, nonEmpty(obj.ManifestPath, "objective.yaml")),
					fmt.Sprintf("Implement the missing instrumentation or persistence layer required to complete %s with automated test coverage.", k.Label),
					fmt.Sprintf("Closes the reliability/telemetry gap (%s -> %s) so regressions are caught automatically.", curFmt, tgtFmt),
					[]string{
						fmt.Sprintf("Audit existing implementation for %s inside %s.", k.Label, strings.Join(scopeGlobs, ", ")),
						"Implement the end-to-end feature/telemetry wiring following repository conventions.",
						"Add unit/integration tests and confirm check-all passes cleanly.",
					},
				)
			}
		}
	}

	// Real codebase-level performance inspection (JS bundle weight, Lighthouse budget, nginx compression/cache, heavy images).
	if scopeRoot != "" {
		delta, reasons := inspectCodebasePerformance(scopeRoot, appName, addRichFinding)
		perf += delta
		perfReasons = append(perfReasons, reasons...)
	}

	if hasTestsInDir(scopeRoot) {
		perf += 6
		perfReasons = append(perfReasons, "test suite present")
	} else if scopeRoot != "" {
		perf -= 14
		addRichFinding(
			"performance", "medium", "platform",
			"Add automated test & latency regression checks",
			fmt.Sprintf("No *_test.go or *.test.ts(x) files found directly under %s.", nonEmpty(appName, "repo")),
			fmt.Sprintf("Scanned %s and found 0 unit/integration test files", nonEmpty(appName, "repo-root")),
			"Add unit & smoke tests covering the primary user journey and critical API/render paths so performance and correctness regressions fail in CI.",
			"Prevents silent latency and functional regressions from shipping to production.",
			[]string{
				"Add a fast unit/component test suite covering core rendering and API flows.",
				"Wire the suite into package.json / check-all.sh so every PR executes it.",
			},
		)
	}
	if failingPRs > 0 {
		perf -= failingPRs * 10
		addRichFinding(
			"performance", "high", "platform",
			fmt.Sprintf("Resolve %d failing CI PR check(s)", failingPRs),
			"Open pull request(s) currently have failing CI checks blocking clean delivery.",
			fmt.Sprintf("%d open PR(s) in %s report ci_status=failing", failingPRs, nonEmpty(appName, repo.Name)),
			"Inspect the failing CI check logs on open PRs, fix broken tests or workflow config, and re-run verification to restore green merges.",
			"Unblocks continuous delivery and eliminates repeated CI retry waste.",
			[]string{
				"Inspect failing GitHub Actions logs for open PRs in this scope.",
				"Fix the failing test, build, or workflow configuration inside scope.",
				"Verify all required CI checks report green.",
			},
		)
	}
	if openIncidents > 0 {
		perf -= openIncidents * 15
		addRichFinding(
			"performance", "high", "sre",
			fmt.Sprintf("Mitigate %d active SRE reliability incident(s)", openIncidents),
			"Unresolved production/staging SRE incidents are degrading SLO reliability.",
			fmt.Sprintf("%d open SRE incident(s) linked to %s", openIncidents, nonEmpty(appName, repo.Name)),
			"Triage the open SRE incident root cause, ship a minimal rollback or reliability fix, and add a guardrail test so it cannot recur.",
			"Restores healthy SLO compliance and clears active reliability alerts.",
			[]string{
				"Review the linked SRE incident triage notes and logs.",
				"Implement the reliability fix and verify locally.",
				"Open PR and confirm incident health probe recovers.",
			},
		)
	}
	perf = clampScore(perf)

	// 2. SECURITY & AUTH PILLAR (0-100) — grounded in sensitive-path locks, auth/consent files, drift & dependency PRs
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
			addRichFinding("security_auth", "high", "platform", "Add .gitignore secret & env hygiene rules",
				"Repository is missing a root .gitignore.",
				"Root .gitignore not found in repository",
				"Add a root .gitignore excluding .env*, *.tfvars, *.tfstate, and local credential artifacts.",
				"Eliminates accidental secret commits across autonomous and human sessions.",
				[]string{"Create .gitignore excluding .env*, *.tfstate, and credential files.", "Run secret-scan check to confirm clean tree."})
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
			secReasons = append(secReasons, "auth & policy guards")
		}
	}
	if obj != nil && len(obj.RiskOverrides.ExtraSensitivePaths) > 0 {
		sec += 4
		secReasons = append(secReasons, "sensitive-path locks")
	} else if obj != nil {
		sec -= 6
		addRichFinding("security_auth", "medium", "platform", "Declare auth & billing sensitive paths in objective.yaml",
			"No extra_sensitive_paths are configured for this product.",
			fmt.Sprintf("Manifest %s has empty risk_overrides.extra_sensitive_paths", nonEmpty(obj.ManifestPath, "objective.yaml")),
			"Add auth, consent, IAM, and billing path globs to risk_overrides.extra_sensitive_paths so high-risk edits always require human review.",
			"Enforces defense-in-depth human approval on security-critical paths.",
			[]string{"List auth, billing, and consent directories in risk_overrides.extra_sensitive_paths.", "Verify adversarial reviewer escalates edits touching those paths."})
	}
	if obj != nil {
		for _, k := range obj.KPIs {
			lowLabel := strings.ToLower(k.Label + " " + k.ID)
			if (strings.Contains(lowLabel, "auth") || strings.Contains(lowLabel, "consent")) && k.Target > 0 && k.Current < k.Target*0.75 {
				sec -= 10
				curFmt := formatAuditMetricVal(k.Current, k.Unit)
				tgtFmt := formatAuditMetricVal(k.Target, k.Unit)
				addRichFinding("security_auth", "medium", nonEmpty(k.Workstream, "platform"),
					fmt.Sprintf("Complete %s (%s -> %s)", k.Label, curFmt, tgtFmt),
					fmt.Sprintf("Auth/consent parity is at %s vs target %s.", curFmt, tgtFmt),
					fmt.Sprintf("KPI %q at %s / %s in %s", k.ID, curFmt, tgtFmt, nonEmpty(obj.ManifestPath, "objective.yaml")),
					fmt.Sprintf("Close the remaining auth/consent wiring gaps for %s and verify zero pre-consent vendor events with E2E tests.", k.Label),
					fmt.Sprintf("Reaches 100%% auth & GDPR consent compliance (%s -> %s).", curFmt, tgtFmt),
					[]string{"Audit consent gating and auth flow parity against template/conventions.", "Add automated test verifying zero analytics/ad calls before consent."})
			}
		}
	}
	if openDepOrSecPRs > 0 {
		sec -= min(openDepOrSecPRs*8, 24)
		addRichFinding("security_auth", "medium", "platform", fmt.Sprintf("Review & merge %d pending dependency/high-risk PR(s)", openDepOrSecPRs),
			"Pending dependency updates or high-risk PRs are open.",
			fmt.Sprintf("%d open dependency or high-risk PR(s) awaiting triage", openDepOrSecPRs),
			"Verify CI checks and security diffs on the pending PRs, then merge clean updates or close superseded ones.",
			"Reduces vulnerability exposure window and clears review backlog.",
			[]string{"Review CI status and changelog/diff on each pending dependency or high-risk PR.", "Approve & ship clean updates or fix failing checks."})
	}
	if openDriftIssues > 0 {
		sec -= min(openDriftIssues*6, 14)
		addRichFinding("security_auth", "high", "platform", fmt.Sprintf("Reconcile %d open Terraform drift issue(s)", openDriftIssues),
			"Unreconciled qa/prod Terraform drift breaks infrastructure-as-code auditability.",
			fmt.Sprintf("%d open Terraform drift issue(s) tracked in %s", openDriftIssues, repo.Name),
			"Inspect the latest read-only Terraform drift plan and update HCL or apply via the gated pipeline so live state matches Git.",
			"Restores deterministic IaC state and auditability.",
			[]string{"Review the drift plan details on the open GitHub drift issue(s).", "Bring Terraform config and live state back in sync without import blocks."})
	}
	if iamMonitorGap {
		sec -= 6
		addRichFinding("security_auth", "low", "sre", "Grant read-only qa/prod monitoring viewer IAM role for SRE reports",
			"SRE report monitoring for qa/prod is currently LIMITED.",
			"Latest SRE report marks qa/prod monitoring visibility as LIMITED",
			"Bind least-privilege roles/monitoring.viewer to the SRE report service account on qa and prod projects.",
			"Unlocks full production/qa latency and error telemetry in daily SRE reports.",
			[]string{"Add roles/monitoring.viewer binding in Terraform IAM module for the SRE reader SA.", "Verify terraform plan shows only the read-only viewer binding."})
	}
	sec = clampScore(sec)

	// 3. COST & BILLING PILLAR (0-100) — grounded in real spend caps, billing/revenue telemetry & CI cost alerts
	cost := 82
	var costReasons []string
	isDarkfactoryRepo := strings.HasSuffix(strings.ToLower(repo.Name), "/darkfactory")
	if isDarkfactoryRepo {
		if allSubsProtected {
			cost += 8
			costReasons = append(costReasons, "Claude/AGY subscription guard on")
		} else {
			cost -= 15
			addRichFinding("cost_billing", "high", "platform", "Enable API-key scrubbing on Claude/AGY subscription harnesses",
				"A primary subscription harness has strip_api_keys disabled, risking accidental pay-as-you-go API charges.",
				"One or more active subscription_oauth harnesses have strip_api_keys=false",
				"Enable strip_api_keys=true on Claude Max and Gemini Ultra harnesses so child sessions always authenticate via OAuth subscription.",
				"Prevents accidental pay-as-you-go API billing on subscription-licensed agents.",
				[]string{"Enable strip_api_keys on all subscription_oauth harnesses in Settings.", "Verify WrapSubscriptionEnv strips ANTHROPIC_API_KEY and GEMINI_API_KEY."})
		}
	}
	if obj != nil {
		if obj.SLO.MonthlySpendCapUSD > 0 {
			cost += 10
			costReasons = append(costReasons, fmt.Sprintf("cap $%.0f/mo", obj.SLO.MonthlySpendCapUSD))
		} else {
			cost -= 15
			addRichFinding("cost_billing", "medium", "platform", "Set monthly_spend_cap_usd budget guardrail",
				"No monthly spend cap is declared in objective.yaml.",
				fmt.Sprintf("Manifest %s has slo_guardrails.monthly_spend_cap_usd = 0", nonEmpty(obj.ManifestPath, "objective.yaml")),
				"Declare a realistic monthly_spend_cap_usd in objective.yaml to enforce per-product cloud and LLM cost alerts.",
				"Prevents runaway cloud or AI spend without an explicit budget ceiling.",
				[]string{fmt.Sprintf("Set slo_guardrails.monthly_spend_cap_usd in %s.", nonEmpty(obj.ManifestPath, "objective.yaml"))})
		}
		// Inspect real Billing / Monetization / Warehouse Cost KPIs declared in this product's objective.yaml!
		for _, k := range obj.KPIs {
			if k.Target <= 0 || k.Current >= k.Target {
				continue
			}
			lowLabel := strings.ToLower(k.Label + " " + k.ID)
			if strings.Contains(lowLabel, "billing") || strings.Contains(lowLabel, "trial") || strings.Contains(lowLabel, "usage") || strings.Contains(lowLabel, "revenue") || strings.Contains(lowLabel, "spend") {
				gapRatio := (k.Target - k.Current) / k.Target
				if gapRatio >= 0.4 {
					cost -= 12
					curFmt := formatAuditMetricVal(k.Current, k.Unit)
					tgtFmt := formatAuditMetricVal(k.Target, k.Unit)
					addRichFinding("cost_billing", "medium", nonEmpty(k.Workstream, "growth"),
						fmt.Sprintf("Close %s (%s -> %s)", k.Label, curFmt, tgtFmt),
						fmt.Sprintf("Product billing/revenue KPI is at %s vs target %s.", curFmt, tgtFmt),
						fmt.Sprintf("KPI %q at %s / %s in %s", k.ID, curFmt, tgtFmt, nonEmpty(obj.ManifestPath, "objective.yaml")),
						fmt.Sprintf("Ship the billing/monetization instrumentation and conversion improvements needed to move %s toward %s.", k.Label, tgtFmt),
						fmt.Sprintf("Advances product revenue/billing coverage from %s toward %s.", curFmt, tgtFmt),
						[]string{fmt.Sprintf("Inspect current billing/event implementation for %s.", k.Label), "Implement missing billing/conversion wiring with tests."})
				}
			}
		}
	}
	if repo.LocalPath != "" && hasTerraformOrInfra(repo.LocalPath) {
		cost += 4
		costReasons = append(costReasons, "IaC cost-tracked")
	}
	if ciCostAlert != "" {
		cost -= 16
		addRichFinding("cost_billing", "high", "platform", "Reduce GitHub Actions CI minutes (exceeded 500 min/7d budget)",
			ciCostAlert,
			"Weekly SRE report flagged GitHub Actions minutes above the 500 min/7d threshold",
			"Narrow path filters, cache Python/Node toolchains, and skip unchanged project jobs in .github/workflows/pr-checks.yml.",
			"Cuts weekly CI spend and shortens PR verification turnaround time.",
			[]string{"Audit longest-running jobs in .github/workflows/pr-checks.yml.", "Add path scoping and pass-marker caching for unchanged workspaces.", "Re-verify CI minutes stay within the 500 min/7d budget."})
	}
	cost = clampScore(cost)

	// 4. GOAL ALIGNMENT, DISTRIBUTION & PRODUCT EVOLUTION HEALTH (0-100)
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
		contracts := LoadAnalyticsKPIContracts(repo.LocalPath, obj.AppName)
		toolAudit := InspectProductToolSurface(repo.LocalPath, *obj, contracts)
		appRelPrefix := ""
		if strings.HasPrefix(obj.ManifestPath, "apps/") {
			appRelPrefix = "apps/" + obj.AppName + "/"
		}

		if obj.GapScore >= 40 {
			// A. Distribution, Outreach & YouTube Launch gap (don't treat 0-traffic goal gaps as pure engineering!)
			outreachTitle, outreachHyp, outreachSteps := buildAudienceOutreachPlan(*obj, toolAudit, appRelPrefix, metricLabel, curFmt, tgtFmt)
			addRichFinding("backlog_gap", "high", "growth",
				strings.TrimPrefix(outreachTitle, fmt.Sprintf("[%s][growth] ", obj.AppName)),
				fmt.Sprintf("%s is at %s vs target %s — shipping features alone won't drive traffic without targeted outreach & distribution.", metricLabel, curFmt, tgtFmt),
				fmt.Sprintf("North Star %s at %s / %s (%d%% gap); growth_playbook=%v (%s audience)", metricLabel, curFmt, tgtFmt, obj.GapScore, toolAudit.HasGrowthPlaybook, toolAudit.AudienceKind),
				outreachHyp,
				fmt.Sprintf("Unlocks top-of-funnel distribution & outreach to move %s (%s -> %s).", metricLabel, curFmt, tgtFmt),
				outreachSteps,
			)
			if !toolAudit.HasDemoOrVideo || obj.NorthStarCurrent == 0 {
				ytTitle, ytHyp, ytSteps := buildYouTubeLaunchPlan(*obj, toolAudit, appRelPrefix, metricLabel, curFmt, tgtFmt)
				addRichFinding("backlog_gap", "medium", "growth",
					strings.TrimPrefix(ytTitle, fmt.Sprintf("[%s][growth] ", obj.AppName)),
					fmt.Sprintf("No launch video script or self-serve demo kit wired to showcase %s on YouTube and the landing page.", nonEmpty(obj.DisplayName, appName)),
					fmt.Sprintf("has_demo_or_video=%v across %s (%s)", toolAudit.HasDemoOrVideo, nonEmpty(appRelPrefix, "repo"), toolAudit.Framework),
					ytHyp,
					fmt.Sprintf("Provides a repeatable 90-second YouTube product demo that converts visitors into %s.", metricLabel),
					ytSteps,
				)
			}
		}

		// B. Tool-grounded Product Capability Gap (from real README Known Gaps or analytics/kpis.yaml no_source).
		if len(toolAudit.KnownGaps) > 0 {
			topGap := toolAudit.KnownGaps[0]
			addRichFinding("backlog_gap", "high", "product",
				fmt.Sprintf("Close tool gap: %s", truncateTitle(topGap, 72)),
				fmt.Sprintf("Documented product gap in %s blocks clean user attribution, conversion, or end-to-end execution.", nonEmpty(obj.DisplayName, appName)),
				topGap,
				fmt.Sprintf("Resolve this documented gap inside %s with tests and updated docs so %s works end-to-end.", nonEmpty(appRelPrefix, "the product"), nonEmpty(obj.DisplayName, appName)),
				fmt.Sprintf("Removes a concrete structural blocker in %s.", nonEmpty(obj.DisplayName, appName)),
				[]string{
					fmt.Sprintf("Inspect the affected code path referenced by: %s", topGap),
					"Implement the minimal clean fix respecting privacy, consent, and SLO guardrails.",
					"Add automated tests verifying the fix and remove the resolved gap note from README.",
				},
			)
		}

		// C. Product Simplification & Pruning Opportunity (remove dead modules/deps or trim pre-PMF bloat).
		if len(toolAudit.UnusedModules) > 0 || len(toolAudit.UnusedDependencies) > 0 {
			var parts []string
			if len(toolAudit.UnusedModules) > 0 {
				parts = append(parts, fmt.Sprintf("%d unused module(s): %s", len(toolAudit.UnusedModules), strings.Join(toolAudit.UnusedModules, ", ")))
			}
			if len(toolAudit.UnusedDependencies) > 0 {
				parts = append(parts, fmt.Sprintf("%d unused dep(s): %s", len(toolAudit.UnusedDependencies), strings.Join(toolAudit.UnusedDependencies, ", ")))
			}
			addRichFinding("backlog_gap", "medium", "product",
				fmt.Sprintf("Prune unused modules & dependencies in %s", nonEmpty(obj.DisplayName, appName)),
				"Unreferenced code and packages add bundle weight and cognitive drag without delivering user value.",
				strings.Join(parts, "; "),
				"Delete verified dead modules and unused packages so the product stays lean and fast to evolve.",
				"Shrinks bundle & maintenance surface with zero user-facing loss.",
				[]string{
					"Confirm zero live references to the listed unused modules/dependencies.",
					"Delete dead code/deps and run typecheck + test suite + bundle budget check.",
				},
			)
		} else if len(toolAudit.OversizedFiles) > 0 || (obj.GapScore >= 50 && (toolAudit.RouteCount >= 3 || toolAudit.ComponentCount >= 8)) {
			ev := fmt.Sprintf("%d route(s), %d UI component(s) while %s is %s / %s", toolAudit.RouteCount, toolAudit.ComponentCount, metricLabel, curFmt, tgtFmt)
			if len(toolAudit.OversizedFiles) > 0 {
				ev = "Oversized files: " + strings.Join(toolAudit.OversizedFiles, ", ")
			}
			addRichFinding("backlog_gap", "medium", "product",
				fmt.Sprintf("Simplify & prune non-essential UI surface in %s", nonEmpty(obj.DisplayName, appName)),
				"Keep the product sharp over time by cutting unused flows, secondary controls, or monolithic screens that slow down first-run value.",
				ev,
				fmt.Sprintf("Audit %s's landing-to-core-action journey, remove or hide secondary controls not driving %s, and decompose oversized screens.", nonEmpty(obj.DisplayName, appName), metricLabel),
				"Shortens time-to-first-value and eliminates pre-PMF UI bloat.",
				[]string{
					fmt.Sprintf("Walk the first-run journey in %s and identify non-essential screens or controls to cut.", nonEmpty(appRelPrefix, "the product")),
					"Remove redundant UI branches/files and keep core flows focused.",
					"Verify tests & mobile layout stay clean.",
				},
			)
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

type richFindingFn func(pillar, sev, workstream, title, detail, evidence, recommendation, expectedImpact string, steps []string)

// inspectCodebasePerformance analyzes real files inside a product workspace (JS bundle chunks,
// Lighthouse / perf budget scripts, nginx compression & caching, and oversized static images)
// to emit concrete, actionable Performance Recommendations instead of generic score arithmetic.
func inspectCodebasePerformance(scopeRoot, appName string, addRichFinding richFindingFn) (int, []string) {
	delta := 0
	var reasons []string

	// Locate the web frontend directory (either directly in scopeRoot or under scopeRoot/web).
	webRoot := ""
	webRelPrefix := ""
	if fileExists(filepath.Join(scopeRoot, "package.json")) {
		webRoot = scopeRoot
		if appName != "" {
			webRelPrefix = "apps/" + appName + "/"
		}
	} else if fileExists(filepath.Join(scopeRoot, "web", "package.json")) {
		webRoot = filepath.Join(scopeRoot, "web")
		webRelPrefix = "web/"
	}

	// 1. Check nginx.conf compression & immutable static cache headers.
	if rawNginx, err := os.ReadFile(filepath.Join(scopeRoot, "nginx.conf")); err == nil {
		txt := strings.ToLower(string(rawNginx))
		hasGzip := strings.Contains(txt, "gzip on")
		hasCache := strings.Contains(txt, "cache-control")
		if hasGzip && hasCache {
			delta += 4
			reasons = append(reasons, "nginx gzip + cache")
		} else {
			delta -= 8
			missing := []string{}
			if !hasGzip {
				missing = append(missing, "gzip compression")
			}
			if !hasCache {
				missing = append(missing, "immutable Cache-Control headers")
			}
			addRichFinding(
				"performance", "medium", "sre",
				"Enable nginx gzip compression & immutable static caching",
				fmt.Sprintf("nginx.conf is missing %s for static delivery.", strings.Join(missing, " and ")),
				fmt.Sprintf("%snginx.conf lacks %s", webRelPrefix, strings.Join(missing, ", ")),
				"Enable `gzip on; gzip_proxied any;` and long-lived `Cache-Control: public, max-age=31536000, immutable` for content-hashed `/assets/*` files.",
				"Cuts repeat-visit transfer size by ~65% and lowers TTFB/LCP on mobile.",
				[]string{
					fmt.Sprintf("Update %snginx.conf to enable gzip for text/css/js/svg/json and set immutable Cache-Control on /assets/.", webRelPrefix),
					"Keep `Cache-Control: no-cache` on `index.html` so deploys roll out cleanly.",
					"Verify nginx config syntax and static cache headers.",
				},
			)
		}
	}

	if webRoot == "" {
		return delta, reasons
	}

	// 2. Check package.json for automated Lighthouse / Core Web Vitals & bundle-size budget enforcement.
	if rawPkg, err := os.ReadFile(filepath.Join(webRoot, "package.json")); err == nil {
		lowPkg := strings.ToLower(string(rawPkg))
		isWebFramework := strings.Contains(lowPkg, `"vite"`) || strings.Contains(lowPkg, `"next"`)
		if isWebFramework {
			hasLighthouse := strings.Contains(lowPkg, `"lighthouse"`) || strings.Contains(lowPkg, `"web-vitals"`)
			hasBundleBudget := strings.Contains(lowPkg, `"check:bundle"`) ||
				strings.Contains(lowPkg, `"size-limit"`) ||
				strings.Contains(lowPkg, `check-bundle`) ||
				strings.Contains(lowPkg, `"perf"`)
			switch {
			case hasLighthouse && hasBundleBudget:
				delta += 5
				reasons = append(reasons, "Lighthouse + bundle budget")
			case hasLighthouse:
				delta += 4
				reasons = append(reasons, "Lighthouse perf budget")
			case hasBundleBudget:
				delta -= 3
				reasons = append(reasons, "bundle budget (no Lighthouse)")
				addRichFinding(
					"performance", "medium", "sre",
					"Add automated Lighthouse Core Web Vitals check",
					"Web app enforces JS bundle budgets (check:bundle) but has no Lighthouse / Core Web Vitals audit script in package.json.",
					fmt.Sprintf("%spackage.json defines check:bundle, but no lighthouse / web-vitals audit script", webRelPrefix),
					"Add a `lighthouse` script (mirroring `web-template`'s `scripts/lighthouse.mjs`) enforcing Performance >= 90, LCP <= 2.5s, and CLS <= 0.1 in CI.",
					"Catches Core Web Vitals, accessibility, and mobile rendering regressions alongside existing bundle checks.",
					[]string{
						fmt.Sprintf("Add a `lighthouse` script to %spackage.json and wire %sscripts/lighthouse.mjs.", webRelPrefix, webRelPrefix),
						"Configure strict thresholds (Performance >= 90, LCP <= 2.5s, CLS <= 0.1) against the production build.",
						"Run the script locally to confirm baseline scores pass.",
					},
				)
			default:
				delta -= 6
				addRichFinding(
					"performance", "medium", "sre",
					"Add automated Lighthouse & bundle performance budget check",
					"Web app has no Lighthouse, web-vitals, or bundle-size budget script in package.json.",
					fmt.Sprintf("%spackage.json defines no lighthouse / check:bundle / size-limit / web-vitals check", webRelPrefix),
					"Add a `lighthouse` / bundle budget script (mirroring `web-template`'s `scripts/lighthouse.mjs`) enforcing LCP, CLS, and max JS transfer size in CI.",
					"Catches Core Web Vitals and JS weight regressions automatically before merge.",
					[]string{
						fmt.Sprintf("Add a `lighthouse` and bundle budget script to %spackage.json.", webRelPrefix),
						fmt.Sprintf("Configure strict thresholds (Performance >= 90, LCP <= 2.5s, CLS <= 0.1) inside %sscripts/.", webRelPrefix),
						"Run the script locally to confirm baseline scores pass.",
					},
				)
			}
		}
	}

	// 3. Check built JS bundle size & code-splitting configuration (dist/assets/*.js).
	var largestJSName string
	var largestJSBytes int64
	if entries, err := os.ReadDir(filepath.Join(webRoot, "dist", "assets")); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".js") {
				continue
			}
			if info, iErr := ent.Info(); iErr == nil && info.Size() > largestJSBytes {
				largestJSBytes = info.Size()
				largestJSName = ent.Name()
			}
		}
	}
	if largestJSBytes > 350*1024 {
		kb := largestJSBytes / 1024
		sev := "medium"
		penalty := 6
		if largestJSBytes > 500*1024 {
			sev = "high"
			penalty = 10
		}
		delta -= penalty
		hasManualChunks := false
		if rawVite, err := os.ReadFile(filepath.Join(webRoot, "vite.config.ts")); err == nil {
			hasManualChunks = strings.Contains(string(rawVite), "manualChunks")
		}
		evidence := fmt.Sprintf("%sdist/assets/%s is %d KB (exceeds 350 KB single-chunk budget; manualChunks=%v)", webRelPrefix, largestJSName, kb, hasManualChunks)
		addRichFinding(
			"performance", sev, "sre",
			fmt.Sprintf("Split oversized JS bundle (%d KB) via route lazy-loading & manualChunks", kb),
			fmt.Sprintf("Primary JS chunk %s is %d KB uncompressed, slowing cold mobile parse and TTI.", largestJSName, kb),
			evidence,
			fmt.Sprintf("Lazy-load secondary views with `React.lazy()` + `<Suspense>` and configure `build.rollupOptions.output.manualChunks` in `%svite.config.ts` to isolate heavy vendor chunks.", webRelPrefix),
			fmt.Sprintf("Reduces initial cold-load JS by ~35-50%% (target < 250 KB initial chunk) and speeds up mobile FCP/TTI."),
			[]string{
				fmt.Sprintf("Add vendor chunk splitting (`manualChunks`) in `%svite.config.ts`.", webRelPrefix),
				fmt.Sprintf("Convert heavy non-landing views/terminals in `%ssrc/` to `React.lazy()` dynamic imports.", webRelPrefix),
				fmt.Sprintf("Run `npm run build` inside `%s` and verify every initial JS chunk stays under 350 KB.", nonEmpty(strings.TrimSuffix(webRelPrefix, "/"), ".")),
			},
		)
	} else if largestJSBytes > 0 {
		reasons = append(reasons, fmt.Sprintf("JS bundle %dKB", largestJSBytes/1024))
	}

	// 4. Scan public/ and src/assets/ for oversized uncompressed PNG/JPEG assets (> 300 KB).
	var heavyAssets []string
	for _, sub := range []string{"public", filepath.Join("src", "assets")} {
		root := filepath.Join(webRoot, sub)
		if !fileExists(root) {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || len(heavyAssets) >= 3 {
				return filepath.SkipDir
			}
			if d.IsDir() {
				return nil
			}
			low := strings.ToLower(d.Name())
			if !strings.HasSuffix(low, ".png") && !strings.HasSuffix(low, ".jpg") && !strings.HasSuffix(low, ".jpeg") {
				return nil
			}
			if info, iErr := d.Info(); iErr == nil && info.Size() > 300*1024 {
				rel, _ := filepath.Rel(webRoot, p)
				heavyAssets = append(heavyAssets, fmt.Sprintf("%s%s (%d KB)", webRelPrefix, filepath.ToSlash(rel), info.Size()/1024))
			}
			return nil
		})
	}
	if len(heavyAssets) > 0 {
		delta -= 6
		addRichFinding(
			"performance", "medium", "sre",
			fmt.Sprintf("Optimize %d oversized static image asset(s) to WebP/AVIF", len(heavyAssets)),
			fmt.Sprintf("Found uncompressed raster assets > 300 KB: %s.", strings.Join(heavyAssets, ", ")),
			"Heavy static images: "+strings.Join(heavyAssets, ", "),
			"Convert oversized PNG/JPEG assets to WebP/AVIF, add explicit `width`/`height` attributes to prevent CLS, and apply `loading=\"lazy\"` on below-the-fold images.",
			"Cuts image bandwidth by ~60-80% and improves LCP on mobile networks.",
			[]string{
				"Convert the listed images to WebP/AVIF at appropriate display dimensions.",
				"Update image references with explicit width/height and `loading=\"lazy\"` where below the fold.",
				"Verify visual rendering and build tests pass cleanly.",
			},
		)
	}

	return delta, reasons
}
