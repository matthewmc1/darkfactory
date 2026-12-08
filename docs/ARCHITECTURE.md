# darkfactory — Technical Architecture Blueprint (v0.3)

- **Status:** Ready for Implementation Review (Includes AI-Native Task & Lease Engine)
- **Companion Documents:** [PRD.md](./PRD.md) · [TOOL_SELECTION.md](./TOOL_SELECTION.md)

---

## 1. Security Boundary & Process Topology

A single hardened Linux host runs **one shared gateway (`dfd`)** and **one unprivileged user broker (`dfd-user`) per engineer** under `systemd --user` (with `loginctl enable-linger`).

```mermaid
sequenceDiagram
    participant Phone as Phone / Laptop PWA
    participant TS as Tailscale Serve + tailscaled
    participant GW as dfd Gateway (svc-dfd)
    participant Broker as dfd-user (UID: eng-alice)
    participant Herdr as herdr-core (UID: eng-alice)
    participant Sandbox as bwrap + Rootless Compose

    Phone->>TS: HTTPS / WS (https://df.tailnet.ts.net)
    TS->>GW: Proxied req + RemoteAddr
    GW->>TS: localapi WhoIs(RemoteAddr)
    TS-->>GW: Login: alice@company.com -> mapped UID eng-alice
    GW->>Broker: Unix socket RPC (/run/user/1001/darkfactory/broker.sock)
    Broker->>Herdr: OpenRPC (spawn / prompt / approve / subscribe)
    Herdr->>Sandbox: Agent tool cmd inside bwrap (worktree RW only)
    Broker-->>GW: Normalized Event (state_changed / approval_requested)
    GW-->>Phone: WS Event + Redacted VAPID Push (if blocked)
```

### Non-Negotiable Security Invariants

1. **Zero Ambient Root / Zero Host `docker.sock`:** Neither `dfd`, `dfd-user`, nor any engineer UID belongs to the host `docker` group. Container builds and preview stacks run exclusively on per-user Rootless Docker/Podman (`/run/user/<uid>/docker.sock`).
2. **Strict UID Routing:** `dfd` never trusts client-supplied user IDs; it calls `tailscale.com/client/tailscale.LocalClient.WhoIs` on the TCP peer address, resolves `tailscale_login -> linux_uid` from root-owned `/etc/darkfactory/config.yaml`, and connects *only* to `/run/user/<uid>/darkfactory/broker.sock`.
3. **Read-Only Share Tokens:** Opt-in share links mint an HMAC/random token stored in SQLite (`share_links`) bound to a single `run_id`, expiry timestamp, and `mode = 'read_only'`. The gateway enforces strict allowlisting for share viewers (semantic timeline, sanitized diff summary, Compose health—never raw PTY input, approval mutation, or env vars).
4. **Credential Isolation Inside `bwrap`:** Agent processes (`claude`, `agy`) run under `eng-<user>` so their native harness can authenticate using `~eng-<user>/.claude` or `~eng-<user>/.gemini`, **while every shell/tool command executed by the agent** is wrapped in `bwrap` (via harness `PreToolUse` hook / sandbox wrapper):
   - `--ro-bind /usr /usr`, `--ro-bind /bin /bin`, `--ro-bind /lib /lib` (and language toolchains)
   - `--bind <worktree_path> <worktree_path>` (and explicitly declared linked sibling worktrees)
   - `--tmpfs /tmp` (isolated ephemeral scratch)
   - `--unshare-pid` + `--die-with-parent` (clean process reaping on stop/failover!)
   - **Explicitly excluded:** `~eng-<user>/.claude`, `~eng-<user>/.gemini`, `/etc/darkfactory`, `/var/lib/darkfactory`, other engineers' `/home/*`.
5. **Short-Lived GitHub App Tokens:** `dfd` holds `/etc/darkfactory/github-app.pem` (`0600 svc-dfd:svc-dfd`). When `dfd-user` runs a git fetch/push, its git credential helper calls `dfd` over an authenticated local RPC (`MintGitToken(uid, repo, branch)`). `dfd` verifies the branch is **not** `main`/`master`/protected, mints a 1-hour GitHub App installation token scoped strictly to that single repository, logs the mint to `audit.jsonl`, and returns it in memory (never persisted on disk).

---

## 2. Core Data Model (SQLite WAL)

Located at `/var/lib/darkfactory/state.db` (WAL mode, `busy_timeout=5000`, foreign keys enforced).

