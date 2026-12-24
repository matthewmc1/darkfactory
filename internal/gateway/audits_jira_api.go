package gateway

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/store"
)

func (s *Server) jiraBridge() *factory.JiraBridge {
	s.jiraMu.Lock()
	defer s.jiraMu.Unlock()
	if s.Jira == nil {
		s.Jira = factory.NewJiraBridge()
	}
	return s.Jira
}

func (s *Server) registerAuditAndJiraRoutes(mux *http.ServeMux) {
	// Periodic Performance, Security & Auth, Cost & Billing, and Goal-Gap Audits.
	mux.HandleFunc("GET /api/v1/factory/audits", s.withAuth(s.handleListWorkstreamAudits))
	mux.HandleFunc("POST /api/v1/factory/audits/run", s.withWriteAuth(s.handleRunPillarAudits))
	mux.HandleFunc("POST /api/v1/factory/audits/promote-gap", s.withWriteAuth(s.handlePromoteAuditGap))

	// Unified Jira <-> GitHub PR Ticket Workflow (Orca Jira CLI + Jira Cloud REST API v3 + Manual Import).
	mux.HandleFunc("GET /api/v1/factory/jira/status", s.withAuth(s.handleJiraStatus))
	mux.HandleFunc("PATCH /api/v1/factory/jira/config", s.withWriteAuth(s.handleUpdateJiraConfig))
	mux.HandleFunc("POST /api/v1/factory/jira/sync", s.withWriteAuth(s.handleSyncJiraTickets))
	mux.HandleFunc("POST /api/v1/factory/jira/tickets", s.withWriteAuth(s.handleImportJiraTicket))
	mux.HandleFunc("POST /api/v1/factory/jira/tickets/{key}/ai-ready", s.withWriteAuth(s.handlePromoteJiraTicketAIReady))
}

func (s *Server) handleListWorkstreamAudits(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	audits, err := s.Store.ListWorkstreamAudits(r.Context(), repo)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audits": audits})
}

func (s *Server) handleRunPillarAudits(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Repo                 string `json:"repo"`
		CreateBacklogTickets bool   `json:"create_backlog_tickets"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	eng := s.factoryEngine(p)
	report, err := eng.RunPillarAudits(r.Context(), strings.TrimSpace(body.Repo), body.CreateBacklogTickets)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"report": report,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handlePromoteAuditGap(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		RepoName     string `json:"repo_name"`
		AppName      string `json:"app_name"`
		FindingID    string `json:"finding_id"`
		FindingTitle string `json:"finding_title"`
		AIReady      bool   `json:"ai_ready"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.RepoName) == "" || (strings.TrimSpace(body.FindingID) == "" && strings.TrimSpace(body.FindingTitle) == "") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name and finding_id are required"})
		return
	}
	actor := nonEmptyString(p.TailscaleLogin, p.Username, "operator")
	finding, job, sess, err := s.factoryEngine(p).PromoteAuditFinding(
		r.Context(),
		strings.TrimSpace(body.RepoName),
		strings.TrimSpace(body.AppName),
		strings.TrimSpace(body.FindingID),
		body.AIReady,
		actor,
		strings.TrimSpace(body.FindingTitle),
	)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"finding": finding,
		"job":     job,
		"session": sess,
		"status":  s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleJiraStatus(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	cfg, _ := s.Store.GetJiraConfig(r.Context())
	conn := s.jiraBridge().ConnectionStatus(r.Context(), cfg)
	tickets, _ := s.Store.ListJiraTickets(r.Context(), "", "", 80)
	if tickets == nil {
		tickets = []store.JiraTicket{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":  cfg,
		"status":  conn,
		"tickets": tickets,
	})
}

