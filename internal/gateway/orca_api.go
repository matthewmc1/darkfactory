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
		Kind        string `json:"kind"` // pr | issue | app | task
		ID          string `json:"id"`
		RepoName    string `json:"repo_name"`
		AppName     string `json:"app_name"`
		PRNumber    int    `json:"pr_number"`
		IssueNumber int    `json:"issue_number"`
		Agent       string `json:"agent"`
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

	case "app":
		if req.RepoName == "" || req.AppName == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name and app_name are required"})
			return
		}
		req.Title = req.AppName
	}

	// Enrich with registered local repository path, default branch & default runner.
	if reg, err := s.Store.GetRepoByName(ctx, req.RepoName); err == nil {
		req.RepoLocalPath = reg.LocalPath
		req.DefaultBranch = reg.DefaultBranch
		if req.PreferredRunner == "" {
			req.PreferredRunner = reg.DefaultRunner
		}
	}

	// Enrich with per-app objective.yaml KPIs, mission, and scope paths.
	if req.AppName != "" {
		if obj, err := s.Store.GetAppObjective(ctx, req.RepoName, req.AppName); err == nil {
			req.AppDisplayName = obj.DisplayName
			req.AppMission = obj.Mission
			req.ManifestPath = obj.ManifestPath
			req.ObjectiveContext = factory.FormatObjectiveContext(obj)
			if len(req.ScopePaths) == 0 {
				req.ScopePaths = []string{"apps/" + obj.AppName + "/**"}
			}
			if kind == "app" {
				req.Title = obj.DisplayName
			}
		}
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
			ContextPrompt:     orca.BuildContextPrompt(req, false),
			ObjectiveSnapshot: req.ObjectiveContext,
			DeliveryStatus:    "in_progress",
			DeliverySummary:   res.Message,
			ReviewState:       "pending",
			StartedAt:         now,
		}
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