```sql
-- Append-only event stream powering WebSocket reconnect replay (?since_event_id=...)
CREATE TABLE events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          TEXT NOT NULL,              -- RFC3339Nano UTC
    owner_uid   INTEGER NOT NULL,
    run_id      TEXT,                       -- NULL for host-wide service events
    kind        TEXT NOT NULL,              -- run_created | state_changed | approval_requested |
                                            -- approval_resolved | model_switched | failover_triggered |
                                            -- checkpoint_created | service_health_changed |
                                            -- task_created | task_claimed | task_transitioned |
                                            -- task_scope_conflict | task_lease_stale | task_released
    payload_json TEXT NOT NULL
);
CREATE INDEX idx_events_owner_id ON events(owner_uid, id);
CREATE INDEX idx_events_run_id   ON events(run_id, id);

-- Materialized active & historical agent runs
CREATE TABLE runs (
    id                  TEXT PRIMARY KEY,   -- e.g. "run_01J..."
    task_id             TEXT REFERENCES tasks(id), -- optional linked shared task
    owner_uid           INTEGER NOT NULL,
    owner_login         TEXT NOT NULL,      -- Tailscale login
    repo                TEXT NOT NULL,      -- "org/billing-api"
    branch              TEXT NOT NULL,      -- "df/add-idempotency-keys-01j"
    worktree_path       TEXT NOT NULL,
    linked_worktrees_json TEXT NOT NULL DEFAULT '[]',
    title               TEXT NOT NULL,
    prompt              TEXT NOT NULL,
    backend             TEXT NOT NULL,      -- "herdr" | "tmux"
    backend_session_id  TEXT NOT NULL,
    active_runner       TEXT NOT NULL,      -- "claude-max" | "gemini-ultra"
    active_model        TEXT NOT NULL,
    resume_ids_json     TEXT NOT NULL DEFAULT '{}', -- {"claude-max": "uuid", "gemini-ultra": "uuid"}
    state               TEXT NOT NULL,      -- queued | starting | working | blocked_approval |
                                            -- blocked_input | failing_over | rate_limited_all |
                                            -- idle | completed | failed | paused
    port_base           INTEGER NOT NULL,   -- deterministic 10-port slot (e.g. 20000..20009)
    compose_project     TEXT NOT NULL,      -- "df-alice-01j"
    preview_url         TEXT,               -- "https://df.tailnet.ts.net/preview/run_01J/"
    failover_timestamps_json TEXT NOT NULL DEFAULT '[]', -- circuit breaker rolling 1h window
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);

-- Pending & resolved human-in-the-loop approvals
CREATE TABLE approvals (
    id              TEXT PRIMARY KEY,
    run_id          TEXT NOT NULL REFERENCES runs(id),
    owner_uid       INTEGER NOT NULL,
    kind            TEXT NOT NULL,          -- destructive_cmd | pr_merge | deploy_staging | custom_prompt
    summary         TEXT NOT NULL,          -- concise mobile card headline
    command_preview TEXT,                   -- exact shell cmd / action requested
    diff_stat       TEXT,                   -- short git diff --stat snapshot
    status          TEXT NOT NULL,          -- pending | approved | denied | expired
    decision_note   TEXT,
    created_at      TEXT NOT NULL,
    resolved_at     TEXT
);

-- Deterministic conflict-free port allocations
CREATE TABLE port_slots (
    slot            INTEGER PRIMARY KEY,    -- 0..999 -> base = 20000 + slot*10
    run_id          TEXT UNIQUE REFERENCES runs(id),
    owner_uid       INTEGER,
    allocated_at    TEXT
);

-- Expiring opt-in read-only share links
CREATE TABLE share_links (
    token_hash      TEXT PRIMARY KEY,
    run_id          TEXT NOT NULL REFERENCES runs(id),
    created_by_uid  INTEGER NOT NULL,
    expires_at      TEXT NOT NULL,
    revoked_at      TEXT
);

-- Native PWA Web Push (VAPID) subscriptions per engineer device
CREATE TABLE push_subscriptions (
    id              TEXT PRIMARY KEY,
    owner_uid       INTEGER NOT NULL,
    endpoint        TEXT NOT NULL UNIQUE,
    p256dh          TEXT NOT NULL,
    auth            TEXT NOT NULL,
    device_label    TEXT,
    created_at      TEXT NOT NULL
);

-- Shared host-wide AI-native task queue & workflow state
CREATE TABLE tasks (
    id                  TEXT PRIMARY KEY,   -- e.g. "DF-104"
    parent_id           TEXT REFERENCES tasks(id),
    repo                TEXT NOT NULL,      -- "org/billing-api"
    title               TEXT NOT NULL,
    spec_markdown       TEXT NOT NULL,      -- machine-readable goal, acceptance criteria, test cmd
    status              TEXT NOT NULL,      -- planned | picked_up | in_progress | blocked |
                                            -- in_review | done | cancelled
    priority            INTEGER NOT NULL DEFAULT 2, -- 0=P0 .. 4=P4
    labels_json         TEXT NOT NULL DEFAULT '["planned"]', -- system + custom tags
    scope_paths_json    TEXT NOT NULL DEFAULT '[]', -- optional globs e.g. ["org/billing-api:internal/payments/**"]
    claimed_by_uid      INTEGER,
    claimed_by_login    TEXT,
    claimed_by_run_id   TEXT REFERENCES runs(id),
    lease_mode          TEXT NOT NULL DEFAULT 'none', -- none | active | approval_hold | stale
    lease_expires_at    TEXT,               -- RFC3339 UTC; ignored while lease_mode='approval_hold'
    branch              TEXT,               -- linked git branch / WIP checkpoint branch
    pr_url              TEXT,
    created_by_login    TEXT NOT NULL,
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);
CREATE INDEX idx_tasks_status_prio ON tasks(status, priority, created_at);
CREATE INDEX idx_tasks_run         ON tasks(claimed_by_run_id);

-- Directed Acyclic Graph (DAG) task dependencies
CREATE TABLE task_dependencies (
    task_id             TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    depends_on_task_id  TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, depends_on_task_id),
    CHECK (task_id <> depends_on_task_id)
);

-- Active repo/file-glob scope locks held across all user sessions on the host
CREATE TABLE task_scope_locks (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id             TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    run_id              TEXT NOT NULL REFERENCES runs(id),
    owner_uid           INTEGER NOT NULL,
    repo                TEXT NOT NULL,
    path_glob           TEXT NOT NULL,      -- normalized POSIX glob (e.g. "internal/payments/**")
    acquired_at         TEXT NOT NULL
);
CREATE INDEX idx_scope_locks_repo ON task_scope_locks(repo);

-- Structured handoff/progress notes appended by agents & humans
CREATE TABLE task_activity (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id             TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    actor_login         TEXT NOT NULL,      -- engineer login or "agent:<runner>:<run_id>"
    kind                TEXT NOT NULL,      -- claimed | progress | stage_change | failover |
                                            -- scope_drift | released | comment
    body                TEXT NOT NULL,
    created_at          TEXT NOT NULL
);
CREATE INDEX idx_task_activity_task ON task_activity(task_id, id);
```

