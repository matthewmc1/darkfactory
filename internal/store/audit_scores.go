package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// AuditFinding captures one concrete Performance, Security & Auth, Cost & Billing, or Goal-Gap finding
// with observed evidence, an actionable engineering recommendation, and full GitHub/worker lifecycle state.
type AuditFinding struct {
	ID                     string   `json:"id"`
	Pillar                 string   `json:"pillar"`   // performance | security_auth | cost_billing | backlog_gap
	Severity               string   `json:"severity"` // low | medium | high | critical
	Title                  string   `json:"title"`
	Detail                 string   `json:"detail"`
	Evidence               string   `json:"evidence,omitempty"`
	Recommendation         string   `json:"recommendation,omitempty"`
	ExpectedImpact         string   `json:"expected_impact,omitempty"`
	ActionSteps            []string `json:"action_steps,omitempty"`
	Workstream             string   `json:"workstream"`
	RecommendedTicketTitle string   `json:"recommended_ticket_title"`
	ScopePaths             []string `json:"scope_paths"`
	TicketCreated          bool     `json:"ticket_created,omitempty"`
	GitHubIssueNumber      int      `json:"github_issue_number,omitempty"`
	GitHubIssueURL         string   `json:"github_issue_url,omitempty"`
	WorkflowState          string   `json:"workflow_state,omitempty"` // open | needs_human | ai_ready | building | delivered
	WorkerJobID            string   `json:"worker_job_id,omitempty"`
	JiraKey                string   `json:"jira_key,omitempty"`
}

// WorkstreamAudit stores periodic 0-100 pillar scores rendered directly on Repo & App Workspace cards.
type WorkstreamAudit struct {
	ID                   string         `json:"id"`
	RepoName             string         `json:"repo_name"`
	AppName              string         `json:"app_name"`
	PerformanceScore     int            `json:"performance_score"`
	PerformanceSummary   string         `json:"performance_summary"`
	SecurityAuthScore    int            `json:"security_auth_score"`
	SecurityAuthSummary  string         `json:"security_auth_summary"`
	CostBillingScore     int            `json:"cost_billing_score"`
	CostBillingSummary   string         `json:"cost_billing_summary"`
	GoalAlignmentScore   int            `json:"goal_alignment_score"`
	GoalAlignmentSummary string         `json:"goal_alignment_summary"`
	OverallScore         int            `json:"overall_score"`
	Findings             []AuditFinding `json:"findings"`
	AuditedAt            string         `json:"audited_at"`
}

// JiraConfig stores non-secret Jira integration configuration (API token always comes from JIRA_API_TOKEN env or Orca keychain).
type JiraConfig struct {
	Enabled         bool     `json:"enabled"`
	Mode            string   `json:"mode"` // auto | orca | rest
	BaseURL         string   `json:"base_url"`
	Email           string   `json:"email"`
	ProjectKeys     []string `json:"project_keys"`
	DefaultRepo     string   `json:"default_repo"`
	JQLFilter       string   `json:"jql_filter"`
	AIReadyLabel    string   `json:"ai_ready_label"`
	AIReadyStatus   string   `json:"ai_ready_status"`
	MirrorToGitHub  bool     `json:"mirror_to_github"`
	SyncIntervalMin int      `json:"sync_interval_min"`
	UpdatedAt       string   `json:"updated_at"`
}

// JiraTicket tracks a Jira issue through darkfactory's `needs_human` -> `ai_ready` -> GitHub PR -> delivered flow.
type JiraTicket struct {
	Key               string   `json:"key"`
	ProjectKey        string   `json:"project_key"`
	RepoName          string   `json:"repo_name"`
	AppName           string   `json:"app_name,omitempty"`
	Workstream        string   `json:"workstream"`
	Title             string   `json:"title"`
	BodyMarkdown      string   `json:"body_markdown"`
	Status            string   `json:"status"`
	Priority          string   `json:"priority"`
	Labels            []string `json:"labels"`
	Assignee          string   `json:"assignee,omitempty"`
	HTMLURL           string   `json:"html_url,omitempty"`
	Source            string   `json:"source"`         // orca_jira | jira_rest | manual
	WorkflowState     string   `json:"workflow_state"` // needs_human | ai_ready | in_progress | in_review | delivered
	GitHubIssueNumber int      `json:"github_issue_number,omitempty"`
	GitHubIssueURL    string   `json:"github_issue_url,omitempty"`
	PRNumber          int      `json:"pr_number,omitempty"`
	PRURL             string   `json:"pr_url,omitempty"`
	WorkerJobID       string   `json:"worker_job_id,omitempty"`
	SessionID         string   `json:"session_id,omitempty"`
	UpdatedAt         string   `json:"updated_at"`
}

