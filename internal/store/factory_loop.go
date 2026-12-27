package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// FactoryLoopConfig controls the continuous GitHub ai-ready -> PR -> adversarial risk-review -> merge loop.
type FactoryLoopConfig struct {
	Enabled             bool     `json:"enabled"`
	PollIntervalSec     int      `json:"poll_interval_sec"`
	AutoMergeEnabled    bool     `json:"auto_merge_enabled"`
	DailyAutoMergeCap   int      `json:"daily_auto_merge_cap"`
	MaxCIRetries        int      `json:"max_ci_retries"`
	GitHubProjectOwner  string   `json:"github_project_owner"`
	GitHubProjectNumber int      `json:"github_project_number"`
	PlannerEnabled      bool     `json:"planner_enabled"`
	PlannerIntervalMin  int      `json:"planner_interval_min"`
	ExtraSensitivePaths []string `json:"extra_sensitive_paths"`
	UpdatedAt           string   `json:"updated_at"`
}

// AppKPI represents a single measurable metric inside apps/<app>/objective.yaml.
type AppKPI struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	Target     float64 `json:"target"`
	Current    float64 `json:"current"`
	Unit       string  `json:"unit,omitempty"`
	Direction  string  `json:"direction,omitempty"` // higher_is_better (default) | lower_is_better
	Workstream string  `json:"workstream,omitempty"`
}

// AppSLOGuardrails defines hard SRE/budget limits for an app.
type AppSLOGuardrails struct {
	ErrorRateMaxPct    float64 `json:"error_rate_max_pct"`
	P95LatencyMs       int     `json:"p95_latency_ms"`
	UptimeMinPct       float64 `json:"uptime_min_pct"`
	MonthlySpendCapUSD float64 `json:"monthly_spend_cap_usd"`
}

// AppRiskOverrides configures per-app risk ceilings and daily auto-merge caps.
type AppRiskOverrides struct {
	AutoMergeDailyCap   int      `json:"auto_merge_daily_cap,omitempty"`
	ExtraSensitivePaths []string `json:"extra_sensitive_paths,omitempty"`
}

// AppObservabilityConfig maps an app to its GCP Cloud Run / OTel / PostHog identifiers.
type AppObservabilityConfig struct {
	GCPService        string `json:"gcp_service,omitempty"`
	OTelServiceName   string `json:"otel_service_name,omitempty"`
	PostHogProjectTag string `json:"posthog_project_tag,omitempty"`
	HealthURL         string `json:"health_url,omitempty"`
}

// AppObjective persists a parsed apps/<app>/objective.yaml manifest.
type AppObjective struct {
	ID               string                 `json:"id"`
	RepoName         string                 `json:"repo_name"`
	AppName          string                 `json:"app_name"`
	DisplayName      string                 `json:"display_name"`
	Owner            string                 `json:"owner"`
	Mission          string                 `json:"mission"`
	ManifestPath     string                 `json:"manifest_path"`
	PortfolioWeight  int                    `json:"portfolio_weight"`
	NorthStarMetric  string                 `json:"north_star_metric"`
	NorthStarTarget  float64                `json:"north_star_target"`
	NorthStarCurrent float64                `json:"north_star_current"`
	NorthStarUnit    string                 `json:"north_star_unit"`
	NorthStarSource  string                 `json:"north_star_source"`
	KPIs             []AppKPI               `json:"kpis"`
	SLO              AppSLOGuardrails       `json:"slo_guardrails"`
	Workstreams      []string               `json:"workstreams"`
	RiskOverrides    AppRiskOverrides       `json:"risk_overrides"`
	Observability    AppObservabilityConfig `json:"observability"`
	GapScore         int                    `json:"gap_score"`
	UpdatedAt        string                 `json:"updated_at"`
}

// PRReviewFinding captures one concrete finding emitted by the adversarial reviewer or static scanner.
type PRReviewFinding struct {
	Severity string `json:"severity"` // low | medium | high | critical
	Category string `json:"category"` // security | correctness | objective | tests | scope | infra
	Path     string `json:"path,omitempty"`
	Message  string `json:"message"`
}

// PRCheckItem captures a single GitHub Actions CheckRun or CommitStatus from statusCheckRollup.
type PRCheckItem struct {
	Name       string `json:"name"`
	Workflow   string `json:"workflow,omitempty"`
	Status     string `json:"status"`     // completed | in_progress | queued
	Conclusion string `json:"conclusion"` // success | failure | skipped | cancelled | timed_out | action_required | neutral | pending
	DetailsURL string `json:"details_url,omitempty"`
}

// PRReview tracks one GitHub PR through static risk floor + cross-harness adversarial review + merge/escalation.
type PRReview struct {
	ID              string            `json:"id"`
	RepoName        string            `json:"repo_name"`
	PRNumber        int               `json:"pr_number"`
	PRURL           string            `json:"pr_url"`
	Title           string            `json:"title"`
	Branch          string            `json:"branch"`
	HeadSHA         string            `json:"head_sha"`
	IssueNumber     int               `json:"issue_number,omitempty"`
	TaskID          string            `json:"task_id,omitempty"`
	AppName         string            `json:"app_name,omitempty"`
	Workstream      string            `json:"workstream"`
	BuilderRunner   string            `json:"builder_runner"`
	ReviewerRunner  string            `json:"reviewer_runner"`
	FilesChanged    int               `json:"files_changed"`
	LinesChanged    int               `json:"lines_changed"`
	TouchedPaths    []string          `json:"touched_paths"`
	StaticRiskFloor string            `json:"static_risk_floor"` // low | medium | high
	StaticReasons   []string          `json:"static_reasons"`
	AIRiskLevel     string            `json:"ai_risk_level"` // low | medium | high | pending
	AIVerdict       string            `json:"ai_verdict"`    // approve | request_changes | needs_human | pending
	EffectiveRisk   string            `json:"effective_risk"`
	ObjectiveScore  int               `json:"objective_score"` // 0-100 alignment with app objective.yaml
	Findings        []PRReviewFinding `json:"findings"`
	ReviewSummary   string            `json:"review_summary"`
	CIStatus        string            `json:"ci_status"` // pending | passing | failing
	CIChecks        []PRCheckItem     `json:"ci_checks"`
	CIRetryCount    int               `json:"ci_retry_count"`
	State           string            `json:"state"` // pending_review | auto_merged | escalated_human | approved_merged | changes_requested | closed
	ApprovalID      string            `json:"approval_id,omitempty"`
	MergedAt        string            `json:"merged_at,omitempty"`
	CreatedAt       string            `json:"created_at"`
	UpdatedAt       string            `json:"updated_at"`
}