---

## 2.5 AI-Native Task & Scope-Lock Engine (MCP + Atomic Claiming)

### Kernel-Verified MCP Identity Chain
Every spawned agent (`claude` or `agy`) is auto-configured with a stdio MCP server command (`df mcp-tasks`). Rather than trusting the agent to self-report who it is, `df mcp-tasks` talks exclusively to its parent `dfd-user` Unix socket; `dfd-user` attaches the **kernel-verified UID + `run_id`** before forwarding the RPC to `dfd`.

### MCP Tools Exposed to Agents

| MCP Tool | Authorization Rule | Behavior |
| :--- | :--- | :--- |
| `tasks_list_ready(repo?, labels?, include_blocked?)` | Any authenticated `run_id` | Returns tasks with `status='planned'`, all `depends_on` tasks `done`, and zero active `task_scope_locks` overlapping their `scope_paths`. |
| `tasks_get(task_id)` | Any authenticated `run_id` | Returns full task spec, labels, dependency state, linked branch/PR, active locks, and recent `task_activity`. |
| `tasks_claim(task_id, lease_ttl_sec?)` | Any authenticated `run_id` | Executes an atomic `BEGIN IMMEDIATE` transaction (see below). Transitions `planned` -> `picked_up`, updates labels, inserts `task_scope_locks`, binds `claimed_by_run_id`, and returns conflict diagnostics on failure. |
| `tasks_heartbeat(task_id, progress_note?, stage?)` | **Owner `run_id` only** | Extends `lease_expires_at` (+15m default), optionally advances `picked_up` -> `in_progress`, and logs progress. Also auto-called every 60s by `dfd-user` while the run is `working`. |
| `tasks_transition(task_id, status, labels_add?, labels_remove?, summary?, pr_url?)` | **Owner `run_id` only** | Advances workflow status (`in_progress` -> `in_review` -> `done` or `blocked`), updates system + custom labels, releases `task_scope_locks` on `done`/`cancelled`, and unlocks downstream dependent tasks. |
| `tasks_create_subtask(parent_id, title, spec_markdown, repo, scope_paths?, depends_on?, labels?)` | Any authenticated `run_id` | Lets planning agents decompose epics into conflict-free, dependency-ordered child tasks labeled `planned` (cycle check enforced on DAG insert). |
| `tasks_release(task_id, reason)` | **Owner `run_id` only** (or human owner/admin via PWA/CLI) | Releases `task_scope_locks`, preserves `branch` (including any `wip(df)` checkpoint), logs handoff note, and returns status to `planned` with `needs-human` or `planned` label. |

