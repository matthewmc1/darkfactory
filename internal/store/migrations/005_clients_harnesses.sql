-- darkfactory SQLite migration 005: Client portfolio oversight, multi-harness tasks, Change-ID stacks & Speculative Merge Train

ALTER TABLE registered_repos ADD COLUMN client_name    TEXT NOT NULL DEFAULT 'Exotherm Platform';
ALTER TABLE registered_repos ADD COLUMN oversight_tier TEXT NOT NULL DEFAULT 'architectural';
ALTER TABLE registered_repos ADD COLUMN vcs_mode       TEXT NOT NULL DEFAULT 'git-worktree';

ALTER TABLE tasks ADD COLUMN preferred_harness TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS change_units (
    id                 TEXT PRIMARY KEY,
    change_id          TEXT NOT NULL UNIQUE,
    stack_id           TEXT NOT NULL DEFAULT '',
    parent_change_id   TEXT NOT NULL DEFAULT '',
    repo_name          TEXT NOT NULL,
    task_id            TEXT NOT NULL DEFAULT '',
    run_id             TEXT NOT NULL DEFAULT '',
    title              TEXT NOT NULL,
    intent_summary     TEXT NOT NULL DEFAULT '',
    author_harness     TEXT NOT NULL DEFAULT 'claude-max',
    reviewer_harness   TEXT NOT NULL DEFAULT '',
    scope_paths_json   TEXT NOT NULL DEFAULT '[]',
    vcs_mode           TEXT NOT NULL DEFAULT 'git-worktree',
    risk_tier          TEXT NOT NULL DEFAULT 'tier1_adversarial',
    risk_reasons_json  TEXT NOT NULL DEFAULT '[]',
    conflict_state     TEXT NOT NULL DEFAULT 'clean',
    train_state        TEXT NOT NULL DEFAULT 'draft',
    batch_id           TEXT NOT NULL DEFAULT '',
    verification_json  TEXT NOT NULL DEFAULT '{}',
    commit_sha         TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    landed_at          TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_change_units_repo_state ON change_units(repo_name, train_state, created_at DESC);

CREATE TABLE IF NOT EXISTS merge_batches (
    id                     TEXT PRIMARY KEY,
    repo_name              TEXT NOT NULL,
    change_ids_json        TEXT NOT NULL DEFAULT '[]',
    status                 TEXT NOT NULL DEFAULT 'testing',
    evicted_change_id      TEXT NOT NULL DEFAULT '',
    bisect_steps           INTEGER NOT NULL DEFAULT 0,
    throughput_per_day_est INTEGER NOT NULL DEFAULT 0,
    note                   TEXT NOT NULL DEFAULT '',
    created_at             TEXT NOT NULL,
    completed_at           TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_merge_batches_time ON merge_batches(created_at DESC);