// SREIncident represents an observability/analytics alert triaged into a GitHub ticket or rollback PR.
type SREIncident struct {
	ID                string `json:"id"`
	RepoName          string `json:"repo_name"`
	AppName           string `json:"app_name"`
	ServiceName       string `json:"service_name"`
	Source            string `json:"source"` // gcp_monitoring | otel | posthog | synthetic | manual
	ExternalID        string `json:"external_id,omitempty"`
	Severity          string `json:"severity"` // P0 | P1 | P2 | P3
	Title             string `json:"title"`
	Summary           string `json:"summary"`
	LogsSnippet       string `json:"logs_snippet,omitempty"`
	Stacktrace        string `json:"stacktrace,omitempty"`
	SuspectSHA        string `json:"suspect_sha,omitempty"`
	SuspectAuthor     string `json:"suspect_author,omitempty"`
	GitHubIssueNumber int    `json:"github_issue_number,omitempty"`
	GitHubIssueURL    string `json:"github_issue_url,omitempty"`
	FixPRNumber       int    `json:"fix_pr_number,omitempty"`
	FixPRURL          string `json:"fix_pr_url,omitempty"`
	Status            string `json:"status"` // open | triaging | ticket_raised | mitigated | resolved
	TriageNotes       string `json:"triage_notes,omitempty"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
	ResolvedAt        string `json:"resolved_at,omitempty"`
}

// WorkerNode represents a local or Tailscale-connected Mac/Linux execution node polling the Hub queue.
type WorkerNode struct {
	ID              string   `json:"id"`
	Hostname        string   `json:"hostname"`
	OS              string   `json:"os"`
	Arch            string   `json:"arch"`
	TailscaleIP     string   `json:"tailscale_ip,omitempty"`
	Capabilities    []string `json:"capabilities"`
	MaxSlots        int      `json:"max_slots"`
	ActiveSlots     int      `json:"active_slots"`
	Status          string   `json:"status"` // online | degraded | offline
	LastHeartbeatAt string   `json:"last_heartbeat_at"`
	RegisteredAt    string   `json:"registered_at"`
}

// WorkerJob is an API-queued execution unit leased by a local or remote Tailscale worker node.
type WorkerJob struct {
	ID                string   `json:"id"`
	RepoName          string   `json:"repo_name"`
	TaskID            string   `json:"task_id,omitempty"`
	GitHubIssueNumber int      `json:"github_issue_number,omitempty"`
	AppName           string   `json:"app_name,omitempty"`
	Workstream        string   `json:"workstream"`
	Title             string   `json:"title"`
	Prompt            string   `json:"prompt"`
	PreferredRunner   string   `json:"preferred_runner,omitempty"`
	ScopePaths        []string `json:"scope_paths"`
	WorkerID          string   `json:"worker_id,omitempty"`
	RunID             string   `json:"run_id,omitempty"`
	PRNumber          int      `json:"pr_number,omitempty"`
	PRURL             string   `json:"pr_url,omitempty"`
	Status            string   `json:"status"` // queued | leased | running | completed | failed
	ResultSummary     string   `json:"result_summary,omitempty"`
	CreatedAt         string   `json:"created_at"`
	LeasedAt          string   `json:"leased_at,omitempty"`
	CompletedAt       string   `json:"completed_at,omitempty"`
	UpdatedAt         string   `json:"updated_at"`
}

// DefaultFactoryLoopConfig returns safe Stage 1 defaults with defense-in-depth auto-merge rails.
func DefaultFactoryLoopConfig() FactoryLoopConfig {
	return FactoryLoopConfig{
		Enabled:             true,
		PollIntervalSec:     60,
		AutoMergeEnabled:    true,
		DailyAutoMergeCap:   8,
		MaxCIRetries:        2,
		PlannerEnabled:      true,
		PlannerIntervalMin:  60,
		ExtraSensitivePaths: []string{},
		UpdatedAt:           NowUTC(),
	}
}

func (s *Store) GetFactoryLoopConfig(ctx context.Context) (FactoryLoopConfig, error) {
	cfg := DefaultFactoryLoopConfig()
	var enabled, autoMerge, planner int
	var extraJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT enabled, poll_interval_sec, auto_merge_enabled, daily_auto_merge_cap,
		       max_ci_retries, github_project_owner, github_project_number,
		       planner_enabled, planner_interval_min, extra_sensitive_paths_json, updated_at
		FROM factory_loop_config WHERE id = 1
	`).Scan(
		&enabled, &cfg.PollIntervalSec, &autoMerge, &cfg.DailyAutoMergeCap,
		&cfg.MaxCIRetries, &cfg.GitHubProjectOwner, &cfg.GitHubProjectNumber,
		&planner, &cfg.PlannerIntervalMin, &extraJSON, &cfg.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		_ = s.SaveFactoryLoopConfig(ctx, cfg)
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	cfg.Enabled = enabled != 0
	cfg.AutoMergeEnabled = autoMerge != 0
	cfg.PlannerEnabled = planner != 0
	_ = json.Unmarshal([]byte(extraJSON), &cfg.ExtraSensitivePaths)
	if cfg.ExtraSensitivePaths == nil {
		cfg.ExtraSensitivePaths = []string{}
	}
	return cfg, nil
}