### Atomic Claim & Scope-Conflict Algorithm (`BEGIN IMMEDIATE`)
```text
1. BEGIN IMMEDIATE on /var/lib/darkfactory/state.db
2. Verify task exists and status == 'planned' AND claimed_by_run_id IS NULL
   - Else ROLLBACK -> return {conflict: "already_claimed", held_by_login, held_by_run_id}
3. Check task_dependencies: all depends_on_task_id must have status == 'done'
   - Else ROLLBACK -> return {conflict: "unmet_dependency", blocking_task_ids: [...]}
4. For each declared scope_path (repo, glob) on the task:
   - Query task_scope_locks WHERE repo = ?
   - Check bidirectional glob overlap (e.g., "internal/**" overlaps "internal/payments/stripe.go")
   - If any overlap exists with another task:
       ROLLBACK -> return {conflict: "scope_lock_overlap", held_by_task, held_by_login, locked_glob}
5. UPDATE tasks SET status='picked_up', claimed_by_uid=?, claimed_by_login=?,
       claimed_by_run_id=?, lease_mode='active', lease_expires_at=now+15m,
       labels_json = replace_system_label(labels_json, 'picked-up', 'runner:' || active_runner)
6. INSERT INTO task_scope_locks (...) for each declared scope_path
7. INSERT INTO events (kind='task_claimed', ...) + INSERT INTO task_activity (...)
8. COMMIT
```

### Approval-Hold Leases, Scope-Drift Guard & Failover Continuity
- **Failover Continuity:** Because `claimed_by_run_id` and `task_scope_locks.run_id` bind to the durable darkfactory `run_id` (not the transient `claude`/`agy` PID), automatic Claude Pro Max <-> Gemini Ultra failover preserves all locks seamlessly, swaps the `runner:*` label, and records a `failover` activity entry.
- **Approval Hold (No Task Stealing):** When a run enters `blocked_approval`, `blocked_input`, or `rate_limited_all`, `dfd` switches `lease_mode = 'approval_hold'` (pausing TTL expiration) and attaches the `blocked` + `needs-human` labels so another agent cannot steal in-flight work waiting on a human.
- **Stale Lease Sweeper:** A background sweeper in `dfd` runs every 60s; if `lease_mode = 'active'` and `lease_expires_at < now` (and the owning `dfd-user` confirms the session is dead/unreconciled), `dfd` marks `lease_mode = 'stale'`, adds label `stale-claim`, notifies the engineer via redacted Web Push, and lets the owner (or configured auto-reclaim policy) release the locks cleanly while keeping the `wip(df)` branch pointer intact.
- **Scope-Drift Check:** On heartbeat and pre-PR, `dfd-user` compares `git diff --name-only` against active `task_scope_locks` held by *other* tasks on the same repo. Any overlap immediately attaches the `scope-drift` label and pauses for human review before push/PR.

---

## 3. Declarative Repo Configuration (`.darkfactory/pipeline.yaml`)

Each repository opts into worktree previews, linked sibling repos, and model routing with a single declarative file:

```yaml
version: 1
service: billing-api

worktree:
  default_base_branch: main
  setup_commands:
    - "cp .env.example .env.local"
  # Optional sibling repos checked out into linked worktrees for cross-service features
  linked_repos:
    - repo: org/shared-protos
      branch_strategy: match_or_default

compose:
  file: docker-compose.dev.yml
  # darkfactory injects DF_PORT_0 .. DF_PORT_9 and COMPOSE_PROJECT_NAME automatically
  preview_port_env: DF_PORT_0
  healthcheck_url: "http://127.0.0.1:${DF_PORT_0}/healthz"
  startup_timeout: 90s

models:
  default: claude-max
  auto_failover: true
  max_auto_failovers_per_hour: 2
  stage_presets:
    plan: gemini-ultra
    implement: claude-max
    review: gemini-ultra

guardrails:
  # Always pause into blocked_approval (enforced alongside global host rules)
  require_approval_patterns:
    - "prisma migrate"
    - "drizzle-kit push"
    - "docker compose .* down -v"
    - "git push.*--force"
```

---

## 4. Meta-Harness & Automatic Failover Protocol

### Go `SessionBackend` & `AgentAdapter` Contracts

```go
// Abstracts herdr-core (primary) and tmux (secondary/fallback)
type SessionBackend interface {
    Name() string // "herdr" | "tmux"
    CreateSession(ctx context.Context, req CreateSessionReq) (SessionHandle, error)
    SendInput(ctx context.Context, sessionID string, text string) error
    Interrupt(ctx context.Context, sessionID string) error
    AttachPTY(ctx context.Context, sessionID string) (io.ReadWriteCloser, error)
    SubscribeEvents(ctx context.Context) (<-chan BackendEvent, error)
    KillSession(ctx context.Context, sessionID string) error
}

// Abstracts compliant native runners (claude-max, gemini-ultra) and Phase 2 API runners
type AgentAdapter interface {
    ID() string // "claude-max" | "gemini-ultra"
    BuildLaunchCmd(worktree string, promptFile string, resumeID string) []string
    ParseTranscript(worktree string, sessionID string) ([]SemanticTurn, error)
    DetectRateLimit(line string, exitCode int) (limited bool, retryAfter time.Duration)
}
```

### Unattended Failover Sequence (Circuit-Broken & Deterministic)

```text
1. Rate limit detected on Runner A (stderr / hook / exit pattern)
2. Check circuit breaker: len(failovers in last 60m) < 2
   - If exceeded OR Runner B is already in cooldown:
       set state = "rate_limited_all"
       send redacted VAPID push ("Rate limited · billing-api#01J")
       STOP (no ping-pong loop)
3. Set state = "failing_over", emit event
4. Stop Runner A cleanly + reap bwrap child process group (SIGTERM -> 5s -> SIGKILL)
5. Save Runner A's native session UUID into runs.resume_ids_json
6. If worktree is dirty:
       git add -A && git commit -m "wip(df): checkpoint [claude-max->gemini-ultra] <ts>"
7. Generate deterministic local handoff bundle (.darkfactory/state/<run-id>/handoff.md):
       - Original task prompt & stage criteria
       - Linked sibling worktree paths (if any)
       - Branch commits since base + git diff --stat + bounded diff of recent WIP commit
       - Last test/compose health output
       - Last N semantic turns & tool results parsed directly from Runner A's local transcript
8. Launch Runner B in the exact same worktree & herdr workspace with handoff.md injected
9. Record failover timestamp, append audit.jsonl entry, emit state = "working"
10. Send non-intrusive redacted push ("Auto-switched to Gemini Ultra · billing-api#01J")
```

---

## 5. Redacted Mobile Push & Preview Proxy Design

### Redacted VAPID Web Push Payload (Zero Data Leakage Outside Tailscale)
```json
{
  "title": "Approval needed · billing-api",
  "body": "Run #01J9X is paused waiting for review",
  "tag": "approval-01J9X",
  "url": "/runs/run_01J9X?tab=triage"
}
```
- **Never included in push payload:** shell commands, file paths, code diffs, env var names, or error stack traces.
- When tapped on iOS/Android, the installed PWA opens over the private Tailscale WireGuard tunnel and fetches full diff/command context directly from `dfd`.

### Dynamic Tailscale Preview Reverse Proxy
- `dfd` exposes `/preview/<run_id>/*` (or host-scoped preview ports via `tailscale serve`), proxying strictly to `127.0.0.1:<run.port_base>` only if:
  1. Caller passes Tailscale WhoIs authentication, AND
  2. Caller either owns `<run_id>` or presents a valid non-expired `read_only` share token for `<run_id>`.

