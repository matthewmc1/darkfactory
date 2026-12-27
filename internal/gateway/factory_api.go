package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// FactoryPipelineFunnel gives live counts across each stage of the risk-gated GitHub loop.
type FactoryPipelineFunnel struct {
	NeedsHumanIssues int `json:"needs_human_issues"`
	AIReadyIssues    int `json:"ai_ready_issues"`
	QueuedJobs       int `json:"queued_jobs"`
	ActiveJobs       int `json:"active_jobs"`
	PendingPRReviews int `json:"pending_pr_reviews"`
	EscalatedPRs     int `json:"escalated_prs"`
	AutoMergedToday        int `json:"auto_merged_today"`
	AutoMergedTotal        int `json:"auto_merged_total"`
	OpenIncidents          int `json:"open_incidents"`
	SessionsAwaitingReview int `json:"sessions_awaiting_review"`
	SessionsDelivered      int `json:"sessions_delivered"`
	JiraNeedsHuman         int `json:"jira_needs_human"`
	JiraAIReady            int `json:"jira_ai_ready"`
}

// FactoryStatusResponse is the unified snapshot backing the Factory Loop, Objectives, SRE & Worker Fleet UI.
type FactoryStatusResponse struct {
	Config                  store.FactoryLoopConfig      `json:"config"`
	Funnel                  FactoryPipelineFunnel        `json:"funnel"`
	LastTick                *factory.LoopTickReport      `json:"last_tick,omitempty"`
	GitHubWebhookConfigured bool                         `json:"github_webhook_configured"`
	OrcaInstalled           bool                         `json:"orca_installed"`
	ProjectV2Ready          bool                         `json:"project_v2_ready"`
	ProjectV2Detail         string                       `json:"project_v2_detail"`
	Objectives              []store.AppObjective         `json:"objectives"`
	PRReviews               []store.PRReview             `json:"pr_reviews"`
	NeedsHumanIssues        []store.ProjectIssue         `json:"needs_human_issues"`
	AIReadyIssues           []store.ProjectIssue         `json:"ai_ready_issues"`
	Incidents               []store.SREIncident          `json:"incidents"`
	Workers                 []store.WorkerNode           `json:"workers"`
	Jobs                    []store.WorkerJob            `json:"jobs"`
	AutomationSessions      []store.AutomationSession    `json:"automation_sessions"`
	Audits                  []store.WorkstreamAudit      `json:"audits"`
	JiraTickets             []store.JiraTicket           `json:"jira_tickets"`
	JiraConfig              store.JiraConfig             `json:"jira_config"`
	JiraStatus              factory.JiraConnectionStatus `json:"jira_status"`
}

func (s *Server) factoryEngine(p auth.Principal) *factory.Engine {
	if s.Factory != nil {
		return s.Factory
	}
	return factory.NewEngine(s.Store, s.Tasks, s.Notify, p.UID)
}