func (s *Server) handleUpdateJiraConfig(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	cfg, err := s.Store.GetJiraConfig(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var patch struct {
		Enabled         *bool    `json:"enabled"`
		Mode            *string  `json:"mode"`
		BaseURL         *string  `json:"base_url"`
		Email           *string  `json:"email"`
		ProjectKeys     []string `json:"project_keys"`
		DefaultRepo     *string  `json:"default_repo"`
		JQLFilter       *string  `json:"jql_filter"`
		AIReadyLabel    *string  `json:"ai_ready_label"`
		AIReadyStatus   *string  `json:"ai_ready_status"`
		MirrorToGitHub  *bool    `json:"mirror_to_github"`
		SyncIntervalMin *int     `json:"sync_interval_min"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if patch.Enabled != nil {
		cfg.Enabled = *patch.Enabled
	}
	if patch.Mode != nil {
		cfg.Mode = strings.TrimSpace(*patch.Mode)
	}
	if patch.BaseURL != nil {
		cfg.BaseURL = strings.TrimSpace(*patch.BaseURL)
	}
	if patch.Email != nil {
		cfg.Email = strings.TrimSpace(*patch.Email)
	}
	if patch.ProjectKeys != nil {
		cleaned := []string{}
		for _, k := range patch.ProjectKeys {
			if k = strings.ToUpper(strings.TrimSpace(k)); k != "" {
				cleaned = append(cleaned, k)
			}
		}
		cfg.ProjectKeys = cleaned
	}
	if patch.DefaultRepo != nil {
		cfg.DefaultRepo = strings.TrimSpace(*patch.DefaultRepo)
	}
	if patch.JQLFilter != nil {
		cfg.JQLFilter = strings.TrimSpace(*patch.JQLFilter)
	}
	if patch.AIReadyLabel != nil {
		cfg.AIReadyLabel = strings.TrimSpace(*patch.AIReadyLabel)
	}
	if patch.AIReadyStatus != nil {
		cfg.AIReadyStatus = strings.TrimSpace(*patch.AIReadyStatus)
	}
	if patch.MirrorToGitHub != nil {
		cfg.MirrorToGitHub = *patch.MirrorToGitHub
	}
	if patch.SyncIntervalMin != nil {
		cfg.SyncIntervalMin = *patch.SyncIntervalMin
	}
	saved, err := s.Store.SaveJiraConfig(r.Context(), cfg)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.jiraBridge().InvalidateCache()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"config": saved,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleSyncJiraTickets(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	cfg, _ := s.Store.GetJiraConfig(r.Context())
	jb := s.jiraBridge()
	jb.InvalidateCache()
	fetched, mode, err := jb.FetchTickets(r.Context(), cfg)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":     false,
			"mode":   mode,
			"error":  err.Error(),
			"status": s.buildFactoryStatus(r.Context(), p),
		})
		return
	}
	synced := 0
	for _, tk := range fetched {
		if _, uErr := s.Store.UpsertJiraTicket(r.Context(), tk); uErr == nil {
			synced++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"mode":   mode,
		"synced": synced,
		"status": s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handleImportJiraTicket(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		Key          string   `json:"key"`
		RepoName     string   `json:"repo_name"`
		AppName      string   `json:"app_name"`
		Workstream   string   `json:"workstream"`
		Title        string   `json:"title"`
		BodyMarkdown string   `json:"body_markdown"`
		Priority     string   `json:"priority"`
		HTMLURL      string   `json:"html_url"`
		Labels       []string `json:"labels"`
		MoveAIReady  bool     `json:"move_ai_ready"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	key := strings.ToUpper(strings.TrimSpace(body.Key))
	title := strings.TrimSpace(body.Title)
	if key == "" || title == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "key (e.g. EXO-101) and title are required"})
		return
	}
	cfg, _ := s.Store.GetJiraConfig(r.Context())
	repoName := nonEmptyString(body.RepoName, cfg.DefaultRepo)
	htmlURL := strings.TrimSpace(body.HTMLURL)
	if htmlURL == "" && cfg.BaseURL != "" {
		htmlURL = strings.TrimRight(cfg.BaseURL, "/") + "/browse/" + key
	}
	labels := body.Labels
	if len(labels) == 0 {
		labels = []string{factory.LabelNeedsHuman, "jira"}
	}
	saved, err := s.Store.UpsertJiraTicket(r.Context(), store.JiraTicket{
		Key:           key,
		RepoName:      repoName,
		AppName:       strings.TrimSpace(body.AppName),
		Workstream:    nonEmptyString(body.Workstream, "product"),
		Title:         title,
		BodyMarkdown:  strings.TrimSpace(body.BodyMarkdown),
		Status:        "To Do",
		Priority:      nonEmptyString(body.Priority, "Medium"),
		Labels:        labels,
		HTMLURL:       htmlURL,
		Source:        "manual",
		WorkflowState: "needs_human",
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	var job *store.WorkerJob
	var sess *store.AutomationSession
	if body.MoveAIReady {
		actor := nonEmptyString(p.TailscaleLogin, p.Username, "operator")
		promoted, j, se, pErr := s.factoryEngine(p).PromoteJiraTicketAIReady(
			r.Context(), s.jiraBridge(), saved.Key, repoName, strings.TrimSpace(body.AppName), actor,
		)
		if pErr != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": pErr.Error()})
			return
		}
		saved = promoted
		job = &j
		sess = &se
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":      true,
		"ticket":  saved,
		"job":     job,
		"session": sess,
		"status":  s.buildFactoryStatus(r.Context(), p),
	})
}

func (s *Server) handlePromoteJiraTicketAIReady(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	key := strings.ToUpper(strings.TrimSpace(r.PathValue("key")))
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing jira ticket key"})
		return
	}
	var body struct {
		RepoName string `json:"repo_name"`
		AppName  string `json:"app_name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	actor := nonEmptyString(p.TailscaleLogin, p.Username, "operator")
	tk, job, sess, err := s.factoryEngine(p).PromoteJiraTicketAIReady(
		r.Context(), s.jiraBridge(), key, strings.TrimSpace(body.RepoName), strings.TrimSpace(body.AppName), actor,
	)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"ticket":  tk,
		"job":     job,
		"session": sess,
		"status":  s.buildFactoryStatus(r.Context(), p),
	})
}
