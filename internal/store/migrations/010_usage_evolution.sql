-- Longitudinal product usage & KPI snapshots so darkfactory tracks how usage patterns
-- evolve over time (improving, stagnant, regressing, uninstrumented) and breaks down
-- product objectives into phased solutions that compound real user value.

CREATE TABLE IF NOT EXISTS usage_metric_snapshots (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    repo_name    TEXT NOT NULL,
    app_name     TEXT NOT NULL,
    metric_id    TEXT NOT NULL,
    metric_label TEXT NOT NULL DEFAULT '',
    value        REAL NOT NULL DEFAULT 0,
    target       REAL NOT NULL DEFAULT 0,
    unit         TEXT NOT NULL DEFAULT '',
    direction    TEXT NOT NULL DEFAULT 'higher_is_better',
    source       TEXT NOT NULL DEFAULT 'objective_scan', -- objective_scan | posthog | bigquery | telemetry | operator
    note         TEXT NOT NULL DEFAULT '',
    captured_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_usage_snapshots_scope
    ON usage_metric_snapshots(repo_name, app_name, metric_id, captured_at DESC);
