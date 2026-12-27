package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/orca"
	"github.com/matthewmc1/darkfactory/internal/store"
)

func (s *Server) orcaBridge() *orca.Bridge {
	if s.Orca != nil {
		return s.Orca
	}
	return orca.NewBridge()
}

func (s *Server) registerOrcaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/orca/status", s.withAuth(s.handleOrcaStatus))
	mux.HandleFunc("POST /api/v1/orca/sync", s.withWriteAuth(s.handleOrcaSync))
	mux.HandleFunc("POST /api/v1/orca/handoff", s.withWriteAuth(s.handleOrcaHandoff))
}

func (s *Server) handleOrcaStatus(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	fresh := !p.IsReadOnlyShare() && (r.URL.Query().Get("fresh") == "1" || r.URL.Query().Get("fresh") == "true")
	writeJSON(w, http.StatusOK, s.orcaBridge().Status(r.Context(), fresh))
}

func (s *Server) handleOrcaSync(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	ctx := r.Context()
	repos, err := s.Store.ListRepos(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	objs, _ := s.Store.ListAppObjectives(ctx, "")
	appsByRepo := map[string][]orca.AppWorkspaceSpec{}
	for _, o := range objs {
		appsByRepo[o.RepoName] = append(appsByRepo[o.RepoName], orca.AppWorkspaceSpec{
			AppName:      o.AppName,
			DisplayName:  o.DisplayName,
			Mission:      o.Mission,
			ManifestPath: o.ManifestPath,
		})
	}

	var targets []orca.SyncTarget
	for _, repo := range repos {
		if strings.HasPrefix(repo.Name, "org/") || strings.TrimSpace(repo.LocalPath) == "" {
			continue
		}
		targets = append(targets, orca.SyncTarget{
			RepoName:      repo.Name,
			RepoLocalPath: repo.LocalPath,
			DefaultBranch: repo.DefaultBranch,
			Apps:          appsByRepo[repo.Name],
		})
	}

	res := s.orcaBridge().SyncAll(ctx, targets)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      res.OK,
		"sync":    res,
		"status":  s.orcaBridge().Status(ctx, true),
	})
}