func (s *Server) registerFactoryRoutes(mux *http.ServeMux) {
	// Continuous GitHub Loop, Risk-Gated PR Review & Per-App Objective Functions.
	mux.HandleFunc("GET /api/v1/factory/status", s.withAuth(s.handleFactoryStatus))
	mux.HandleFunc("PATCH /api/v1/factory/config", s.withWriteAuth(s.handleUpdateFactoryConfig))
	mux.HandleFunc("POST /api/v1/factory/tick", s.withWriteAuth(s.handleFactoryTick))
	mux.HandleFunc("POST /api/v1/factory/labels/init", s.withWriteAuth(s.handleFactoryLabelsInit))
	mux.HandleFunc("POST /api/v1/factory/issues/approve-ai-ready", s.withWriteAuth(s.handleApproveIssueAIReady))
	mux.HandleFunc("POST /api/v1/factory/prs/review", s.withWriteAuth(s.handleReviewSinglePR))
	mux.HandleFunc("POST /api/v1/factory/prs/{id}/refresh-checks", s.withWriteAuth(s.handleRefreshPRChecks))
	mux.HandleFunc("GET /api/v1/factory/prs/{id}/diff", s.withAuth(s.handleGetPRDiff))
	mux.HandleFunc("POST /api/v1/factory/prs/{id}/approve-merge", s.withWriteAuth(s.handleApproveAndMergePR))
	mux.HandleFunc("GET /api/v1/factory/objectives", s.withAuth(s.handleListObjectives))
	mux.HandleFunc("POST /api/v1/factory/objectives/scan", s.withWriteAuth(s.handleScanObjectives))
	mux.HandleFunc("POST /api/v1/factory/objectives/{id}/metrics", s.withSREAuth(s.handleIngestObjectiveMetrics))
	mux.HandleFunc("POST /api/v1/factory/planner/run", s.withWriteAuth(s.handleRunPlanner))
	mux.HandleFunc("POST /api/v1/factory/planner/dispatch", s.withWriteAuth(s.handleDispatchPlannerProposal))

	// Stage 2 Real-Time GitHub App Webhook Receiver (authenticated strictly via HMAC-SHA256).
	mux.HandleFunc("POST /api/v1/webhooks/github", s.handleGitHubWebhook)

	// SRE Observability & Incident Triage Plane (accessible to SRE role + Engineers/Admins).
	mux.HandleFunc("GET /api/v1/sre/incidents", s.withSREAuth(s.handleListSREIncidents))
	mux.HandleFunc("POST /api/v1/sre/incidents", s.withSREAuth(s.handleCreateSREIncident))
	mux.HandleFunc("POST /api/v1/sre/webhooks/gcp", s.withSREAuth(s.handleSREWebhook))
	mux.HandleFunc("POST /api/v1/sre/incidents/{id}/triage", s.withSREAuth(s.handleTriageSREIncident))
	mux.HandleFunc("POST /api/v1/sre/incidents/{id}/resolve", s.withSREAuth(s.handleResolveSREIncident))

	// Hub <-> Worker Pull Queue API (Stage 1 embedded Mac -> Stage 2 GCP Hub + Dedicated Mac Worker over Tailscale).
	mux.HandleFunc("GET /api/v1/workers", s.withAuth(s.handleListWorkers))
	mux.HandleFunc("POST /api/v1/workers/register", s.withWriteAuth(s.handleRegisterWorker))
	mux.HandleFunc("POST /api/v1/workers/jobs/lease", s.withWriteAuth(s.handleLeaseWorkerJob))
	mux.HandleFunc("POST /api/v1/workers/jobs/{id}/complete", s.withWriteAuth(s.handleCompleteWorkerJob))
	mux.HandleFunc("POST /api/v1/workers/jobs/{id}/requeue", s.withWriteAuth(s.handleRequeueWorkerJob))
	s.registerWorkerLiveRoutes(mux)

	// Unified Automation Context Sessions & Delivery Review Trail (Desktop + Mobile).
	s.registerSessionRoutes(mux)

	// Periodic Pillar Audits (Perf / Security & Auth / Cost & Billing / Goals) & Jira Ticket Workflow.
	s.registerAuditAndJiraRoutes(mux)

	// Longitudinal Product Usage Evolution & Pattern-Driven Objective Breakdown.
	s.registerUsageEvolutionRoutes(mux)
}

// withSREAuth allows SRE, engineer, and admin principals (blocking read-only share links).
func (s *Server) withSREAuth(h authedHandler) http.HandlerFunc {
	return s.withAuth(func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if p.IsReadOnlyShare() {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "read-only share links cannot access SRE incident operations"})
			return
		}
		h(w, r, p)
	})
}