func DefaultJiraConfig() JiraConfig {
	return JiraConfig{
		Enabled:         true,
		Mode:            "auto",
		ProjectKeys:     []string{},
		JQLFilter:       "statusCategory != Done ORDER BY updated DESC",
		AIReadyLabel:    "ai-ready",
		MirrorToGitHub:  true,
		SyncIntervalMin: 15,
		UpdatedAt:       NowUTC(),
	}
}

func AuditKey(repoName, appName string) string {
	return strings.TrimSpace(repoName) + "::" + strings.TrimSpace(appName)
}

func (s *Store) UpsertWorkstreamAudit(ctx context.Context, a WorkstreamAudit) (WorkstreamAudit, error) {
	a.RepoName = strings.TrimSpace(a.RepoName)
	a.AppName = strings.TrimSpace(a.AppName)
	a.ID = AuditKey(a.RepoName, a.AppName)
	if a.AuditedAt == "" {
		a.AuditedAt = NowUTC()
	}
	if a.Findings == nil {
		a.Findings = []AuditFinding{}
	}
	findingsJSON, _ := json.Marshal(a.Findings)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO workstream_audits (
			id, repo_name, app_name,
			performance_score, performance_summary,
			security_auth_score, security_auth_summary,
			cost_billing_score, cost_billing_summary,
			goal_alignment_score, goal_alignment_summary,
			overall_score, findings_json, audited_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			performance_score = excluded.performance_score,
			performance_summary = excluded.performance_summary,
			security_auth_score = excluded.security_auth_score,
			security_auth_summary = excluded.security_auth_summary,
			cost_billing_score = excluded.cost_billing_score,
			cost_billing_summary = excluded.cost_billing_summary,
			goal_alignment_score = excluded.goal_alignment_score,
			goal_alignment_summary = excluded.goal_alignment_summary,
			overall_score = excluded.overall_score,
			findings_json = excluded.findings_json,
			audited_at = excluded.audited_at
	`,
		a.ID, a.RepoName, a.AppName,
		a.PerformanceScore, a.PerformanceSummary,
		a.SecurityAuthScore, a.SecurityAuthSummary,
		a.CostBillingScore, a.CostBillingSummary,
		a.GoalAlignmentScore, a.GoalAlignmentSummary,
		a.OverallScore, string(findingsJSON), a.AuditedAt,
	)
	if err != nil {
		return WorkstreamAudit{}, err
	}
	return a, nil
}

func (s *Store) ListWorkstreamAudits(ctx context.Context, repoName string) ([]WorkstreamAudit, error) {
	q := `
		SELECT id, repo_name, app_name,
			performance_score, performance_summary,
			security_auth_score, security_auth_summary,
			cost_billing_score, cost_billing_summary,
			goal_alignment_score, goal_alignment_summary,
			overall_score, findings_json, audited_at
		FROM workstream_audits WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(repoName) != "" {
		q += ` AND repo_name = ?`
		args = append(args, strings.TrimSpace(repoName))
	}
	q += ` ORDER BY repo_name ASC, app_name ASC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkstreamAudit{}
	for rows.Next() {
		var a WorkstreamAudit
		var findingsRaw string
		if err := rows.Scan(
			&a.ID, &a.RepoName, &a.AppName,
			&a.PerformanceScore, &a.PerformanceSummary,
			&a.SecurityAuthScore, &a.SecurityAuthSummary,
			&a.CostBillingScore, &a.CostBillingSummary,
			&a.GoalAlignmentScore, &a.GoalAlignmentSummary,
			&a.OverallScore, &findingsRaw, &a.AuditedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(findingsRaw), &a.Findings)
		if a.Findings == nil {
			a.Findings = []AuditFinding{}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetJiraConfig(ctx context.Context) (JiraConfig, error) {
	cfg := DefaultJiraConfig()
	var enabled, mirror int
	var projRaw string
	err := s.db.QueryRowContext(ctx, `
		SELECT enabled, mode, base_url, email, project_keys_json, default_repo,
			jql_filter, ai_ready_label, ai_ready_status, mirror_to_github, sync_interval_min, updated_at
		FROM jira_config WHERE id = 1
	`).Scan(
		&enabled, &cfg.Mode, &cfg.BaseURL, &cfg.Email, &projRaw, &cfg.DefaultRepo,
		&cfg.JQLFilter, &cfg.AIReadyLabel, &cfg.AIReadyStatus, &mirror, &cfg.SyncIntervalMin, &cfg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	cfg.Enabled = enabled != 0
	cfg.MirrorToGitHub = mirror != 0
	_ = json.Unmarshal([]byte(projRaw), &cfg.ProjectKeys)
	if cfg.ProjectKeys == nil {
		cfg.ProjectKeys = []string{}
	}
	if cfg.AIReadyLabel == "" {
		cfg.AIReadyLabel = "ai-ready"
	}
	return cfg, nil
}

func (s *Store) SaveJiraConfig(ctx context.Context, cfg JiraConfig) (JiraConfig, error) {
	if cfg.Mode == "" {
		cfg.Mode = "auto"
	}
	if cfg.AIReadyLabel == "" {
		cfg.AIReadyLabel = "ai-ready"
	}
	if cfg.JQLFilter == "" {
		cfg.JQLFilter = "statusCategory != Done ORDER BY updated DESC"
	}
	if cfg.SyncIntervalMin <= 0 {
		cfg.SyncIntervalMin = 15
	}
	if cfg.ProjectKeys == nil {
		cfg.ProjectKeys = []string{}
	}
	cfg.UpdatedAt = NowUTC()
	projJSON, _ := json.Marshal(cfg.ProjectKeys)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO jira_config (
			id, enabled, mode, base_url, email, project_keys_json, default_repo,
			jql_filter, ai_ready_label, ai_ready_status, mirror_to_github, sync_interval_min, updated_at
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			enabled = excluded.enabled,
			mode = excluded.mode,
			base_url = excluded.base_url,
			email = excluded.email,
			project_keys_json = excluded.project_keys_json,
			default_repo = excluded.default_repo,
			jql_filter = excluded.jql_filter,
			ai_ready_label = excluded.ai_ready_label,
			ai_ready_status = excluded.ai_ready_status,
			mirror_to_github = excluded.mirror_to_github,
			sync_interval_min = excluded.sync_interval_min,
			updated_at = excluded.updated_at
	`,
		boolToInt(cfg.Enabled), cfg.Mode, strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"),
		strings.TrimSpace(cfg.Email), string(projJSON), strings.TrimSpace(cfg.DefaultRepo),
		strings.TrimSpace(cfg.JQLFilter), strings.TrimSpace(cfg.AIReadyLabel), strings.TrimSpace(cfg.AIReadyStatus),
		boolToInt(cfg.MirrorToGitHub), cfg.SyncIntervalMin, cfg.UpdatedAt,
	)
	return cfg, err
}

