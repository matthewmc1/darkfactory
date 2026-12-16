-- darkfactory SQLite migration 006: Harness License Profiles, Anti-Sleep/Watchdog Ops Config, Integrations & Watchdog Event Log

CREATE TABLE IF NOT EXISTS harness_licenses (
    runner_id            TEXT PRIMARY KEY,
    display_name         TEXT NOT NULL,
    license_mode         TEXT NOT NULL DEFAULT 'subscription_oauth', -- subscription_oauth | api_key
    plan_label           TEXT NOT NULL DEFAULT '',
    model_override       TEXT NOT NULL DEFAULT '',
    priority             INTEGER NOT NULL DEFAULT 10,
    enabled              INTEGER NOT NULL DEFAULT 1,
    strip_api_keys       INTEGER NOT NULL DEFAULT 1,
    auto_failover_target TEXT NOT NULL DEFAULT '',
    custom_binary        TEXT NOT NULL DEFAULT '',
    updated_at           TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS factory_ops_config (
    id                       INTEGER PRIMARY KEY CHECK (id = 1),
    keep_awake_mode          TEXT NOT NULL DEFAULT 'auto', -- auto | always | off
    keep_awake_ttl_sec       INTEGER NOT NULL DEFAULT 420,
    stall_timeout_min        INTEGER NOT NULL DEFAULT 15,
    auto_nudge_on_stall      INTEGER NOT NULL DEFAULT 1,
    auto_failover_on_quota   INTEGER NOT NULL DEFAULT 1,
    auto_failover_on_stall   INTEGER NOT NULL DEFAULT 1,
    battery_warn_pct         INTEGER NOT NULL DEFAULT 30,
    autopilot_enabled        INTEGER NOT NULL DEFAULT 0,
    autopilot_max_parallel   INTEGER NOT NULL DEFAULT 2,
    ntfy_topic               TEXT NOT NULL DEFAULT '',
    slack_webhook_url        TEXT NOT NULL DEFAULT '',
    macos_notify_enabled     INTEGER NOT NULL DEFAULT 1,
    github_sync_interval_min INTEGER NOT NULL DEFAULT 5,
    updated_at               TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS watchdog_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT NOT NULL,
    severity   TEXT NOT NULL DEFAULT 'info', -- info | warn | critical
    run_id     TEXT NOT NULL DEFAULT '',
    repo       TEXT NOT NULL DEFAULT '',
    summary    TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_watchdog_events_time ON watchdog_events(id DESC);