func (s *Store) SaveFactoryLoopConfig(ctx context.Context, cfg FactoryLoopConfig) error {
	if cfg.PollIntervalSec < 15 {
		cfg.PollIntervalSec = 15
	}
	if cfg.DailyAutoMergeCap < 0 {
		cfg.DailyAutoMergeCap = 0
	}
	if cfg.MaxCIRetries < 0 {
		cfg.MaxCIRetries = 0
	}
	if cfg.PlannerIntervalMin < 5 {
		cfg.PlannerIntervalMin = 5
	}
	if cfg.ExtraSensitivePaths == nil {
		cfg.ExtraSensitivePaths = []string{}
	}
	extraJSON, _ := json.Marshal(cfg.ExtraSensitivePaths)
	cfg.UpdatedAt = NowUTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO factory_loop_config(
			id, enabled, poll_interval_sec, auto_merge_enabled, daily_auto_merge_cap,
			max_ci_retries, github_project_owner, github_project_number,
			planner_enabled, planner_interval_min, extra_sensitive_paths_json, updated_at
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			enabled = excluded.enabled,
			poll_interval_sec = excluded.poll_interval_sec,
			auto_merge_enabled = excluded.auto_merge_enabled,
			daily_auto_merge_cap = excluded.daily_auto_merge_cap,
			max_ci_retries = excluded.max_ci_retries,
			github_project_owner = excluded.github_project_owner,
			github_project_number = excluded.github_project_number,
			planner_enabled = excluded.planner_enabled,
			planner_interval_min = excluded.planner_interval_min,
			extra_sensitive_paths_json = excluded.extra_sensitive_paths_json,
			updated_at = excluded.updated_at
	`, boolToInt(cfg.Enabled), cfg.PollIntervalSec, boolToInt(cfg.AutoMergeEnabled), cfg.DailyAutoMergeCap,
		cfg.MaxCIRetries, strings.TrimSpace(cfg.GitHubProjectOwner), cfg.GitHubProjectNumber,
		boolToInt(cfg.PlannerEnabled), cfg.PlannerIntervalMin, string(extraJSON), cfg.UpdatedAt)
	return err
}

func (s *Store) UpsertAppObjective(ctx context.Context, obj AppObjective) (AppObjective, error) {
	if obj.ID == "" {
		obj.ID = NewID("obj")
	}
	if obj.DisplayName == "" {
		obj.DisplayName = obj.AppName
	}
	if obj.KPIs == nil {
		obj.KPIs = []AppKPI{}
	}
	if obj.Workstreams == nil {
		obj.Workstreams = []string{"product", "platform", "sre", "growth"}
	}
	obj.UpdatedAt = NowUTC()
	kpisJSON, _ := json.Marshal(obj.KPIs)
	sloJSON, _ := json.Marshal(obj.SLO)
	wsJSON, _ := json.Marshal(obj.Workstreams)
	riskJSON, _ := json.Marshal(obj.RiskOverrides)
	obsJSON, _ := json.Marshal(obj.Observability)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO app_objectives(
			id, repo_name, app_name, display_name, owner, mission, manifest_path,
			portfolio_weight, north_star_metric, north_star_target, north_star_current,
			north_star_unit, north_star_source, kpis_json, slo_json, workstreams_json,
			risk_overrides_json, observability_json, gap_score, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(repo_name, app_name) DO UPDATE SET
			display_name = excluded.display_name,
			owner = excluded.owner,
			mission = excluded.mission,
			manifest_path = excluded.manifest_path,
			portfolio_weight = excluded.portfolio_weight,
			north_star_metric = excluded.north_star_metric,
			north_star_target = excluded.north_star_target,
			north_star_current = excluded.north_star_current,
			north_star_unit = excluded.north_star_unit,
			north_star_source = excluded.north_star_source,
			kpis_json = excluded.kpis_json,
			slo_json = excluded.slo_json,
			workstreams_json = excluded.workstreams_json,
			risk_overrides_json = excluded.risk_overrides_json,
			observability_json = excluded.observability_json,
			gap_score = excluded.gap_score,
			updated_at = excluded.updated_at
	`, obj.ID, obj.RepoName, obj.AppName, obj.DisplayName, obj.Owner, obj.Mission, obj.ManifestPath,
		obj.PortfolioWeight, obj.NorthStarMetric, obj.NorthStarTarget, obj.NorthStarCurrent,
		obj.NorthStarUnit, obj.NorthStarSource, string(kpisJSON), string(sloJSON), string(wsJSON),
		string(riskJSON), string(obsJSON), obj.GapScore, obj.UpdatedAt)
	if err != nil {
		return obj, err
	}
	return s.GetAppObjective(ctx, obj.RepoName, obj.AppName)
}

func (s *Store) GetAppObjective(ctx context.Context, repoName, appName string) (AppObjective, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, repo_name, app_name, display_name, owner, mission, manifest_path,
		       portfolio_weight, north_star_metric, north_star_target, north_star_current,
		       north_star_unit, north_star_source, kpis_json, slo_json, workstreams_json,
		       risk_overrides_json, observability_json, gap_score, updated_at
		FROM app_objectives WHERE repo_name = ? AND app_name = ?
	`, repoName, appName)
	return scanAppObjective(row)
}

func (s *Store) GetAppObjectiveByID(ctx context.Context, id string) (AppObjective, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, repo_name, app_name, display_name, owner, mission, manifest_path,
		       portfolio_weight, north_star_metric, north_star_target, north_star_current,
		       north_star_unit, north_star_source, kpis_json, slo_json, workstreams_json,
		       risk_overrides_json, observability_json, gap_score, updated_at
		FROM app_objectives WHERE id = ?
	`, id)
	return scanAppObjective(row)
}

