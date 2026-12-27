-- v0.14.0: Periodic Pillar Audits (Performance, Security & Auth, Cost & Billing, Goals)
-- and Unified Jira <-> GitHub PR Ticket Workflow (`needs-human` -> `ai-ready` -> PR -> Delivered).

CREATE TABLE IF NOT EXISTS workstream_audits (
    id                    TEXT PRIMARY KEY, -- repo_name::app_name (app_name="" for repo aggregate)
    repo_name             TEXT NOT NULL,
    app_name              TEXT NOT NULL DEFAULT '',
    performance_score     INTEGER NOT NULL DEFAULT 0,
    performance_summary   TEXT NOT NULL DEFAULT '',
    security_auth_score   INTEGER NOT NULL DEFAULT 0,
    security_auth_summary TEXT NOT NULL DEFAULT '',
    cost_billing_score    INTEGER NOT NULL DEFAULT 0,
    cost_billing_summary  TEXT NOT NULL DEFAULT '',
    goal_alignment_score  INTEGER NOT NULL DEFAULT 0,
    goal_alignment_summary TEXT NOT NULL DEFAULT '',
    overall_score         INTEGER NOT NULL DEFAULT 0,
    findings_json         TEXT NOT NULL DEFAULT '[]',
    audited_at            TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_workstream_audits_repo ON workstream_audits(repo_name, app_name);

CREATE TABLE IF NOT EXISTS jira_config (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    enabled           INTEGER NOT NULL DEFAULT 1,
    mode              TEXT NOT NULL DEFAULT 'auto', -- auto | orca | rest
    base_url          TEXT NOT NULL DEFAULT '',
    email             TEXT NOT NULL DEFAULT '',
    project_keys_json TEXT NOT NULL DEFAULT '[]',
    default_repo      TEXT NOT NULL DEFAULT '',
    jql_filter        TEXT NOT NULL DEFAULT 'statusCategory != Done ORDER BY updated DESC',
    ai_ready_label    TEXT NOT NULL DEFAULT 'ai-ready',
    ai_ready_status   TEXT NOT NULL DEFAULT '',
    mirror_to_github  INTEGER NOT NULL DEFAULT 1,
    sync_interval_min INTEGER NOT NULL DEFAULT 15,
    updated_at        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS jira_tickets (
    key                 TEXT PRIMARY KEY,
    project_key         TEXT NOT NULL DEFAULT '',
    repo_name           TEXT NOT NULL DEFAULT '',
    app_name            TEXT NOT NULL DEFAULT '',
    workstream          TEXT NOT NULL DEFAULT 'product',
    title               TEXT NOT NULL,
    body_markdown       TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'To Do',
    priority            TEXT NOT NULL DEFAULT 'Medium',
    labels_json         TEXT NOT NULL DEFAULT '[]',
    assignee            TEXT NOT NULL DEFAULT '',
    html_url            TEXT NOT NULL DEFAULT '',
    source              TEXT NOT NULL DEFAULT 'manual', -- orca_jira | jira_rest | manual
    workflow_state      TEXT NOT NULL DEFAULT 'needs_human', -- needs_human | ai_ready | in_progress | in_review | delivered
    github_issue_number INTEGER NOT NULL DEFAULT 0,
    github_issue_url    TEXT NOT NULL DEFAULT '',
    pr_number           INTEGER NOT NULL DEFAULT 0,
    pr_url              TEXT NOT NULL DEFAULT '',
    worker_job_id       TEXT NOT NULL DEFAULT '',
    session_id          TEXT NOT NULL DEFAULT '',
    updated_at          TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_jira_tickets_state ON jira_tickets(workflow_state, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_jira_tickets_repo_app ON jira_tickets(repo_name, app_name);