---

## 6. Proposed Repository Layout (Go Single Binary + Embedded PWA + Ansible)

```text
darkfactory/
├── README.md
├── docs/
│   ├── PRD.md
│   ├── TOOL_SELECTION.md
│   └── ARCHITECTURE.md
├── cmd/
│   └── df/                       # Single Go binary: `df` CLI, `df gateway` (dfd), `df broker` (dfd-user), `df mcp-tasks`
├── internal/
│   ├── auth/                     # Tailscale localapi WhoIs, UID mapping, read-only share tokens
│   ├── broker/                   # Unix socket RPC server (dfd-user) & client (dfd)
│   ├── store/                    # SQLite (WAL) migrations, event log, audit.jsonl writer
│   ├── tasks/                    # Shared AI-native task engine, atomic claims, glob scope locks, DAG, MCP server
│   ├── mux/
│   │   ├── herdr/                # herdr-core OpenRPC client + live event subscriber
│   │   └── tmux/                 # tmux CLI/control-mode adapter
│   ├── harness/
│   │   ├── claude/               # Official `claude` CLI adapter + hook parser + rate-limit detector
│   │   ├── antigravity/          # Official `agy` CLI adapter + rate-limit detector
│   │   └── failover/             # WIP Git checkpoint, deterministic handoff generator, circuit breaker
│   ├── sandbox/                  # bwrap wrapper generator + worktree/port allocator
│   ├── gitauth/                  # GitHub App JWT + 1h repo-scoped token minter + git credential helper
│   ├── services/                 # Rootless Compose discovery, health probes, log streaming, preview proxy
│   └── notify/                   # VAPID Web Push sender + optional Slack webhook
├── web/                          # React + TypeScript + Tailwind + xterm.js Mobile-First PWA (embedded via embed.FS)
└── infra/
    ├── terraform/                # Host & tsrecorder node provisioning
    └── ansible/                  # Hardening, ufw, Tailscale SSH, per-engineer UIDs, bwrap, Rootless Docker, systemd units
```

---

## 7. Threat Model & Mitigations Checklist

| Threat | Mitigation in v0.2 Architecture |
| :--- | :--- |
| **Prompt-injected agent reads `~/.claude`, `~/.gemini`, or `/etc/darkfactory/github-app.pem`** | Agent shell commands execute inside `bwrap` without bind-mounting home credential dirs; `github-app.pem` is `0600 svc-dfd:svc-dfd`, unreadable by engineer UIDs. |
| **Agent escapes container or escalates via host `docker.sock`** | Host `docker.sock` is never mounted or accessible; each engineer uses Rootless Docker/Podman under their own unprivileged UID. |
| **Compromised or curious engineer attacks teammate's running agents** | Strict owner-only Tailscale WhoIs -> UID broker socket routing (`0660 eng-<user>:dfd-gateway`); `0700` engineer homes; share links are strictly read-only. |
| **Agent force-pushes `main` or triggers production deploy unattended** | GitHub App token minter refuses protected branches; GitHub branch protection enforces PR review; harness hooks force `blocked_approval` on destructive/merge/deploy actions. |
| **Phone notification leaks proprietary code/secrets via Apple APNs / Google FCM** | VAPID push payloads are strictly redacted (`title + run_id + deep_link`); full diffs load exclusively over Tailscale WireGuard. |
| **Stolen laptop / terminated engineer retains SSH or PWA access** | Revoking the user in org IdP / Tailscale immediately cuts off Tailscale SSH (12h Check Mode MFA) and Tailscale Serve WhoIs; zero static SSH keys exist on the host. |
| **Dual subscription rate-limit causes infinite failover loop** | Per-session rolling-hour circuit breaker (max 2 auto-failovers/hr) halts cleanly in `rate_limited_all` and alerts the engineer. |
| **Rogue or prompt-injected agent spoofs identity or steals/releases another user's task lock** | `df mcp-tasks` talks through `dfd-user`, which stamps kernel-verified UID + `run_id`; `dfd` enforces strict owner-`run_id` checks on heartbeats, transitions, and releases. |
| **Two parallel agents across different user sessions edit overlapping modules concurrently** | Atomic SQLite `BEGIN IMMEDIATE` claim rejects overlapping `task_scope_locks` across all users; `dfd-user` detects runtime `scope-drift` via `git diff --name-only` before push/PR. |
