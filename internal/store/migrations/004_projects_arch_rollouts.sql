-- darkfactory SQLite migration 004: Factory Projects, Architecture Decisions (ADRs), GitHub Key Issues, and Rollout Tracking Over Time

ALTER TABLE registered_repos ADD COLUMN display_name        TEXT NOT NULL DEFAULT '';
ALTER TABLE registered_repos ADD COLUMN github_repo         TEXT NOT NULL DEFAULT '';
ALTER TABLE registered_repos ADD COLUMN blueprint           TEXT NOT NULL DEFAULT 'custom';
ALTER TABLE registered_repos ADD COLUMN direction_markdown  TEXT NOT NULL DEFAULT '';
ALTER TABLE registered_repos ADD COLUMN design_standards    TEXT NOT NULL DEFAULT '';
ALTER TABLE registered_repos ADD COLUMN guardrail_profile   TEXT NOT NULL DEFAULT 'standard';
ALTER TABLE registered_repos ADD COLUMN preferred_backend   TEXT NOT NULL DEFAULT 'herdr';
ALTER TABLE registered_repos ADD COLUMN max_parallel_runs   INTEGER NOT NULL DEFAULT 4;
ALTER TABLE registered_repos ADD COLUMN rollout_stages_json TEXT NOT NULL DEFAULT '["preview","staging","production"]';
ALTER TABLE registered_repos ADD COLUMN updated_at          TEXT NOT NULL DEFAULT '';

ALTER TABLE tasks ADD COLUMN github_issue_number INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN github_issue_url    TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN adr_ids_json        TEXT NOT NULL DEFAULT '[]';

CREATE TABLE IF NOT EXISTS project_adrs (
    id                TEXT PRIMARY KEY,
    repo_id           TEXT NOT NULL DEFAULT '',
    repo_name         TEXT NOT NULL,
    number            INTEGER NOT NULL DEFAULT 1,
    title             TEXT NOT NULL,
    status            TEXT NOT NULL DEFAULT 'proposed',
    context_markdown  TEXT NOT NULL DEFAULT '',
    decision_markdown TEXT NOT NULL DEFAULT '',
    guardrails_json   TEXT NOT NULL DEFAULT '[]',
    design_rules_json TEXT NOT NULL DEFAULT '[]',
    author_login      TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_project_adrs_repo ON project_adrs(repo_name, number);

CREATE TABLE IF NOT EXISTS project_issues (
    id             TEXT PRIMARY KEY,
    repo_id        TEXT NOT NULL DEFAULT '',
    repo_name      TEXT NOT NULL,
    github_number  INTEGER NOT NULL DEFAULT 0,
    title          TEXT NOT NULL,
    body_markdown  TEXT NOT NULL DEFAULT '',
    state          TEXT NOT NULL DEFAULT 'open',
    priority       INTEGER NOT NULL DEFAULT 2,
    labels_json    TEXT NOT NULL DEFAULT '[]',
    html_url       TEXT NOT NULL DEFAULT '',
    linked_task_id TEXT NOT NULL DEFAULT '',
    source         TEXT NOT NULL DEFAULT 'manual',
    updated_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_project_issues_repo ON project_issues(repo_name, state, priority);

CREATE TABLE IF NOT EXISTS rollouts (
    id                   TEXT PRIMARY KEY,
    repo_name            TEXT NOT NULL,
    version              TEXT NOT NULL,
    stage                TEXT NOT NULL DEFAULT 'preview',
    status               TEXT NOT NULL DEFAULT 'planned',
    commit_sha           TEXT NOT NULL DEFAULT '',
    summary              TEXT NOT NULL DEFAULT '',
    linked_task_ids_json TEXT NOT NULL DEFAULT '[]',
    pr_urls_json         TEXT NOT NULL DEFAULT '[]',
    health_snapshot_json TEXT NOT NULL DEFAULT '{}',
    created_by_login     TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rollouts_repo_time ON rollouts(repo_name, created_at DESC);

CREATE TABLE IF NOT EXISTS rollout_events (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    rollout_id   TEXT NOT NULL,
    repo_name    TEXT NOT NULL,
    stage        TEXT NOT NULL,
    event_type   TEXT NOT NULL,
    actor_login  TEXT NOT NULL DEFAULT '',
    note         TEXT NOT NULL DEFAULT '',
    metrics_json TEXT NOT NULL DEFAULT '{}',
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rollout_events_time ON rollout_events(created_at DESC);