func (s *Server) buildFactoryStatus(ctx context.Context, p auth.Principal) FactoryStatusResponse {
	eng := s.factoryEngine(p)
	cfg, _ := s.Store.GetFactoryLoopConfig(ctx)
	objs, _ := s.Store.ListAppObjectives(ctx, "")
	prs, _ := s.Store.ListPRReviews(ctx, "", "", 80)
	incidents, _ := s.Store.ListSREIncidents(ctx, "", 50)
	workers, _ := s.Store.ListWorkerNodes(ctx)
	jobs, _ := s.Store.ListWorkerJobs(ctx, "", 80)
	issues, _ := s.Store.ListProjectIssues(ctx, "")
	sessions, _ := s.Store.ListAutomationSessions(ctx, "", "", "", "", 40)
	audits, _ := s.Store.ListWorkstreamAudits(ctx, "")
	jiraCfg, _ := s.Store.GetJiraConfig(ctx)
	jiraTickets, _ := s.Store.ListJiraTickets(ctx, "", "", 80)
	jiraStatus := s.jiraBridge().ConnectionStatus(ctx, jiraCfg)

	if objs == nil {
		objs = []store.AppObjective{}
	}
	if prs == nil {
		prs = []store.PRReview{}
	}
	if incidents == nil {
		incidents = []store.SREIncident{}
	}
	if workers == nil {
		workers = []store.WorkerNode{}
	}
	if jobs == nil {
		jobs = []store.WorkerJob{}
	}
	if sessions == nil {
		sessions = []store.AutomationSession{}
	}
	if audits == nil {
		audits = []store.WorkstreamAudit{}
	}
	if jiraTickets == nil {
		jiraTickets = []store.JiraTicket{}
	}

	needsHuman := []store.ProjectIssue{}
	aiReady := []store.ProjectIssue{}
	for _, iss := range issues {
		if iss.State != "open" {
			continue
		}
		hasNH, hasAR := false, false
		for _, l := range iss.Labels {
			ll := strings.ToLower(strings.TrimSpace(l))
			if ll == factory.LabelNeedsHuman || ll == "owner-review" {
				hasNH = true
			}
			if ll == factory.LabelAIReady {
				hasAR = true
			}
		}
		if hasNH {
			needsHuman = append(needsHuman, iss)
		} else if hasAR {
			aiReady = append(aiReady, iss)
		}
	}

	funnel := FactoryPipelineFunnel{
		NeedsHumanIssues: len(needsHuman),
		AIReadyIssues:    len(aiReady),
	}
	for _, j := range jobs {
		switch j.Status {
		case "queued":
			funnel.QueuedJobs++
		case "leased", "running":
			funnel.ActiveJobs++
		}
	}
	for _, pr := range prs {
		switch pr.State {
		case "pending_review":
			funnel.PendingPRReviews++
		case "escalated_human":
			funnel.EscalatedPRs++
		case "auto_merged":
			funnel.AutoMergedTotal++
		}
	}
	repos, _ := s.Store.ListRepos(ctx)
	for _, r := range repos {
		if n, err := s.Store.CountAutoMergedToday(ctx, r.Name); err == nil {
			funnel.AutoMergedToday += n
		}
	}
	for _, inc := range incidents {
		if inc.Status != "resolved" {
			funnel.OpenIncidents++
		}
	}
	for _, sess := range sessions {
		switch sess.DeliveryStatus {
		case "awaiting_review":
			funnel.SessionsAwaitingReview++
		case "delivered":
			funnel.SessionsDelivered++
		}
	}
	for _, jt := range jiraTickets {
		switch jt.WorkflowState {
		case "needs_human":
			funnel.JiraNeedsHuman++
		case "ai_ready", "in_progress", "in_review":
			funnel.JiraAIReady++
		}
	}

	projReady, projDetail := false, "GitHub CLI not checked"
	if eng.GitHub != nil {
		projReady, projDetail = eng.GitHub.CheckProjectV2Scope(ctx)
	}

	orcaInstalled := harness.ResolveBinary("orca", "") != ""
	if !orcaInstalled && runtime.GOOS == "darwin" {
		if _, err := os.Stat("/Applications/Orca.app"); err == nil {
			orcaInstalled = true
		}
	}

	return FactoryStatusResponse{
		Config:                  cfg,
		Funnel:                  funnel,
		LastTick:                eng.LastTickReport(),
		GitHubWebhookConfigured: strings.TrimSpace(os.Getenv("DARKFACTORY_GITHUB_WEBHOOK_SECRET")) != "",
		OrcaInstalled:           orcaInstalled,
		ProjectV2Ready:          projReady,
		ProjectV2Detail:         projDetail,
		Objectives:              objs,
		PRReviews:               prs,
		NeedsHumanIssues:        needsHuman,
		AIReadyIssues:           aiReady,
		Incidents:               incidents,
		Workers:                 workers,
		Jobs:                    jobs,
		AutomationSessions:      sessions,
		Audits:                  audits,
		JiraTickets:             jiraTickets,
		JiraConfig:              jiraCfg,
		JiraStatus:              jiraStatus,
	}
}

func (s *Server) handleFactoryStatus(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	writeJSON(w, http.StatusOK, s.buildFactoryStatus(r.Context(), p))
}