func (s *Store) UpsertJiraTicket(ctx context.Context, tk JiraTicket) (JiraTicket, error) {
	tk.Key = strings.ToUpper(strings.TrimSpace(tk.Key))
	if tk.ProjectKey == "" && strings.Contains(tk.Key, "-") {
		tk.ProjectKey = strings.SplitN(tk.Key, "-", 2)[0]
	}
	if tk.Workstream == "" {
		tk.Workstream = "product"
	}
	if tk.Status == "" {
		tk.Status = "To Do"
	}
	if tk.Priority == "" {
		tk.Priority = "Medium"
	}
	if tk.Source == "" {
		tk.Source = "manual"
	}
	if tk.WorkflowState == "" {
		tk.WorkflowState = "needs_human"
	}
	if tk.Labels == nil {
		tk.Labels = []string{}
	}
	tk.UpdatedAt = NowUTC()
	labelsJSON, _ := json.Marshal(tk.Labels)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO jira_tickets (
			key, project_key, repo_name, app_name, workstream, title, body_markdown,
			status, priority, labels_json, assignee, html_url, source, workflow_state,
			github_issue_number, github_issue_url, pr_number, pr_url, worker_job_id, session_id, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			project_key = excluded.project_key,
			repo_name = COALESCE(NULLIF(excluded.repo_name, ''), jira_tickets.repo_name),
			app_name = COALESCE(NULLIF(excluded.app_name, ''), jira_tickets.app_name),
			workstream = excluded.workstream,
			title = excluded.title,
			body_markdown = excluded.body_markdown,
			status = excluded.status,
			priority = excluded.priority,
			labels_json = excluded.labels_json,
			assignee = excluded.assignee,
			html_url = COALESCE(NULLIF(excluded.html_url, ''), jira_tickets.html_url),
			source = excluded.source,
			workflow_state = excluded.workflow_state,
			github_issue_number = CASE WHEN excluded.github_issue_number > 0 THEN excluded.github_issue_number ELSE jira_tickets.github_issue_number END,
			github_issue_url = COALESCE(NULLIF(excluded.github_issue_url, ''), jira_tickets.github_issue_url),
			pr_number = CASE WHEN excluded.pr_number > 0 THEN excluded.pr_number ELSE jira_tickets.pr_number END,
			pr_url = COALESCE(NULLIF(excluded.pr_url, ''), jira_tickets.pr_url),
			worker_job_id = COALESCE(NULLIF(excluded.worker_job_id, ''), jira_tickets.worker_job_id),
			session_id = COALESCE(NULLIF(excluded.session_id, ''), jira_tickets.session_id),
			updated_at = excluded.updated_at
	`,
		tk.Key, tk.ProjectKey, tk.RepoName, tk.AppName, tk.Workstream, tk.Title, tk.BodyMarkdown,
		tk.Status, tk.Priority, string(labelsJSON), tk.Assignee, tk.HTMLURL, tk.Source, tk.WorkflowState,
		tk.GitHubIssueNumber, tk.GitHubIssueURL, tk.PRNumber, tk.PRURL, tk.WorkerJobID, tk.SessionID, tk.UpdatedAt,
	)
	if err != nil {
		return JiraTicket{}, err
	}
	return s.GetJiraTicket(ctx, tk.Key)
}

func (s *Store) GetJiraTicket(ctx context.Context, key string) (JiraTicket, error) {
	var tk JiraTicket
	var labelsRaw string
	err := s.db.QueryRowContext(ctx, `
		SELECT key, project_key, repo_name, app_name, workstream, title, body_markdown,
			status, priority, labels_json, assignee, html_url, source, workflow_state,
			github_issue_number, github_issue_url, pr_number, pr_url, worker_job_id, session_id, updated_at
		FROM jira_tickets WHERE key = ?
	`, strings.ToUpper(strings.TrimSpace(key))).Scan(
		&tk.Key, &tk.ProjectKey, &tk.RepoName, &tk.AppName, &tk.Workstream, &tk.Title, &tk.BodyMarkdown,
		&tk.Status, &tk.Priority, &labelsRaw, &tk.Assignee, &tk.HTMLURL, &tk.Source, &tk.WorkflowState,
		&tk.GitHubIssueNumber, &tk.GitHubIssueURL, &tk.PRNumber, &tk.PRURL, &tk.WorkerJobID, &tk.SessionID, &tk.UpdatedAt,
	)
	if err != nil {
		return JiraTicket{}, err
	}
	_ = json.Unmarshal([]byte(labelsRaw), &tk.Labels)
	if tk.Labels == nil {
		tk.Labels = []string{}
	}
	return tk, nil
}

func (s *Store) ListJiraTickets(ctx context.Context, repoName, workflowState string, limit int) ([]JiraTicket, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	q := `
		SELECT key, project_key, repo_name, app_name, workstream, title, body_markdown,
			status, priority, labels_json, assignee, html_url, source, workflow_state,
			github_issue_number, github_issue_url, pr_number, pr_url, worker_job_id, session_id, updated_at
		FROM jira_tickets WHERE 1=1
	`
	var args []any
	if strings.TrimSpace(repoName) != "" {
		q += ` AND repo_name = ?`
		args = append(args, strings.TrimSpace(repoName))
	}
	if strings.TrimSpace(workflowState) != "" {
		q += ` AND workflow_state = ?`
		args = append(args, strings.TrimSpace(workflowState))
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JiraTicket{}
	for rows.Next() {
		var tk JiraTicket
		var labelsRaw string
		if err := rows.Scan(
			&tk.Key, &tk.ProjectKey, &tk.RepoName, &tk.AppName, &tk.Workstream, &tk.Title, &tk.BodyMarkdown,
			&tk.Status, &tk.Priority, &labelsRaw, &tk.Assignee, &tk.HTMLURL, &tk.Source, &tk.WorkflowState,
			&tk.GitHubIssueNumber, &tk.GitHubIssueURL, &tk.PRNumber, &tk.PRURL, &tk.WorkerJobID, &tk.SessionID, &tk.UpdatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(labelsRaw), &tk.Labels)
		if tk.Labels == nil {
			tk.Labels = []string{}
		}
		out = append(out, tk)
	}
	return out, rows.Err()
}
