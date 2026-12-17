-- darkfactory schema migration 007: autonomous GitHub factory loop, per-app objective functions,
-- defense-in-depth adversarial PR risk reviews, SRE observability incidents, and Hub<->Worker queue.

CREATE TABLE IF NOT EXISTS factory_loop_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  enabled INTEGER NOT NULL DEFAULT 1,
  poll_interval_sec INTEGER NOT NULL DEFAULT 60,
  auto_merge_enabled INTEGER NOT NULL DEFAULT 1,
  daily_auto_merge_cap INTEGER NOT NULL DEFAULT 8,
  max_ci_retries INTEGER NOT NULL DEFAULT 2,
  github_project_owner TEXT NOT NULL DEFAULT '',
  github_project_number INTEGER NOT NULL DEFAULT 0,
  planner_enabled INTEGER NOT NULL DEFAULT 1,
  planner_interval_min INTEGER NOT NULL DEFAULT 60,
  extra_sensitive_paths_json TEXT NOT NULL DEFAULT '[]',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS app_objectives (
  id TEXT PRIMARY KEY,
  repo_name TEXT NOT NULL,
  app_name TEXT NOT NULL,
  display_name TEXT NOT NULL,
  owner TEXT NOT NULL DEFAULT '',
  mission TEXT NOT NULL DEFAULT '',
  manifest_path TEXT NOT NULL DEFAULT '',
  portfolio_weight INTEGER NOT NULL DEFAULT 25,
  north_star_metric TEXT NOT NULL DEFAULT '',
  north_star_target REAL NOT NULL DEFAULT 0,
  north_star_current REAL NOT NULL DEFAULT 0,
  north_star_unit TEXT NOT NULL DEFAULT '',
  north_star_source TEXT NOT NULL DEFAULT 'manual',
  kpis_json TEXT NOT NULL DEFAULT '[]',
  slo_json TEXT NOT NULL DEFAULT '{}',
  workstreams_json TEXT NOT NULL DEFAULT '[]',
  risk_overrides_json TEXT NOT NULL DEFAULT '{}',
  observability_json TEXT NOT NULL DEFAULT '{}',
  gap_score INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  UNIQUE(repo_name, app_name)
);

CREATE INDEX IF NOT EXISTS idx_app_objectives_repo ON app_objectives(repo_name, gap_score DESC);

CREATE TABLE IF NOT EXISTS pr_reviews (
  id TEXT PRIMARY KEY,
  repo_name TEXT NOT NULL,
  pr_number INTEGER NOT NULL,
  pr_url TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL,
  branch TEXT NOT NULL DEFAULT '',
  head_sha TEXT NOT NULL DEFAULT '',
  issue_number INTEGER NOT NULL DEFAULT 0,
  task_id TEXT NOT NULL DEFAULT '',
  app_name TEXT NOT NULL DEFAULT '',
  workstream TEXT NOT NULL DEFAULT 'product',
  builder_runner TEXT NOT NULL DEFAULT '',
  reviewer_runner TEXT NOT NULL DEFAULT '',
  files_changed INTEGER NOT NULL DEFAULT 0,
  lines_changed INTEGER NOT NULL DEFAULT 0,
  touched_paths_json TEXT NOT NULL DEFAULT '[]',
  static_risk_floor TEXT NOT NULL DEFAULT 'low',
  static_reasons_json TEXT NOT NULL DEFAULT '[]',
  ai_risk_level TEXT NOT NULL DEFAULT 'pending',
  ai_verdict TEXT NOT NULL DEFAULT 'pending',
  effective_risk TEXT NOT NULL DEFAULT 'medium',
  objective_score INTEGER NOT NULL DEFAULT 0,
  findings_json TEXT NOT NULL DEFAULT '[]',
  review_summary TEXT NOT NULL DEFAULT '',
  ci_status TEXT NOT NULL DEFAULT 'pending',
  ci_retry_count INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL DEFAULT 'pending_review',
  approval_id TEXT NOT NULL DEFAULT '',
  merged_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(repo_name, pr_number)
);

CREATE INDEX IF NOT EXISTS idx_pr_reviews_state ON pr_reviews(state, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_pr_reviews_merged ON pr_reviews(repo_name, merged_at DESC);

CREATE TABLE IF NOT EXISTS sre_incidents (
  id TEXT PRIMARY KEY,
  repo_name TEXT NOT NULL DEFAULT '',
  app_name TEXT NOT NULL DEFAULT '',
  service_name TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'gcp_monitoring',
  external_id TEXT NOT NULL DEFAULT '',
  severity TEXT NOT NULL DEFAULT 'P2',
  title TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  logs_snippet TEXT NOT NULL DEFAULT '',
  stacktrace TEXT NOT NULL DEFAULT '',
  suspect_sha TEXT NOT NULL DEFAULT '',
  suspect_author TEXT NOT NULL DEFAULT '',
  github_issue_number INTEGER NOT NULL DEFAULT 0,
  github_issue_url TEXT NOT NULL DEFAULT '',
  fix_pr_number INTEGER NOT NULL DEFAULT 0,
  fix_pr_url TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'open',
  triage_notes TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  resolved_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_sre_incidents_status ON sre_incidents(status, severity, created_at DESC);

CREATE TABLE IF NOT EXISTS worker_nodes (
  id TEXT PRIMARY KEY,
  hostname TEXT NOT NULL,
  os TEXT NOT NULL DEFAULT '',
  arch TEXT NOT NULL DEFAULT '',
  tailscale_ip TEXT NOT NULL DEFAULT '',
  capabilities_json TEXT NOT NULL DEFAULT '[]',
  max_slots INTEGER NOT NULL DEFAULT 2,
  active_slots INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'online',
  last_heartbeat_at TEXT NOT NULL,
  registered_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS worker_jobs (
  id TEXT PRIMARY KEY,
  repo_name TEXT NOT NULL,
  task_id TEXT NOT NULL DEFAULT '',
  github_issue_number INTEGER NOT NULL DEFAULT 0,
  app_name TEXT NOT NULL DEFAULT '',
  workstream TEXT NOT NULL DEFAULT 'product',
  title TEXT NOT NULL,
  prompt TEXT NOT NULL DEFAULT '',
  preferred_runner TEXT NOT NULL DEFAULT '',
  scope_paths_json TEXT NOT NULL DEFAULT '[]',
  worker_id TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  pr_number INTEGER NOT NULL DEFAULT 0,
  pr_url TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'queued',
  result_summary TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  leased_at TEXT NOT NULL DEFAULT '',
  completed_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_worker_jobs_status ON worker_jobs(status, created_at ASC);
