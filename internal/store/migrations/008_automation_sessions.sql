-- v0.13.0: Unified Automation Context Sessions & Delivery Review Trail
-- Every automation (worker build, adversarial PR review, objective planner, SRE triage, Orca handoff)
-- records its full context prompt, objective snapshot, step-by-step transcript, Orca workspace/session links,
-- delivery artifacts, and human review/delivery sign-off for everyone connected on Desktop & Mobile.

CREATE TABLE IF NOT EXISTS automation_sessions (
    id                 TEXT PRIMARY KEY,
    kind               TEXT NOT NULL,          -- worker_job | pr_review | planner | sre_triage | orca_handoff
    repo_name          TEXT NOT NULL,
    app_name           TEXT NOT NULL DEFAULT '',
    title              TEXT NOT NULL,
    trigger_source     TEXT NOT NULL DEFAULT 'factory_loop',
    runner             TEXT NOT NULL DEFAULT '',
    worker_id          TEXT NOT NULL DEFAULT '',
    job_id             TEXT NOT NULL DEFAULT '',
    pr_review_id       TEXT NOT NULL DEFAULT '',
    pr_number          INTEGER NOT NULL DEFAULT 0,
    pr_url             TEXT NOT NULL DEFAULT '',
    issue_number       INTEGER NOT NULL DEFAULT 0,
    issue_url          TEXT NOT NULL DEFAULT '',
    branch             TEXT NOT NULL DEFAULT '',
    orca_workspace_id  TEXT NOT NULL DEFAULT '',
    orca_session_id    TEXT NOT NULL DEFAULT '',
    context_prompt     TEXT NOT NULL DEFAULT '',
    objective_snapshot TEXT NOT NULL DEFAULT '',
    transcript_json    TEXT NOT NULL DEFAULT '[]',
    delivery_status    TEXT NOT NULL DEFAULT 'in_progress', -- in_progress | awaiting_review | changes_requested | delivered | failed
    delivery_summary   TEXT NOT NULL DEFAULT '',
    delivery_artifacts TEXT NOT NULL DEFAULT '[]',
    review_state       TEXT NOT NULL DEFAULT 'pending',     -- pending | approved | changes_requested | auto_delivered
    reviewed_by        TEXT NOT NULL DEFAULT '',
    review_note        TEXT NOT NULL DEFAULT '',
    reviewed_at        TEXT NOT NULL DEFAULT '',
    started_at         TEXT NOT NULL,
    completed_at       TEXT NOT NULL DEFAULT '',
    updated_at         TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_automation_sessions_updated ON automation_sessions(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_automation_sessions_repo_app ON automation_sessions(repo_name, app_name, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_automation_sessions_job ON automation_sessions(job_id);
CREATE INDEX IF NOT EXISTS idx_automation_sessions_pr ON automation_sessions(repo_name, pr_number);
CREATE INDEX IF NOT EXISTS idx_automation_sessions_status ON automation_sessions(delivery_status, review_state);