// SweepStaleWorkerJobs re-queues jobs stuck in leased/running past maxAge so crashed workers never stall work.
func (s *Store) SweepStaleWorkerJobs(ctx context.Context, maxAge time.Duration) (int, error) {
	if maxAge <= 0 {
		maxAge = 45 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-maxAge).Format(time.RFC3339Nano)
	now := NowUTC()
	res, err := s.db.ExecContext(ctx, `
		UPDATE worker_jobs
		SET status = 'queued', worker_id = '', leased_at = '', result_summary = 'Re-queued after stale worker lease expired', updated_at = ?
		WHERE status IN ('leased', 'running') AND updated_at < ?
	`, now, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *Store) ListAppObjectives(ctx context.Context, repoName string) ([]AppObjective, error) {
	q := `
		SELECT id, repo_name, app_name, display_name, owner, mission, manifest_path,
		       portfolio_weight, north_star_metric, north_star_target, north_star_current,
		       north_star_unit, north_star_source, kpis_json, slo_json, workstreams_json,
		       risk_overrides_json, observability_json, gap_score, updated_at
		FROM app_objectives`
	var args []any
	if strings.TrimSpace(repoName) != "" {
		q += ` WHERE repo_name = ?`
		args = append(args, strings.TrimSpace(repoName))
	}
	q += ` ORDER BY gap_score DESC, portfolio_weight DESC, app_name ASC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppObjective{}
	for rows.Next() {
		o, err := scanAppObjective(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func scanAppObjective(scanner interface{ Scan(...any) error }) (AppObjective, error) {
	var o AppObjective
	var kpisJSON, sloJSON, wsJSON, riskJSON, obsJSON string
	if err := scanner.Scan(
		&o.ID, &o.RepoName, &o.AppName, &o.DisplayName, &o.Owner, &o.Mission, &o.ManifestPath,
		&o.PortfolioWeight, &o.NorthStarMetric, &o.NorthStarTarget, &o.NorthStarCurrent,
		&o.NorthStarUnit, &o.NorthStarSource, &kpisJSON, &sloJSON, &wsJSON,
		&riskJSON, &obsJSON, &o.GapScore, &o.UpdatedAt,
	); err != nil {
		return o, err
	}
	_ = json.Unmarshal([]byte(kpisJSON), &o.KPIs)
	_ = json.Unmarshal([]byte(sloJSON), &o.SLO)
	_ = json.Unmarshal([]byte(wsJSON), &o.Workstreams)
	_ = json.Unmarshal([]byte(riskJSON), &o.RiskOverrides)
	_ = json.Unmarshal([]byte(obsJSON), &o.Observability)
	if o.KPIs == nil {
		o.KPIs = []AppKPI{}
	}
	if o.Workstreams == nil {
		o.Workstreams = []string{}
	}
	return o, nil
}

func (s *Store) UpsertPRReview(ctx context.Context, r PRReview) (PRReview, error) {
	now := NowUTC()
	if r.ID == "" {
		r.ID = NewID("prr")
	}
	if r.CreatedAt == "" {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	if r.Workstream == "" {
		r.Workstream = "product"
	}
	if r.StaticRiskFloor == "" {
		r.StaticRiskFloor = "low"
	}
	if r.AIRiskLevel == "" {
		r.AIRiskLevel = "pending"
	}
	if r.AIVerdict == "" {
		r.AIVerdict = "pending"
	}
	if r.EffectiveRisk == "" {
		r.EffectiveRisk = "medium"
	}
	if r.CIStatus == "" {
		r.CIStatus = "pending"
	}
	if r.State == "" {
		r.State = "pending_review"
	}
	if r.TouchedPaths == nil {
		r.TouchedPaths = []string{}
	}
	if r.StaticReasons == nil {
		r.StaticReasons = []string{}
	}
	if r.Findings == nil {
		r.Findings = []PRReviewFinding{}
	}
	if r.CIChecks == nil {
		r.CIChecks = []PRCheckItem{}
	}
	pathsJSON, _ := json.Marshal(r.TouchedPaths)
	reasonsJSON, _ := json.Marshal(r.StaticReasons)
	findingsJSON, _ := json.Marshal(r.Findings)
	checksJSON, _ := json.Marshal(r.CIChecks)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO pr_reviews(
			id, repo_name, pr_number, pr_url, title, branch, head_sha, issue_number,
			task_id, app_name, workstream, builder_runner, reviewer_runner,
			files_changed, lines_changed, touched_paths_json, static_risk_floor,
			static_reasons_json, ai_risk_level, ai_verdict, effective_risk,
			objective_score, findings_json, review_summary, ci_status, ci_checks_json, ci_retry_count,
			state, approval_id, merged_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(repo_name, pr_number) DO UPDATE SET
			pr_url = excluded.pr_url,
			title = excluded.title,
			branch = excluded.branch,
			head_sha = excluded.head_sha,
			issue_number = CASE WHEN excluded.issue_number > 0 THEN excluded.issue_number ELSE pr_reviews.issue_number END,
			task_id = CASE WHEN excluded.task_id != '' THEN excluded.task_id ELSE pr_reviews.task_id END,
			app_name = CASE WHEN excluded.app_name != '' THEN excluded.app_name ELSE pr_reviews.app_name END,
			workstream = excluded.workstream,
			builder_runner = CASE WHEN excluded.builder_runner != '' THEN excluded.builder_runner ELSE pr_reviews.builder_runner END,
			reviewer_runner = CASE WHEN excluded.reviewer_runner != '' THEN excluded.reviewer_runner ELSE pr_reviews.reviewer_runner END,
			files_changed = excluded.files_changed,
			lines_changed = excluded.lines_changed,
			touched_paths_json = excluded.touched_paths_json,
			static_risk_floor = excluded.static_risk_floor,
			static_reasons_json = excluded.static_reasons_json,
			ai_risk_level = excluded.ai_risk_level,
			ai_verdict = excluded.ai_verdict,
			effective_risk = excluded.effective_risk,
			objective_score = excluded.objective_score,
			findings_json = excluded.findings_json,
			review_summary = excluded.review_summary,
			ci_status = excluded.ci_status,
			ci_checks_json = excluded.ci_checks_json,
			ci_retry_count = excluded.ci_retry_count,
			state = excluded.state,
			approval_id = CASE WHEN excluded.approval_id != '' THEN excluded.approval_id ELSE pr_reviews.approval_id END,
			merged_at = CASE WHEN excluded.merged_at != '' THEN excluded.merged_at ELSE pr_reviews.merged_at END,
			updated_at = excluded.updated_at
	`, r.ID, r.RepoName, r.PRNumber, r.PRURL, r.Title, r.Branch, r.HeadSHA, r.IssueNumber,
		r.TaskID, r.AppName, r.Workstream, r.BuilderRunner, r.ReviewerRunner,
		r.FilesChanged, r.LinesChanged, string(pathsJSON), r.StaticRiskFloor,
		string(reasonsJSON), r.AIRiskLevel, r.AIVerdict, r.EffectiveRisk,
		r.ObjectiveScore, string(findingsJSON), r.ReviewSummary, r.CIStatus, string(checksJSON), r.CIRetryCount,
		r.State, r.ApprovalID, r.MergedAt, r.CreatedAt, r.UpdatedAt)
	if err != nil {
		return r, err
	}
	return s.GetPRReviewByNumber(ctx, r.RepoName, r.PRNumber)
}

