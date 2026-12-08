-- darkfactory SQLite migration 002: persistent custom service probes & health telemetry

CREATE TABLE IF NOT EXISTS service_probes (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    kind            TEXT NOT NULL DEFAULT 'staging', -- staging | preview | external
    compose_project TEXT NOT NULL DEFAULT '',
    docker_host     TEXT NOT NULL DEFAULT '',
    health_url      TEXT NOT NULL,
    preview_url     TEXT NOT NULL DEFAULT '',
    repo            TEXT NOT NULL DEFAULT '',
    owner_uid       INTEGER NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS service_probe_samples (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    service_id  TEXT NOT NULL,
    status      TEXT NOT NULL, -- healthy | degraded | stopped
    http_code   INTEGER NOT NULL DEFAULT 0,
    latency_ms  INTEGER NOT NULL DEFAULT 0,
    checked_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_probe_samples_svc ON service_probe_samples(service_id, id DESC);