func (s *Server) handleUpdateFactoryConfig(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	cfg, err := s.Store.GetFactoryLoopConfig(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var patch struct {
		Enabled             *bool    `json:"enabled"`
		PollIntervalSec     *int     `json:"poll_interval_sec"`
		AutoMergeEnabled    *bool    `json:"auto_merge_enabled"`
		DailyAutoMergeCap   *int     `json:"daily_auto_merge_cap"`
		MaxCIRetries        *int     `json:"max_ci_retries"`
		GitHubProjectOwner  *string  `json:"github_project_owner"`
		GitHubProjectNumber *int     `json:"github_project_number"`
		PlannerEnabled      *bool    `json:"planner_enabled"`
		PlannerIntervalMin  *int     `json:"planner_interval_min"`
		ExtraSensitivePaths []string `json:"extra_sensitive_paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if patch.Enabled != nil {
		cfg.Enabled = *patch.Enabled
	}
	if patch.PollIntervalSec != nil {
		cfg.PollIntervalSec = *patch.PollIntervalSec
	}
	if patch.AutoMergeEnabled != nil {
		cfg.AutoMergeEnabled = *patch.AutoMergeEnabled
	}
	if patch.DailyAutoMergeCap != nil {
		cfg.DailyAutoMergeCap = *patch.DailyAutoMergeCap
	}
	if patch.MaxCIRetries != nil {
		cfg.MaxCIRetries = *patch.MaxCIRetries
	}
	if patch.GitHubProjectOwner != nil {
		cfg.GitHubProjectOwner = strings.TrimSpace(*patch.GitHubProjectOwner)
	}
	if patch.GitHubProjectNumber != nil {
		cfg.GitHubProjectNumber = *patch.GitHubProjectNumber
	}
	if patch.PlannerEnabled != nil {
		cfg.PlannerEnabled = *patch.PlannerEnabled
	}
	if patch.PlannerIntervalMin != nil {
		cfg.PlannerIntervalMin = *patch.PlannerIntervalMin
	}
	if patch.ExtraSensitivePaths != nil {
		cfg.ExtraSensitivePaths = patch.ExtraSensitivePaths
	}
	if err := s.Store.SaveFactoryLoopConfig(r.Context(), cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, s.buildFactoryStatus(r.Context(), p))
}

func (s *Server) handleFactoryTick(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo string `json:"repo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	eng := s.factoryEngine(p)
	rep := eng.Tick(r.Context(), strings.TrimSpace(body.Repo))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"report": rep,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleFactoryLabelsInit(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo string `json:"repo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Repo) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo (owner/name) is required"})
		return
	}
	eng := s.factoryEngine(p)
	if err := eng.GitHub.EnsureStandardLabels(r.Context(), strings.TrimSpace(body.Repo)); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"repo":   strings.TrimSpace(body.Repo),
		"labels": len(factory.StandardFactoryLabels),
	})
}

func (s *Server) handleApproveIssueAIReady(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo        string `json:"repo"`
		IssueNumber int    `json:"issue_number"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Repo) == "" || body.IssueNumber <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo and positive issue_number are required"})
		return
	}
	eng := s.factoryEngine(p)
	job, err := eng.ApproveIssueAIReady(r.Context(), strings.TrimSpace(body.Repo), body.IssueNumber)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"job":    job,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleReviewSinglePR(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo     string `json:"repo"`
		PRNumber int    `json:"pr_number"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Repo) == "" || body.PRNumber <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo and positive pr_number are required"})
		return
	}
	eng := s.factoryEngine(p)
	pr, disp, err := eng.ReviewSinglePR(r.Context(), strings.TrimSpace(body.Repo), body.PRNumber)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"pr_review":   pr,
		"disposition": disp,
		"status":      s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleRefreshPRChecks(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing pr review id"})
		return
	}
	eng := s.factoryEngine(p)
	pr, err := eng.RefreshPRChecks(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"pr_review": pr,
		"status":    s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleGetPRDiff(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing pr review id"})
		return
	}
	pr, err := s.Store.GetPRReview(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pr review not found"})
		return
	}
	eng := s.factoryEngine(p)
	diffText, err := eng.GitHub.GetPRDiff(r.Context(), pr.RepoName, pr.PRNumber)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	const maxDiffBytes = 64 * 1024
	truncated := false
	if len(diffText) > maxDiffBytes {
		diffText = diffText[:maxDiffBytes] + "\n... [diff truncated at 64 KiB — click Open in Orca or GitHub for full diff]"
		truncated = true
	}
	repoPath := pr.RepoName
	if reg, err := s.Store.GetRepoByName(r.Context(), pr.RepoName); err == nil && reg.LocalPath != "" {
		repoPath = reg.LocalPath
	}
	q := url.Values{}
	q.Set("repo", repoPath)
	q.Set("name", "pr-"+strconv.Itoa(pr.PRNumber))
	if pr.Branch != "" {
		q.Set("branch", pr.Branch)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pr_review":         pr,
		"diff":              diffText,
		"truncated":         truncated,
		"orca_worktree_url": "orca://worktree/create?" + q.Encode(),
	})
}

func (s *Server) handleApproveAndMergePR(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing pr review id"})
		return
	}
	eng := s.factoryEngine(p)
	updated, err := eng.ApproveAndMergePR(r.Context(), id, p.TailscaleLogin)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"pr_review": updated,
		"status":    s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleListObjectives(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	objs, err := s.Store.ListAppObjectives(r.Context(), repo)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"objectives": objs})
}

func (s *Server) handleScanObjectives(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo string `json:"repo"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	eng := s.factoryEngine(p)
	objs, err := eng.ScanAllObjectives(r.Context(), strings.TrimSpace(body.Repo))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"objectives": objs})
}

