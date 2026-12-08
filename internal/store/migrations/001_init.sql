-- darkfactory SQLite (WAL) initial schema (v0.3)

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    applied_at  TEXT NOT NULL
);

-- Shared host-wide AI-native task queue & workflow state
CREATE TABLE IF NOT EXISTS tasks (
    id                  TEXT PRIMARY KEY,
    parent_id           TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    repo                TEXT NOT NULL,
    title               TEXT NOT NULL,
    spec_markdown       TEXT NOT NULL,
    status              TEXT NOT NULL,              -- planned | picked_up | in_progress | blocked | in_review | done | cancelled
    priority            INTEGER NOT NULL DEFAULT 2, -- 0=P0 .. 4=P4
    labels_json         TEXT NOT NULL DEFAULT '["planned"]',
    scope_paths_json    TEXT NOT NULL DEFAULT '[]',
    claimed_by_uid      INTEGER,
    claimed_by_login    TEXT,
    claimed_by_run_id   TEXT,
    lease_mode          TEXT NOT NULL DEFAULT 'none', -- none | active | approval_hold | stale
    lease_expires_at    TEXT,
    branch              TEXT,
    pr_url              TEXT,
    created_by_login    TEXT NOT NULL,
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_tasks_status_prio ON tasks(status, priority, created_at);
CREATE INDEX IF NOT EXISTS idx_tasks_run         ON tasks(claimed_by_run_id);

-- Materialized active & historical agent runs
CREATE TABLE IF NOT EXISTS runs (
    id                       TEXT PRIMARY KEY,
    task_id                  TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    owner_uid                INTEGER NOT NULL,
    owner_login              TEXT NOT NULL,
    repo                     TEXT NOT NULL,
    branch                   TEXT NOT NULL,
    worktree_path            TEXT NOT NULL,
    linked_worktrees_json    TEXT NOT NULL DEFAULT '[]',
    title                    TEXT NOT NULL,
    prompt                   TEXT NOT NULL,
    backend                  TEXT NOT NULL,              -- herdr | tmux
    backend_session_id       TEXT NOT NULL,
    active_runner            TEXT NOT NULL,              -- claude-max | gemini-ultra
    active_model             TEXT NOT NULL,
    resume_ids_json          TEXT NOT NULL DEFAULT '{}',
    state                    TEXT NOT NULL,              -- queued | starting | working | blocked_approval | blocked_input | failing_over | rate_limited_all | idle | completed | failed | paused
    port_base                INTEGER NOT NULL,
    compose_project          TEXT NOT NULL,
    preview_url              TEXT,
    failover_timestamps_json TEXT NOT NULL DEFAULT '[]',
    created_at               TEXT NOT NULL,
    updated_at               TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_runs_owner ON runs(owner_uid, updated_at);
CREATE INDEX IF NOT EXISTS idx_runs_state ON runs(state);

-- Append-only event stream powering WebSocket reconnect replay (?since_event_id=...)
CREATE TABLE IF NOT EXISTS events (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    ts           TEXT NOT NULL,
    owner_uid    INTEGER NOT NULL,
    run_id       TEXT,
    kind         TEXT NOT NULL,
    payload_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_owner_id ON events(owner_uid, id);
CREATE INDEX IF NOT EXISTS idx_events_run_id   ON events(run_id, id);

-- Pending & resolved human-in-the-loop approvals
CREATE TABLE IF NOT EXISTS approvals (
    id              TEXT PRIMARY KEY,
    run_id          TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    owner_uid       INTEGER NOT NULL,
    kind            TEXT NOT NULL,
    summary         TEXT NOT NULL,
    command_preview TEXT,
    diff_stat       TEXT,
    status          TEXT NOT NULL, -- pending | approved | denied | expired
    decision_note   TEXT,
    created_at      TEXT NOT NULL,
    resolved_at     TEXT
);
CREATE INDEX IF NOT EXISTS idx_approvals_owner_status ON approvals(owner_uid, status, created_at);

-- Deterministic conflict-free port allocations (slot s -> 20000 + s*10 .. +9)
CREATE TABLE IF NOT EXISTS port_slots (
    slot         INTEGER PRIMARY KEY,
    run_id       TEXT UNIQUE REFERENCES runs(id) ON DELETE CASCADE,
    owner_uid    INTEGER,
    allocated_at TEXT
);

-- Expiring opt-in read-only share links
CREATE TABLE IF NOT EXISTS share_links (
    token_hash     TEXT PRIMARY KEY,
    run_id         TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    created_by_uid INTEGER NOT NULL,
    expires_at     TEXT NOT NULL,
    revoked_at     TEXT
);

-- Native PWA Web Push (VAPID) subscriptions per engineer device
CREATE TABLE IF NOT EXISTS push_subscriptions (
    id           TEXT PRIMARY KEY,
    owner_uid    INTEGER NOT NULL,
    endpoint     TEXT NOT NULL UNIQUE,
    p256dh       TEXT NOT NULL,
    auth         TEXT NOT NULL,
    device_label TEXT,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_push_owner ON push_subscriptions(owner_uid);

-- Directed Acyclic Graph (DAG) task dependencies
CREATE TABLE IF NOT EXISTS task_dependencies (
    task_id            TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    depends_on_task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, depends_on_task_id),
    CHECK (task_id <> depends_on_task_id)
);

-- Active repo/file-glob scope locks held across all user sessions on the host
CREATE TABLE IF NOT EXISTS task_scope_locks (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    run_id      TEXT NOT NULL,
    owner_uid   INTEGER NOT NULL,
    repo        TEXT NOT NULL,
    path_glob   TEXT NOT NULL,
    acquired_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_scope_locks_repo ON task_scope_locks(repo);
CREATE INDEX IF NOT EXISTS idx_scope_locks_task ON task_scope_locks(task_id);

-- Structured handoff/progress notes appended by agents & humans
CREATE TABLE IF NOT EXISTS task_activity (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    actor_login TEXT NOT NULL,
    kind        TEXT NOT NULL,
    body        TEXT NOT NULL,
    created_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_task_activity_task ON task_activity(task_id, id);