func (s *Server) handleOrcaHandoff(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Kind            string `json:"kind"` // pr | issue | app | task | audit_finding | proposal
		ID              string `json:"id"`
		RepoName        string `json:"repo_name"`
		AppName         string `json:"app_name"`
		PRNumber        int    `json:"pr_number"`
		IssueNumber     int    `json:"issue_number"`
		Agent           string `json:"agent"`
		FocusPillar     string `json:"focus_pillar"`
		FindingID       string `json:"finding_id"`
		ProposalTitle   string `json:"proposal_title"`
		ProposalContext string `json:"proposal_context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	ctx := r.Context()
	kind := strings.ToLower(strings.TrimSpace(body.Kind))
	if kind == "" {
		kind = "app"
	}

	req := orca.HandoffRequest{
		Kind:            kind,
		RepoName:        strings.TrimSpace(body.RepoName),
		AppName:         strings.TrimSpace(body.AppName),
		PRNumber:        body.PRNumber,
		IssueNumber:     body.IssueNumber,
		PreferredRunner: strings.TrimSpace(body.Agent),
		FocusPillar:     strings.TrimSpace(body.FocusPillar),
	}

	eng := s.factoryEngine(p)

	switch kind {
	case "pr":
		var pr store.PRReview
		var err error
		if strings.TrimSpace(body.ID) != "" {
			pr, err = s.Store.GetPRReview(ctx, strings.TrimSpace(body.ID))
		} else if req.RepoName != "" && req.PRNumber > 0 {
			pr, err = s.Store.GetPRReviewByNumber(ctx, req.RepoName, req.PRNumber)
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pr id or repo_name + pr_number required"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "pr review not found"})
			return
		}
		req.RepoName = pr.RepoName
		req.PRNumber = pr.PRNumber
		req.Title = pr.Title
		req.Branch = pr.Branch
		req.GitHubURL = pr.PRURL
		if req.GitHubURL == "" && pr.PRNumber > 0 {
			req.GitHubURL = fmt.Sprintf("https://github.com/%s/pull/%d", pr.RepoName, pr.PRNumber)
		}
		if req.AppName == "" {
			req.AppName = pr.AppName
		}
		if req.AppName == "" {
			req.AppName = inferAppFromPaths(pr.TouchedPaths)
		}
		req.ReviewSummary = pr.ReviewSummary
		for _, f := range pr.Findings {
			req.ReviewFindings = append(req.ReviewFindings, fmt.Sprintf("[%s/%s] %s: %s", f.Severity, f.Category, f.Path, f.Message))
		}
		if len(pr.TouchedPaths) > 0 {
			req.ScopePaths = pr.TouchedPaths
		}
		if req.PreferredRunner == "" {
			req.PreferredRunner = pr.BuilderRunner
		}
		if fetcher, ok := eng.GitHub.(factory.ThreadCommentFetcher); ok && pr.PRNumber > 0 {
			if comments, cErr := fetcher.GetThreadComments(ctx, pr.RepoName, "pr", pr.PRNumber, 8); cErr == nil {
				req.ThreadComments = comments
			}
		}

	case "issue":
		issues, _ := s.Store.ListProjectIssues(ctx, req.RepoName)
		var matched *store.ProjectIssue
		for i := range issues {
			iss := issues[i]
			if (body.ID != "" && iss.ID == body.ID) || (req.IssueNumber > 0 && iss.GitHubNumber == req.IssueNumber && (req.RepoName == "" || iss.RepoName == req.RepoName)) {
				matched = &iss
				break
			}
		}
		if matched == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "issue not found"})
			return
		}
		req.RepoName = matched.RepoName
		req.IssueNumber = matched.GitHubNumber
		req.Title = matched.Title
		req.Body = matched.BodyMarkdown
		req.GitHubURL = matched.HTMLURL
		if req.GitHubURL == "" && matched.GitHubNumber > 0 {
			req.GitHubURL = fmt.Sprintf("https://github.com/%s/issues/%d", matched.RepoName, matched.GitHubNumber)
		}
		if req.AppName == "" {
			req.AppName = extractAppFromLabelsOrTitle(matched.Labels, matched.Title)
		}
		if fetcher, ok := eng.GitHub.(factory.ThreadCommentFetcher); ok && matched.GitHubNumber > 0 {
			if comments, cErr := fetcher.GetThreadComments(ctx, matched.RepoName, "issue", matched.GitHubNumber, 8); cErr == nil {
				req.ThreadComments = comments
			}
		}

	case "audit_finding":
		if req.RepoName == "" || strings.TrimSpace(body.FindingID) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name and finding_id are required"})
			return
		}
		if audits, aErr := s.Store.ListWorkstreamAudits(ctx, req.RepoName); aErr == nil {
			for _, a := range audits {
				if req.AppName != "" && !strings.EqualFold(a.AppName, req.AppName) {
					continue
				}
				for _, f := range a.Findings {
					if f.ID == strings.TrimSpace(body.FindingID) {
						req.AppName = a.AppName
						req.FocusPillar = f.Pillar
						req.Title = f.Title
						if f.GitHubIssueNumber > 0 {
							req.IssueNumber = f.GitHubIssueNumber
							req.GitHubURL = f.GitHubIssueURL
						}
						if len(f.ScopePaths) > 0 {
							req.ScopePaths = f.ScopePaths
						}
						var fb strings.Builder
						fmt.Fprintf(&fb, "**Pillar:** %s · **Severity:** %s\n", f.Pillar, f.Severity)
						if f.Evidence != "" {
							fmt.Fprintf(&fb, "**Observed Evidence:** %s\n", f.Evidence)
						}
						if f.Recommendation != "" {
							fmt.Fprintf(&fb, "**Recommended Fix:** %s\n", f.Recommendation)
						} else if f.Detail != "" {
							fmt.Fprintf(&fb, "**Detail:** %s\n", f.Detail)
						}
						if f.ExpectedImpact != "" {
							fmt.Fprintf(&fb, "**Expected Impact:** %s\n", f.ExpectedImpact)
						}
						if len(f.ActionSteps) > 0 {
							fb.WriteString("\n**Implementation Steps:**\n")
							for i, st := range f.ActionSteps {
								fmt.Fprintf(&fb, "%d. %s\n", i+1, st)
							}
						}
						req.Body = fb.String()
						break
					}
				}
			}
		}
		if req.Title == "" {
			req.Title = strings.TrimSpace(body.FindingID)
		}

	case "proposal":
		if req.RepoName == "" || strings.TrimSpace(body.ProposalTitle) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name and proposal_title are required"})
			return
		}
		req.Title = strings.TrimSpace(body.ProposalTitle)
		req.Body = strings.TrimSpace(body.ProposalContext)

	case "app":
		if req.RepoName == "" || req.AppName == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name and app_name are required"})
			return
		}
		req.Title = req.AppName
	}

	// Enrich with registered local repository path, portfolio goal, default branch & default runner.
	if reg, err := s.Store.GetRepoByName(ctx, req.RepoName); err == nil {
		req.RepoLocalPath = reg.LocalPath
		req.DefaultBranch = reg.DefaultBranch
		if req.PreferredRunner == "" {
			req.PreferredRunner = reg.DefaultRunner
		}
		if pm, ok := factory.LoadPortfolioManifest(reg.LocalPath); ok && pm.PortfolioGoal != "" {
			req.PortfolioGoal = pm.PortfolioGoal
		}
	}

	// Resolve Product Objective aggressively so PRs, Issues, Audits & Proposals ALWAYS land in full Product Context!
	resolvedObj := s.resolveProductObjective(ctx, req)
	if resolvedObj != nil {
		s.enrichHandoffWithProductContext(ctx, eng, &req, *resolvedObj)
	}

	result, err := s.orcaBridge().Handoff(ctx, req)
	if err != nil {
		// Return 200 with ok=false and fallback_deeplink so the frontend can seamlessly fall back to orca:// if needed.
		writeJSON(w, http.StatusOK, result)
		return
	}
	s.recordOrcaHandoffSession(ctx, p, req, result)
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) resolveProductObjective(ctx context.Context, req orca.HandoffRequest) *store.AppObjective {
	if s.Store == nil || req.RepoName == "" {
		return nil
	}
	if req.AppName != "" {
		if obj, err := s.Store.GetAppObjective(ctx, req.RepoName, req.AppName); err == nil {
			return &obj
		}
	}
	objs, err := s.Store.ListAppObjectives(ctx, req.RepoName)
	if err != nil || len(objs) == 0 {
		return nil
	}
	// Single-product repo (e.g. matthewmc1/darkfactory): bind automatically!
	if len(objs) == 1 {
		return &objs[0]
	}
	haystack := strings.ToLower(req.Title + " " + req.Branch + " " + req.Body)
	for i := range objs {
		o := objs[i]
		for _, tok := range []string{o.AppName, o.DisplayName, o.Observability.PostHogProjectTag, o.Observability.GCPService} {
			tok = strings.ToLower(strings.TrimSpace(tok))
			if len(tok) >= 4 && strings.Contains(haystack, tok) {
				return &objs[i]
			}
		}
	}
	return nil
}

func (s *Server) enrichHandoffWithProductContext(ctx context.Context, eng *factory.Engine, req *orca.HandoffRequest, obj store.AppObjective) {
	req.AppName = obj.AppName
	req.AppDisplayName = obj.DisplayName
	req.AppMission = obj.Mission
	req.ManifestPath = obj.ManifestPath
	if strings.HasPrefix(obj.ManifestPath, "apps/") {
		req.ProductDir = "apps/" + obj.AppName
	} else {
		req.ProductDir = "."
	}
	req.ObjectiveContext = factory.FormatObjectiveContext(obj)
	if len(req.ScopePaths) == 0 {
		if req.ProductDir != "." {
			req.ScopePaths = []string{req.ProductDir + "/**"}
		} else {
			req.ScopePaths = []string{"**"}
		}
	}
	if req.Kind == "app" {
		req.Title = obj.DisplayName
	}

	// 1. Attach live longitudinal Usage Evolution & detected behavioral patterns (+ analytics/kpis.yaml funnels).
	if ev, err := eng.GetProductUsageEvolution(ctx, obj.RepoName, obj.AppName); err == nil {
		req.UsageEvolutionSummary = ev.Summary
		for i, pat := range ev.Patterns {
			if i >= 4 {
				break
			}
			line := fmt.Sprintf("[%s] %s — %s", pat.Kind, pat.Title, pat.RecommendedAct)
			if len(pat.FunnelEvents) > 0 {
				line += fmt.Sprintf(" (funnel: %s)", strings.Join(pat.FunnelEvents, " -> "))
			}
			req.UsagePatterns = append(req.UsagePatterns, line)
		}
	}

	// 2. Attach 4-Pillar Product Health scores & top open actionable audit recommendations.
	if audits, err := s.Store.ListWorkstreamAudits(ctx, obj.RepoName); err == nil {
		for _, a := range audits {
			if !strings.EqualFold(a.AppName, obj.AppName) {
				continue
			}
			req.HealthScoreSummary = fmt.Sprintf(
				"Overall %d/100 · Performance %d (%s) · Security & Auth %d (%s) · Cost & Billing %d (%s) · Goals %d (%s)",
				a.OverallScore,
				a.PerformanceScore, a.PerformanceSummary,
				a.SecurityAuthScore, a.SecurityAuthSummary,
				a.CostBillingScore, a.CostBillingSummary,
				a.GoalAlignmentScore, a.GoalAlignmentSummary,
			)
			for _, f := range a.Findings {
				if f.WorkflowState == "delivered" {
					continue
				}
				if req.FocusPillar != "" && !strings.EqualFold(f.Pillar, req.FocusPillar) {
					continue
				}
				rec := nonEmptyString(f.Recommendation, f.Detail)
				if f.Evidence != "" {
					rec += " | Evidence: " + f.Evidence
				}
				req.AuditRecommendations = append(req.AuditRecommendations, fmt.Sprintf("[%s/%s] %s — %s", f.Pillar, f.Severity, f.Title, rec))
				if len(req.AuditRecommendations) >= 4 {
					break
				}
			}
			break
		}
	}

	// 3. Attach active product deliverables (open PRs, ai-ready/needs-human issues, active worker jobs).
	if prs, err := s.Store.ListPRReviews(ctx, obj.RepoName, "", 40); err == nil {
		for _, pr := range prs {
			if (pr.State == "escalated_human" || pr.State == "pending_review") &&
				(strings.EqualFold(pr.AppName, obj.AppName) || inferAppFromPaths(pr.TouchedPaths) == obj.AppName) {
				req.OpenProductWork = append(req.OpenProductWork, fmt.Sprintf("Open PR #%d (%s risk · CI %s): %s", pr.PRNumber, pr.EffectiveRisk, pr.CIStatus, pr.Title))
				if len(req.OpenProductWork) >= 4 {
					break
				}
			}
		}
	}
	if jobs, err := s.Store.ListWorkerJobs(ctx, "", 40); err == nil {
		for _, j := range jobs {
			if j.RepoName == obj.RepoName && strings.EqualFold(j.AppName, obj.AppName) &&
				(j.Status == "queued" || j.Status == "leased" || j.Status == "running") {
				req.OpenProductWork = append(req.OpenProductWork, fmt.Sprintf("Active build (%s): %s", j.Status, j.Title))
			}
		}
	}
}

func (s *Server) recordOrcaHandoffSession(ctx context.Context, p auth.Principal, req orca.HandoffRequest, res orca.HandoffResult) {
	if s.Store == nil {
		return
	}
	var sess store.AutomationSession
	if req.PRNumber > 0 {
		if ex, err := s.Store.FindAutomationSessionByPR(ctx, req.RepoName, req.PRNumber); err == nil {
			sess = ex
		}
	} else if req.IssueNumber > 0 {
		if ex, err := s.Store.FindAutomationSessionByIssue(ctx, req.RepoName, req.IssueNumber); err == nil {
			sess = ex
		}
	}
	now := store.NowUTC()
	promptSnap := orca.BuildContextPrompt(req, false)
	if sess.ID == "" {
		sess = store.AutomationSession{
			Kind:              "orca_handoff",
			RepoName:          req.RepoName,
			AppName:           req.AppName,
			Title:             nonEmptyString(req.Title, res.WorkspaceName, "Orca Workspace Session"),
			TriggerSource:     "orca",
			Runner:            res.AgentID,
			PRNumber:          req.PRNumber,
			IssueNumber:       req.IssueNumber,
			Branch:            req.Branch,
			ContextPrompt:     promptSnap,
			ObjectiveSnapshot: req.ObjectiveContext,
			DeliveryStatus:    "in_progress",
			DeliverySummary:   res.Message,
			ReviewState:       "pending",
			StartedAt:         now,
		}
	} else {
		if req.AppName != "" && sess.AppName == "" {
			sess.AppName = req.AppName
		}
		if req.ObjectiveContext != "" {
			sess.ObjectiveSnapshot = req.ObjectiveContext
		}
		sess.ContextPrompt = promptSnap
	}
	if res.WorkspaceID != "" {
		sess.OrcaWorkspaceID = res.WorkspaceID
		sess.DeliveryArtifacts = store.AppendSessionArtifact(sess.DeliveryArtifacts, store.DeliveryArtifact{
			Kind:  "orca_workspace",
			Label: nonEmptyString(res.WorkspaceName, res.WorkspaceID),
			Ref:   res.WorkspaceID,
		})
	}
	if res.SessionID != "" {
		sess.OrcaSessionID = res.SessionID
	}
	if req.GitHubURL != "" {
		artKind := "issue"
		if req.Kind == "pr" {
			artKind = "pr"
			sess.PRURL = req.GitHubURL
		} else {
			sess.IssueURL = req.GitHubURL
		}
		sess.DeliveryArtifacts = store.AppendSessionArtifact(sess.DeliveryArtifacts, store.DeliveryArtifact{
			Kind:  artKind,
			Label: nonEmptyString(req.Title, req.GitHubURL),
			URL:   req.GitHubURL,
		})
	}
	actor := nonEmptyString(p.TailscaleLogin, p.Username, "operator")
	sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
		TS:      now,
		Stage:   "orca_handoff",
		Actor:   actor,
		Summary: res.Message,
		Detail:  fmt.Sprintf("action=%s · workspace=%s · agent=%s", res.Action, nonEmptyString(res.WorkspaceName, res.WorkspaceID), res.AgentID),
	})
	_, _ = s.Store.UpsertAutomationSession(ctx, sess)
}

func inferAppFromPaths(paths []string) string {
	found := ""
	for _, p := range paths {
		p = strings.TrimPrefix(strings.TrimSpace(p), "./")
		if strings.HasPrefix(p, "apps/") {
			rest := strings.TrimPrefix(p, "apps/")
			parts := strings.SplitN(rest, "/", 2)
			if len(parts) > 0 && parts[0] != "" {
				if found == "" {
					found = parts[0]
				} else if found != parts[0] {
					return "" // touches multiple apps -> keep at repo level
				}
			}
		}
	}
	return found
}

func extractAppFromLabelsOrTitle(labels []string, title string) string {
	for _, l := range labels {
		low := strings.ToLower(strings.TrimSpace(l))
		if strings.HasPrefix(low, "app:") {
			return strings.TrimSpace(strings.TrimPrefix(low, "app:"))
		}
	}
	// Match `[constellation]` / `[verifund]` prefixes created by Objective Planner.
	if strings.HasPrefix(title, "[") {
		if end := strings.Index(title, "]"); end > 1 {
			cand := strings.ToLower(strings.TrimSpace(title[1:end]))
			if cand != "" && !strings.Contains(cand, " ") && cand != "sre" && cand != "growth" && cand != "platform" && cand != "product" {
				return cand
			}
		}
	}
	return ""
}
