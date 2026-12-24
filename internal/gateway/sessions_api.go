package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/store"
)

func (s *Server) registerSessionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/factory/sessions", s.withAuth(s.handleListAutomationSessions))
	mux.HandleFunc("GET /api/v1/factory/sessions/{id}", s.withAuth(s.handleGetAutomationSession))
	mux.HandleFunc("POST /api/v1/factory/sessions/{id}/review", s.withWriteAuth(s.handleReviewAutomationSession))
}

func (s *Server) handleListAutomationSessions(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	q := r.URL.Query()
	limit := 50
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := s.Store.ListAutomationSessions(
		r.Context(),
		q.Get("repo"),
		q.Get("app"),
		q.Get("delivery_status"),
		q.Get("review_state"),
		limit,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": items})
}

func (s *Server) handleGetAutomationSession(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	sess, err := s.Store.GetAutomationSession(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "automation session not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (s *Server) handleReviewAutomationSession(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	sess, err := s.Store.GetAutomationSession(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "automation session not found"})
		return
	}
	var body struct {
		Decision   string `json:"decision"` // approved | delivered | changes_requested
		Note       string `json:"note"`
		MergePR    bool   `json:"merge_pr"`
		CloseIssue *bool  `json:"close_issue,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	decision := strings.ToLower(strings.TrimSpace(body.Decision))
	if decision != "approved" && decision != "delivered" && decision != "changes_requested" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "decision must be approved, delivered, or changes_requested"})
		return
	}

	// Optional 1-tap PR merge right from the Context Session review card on mobile/desktop!
	if body.MergePR && sess.PRReviewID != "" && (decision == "approved" || decision == "delivered") {
		if _, mErr := s.factoryEngine(p).ApproveAndMergePR(r.Context(), sess.PRReviewID, p.TailscaleLogin); mErr != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "merge linked PR failed: " + mErr.Error()})
			return
		}
		// Reload updated session after ApproveAndMergePR recorded delivery.
		if reloaded, rErr := s.Store.GetAutomationSession(r.Context(), sess.ID); rErr == nil {
			sess = reloaded
		}
	}

	now := store.NowUTC()
	actor := p.TailscaleLogin
	if actor == "" {
		actor = p.Username
	}
	sess.ReviewedBy = actor
	sess.ReviewedAt = now
	if strings.TrimSpace(body.Note) != "" {
		sess.ReviewNote = strings.TrimSpace(body.Note)
	}

	switch decision {
	case "delivered", "approved":
		sess.ReviewState = "approved"
		sess.DeliveryStatus = "delivered"
		if sess.CompletedAt == "" {
			sess.CompletedAt = now
		}
		if body.Note != "" {
			sess.DeliverySummary = strings.TrimSpace(body.Note)
		} else if sess.DeliverySummary == "" {
			sess.DeliverySummary = fmt.Sprintf("Reviewed and marked delivered by %s.", actor)
		}
	case "changes_requested":
		sess.ReviewState = "changes_requested"
		sess.DeliveryStatus = "changes_requested"
	}

	summary := fmt.Sprintf("Human review (%s) by %s", decision, actor)
	sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
		TS:      now,
		Stage:   "human_review",
		Actor:   actor,
		Summary: summary,
		Detail:  strings.TrimSpace(body.Note),
	})

	// When marking a session delivered/approved with a linked GitHub issue (e.g. already-resolved / no-PR runs
	// or finalized work), close the linked GitHub issue with the delivery note so GitHub stays in sync!
	closedIssueNum := 0
	issueNum := sess.IssueNumber
	if issueNum <= 0 {
		for _, art := range sess.DeliveryArtifacts {
			if art.Kind == "issue" {
				if idx := strings.LastIndex(art.Label, "#"); idx >= 0 {
					if n, pErr := strconv.Atoi(strings.TrimSpace(art.Label[idx+1:])); pErr == nil && n > 0 {
						issueNum = n
						break
					}
				}
			}
		}
	}
	shouldCloseIssue := body.CloseIssue == nil || *body.CloseIssue
	if shouldCloseIssue && (decision == "delivered" || decision == "approved") && issueNum > 0 &&
		strings.Contains(sess.RepoName, "/") && !strings.HasPrefix(sess.RepoName, "org/") {
		var commentParts []string
		commentParts = append(commentParts, fmt.Sprintf("Marked delivered in darkfactory by `%s`.", actor))
		if note := strings.TrimSpace(body.Note); note != "" {
			commentParts = append(commentParts, note)
		} else if ds := strings.TrimSpace(sess.DeliverySummary); ds != "" {
			commentParts = append(commentParts, ds)
		}
		if cErr := s.factoryEngine(p).CloseIssueWithDelivery(
			r.Context(),
			sess.RepoName,
			issueNum,
			actor,
			strings.Join(commentParts, "\n\n"),
		); cErr != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{
				"error": fmt.Sprintf("close linked GitHub issue %s#%d failed: %v", sess.RepoName, issueNum, cErr),
			})
			return
		}
		closedIssueNum = issueNum
		sess.IssueNumber = issueNum
		sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
			TS:      now,
			Stage:   "delivery",
			Actor:   actor,
			Summary: fmt.Sprintf("Closed GitHub issue %s#%d as completed", sess.RepoName, issueNum),
		})
	}

	saved, err := s.Store.UpsertAutomationSession(r.Context(), sess)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    actor,
		Action:   "automation_session.reviewed",
		TargetID: saved.ID,
		Metadata: map[string]any{"decision": decision, "delivery_status": saved.DeliveryStatus, "closed_issue_number": closedIssueNum},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"session":             saved,
		"closed_issue_number": closedIssueNum,
		"status":              s.buildFactoryStatus(r.Context(), p),
	})
}

// recordWorkerJobSessionStart opens an AutomationSession automatically the moment `df worker` leases a job.
func (s *Server) recordWorkerJobSessionStart(ctx context.Context, job *store.WorkerJob, workerID string) {
	if s.Store == nil || job == nil {
		return
	}
	now := store.NowUTC()
	objSnap := ""
	if job.AppName != "" {
		if obj, err := s.Store.GetAppObjective(ctx, job.RepoName, job.AppName); err == nil {
			objSnap = factory.FormatObjectiveContext(obj)
		}
	}
	var artifacts []store.DeliveryArtifact
	if job.GitHubIssueNumber > 0 {
		artifacts = store.AppendSessionArtifact(artifacts, store.DeliveryArtifact{
			Kind:  "issue",
			Label: fmt.Sprintf("%s#%d", job.RepoName, job.GitHubIssueNumber),
			URL:   fmt.Sprintf("https://github.com/%s/issues/%d", job.RepoName, job.GitHubIssueNumber),
		})
	}
	sess := store.AutomationSession{
		Kind:              "worker_job",
		RepoName:          job.RepoName,
		AppName:           job.AppName,
		Title:             job.Title,
		TriggerSource:     "worker",
		Runner:            job.PreferredRunner,
		WorkerID:          workerID,
		JobID:             job.ID,
		IssueNumber:       job.GitHubIssueNumber,
		ContextPrompt:     job.Prompt,
		ObjectiveSnapshot: objSnap,
		Transcript: []store.AutomationSessionEntry{
			{
				TS:      now,
				Stage:   "context_seeded",
				Actor:   workerID,
				Summary: fmt.Sprintf("Leased autonomous job %s (%s · apps/%s)", job.ID, job.RepoName, nonEmptyString(job.AppName, "root")),
				Detail:  fmt.Sprintf("Scope paths: %s", strings.Join(job.ScopePaths, ", ")),
			},
		},
		DeliveryStatus:    "in_progress",
		DeliverySummary:   fmt.Sprintf("Executing on worker %s…", workerID),
		DeliveryArtifacts: artifacts,
		ReviewState:       "pending",
		StartedAt:         now,
	}
	_, _ = s.Store.UpsertAutomationSession(ctx, sess)

	// Mark any linked Jira ticket as in_progress once a worker leases its job.
	if key := factory.ExtractJiraKey(nonEmptyString(job.TaskID, job.Title)); key != "" {
		if tk, tErr := s.Store.GetJiraTicket(ctx, key); tErr == nil && tk.WorkflowState != "delivered" {
			tk.WorkflowState = "in_progress"
			tk.WorkerJobID = job.ID
			_, _ = s.Store.UpsertJiraTicket(ctx, tk)
		}
	}
}

// recordWorkerJobSessionProgress appends execution/verification/delivery output to a worker job's Context Session.
func (s *Server) recordWorkerJobSessionProgress(ctx context.Context, job store.WorkerJob, status, runner, branch, execOut, verifyOut, summary string, prNum int, prURL string) {
	if s.Store == nil {
		return
	}
	now := store.NowUTC()
	sess, err := s.Store.FindAutomationSessionByJob(ctx, job.ID)
	if err != nil {
		sess = store.AutomationSession{
			Kind:          "worker_job",
			RepoName:      job.RepoName,
			AppName:       job.AppName,
			Title:         job.Title,
			TriggerSource: "worker",
			WorkerID:      job.WorkerID,
			JobID:         job.ID,
			IssueNumber:   job.GitHubIssueNumber,
			ContextPrompt: job.Prompt,
			StartedAt:     now,
		}
	}
	if runner != "" {
		sess.Runner = runner
	}
	if branch != "" {
		sess.Branch = branch
		sess.DeliveryArtifacts = store.AppendSessionArtifact(sess.DeliveryArtifacts, store.DeliveryArtifact{
			Kind:  "branch",
			Label: branch,
			Ref:   branch,
		})
	}
	if prNum > 0 {
		sess.PRNumber = prNum
	}
	if prURL != "" {
		sess.PRURL = prURL
		sess.DeliveryArtifacts = store.AppendSessionArtifact(sess.DeliveryArtifacts, store.DeliveryArtifact{
			Kind:  "pr",
			Label: fmt.Sprintf("%s#%d", job.RepoName, prNum),
			URL:   prURL,
			Ref:   branch,
		})
	}

	if strings.TrimSpace(execOut) != "" {
		sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
			TS:      now,
			Stage:   "execution",
			Actor:   nonEmptyString(runner, job.WorkerID, "df-worker"),
			Summary: "Agent execution completed inside isolated worktree",
			Detail:  truncateSessionDetail(execOut, 1800),
		})
	}
	if strings.TrimSpace(verifyOut) != "" {
		sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
			TS:      now,
			Stage:   "verification",
			Actor:   nonEmptyString(job.WorkerID, "df-worker"),
			Summary: "Repository verification checks ran inside worktree",
			Detail:  truncateSessionDetail(verifyOut, 1800),
		})
	}

	switch status {
	case "running":
		sess.DeliveryStatus = "in_progress"
		if summary != "" {
			sess.DeliverySummary = summary
			sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
				TS:      now,
				Stage:   "execution",
				Actor:   nonEmptyString(job.WorkerID, "df-worker"),
				Summary: summary,
			})
		}
	case "completed":
		sess.DeliveryStatus = "awaiting_review"
		sess.CompletedAt = now
		sess.DeliverySummary = nonEmptyString(summary, fmt.Sprintf("Completed on %s; ready for review.", branch))
		sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
			TS:      now,
			Stage:   "delivery",
			Actor:   nonEmptyString(runner, job.WorkerID, "df-worker"),
			Summary: sess.DeliverySummary,
		})
	case "failed":
		sess.DeliveryStatus = "failed"
		sess.CompletedAt = now
		sess.DeliverySummary = nonEmptyString(summary, "Worker job failed; needs human triage.")
		sess.Transcript = append(sess.Transcript, store.AutomationSessionEntry{
			TS:      now,
			Stage:   "error",
			Actor:   nonEmptyString(job.WorkerID, "df-worker"),
			Summary: sess.DeliverySummary,
		})
	}
	_, _ = s.Store.UpsertAutomationSession(ctx, sess)

	// Keep any linked Jira ticket synchronized with worker job progress & raised GitHub PR!
	if key := factory.ExtractJiraKey(nonEmptyString(job.TaskID, job.Title)); key != "" {
		if tk, tErr := s.Store.GetJiraTicket(ctx, key); tErr == nil {
			if prNum > 0 {
				tk.PRNumber = prNum
			}
			if prURL != "" {
				tk.PRURL = prURL
			}
			switch status {
			case "running":
				if tk.WorkflowState != "delivered" {
					tk.WorkflowState = "in_progress"
				}
			case "completed":
				if tk.WorkflowState != "delivered" {
					tk.WorkflowState = "in_review"
				}
			}
			_, _ = s.Store.UpsertJiraTicket(ctx, tk)
		}
	}
}

func truncateSessionDetail(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]"
}

func nonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