func (s *Store) GetPRReview(ctx context.Context, id string) (PRReview, error) {
	row := s.db.QueryRowContext(ctx, prReviewSelect+` WHERE id = ?`, id)
	return scanPRReview(row)
}

func (s *Store) GetPRReviewByNumber(ctx context.Context, repoName string, prNumber int) (PRReview, error) {
	row := s.db.QueryRowContext(ctx, prReviewSelect+` WHERE repo_name = ? AND pr_number = ?`, repoName, prNumber)
	return scanPRReview(row)
}

func (s *Store) ListPRReviews(ctx context.Context, repoName, state string, limit int) ([]PRReview, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := prReviewSelect + ` WHERE 1=1`
	var args []any
	if strings.TrimSpace(repoName) != "" {
		q += ` AND repo_name = ?`
		args = append(args, strings.TrimSpace(repoName))
	}
	if strings.TrimSpace(state) != "" {
		q += ` AND state = ?`
		args = append(args, strings.TrimSpace(state))
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PRReview{}
	for rows.Next() {
		item, err := scanPRReview(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) CountAutoMergedToday(ctx context.Context, repoName string) (int, error) {
	since := time.Now().UTC().Format("2006-01-02") + "T00:00:00Z"
	var count int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM pr_reviews
		WHERE repo_name = ? AND state = 'auto_merged' AND merged_at >= ?
	`, repoName, since).Scan(&count)
	return count, err
}

const prReviewSelect = `
	SELECT id, repo_name, pr_number, pr_url, title, branch, head_sha, issue_number,
	       task_id, app_name, workstream, builder_runner, reviewer_runner,
	       files_changed, lines_changed, touched_paths_json, static_risk_floor,
	       static_reasons_json, ai_risk_level, ai_verdict, effective_risk,
	       objective_score, findings_json, review_summary, ci_status, ci_checks_json, ci_retry_count,
	       state, approval_id, merged_at, created_at, updated_at
	FROM pr_reviews`

func scanPRReview(scanner interface{ Scan(...any) error }) (PRReview, error) {
	var r PRReview
	var pathsJSON, reasonsJSON, findingsJSON, checksJSON string
	if err := scanner.Scan(
		&r.ID, &r.RepoName, &r.PRNumber, &r.PRURL, &r.Title, &r.Branch, &r.HeadSHA, &r.IssueNumber,
		&r.TaskID, &r.AppName, &r.Workstream, &r.BuilderRunner, &r.ReviewerRunner,
		&r.FilesChanged, &r.LinesChanged, &pathsJSON, &r.StaticRiskFloor,
		&reasonsJSON, &r.AIRiskLevel, &r.AIVerdict, &r.EffectiveRisk,
		&r.ObjectiveScore, &findingsJSON, &r.ReviewSummary, &r.CIStatus, &checksJSON, &r.CIRetryCount,
		&r.State, &r.ApprovalID, &r.MergedAt, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return r, err
	}
	_ = json.Unmarshal([]byte(pathsJSON), &r.TouchedPaths)
	_ = json.Unmarshal([]byte(reasonsJSON), &r.StaticReasons)
	_ = json.Unmarshal([]byte(findingsJSON), &r.Findings)
	_ = json.Unmarshal([]byte(checksJSON), &r.CIChecks)
	if r.TouchedPaths == nil {
		r.TouchedPaths = []string{}
	}
	if r.StaticReasons == nil {
		r.StaticReasons = []string{}
	}
	if r.Findings == nil {
		r.Findings = []PRReviewFinding{}
	}
	if r.CIChecks == nil {
		r.CIChecks = []PRCheckItem{}
	}
	return r, nil
}

func (s *Store) CreateSREIncident(ctx context.Context, inc SREIncident) (SREIncident, error) {
	now := NowUTC()
	if inc.ID == "" {
		inc.ID = NewID("inc")
	}
	if inc.Source == "" {
		inc.Source = "gcp_monitoring"
	}
	if inc.Severity == "" {
		inc.Severity = "P2"
	}
	if inc.Status == "" {
		inc.Status = "open"
	}
	inc.CreatedAt = now
	inc.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sre_incidents(
			id, repo_name, app_name, service_name, source, external_id, severity, title,
			summary, logs_snippet, stacktrace, suspect_sha, suspect_author,
			github_issue_number, github_issue_url, fix_pr_number, fix_pr_url,
			status, triage_notes, created_at, updated_at, resolved_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, inc.ID, inc.RepoName, inc.AppName, inc.ServiceName, inc.Source, inc.ExternalID, inc.Severity, inc.Title,
		inc.Summary, inc.LogsSnippet, inc.Stacktrace, inc.SuspectSHA, inc.SuspectAuthor,
		inc.GitHubIssueNumber, inc.GitHubIssueURL, inc.FixPRNumber, inc.FixPRURL,
		inc.Status, inc.TriageNotes, inc.CreatedAt, inc.UpdatedAt, inc.ResolvedAt)
	return inc, err
}

func (s *Store) UpdateSREIncident(ctx context.Context, inc SREIncident) (SREIncident, error) {
	inc.UpdatedAt = NowUTC()
	_, err := s.db.ExecContext(ctx, `
		UPDATE sre_incidents SET
			repo_name = ?, app_name = ?, service_name = ?, severity = ?, title = ?,
			summary = ?, logs_snippet = ?, stacktrace = ?, suspect_sha = ?, suspect_author = ?,
			github_issue_number = ?, github_issue_url = ?, fix_pr_number = ?, fix_pr_url = ?,
			status = ?, triage_notes = ?, updated_at = ?, resolved_at = ?
		WHERE id = ?
	`, inc.RepoName, inc.AppName, inc.ServiceName, inc.Severity, inc.Title,
		inc.Summary, inc.LogsSnippet, inc.Stacktrace, inc.SuspectSHA, inc.SuspectAuthor,
		inc.GitHubIssueNumber, inc.GitHubIssueURL, inc.FixPRNumber, inc.FixPRURL,
		inc.Status, inc.TriageNotes, inc.UpdatedAt, inc.ResolvedAt, inc.ID)
	if err != nil {
		return inc, err
	}
	return s.GetSREIncident(ctx, inc.ID)
}

func (s *Store) GetSREIncident(ctx context.Context, id string) (SREIncident, error) {
	row := s.db.QueryRowContext(ctx, sreIncidentSelect+` WHERE id = ?`, id)
	return scanSREIncident(row)
}

func (s *Store) ListSREIncidents(ctx context.Context, status string, limit int) ([]SREIncident, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := sreIncidentSelect + ` WHERE 1=1`
	var args []any
	if strings.TrimSpace(status) != "" {
		q += ` AND status = ?`
		args = append(args, strings.TrimSpace(status))
	}
	q += ` ORDER BY CASE status WHEN 'open' THEN 0 WHEN 'triaging' THEN 1 WHEN 'ticket_raised' THEN 2 WHEN 'mitigated' THEN 3 ELSE 4 END, created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SREIncident{}
	for rows.Next() {
		item, err := scanSREIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const sreIncidentSelect = `
	SELECT id, repo_name, app_name, service_name, source, external_id, severity, title,
	       summary, logs_snippet, stacktrace, suspect_sha, suspect_author,
	       github_issue_number, github_issue_url, fix_pr_number, fix_pr_url,
	       status, triage_notes, created_at, updated_at, resolved_at
	FROM sre_incidents`

func scanSREIncident(scanner interface{ Scan(...any) error }) (SREIncident, error) {
	var inc SREIncident
	err := scanner.Scan(
		&inc.ID, &inc.RepoName, &inc.AppName, &inc.ServiceName, &inc.Source, &inc.ExternalID, &inc.Severity, &inc.Title,
		&inc.Summary, &inc.LogsSnippet, &inc.Stacktrace, &inc.SuspectSHA, &inc.SuspectAuthor,
		&inc.GitHubIssueNumber, &inc.GitHubIssueURL, &inc.FixPRNumber, &inc.FixPRURL,
		&inc.Status, &inc.TriageNotes, &inc.CreatedAt, &inc.UpdatedAt, &inc.ResolvedAt,
	)
	return inc, err
}

// UpsertWorkerNode registers or refreshes a local/Tailscale worker node in the Hub fleet.
func (s *Store) UpsertWorkerNode(ctx context.Context, w WorkerNode) (WorkerNode, error) {
	now := NowUTC()
	if w.ID == "" {
		w.ID = NewID("wrk")
	}
	if w.Capabilities == nil {
		w.Capabilities = []string{}
	}
	if w.MaxSlots <= 0 {
		w.MaxSlots = 2
	}
	if w.Status == "" {
		w.Status = "online"
	}
	if w.RegisteredAt == "" {
		w.RegisteredAt = now
	}
	w.LastHeartbeatAt = now
	capsJSON, _ := json.Marshal(w.Capabilities)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO worker_nodes(
			id, hostname, os, arch, tailscale_ip, capabilities_json, max_slots, active_slots,
			status, last_heartbeat_at, registered_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			hostname = excluded.hostname,
			os = excluded.os,
			arch = excluded.arch,
			tailscale_ip = excluded.tailscale_ip,
			capabilities_json = excluded.capabilities_json,
			max_slots = excluded.max_slots,
			active_slots = excluded.active_slots,
			status = excluded.status,
			last_heartbeat_at = excluded.last_heartbeat_at
	`, w.ID, w.Hostname, w.OS, w.Arch, w.TailscaleIP, string(capsJSON), w.MaxSlots, w.ActiveSlots,
		w.Status, w.LastHeartbeatAt, w.RegisteredAt)
	return w, err
}

func (s *Store) ListWorkerNodes(ctx context.Context) ([]WorkerNode, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, hostname, os, arch, tailscale_ip, capabilities_json, max_slots, active_slots,
		       status, last_heartbeat_at, registered_at
		FROM worker_nodes ORDER BY last_heartbeat_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkerNode{}
	seenHosts := map[string]bool{}
	for rows.Next() {
		var w WorkerNode
		var capsJSON string
		if err := rows.Scan(&w.ID, &w.Hostname, &w.OS, &w.Arch, &w.TailscaleIP, &capsJSON, &w.MaxSlots, &w.ActiveSlots, &w.Status, &w.LastHeartbeatAt, &w.RegisteredAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(capsJSON), &w.Capabilities)
		if w.Capabilities == nil {
			w.Capabilities = []string{}
		}
		hostKey := strings.ToLower(strings.TrimSpace(w.Hostname))
		if hostKey != "" {
			if seenHosts[hostKey] {
				continue
			}
			seenHosts[hostKey] = true
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) EnqueueWorkerJob(ctx context.Context, j WorkerJob) (WorkerJob, error) {
	now := NowUTC()
	if j.ID == "" {
		j.ID = NewID("job")
	}
	if j.Workstream == "" {
		j.Workstream = "product"
	}
	if j.ScopePaths == nil {
		j.ScopePaths = []string{}
	}
	if j.Status == "" {
		j.Status = "queued"
	}
	j.CreatedAt = now
	j.UpdatedAt = now
	scopeJSON, _ := json.Marshal(j.ScopePaths)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO worker_jobs(
			id, repo_name, task_id, github_issue_number, app_name, workstream, title, prompt,
			preferred_runner, scope_paths_json, worker_id, run_id, pr_number, pr_url,
			status, result_summary, created_at, leased_at, completed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, j.ID, j.RepoName, j.TaskID, j.GitHubIssueNumber, j.AppName, j.Workstream, j.Title, j.Prompt,
		j.PreferredRunner, string(scopeJSON), j.WorkerID, j.RunID, j.PRNumber, j.PRURL,
		j.Status, j.ResultSummary, j.CreatedAt, j.LeasedAt, j.CompletedAt, j.UpdatedAt)
	return j, err
}

// LeaseNextWorkerJob atomically claims the oldest queued job for a remote/local worker over HTTP.
func (s *Store) LeaseNextWorkerJob(ctx context.Context, workerID string, capabilities []string) (*WorkerJob, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Prevent two worker slots from ever running the exact same GitHub issue concurrently.
	rows, err := tx.QueryContext(ctx, workerJobSelect+`
		WHERE status = 'queued'
		  AND NOT (
		    github_issue_number > 0 AND EXISTS (
		      SELECT 1 FROM worker_jobs active
		      WHERE active.repo_name = worker_jobs.repo_name
		        AND active.github_issue_number = worker_jobs.github_issue_number
		        AND active.status IN ('leased', 'running')
		    )
		  )
		ORDER BY created_at ASC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	capSet := map[string]bool{}
	for _, c := range capabilities {
		capSet[strings.TrimSpace(c)] = true
	}
	var chosen *WorkerJob
	for rows.Next() {
		job, err := scanWorkerJob(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if len(capSet) > 0 && job.PreferredRunner != "" && !capSet[job.PreferredRunner] {
			continue
		}
		chosen = &job
		break
	}
	rows.Close()
	if chosen == nil {
		return nil, nil
	}
	now := NowUTC()
	res, err := tx.ExecContext(ctx, `
		UPDATE worker_jobs SET status = 'leased', worker_id = ?, leased_at = ?, updated_at = ?
		WHERE id = ? AND status = 'queued'
	`, workerID, now, now, chosen.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	chosen.Status = "leased"
	chosen.WorkerID = workerID
	chosen.LeasedAt = now
	chosen.UpdatedAt = now
	return chosen, nil
}

func (s *Store) CompleteWorkerJob(ctx context.Context, jobID, status, runID string, prNumber int, prURL, summary string) (WorkerJob, error) {
	now := NowUTC()
	if status != "completed" && status != "failed" && status != "running" {
		status = "completed"
	}
	completedAt := ""
	if status == "completed" || status == "failed" {
		completedAt = now
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE worker_jobs SET
			status = ?,
			run_id = CASE WHEN ? != '' THEN ? ELSE run_id END,
			pr_number = CASE WHEN ? > 0 THEN ? ELSE pr_number END,
			pr_url = CASE WHEN ? != '' THEN ? ELSE pr_url END,
			result_summary = ?,
			completed_at = CASE WHEN ? != '' THEN ? ELSE completed_at END,
			updated_at = ?
		WHERE id = ?
	`, status, runID, runID, prNumber, prNumber, prURL, prURL, summary, completedAt, completedAt, now, jobID)
	if err != nil {
		return WorkerJob{}, err
	}
	row := s.db.QueryRowContext(ctx, workerJobSelect+` WHERE id = ?`, jobID)
	return scanWorkerJob(row)
}

// ReconcileWorkerActiveJobs resolves any phantom leased/running jobs belonging to `workerID`
// that are no longer reported in the worker's live `activeJobIDs` heartbeat (e.g. if a job
// completion POST was lost during a brief Hub restart). A 20s grace window protects freshly
// leased jobs still spinning up.
func (s *Store) ReconcileWorkerActiveJobs(ctx context.Context, workerID string, activeJobIDs []string) (int, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return 0, nil
	}
	activeSet := map[string]bool{}
	for _, id := range activeJobIDs {
		if id = strings.TrimSpace(id); id != "" {
			activeSet[id] = true
		}
	}
	jobs, err := s.ListWorkerJobs(ctx, "", 100)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	reconciled := 0
	for _, j := range jobs {
		if j.WorkerID != workerID || (j.Status != "running" && j.Status != "leased") {
			continue
		}
		if activeSet[j.ID] {
			continue
		}
		if ts, pErr := time.Parse(time.RFC3339Nano, j.UpdatedAt); pErr == nil && now.Sub(ts) < 20*time.Second {
			continue
		}
		if _, uErr := s.db.ExecContext(ctx, `
			UPDATE worker_jobs
			SET status = 'failed',
			    completed_at = ?,
			    result_summary = 'Worker no longer executing job (completion report missed during hub reconnect). Re-label ai-ready or retry to run again.',
			    updated_at = ?
			WHERE id = ? AND status IN ('leased', 'running')
		`, nowStr, nowStr, j.ID); uErr == nil {
			reconciled++
		}
	}
	return reconciled, nil
}

// RequeueOrphanedWorkerJobs resets any leased/running jobs belonging to a worker that just restarted
// with 0 active slots so restarts never leave tasks orphaned until the 45-minute sweep.
func (s *Store) RequeueOrphanedWorkerJobs(ctx context.Context, workerID string) (int, error) {
	if strings.TrimSpace(workerID) == "" {
		return 0, nil
	}
	now := NowUTC()
	res, err := s.db.ExecContext(ctx, `
		UPDATE worker_jobs
		SET status = 'queued',
		    worker_id = '',
		    leased_at = '',
		    result_summary = 'Re-queued automatically after worker restart',
		    updated_at = ?
		WHERE worker_id = ? AND status IN ('leased', 'running')
	`, now, strings.TrimSpace(workerID))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// RequeueWorkerJob manually resets a stuck or failed job back to `queued` for immediate pickup.
// Refuses to requeue a job that is actively running and updated within the last 5 minutes to prevent branch collisions.
func (s *Store) RequeueWorkerJob(ctx context.Context, jobID string) (WorkerJob, error) {
	id := strings.TrimSpace(jobID)
	cur, err := scanWorkerJob(s.db.QueryRowContext(ctx, workerJobSelect+` WHERE id = ?`, id))
	if err != nil {
		return WorkerJob{}, err
	}
	if cur.Status == "running" || cur.Status == "leased" {
		if ts, pErr := time.Parse(time.RFC3339Nano, cur.UpdatedAt); pErr == nil && time.Since(ts) < 5*time.Minute {
			return cur, fmt.Errorf("job %s is actively %s (updated %s ago); wait for it to finish before retrying", id, cur.Status, time.Since(ts).Round(time.Second))
		}
	}
	now := NowUTC()
	_, err = s.db.ExecContext(ctx, `
		UPDATE worker_jobs
		SET status = 'queued',
		    worker_id = '',
		    leased_at = '',
		    completed_at = '',
		    result_summary = 'Re-queued for autonomous pickup',
		    updated_at = ?
		WHERE id = ?
	`, now, id)
	if err != nil {
		return WorkerJob{}, err
	}
	row := s.db.QueryRowContext(ctx, workerJobSelect+` WHERE id = ?`, id)
	return scanWorkerJob(row)
}

func (s *Store) GetWorkerJob(ctx context.Context, jobID string) (WorkerJob, error) {
	row := s.db.QueryRowContext(ctx, workerJobSelect+` WHERE id = ?`, strings.TrimSpace(jobID))
	return scanWorkerJob(row)
}

func (s *Store) CancelWorkerJob(ctx context.Context, jobID, reason string) (WorkerJob, error) {
	id := strings.TrimSpace(jobID)
	if reason == "" {
		reason = "Cancelled by operator"
	}
	now := NowUTC()
	_, err := s.db.ExecContext(ctx, `
		UPDATE worker_jobs
		SET status = 'cancelled',
		    completed_at = ?,
		    result_summary = ?,
		    updated_at = ?
		WHERE id = ?
	`, now, reason, now, id)
	if err != nil {
		return WorkerJob{}, err
	}
	return s.GetWorkerJob(ctx, id)
}

func (s *Store) ListWorkerJobs(ctx context.Context, status string, limit int) ([]WorkerJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := workerJobSelect + ` WHERE 1=1`
	var args []any
	if strings.TrimSpace(status) != "" {
		q += ` AND status = ?`
		args = append(args, strings.TrimSpace(status))
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkerJob{}
	for rows.Next() {
		item, err := scanWorkerJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const workerJobSelect = `
	SELECT id, repo_name, task_id, github_issue_number, app_name, workstream, title, prompt,
	       preferred_runner, scope_paths_json, worker_id, run_id, pr_number, pr_url,
	       status, result_summary, created_at, leased_at, completed_at, updated_at
	FROM worker_jobs`

func scanWorkerJob(scanner interface{ Scan(...any) error }) (WorkerJob, error) {
	var j WorkerJob
	var scopeJSON string
	if err := scanner.Scan(
		&j.ID, &j.RepoName, &j.TaskID, &j.GitHubIssueNumber, &j.AppName, &j.Workstream, &j.Title, &j.Prompt,
		&j.PreferredRunner, &scopeJSON, &j.WorkerID, &j.RunID, &j.PRNumber, &j.PRURL,
		&j.Status, &j.ResultSummary, &j.CreatedAt, &j.LeasedAt, &j.CompletedAt, &j.UpdatedAt,
	); err != nil {
		return j, err
	}
	_ = json.Unmarshal([]byte(scopeJSON), &j.ScopePaths)
	if j.ScopePaths == nil {
		j.ScopePaths = []string{}
	}
	return j, nil
}
