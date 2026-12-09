-- darkfactory SQLite migration 003: host-wide registered Git repositories for isolated worktrees

CREATE TABLE IF NOT EXISTS registered_repos (
    id             TEXT PRIMARY KEY,
    name           TEXT NOT NULL UNIQUE,
    local_path     TEXT NOT NULL,
    default_branch TEXT NOT NULL DEFAULT 'main',
    default_runner TEXT NOT NULL DEFAULT 'claude-max',
    owner_uid      INTEGER NOT NULL,
    created_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_registered_repos_name ON registered_repos(name);