func (s *Server) handleIngestObjectiveMetrics(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body factory.ObjectiveMetricsUpdate
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	eng := s.factoryEngine(p)
	obj, inc, err := eng.IngestObjectiveMetrics(r.Context(), id, body)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "objective": obj, "incident": inc})
}

func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(os.Getenv("DARKFACTORY_GITHUB_WEBHOOK_SECRET"))
	if secret == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "github webhook secret not configured (set DARKFACTORY_GITHUB_WEBHOOK_SECRET)"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "read body failed"})
		return
	}
	sig := r.Header.Get("X-Hub-Signature-256")
	if !factory.VerifyGitHubWebhookSignature(secret, raw, sig) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid X-Hub-Signature-256"})
		return
	}
	eventType := strings.TrimSpace(r.Header.Get("X-GitHub-Event"))
	eng := s.Factory
	if eng == nil {
		eng = factory.NewEngine(s.Store, s.Tasks, s.Notify, 0)
	}
	out, err := eng.HandleGitHubWebhook(r.Context(), eventType, raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "outcome": out})
}

func (s *Server) handleRunPlanner(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo         string `json:"repo"`
		App          string `json:"app"`
		CreateGitHub bool   `json:"create_github"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	eng := s.factoryEngine(p)
	proposals, err := eng.RunPlannerForApp(r.Context(), strings.TrimSpace(body.Repo), strings.TrimSpace(body.App), body.CreateGitHub)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"proposals": proposals,
		"status":    s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleDispatchPlannerProposal(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Proposal factory.PlannedTicketProposal `json:"proposal"`
		AIReady  bool                          `json:"ai_ready"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	actor := nonEmptyString(p.TailscaleLogin, p.Username, "operator")
	prop, job, sess, err := s.factoryEngine(p).DispatchProposal(r.Context(), body.Proposal, body.AIReady, actor)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"proposal": prop,
		"job":      job,
		"session":  sess,
		"status":   s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleListSREIncidents(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, err := s.Store.ListSREIncidents(r.Context(), status, 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": list})
}

func (s *Server) handleCreateSREIncident(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed reading body"})
		return
	}
	inc, err := factory.ParseObservabilityWebhook("manual", raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved, err := s.Store.CreateSREIncident(r.Context(), inc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if r.URL.Query().Get("auto_triage") == "true" {
		createGH := r.URL.Query().Get("create_github") == "true"
		if triaged, err := s.factoryEngine(p).TriageIncident(r.Context(), saved.ID, createGH); err == nil {
			saved = triaged
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "incident": saved})
}

func (s *Server) handleSREWebhook(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed reading webhook body"})
		return
	}
	inc, err := factory.ParseObservabilityWebhook("gcp_monitoring", raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved, err := s.Store.CreateSREIncident(r.Context(), inc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// Automatically run AI SRE Triage on incoming GCP alerts (creating GitHub ticket only if explicitly enabled).
	createGH := r.URL.Query().Get("create_github") == "true"
	triaged, err := s.factoryEngine(p).TriageIncident(r.Context(), saved.ID, createGH)
	if err == nil {
		saved = triaged
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "incident": saved})
}

func (s *Server) handleTriageSREIncident(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		CreateGitHub bool `json:"create_github"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	triaged, err := s.factoryEngine(p).TriageIncident(r.Context(), id, body.CreateGitHub)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "incident": triaged})
}

func (s *Server) handleResolveSREIncident(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	inc, err := s.Store.GetSREIncident(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "incident not found"})
		return
	}
	inc.Status = "resolved"
	inc.ResolvedAt = store.NowUTC()
	updated, err := s.Store.UpdateSREIncident(r.Context(), inc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "incident": updated})
}

func (s *Server) handleListWorkers(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	nodes, _ := s.Store.ListWorkerNodes(r.Context())
	jobs, _ := s.Store.ListWorkerJobs(r.Context(), "", 50)
	writeJSON(w, http.StatusOK, map[string]any{"workers": nodes, "jobs": jobs})
}

func (s *Server) handleRegisterWorker(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	var body struct {
		store.WorkerNode
		ReclaimOrphans bool     `json:"reclaim_orphans"`
		ActiveJobIDs   []string `json:"active_job_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.Hostname == "" {
		body.Hostname, _ = os.Hostname()
	}
	if body.OS == "" {
		body.OS = runtime.GOOS
	}
	if body.Arch == "" {
		body.Arch = runtime.GOARCH
	}
	saved, err := s.Store.UpsertWorkerNode(r.Context(), body.WorkerNode)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	requeued := 0
	if body.ReclaimOrphans && saved.ActiveSlots == 0 {
		if n, rErr := s.Store.RequeueOrphanedWorkerJobs(r.Context(), saved.ID); rErr == nil && n > 0 {
			requeued = n
			_, _ = s.Store.RecordWatchdogEvent(r.Context(), store.WatchdogEvent{
				Kind:     "worker_orphan_requeued",
				Severity: "info",
				Summary:  "Re-queued " + strconv.Itoa(n) + " orphaned job(s) after worker " + saved.ID + " restarted",
			})
		}
	} else if body.ActiveJobIDs != nil {
		if n, rErr := s.Store.ReconcileWorkerActiveJobs(r.Context(), saved.ID, body.ActiveJobIDs); rErr == nil && n > 0 {
			_, _ = s.Store.RecordWatchdogEvent(r.Context(), store.WatchdogEvent{
				Kind:     "worker_phantom_reconciled",
				Severity: "warn",
				Summary:  "Cleared " + strconv.Itoa(n) + " phantom running job(s) no longer active on worker " + saved.ID,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "worker": saved, "requeued_orphans": requeued})
}

func (s *Server) handleRequeueWorkerJob(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing job id"})
		return
	}
	job, err := s.Store.RequeueWorkerJob(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"job":    job,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleLeaseWorkerJob(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	var body struct {
		WorkerID     string   `json:"worker_id"`
		Capabilities []string `json:"capabilities"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.WorkerID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "worker_id is required"})
		return
	}
	job, err := s.Store.LeaseNextWorkerJob(r.Context(), strings.TrimSpace(body.WorkerID), body.Capabilities)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if job != nil {
		s.recordWorkerJobSessionStart(r.Context(), job, strings.TrimSpace(body.WorkerID))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
}

func (s *Server) handleCompleteWorkerJob(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Status          string `json:"status"`
		RunID           string `json:"run_id"`
		Runner          string `json:"runner"`
		Branch          string `json:"branch"`
		PRNumber        int    `json:"pr_number"`
		PRURL           string `json:"pr_url"`
		ResultSummary   string `json:"result_summary"`
		ExecutionOutput string `json:"execution_output"`
		VerifyOutput    string `json:"verify_output"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	updated, err := s.Store.CompleteWorkerJob(r.Context(), id, body.Status, body.RunID, body.PRNumber, body.PRURL, body.ResultSummary)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.recordWorkerJobSessionProgress(
		r.Context(),
		updated,
		body.Status,
		body.Runner,
		body.Branch,
		body.ExecutionOutput,
		body.VerifyOutput,
		body.ResultSummary,
		body.PRNumber,
		body.PRURL,
	)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": updated})
}
