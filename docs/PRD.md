# darkfactory — Product Requirements Document (PRD)

- **Status:** Aligned v0.3 (Includes AI-Native Host Task & Lease Engine)
- **Owner:** Engineering / Platform
- **Scope:** Remote Agent Platform, Shared AI-Native Task Coordination, Session & State Management, Zero-Trust Engineer Access, Mobile Supervision & Service Status, Multi-Model Meta-Harness (Claude Pro Max + Google AI Ultra)

---

## 1. Executive Summary & Vision

**darkfactory** is an always-on, zero-trust agent platform for building, verifying, and deploying services at scale. Instead of running fragile single-agent sessions on local laptops—where closing the lid terminates long-running work and parallel branches collide—darkfactory runs isolated, worktree-backed agents continuously on a hardened remote Linux host connected over a private **Tailscale** mesh.

Every engineer—whether on a laptop or a phone—gets one clean, native-feeling **Mobile-First PWA** (served privately over `tailscale serve`) to launch tasks, triage approvals, inspect diffs, manage automatic or 1-tap switching between **Claude Pro Max** and **Gemini Ultra**, and monitor live **Rootless Docker Compose** preview and staging services.

### Core Design Pillars

1. **Always-On Remote Execution & Deterministic State:** Agent PTYs (`herdr-core` + `tmux`), Git worktrees, Compose previews, and SQLite (WAL) event logs survive laptop sleeps, cellular handoffs, SSH drops, and daemon restarts.
2. **Defense-in-Depth Multi-Engineer Security:** Zero public ports; **Tailscale SSH** with Grants, 12h MFA Check Mode, and enforced `tsrecorder` auditing; strict per-engineer Linux UID isolation (`0700` homes/OAuth), **Bubblewrap (`bwrap`)** command sandboxing, **Rootless Docker/Podman** (no host `docker.sock`), and short-lived branch-scoped **GitHub App** tokens.
3. **Isolated Worktrees & Connected Compose Services:** Repo-level `.darkfactory/pipeline.yaml` provisions isolated Git worktrees (with optional linked sibling repos), conflict-free port blocks, isolated Rootless Compose preview stacks, and Tailscale preview URLs.
4. **Native-Feeling Full-Lifecycle Phone UX:** Installable Mobile-First PWA with zero extra apps required—redacted native **PWA Web Push (VAPID)** alerts, 1-tap approvals, semantic timelines + live `xterm.js` PTY drawer, task launcher, and live service/preview status.
5. **Compliant Multi-Model Meta-Harness with Auto-Failover:** Orchestrates official **`claude` CLI** (Claude Pro Max) and **`agy` CLI** (Google AI Ultra) with **automatic unattended rate-limit failover** powered by WIP Git checkpoints, deterministic local handoffs, and a cooldown circuit breaker.
6. **AI-Native Shared Task & Conflict-Free Lease Engine:** A host-resident task tracker built directly into `dfd` (shared SQLite WAL + built-in MCP server + CLI + PWA Board) providing atomic task claiming across all user sessions, optional file/module scope locks, dependency DAGs, workflow progression labels (`planned` -> `picked-up` -> `in-progress` -> `in-review` -> `done`), and approval-safe TTL leases.

---

## 2. Locked Architectural Decisions (v0.2)

| Decision Area | Locked Choice |
| :--- | :--- |
| **Compute & Tenancy (Phase 1)** | Single shared hardened Linux host with per-engineer Linux UIDs (`eng-<user>`), admin-provisioned via Ansible/Terraform; federating to multi-host workers in Phase 3. |
| **Execution Sandbox** | Per-engineer UID (`0700` home/OAuth) + **Bubblewrap (`bwrap`)** filesystem sandbox around agent commands + **Rootless Docker/Podman** for container builds and preview services (no host `docker.sock`). |
| **Access & Visibility** | Strict owner-only control of agent sessions (via per-UID `dfd-user` broker) + opt-in read-only share links; shared team visibility for connected services & pipelines. Tailscale SSH Check Mode (`12h` MFA) + `tsrecorder` (`enforceRecorder: true`). |
| **Secrets & Git Auth** | Strict secret separation: agents only receive ephemeral dev/test env vars and short-lived (1h) branch-scoped **darkfactory GitHub App** installation tokens (never `ForwardAgent`, never prod secrets, never direct push to `main`). Destructive commands, PR merges, and staging/prod deploys always gate on human approval. |
| **Connected Services (Phase 1)** | **Rootless Docker Compose** stacks on the remote host (per-worktree preview stacks + staging services), configured via repo-level `.darkfactory/pipeline.yaml` (single-repo default + optional linked sibling repos). |
| **AI-Native Task & Lease Engine** | Built directly into shared `dfd` (SQLite WAL `BEGIN IMMEDIATE` atomic claims + built-in MCP server for `claude`/`agy` + `df task` CLI + PWA Board tab): dependency DAG (`depends_on`), optional repo/file-glob **scope locks**, automatic lifecycle labels (`planned`, `picked-up`, `in-progress`, `in-review`, `blocked`, `done`), and lease TTL heartbeats (paused/held while awaiting human approval; released only on explicit release or dead/abandoned runs). |
| **Multi-Model & Failover** | Native subscriptions only in Phase 1 (**Claude Pro Max** via `claude` + **Google AI Ultra** via `agy`), with **automatic unattended rate-limit failover**, stage defaults, and 1-tap manual switching. Failover uses WIP Git checkpoint commits (`wip(df)` squashed before PR) + deterministic local transcript/diff handoffs + cooldown circuit breaker (max 2 auto-failovers/hr/session). API-backed OpenCode/Pi deferred to Phase 2. |
| **UX & Mobile Surface** | **Full-lifecycle Mobile-First PWA** over `tailscale serve` for all engineers (launch, triage, diffs, model switch, Compose services/previews, 1-tap `xterm.js` drawer), keeping Herdr Mobile & SSH/Mosh as optional power-user escapes. |
| **Push Notifications** | **Native PWA Web Push (VAPID)** with strictly **redacted payloads** (repo/status/run ID only—no code or secrets leave Tailscale; tapping deep-links straight into the PWA over Tailscale) + optional Slack webhook bridge. |
| **Onboarding** | Admin-provisioned engineer UIDs/services via Ansible/Terraform + GitHub App for detached 24/7 Git auth + one-time manual `claude` and `agy` OAuth login per engineer. |
| **Implementation Stack** | **Go** single static binary (`dfd` gateway + `dfd-user` per-UID broker + `df` CLI) using Tailscale native Go `localapi`/WhoIs, SQLite (WAL), OpenRPC & PTY WebSockets + **React/TypeScript/Tailwind/`xterm.js` PWA** embedded via `embed.FS`. |

---

## 3. Target Users & Core Journeys

### Personas

| Persona | Primary Surface | Core Needs |
| :--- | :--- | :--- |
| **Platform / Product Engineer** | Laptop Web PWA, `df` CLI, `herdr` / SSH | Launch 5–15 isolated worktree tasks across single or linked repos; watch preview Compose stacks spin up automatically; seamlessly failover between Claude Max & Gemini Ultra; drop into `xterm.js` or native SSH/Herdr when deep debugging. |
| **On-the-Go / On-Call Engineer** | Phone (Installed darkfactory PWA + Web Push + optional Herdr Mobile/Mosh) | Receive redacted push notifications on iOS/Android with zero extra apps; tap directly into approval cards with concise diffs & command previews; launch new tasks from phone; inspect live Compose preview/staging health & logs; restart degraded services. |
| **Team Admin / Security Lead** | Ansible/Terraform, Tailscale Admin, `tsrecorder`, Audit Log | Provision/deprovision engineer UIDs reproducibly; enforce Tailscale Grants + 12h MFA Check Mode + recorded SSH sessions; guarantee zero cross-user token access, zero `docker.sock` escalation, and zero prod secret exposure. |

### Key End-to-End Journeys

1. **Launch Anywhere (Desktop or Phone -> Detached Continuous Execution):** Engineer starts a task in the PWA (or runs `df run --repo billing-api --task "add idempotency keys"`). `dfd-user` creates an isolated Git worktree, mints a short-lived branch-scoped GitHub App token, allocates non-colliding ports, starts the agent inside `bwrap` + `herdr-core`, and boots the worktree's Rootless Compose stack with a live Tailscale preview link.
2. **Unattended Rate-Limit Failover:** Overnight, a Claude Pro Max session hits a 5-hour rolling quota cap. `dfd-user` detects the rate limit, cleanly terminates active child commands, creates a reversible `wip(df): checkpoint before failover` commit, assembles a deterministic local handoff bundle (`spec + git diff + recent tool/message transcript`), checks the cooldown circuit breaker (<=2 auto-failovers/hr), launches **Gemini Ultra (`agy`)** in the same worktree, and sends a redacted push notice.
3. **Mobile Approval & Preview Verification:** Agent completes implementation, runs tests inside the sandbox, and requests approval to open a PR or run a destructive migration. Engineer gets a redacted Web Push alert on iOS/Android, taps to open the PWA over Tailscale, reviews the diff + taps the live Tailscale preview URL to test the running Compose service on their phone, then taps **Approve**.
4. **Read-Only Pairing / Triage:** Engineer clicks **Share Read-Only** on an active session to drop an expiring link into Slack so a teammate can inspect the semantic timeline and Compose logs without gaining write/control access to the session.
5. **Conflict-Free Multi-Agent Task Pickup (Across Users):** A planning agent (or engineer on phone) breaks an epic into 5 tasks with `depends_on` edges and `scope_paths` (e.g., `billing-api:internal/payments/**`), labeled `planned`. Engineer A's Claude agent and Engineer B's Gemini agent query `tasks_list_ready` via the built-in darkfactory MCP server; `dfd` atomically leases non-overlapping tasks (`planned` -> `picked-up` -> `in-progress`), rejects any overlapping scope claim with the holding task/owner, maintains leases across model failovers and human approval holds, and automatically unlocks downstream dependent tasks when a task moves to `done`.

---

## 4. System Architecture Overview

```mermaid
flowchart TB
    subgraph Clients["Engineer Surfaces (Zero Public Exposure)"]
        Phone["Phone (Installed PWA + VAPID Push\n+ Optional Herdr Mobile / Mosh)"]
        Laptop["Laptop (Web PWA + df CLI\n+ Tailscale SSH / Herdr Client)"]
    end

    subgraph Mesh["Zero-Trust Network (Tailscale)"]
        TS["Tailscale WireGuard Mesh\n• Tailscale SSH + Grants + 12h Check Mode (MFA)\n• tsrecorder (enforceRecorder: true)\n• Tailscale Serve (.ts.net HTTPS + WhoIs)"]
    end

    subgraph Host["Hardened Shared Linux Host (Ansible/Terraform Provisioned)"]
        GW["dfd Gateway (Go Single Binary + Embedded React PWA)\n• Tailscale WhoIs Auth & Strict Owner RBAC\n• AI-Native Shared Task & Scope-Lock Engine (MCP + Board)\n• Shared Team Service/Pipeline Aggregator\n• GitHub App Token Minter (1h, branch-scoped)\n• Redacted VAPID Web Push + Slack Webhook\n• SQLite (WAL) Event Store + Audit Log"]

        subgraph UserA["Per-Engineer Isolation (UID: eng-alice, 0700 Home)"]
            BrokerA["dfd-user (systemd --user)\n• Meta-Harness & Auto-Failover Controller\n• WIP Checkpoint & Deterministic Handoff"]
            MuxA["herdr-core (OpenRPC) + tmux Adapter"]
            RunA["Native Runners\nclaude (Claude Max) | agy (Gemini Ultra)"]
            BoxA["bwrap Sandbox + Worktrees\n+ Rootless Docker/Podman Compose Stack"]
        end

        subgraph UserB["Per-Engineer Isolation (UID: eng-bob, 0700 Home)"]
            BrokerB["dfd-user + herdr-core + tmux\n+ bwrap + Rootless Compose"]
        end

        Staging["Host Staging Compose Services\n(Health Probes + Log Tails + Gated Restart)"]
    end

    Phone <--> TS
    Laptop <--> TS
    TS <--> GW
    GW -- "Verified UID Unix Socket" --> BrokerA
    GW -- "Verified UID Unix Socket" --> BrokerB
    GW -. "Read-only Health & Logs" .-> Staging
    BrokerA <--> MuxA
    MuxA --> RunA
    RunA --> BoxA
    GW -. "Preview Reverse Proxy" .-> BoxA
```

---

## 5. Functional Requirements

### 5.1 Remote Agents, Session Persistence & State Management

| ID | Requirement | Priority | Acceptance Criteria |
| :--- | :--- | :---: | :--- |
| **FR-1.1** | **Two-Tier Daemon Architecture (`dfd` + `dfd-user`)** | P0 | Shared `dfd` gateway authenticates Tailscale identity via local `tailscaled` WhoIs and routes session RPCs exclusively to the matching engineer's `dfd-user` Unix socket (running under `systemd --user` with `loginctl enable-linger`). |
| **FR-1.2** | **Pluggable Multiplexer (`herdr-core` + `tmux`)** | P0 | `dfd-user` implements a `SessionBackend` interface with `herdr-core` (OpenRPC, primary for AI agents) and `tmux` (secondary for long-lived service logs, ops shells, and fallback). |
| **FR-1.3** | **Normalized Semantic State Machine** | P0 | Every session emits live states: `queued`, `starting`, `working`, `blocked_approval`, `blocked_input`, `failing_over`, `rate_limited_all`, `idle`, `completed`, `failed`, `paused`. |
| **FR-1.4** | **Durable SQLite (WAL) Event Store & Crash Recovery** | P0 | Append-only event stream + materialized state tables track runs, worktrees, allocated ports, harness resume IDs, approvals, failovers, and Compose stacks. WebSockets support reconnect replay via `since_event_id`. On reboot/restart, `dfd-user` reconciles live sockets and exposes resumable sessions. |
| **FR-1.5** | **Worktree, Sibling Repo & Compose Isolation** | P0 | Tasks read `.darkfactory/pipeline.yaml` to create isolated Git worktrees (plus optional linked sibling repo worktrees), allocate a deterministic port range, write ephemeral `.env.darkfactory`, launch an isolated Rootless Compose project (`COMPOSE_PROJECT_NAME=df-<user>-<id>`), and publish a Tailscale preview route. |
| **FR-1.6** | **Safe Cleanup & Squash Workflow** | P0 | Before PR creation, darkfactory offers 1-tap squashing of `wip(df)` checkpoint commits into clean feature commits. Worktree teardown halts the Compose stack and verifies no unpushed commits before removal (unless forced). |

### 5.2 Multi-Model Meta-Harness & Automatic Failover (Claude Pro Max + Gemini Ultra)

| ID | Requirement | Priority | Acceptance Criteria |
| :--- | :--- | :---: | :--- |
| **FR-2.1** | **ToS-Compliant Native Runners (Phase 1)** | P0 | `AgentAdapter` wraps official **`claude`** (Claude Pro Max OAuth in `~eng-<user>/.claude`) and official **`agy`** (Google AI Ultra in `~eng-<user>/.gemini`). Never spoofs or shares OAuth tokens across users or unofficial proxies. *(API-backed OpenCode/Pi added in Phase 2.)* |
| **FR-2.2** | **Unattended Auto-Failover + 1-Tap Manual Switch** | P0 | Detects rolling cap / 429 rate-limit signals from either runner; automatically triggers failover from Claude Max -> Gemini Ultra (or vice versa) without waiting for human input, and also supports 1-tap manual switching from PWA/CLI. |
| **FR-2.3** | **WIP Checkpoint & Deterministic Local Handoff** | P0 | On switch/failover: (1) gracefully stop active child processes in the worktree, (2) create a `wip(df): checkpoint [from->to]` commit preserving any dirty edits safely, (3) build `.darkfactory/state/<run-id>/handoff.md` locally from task spec + `git diff` + last test output + trimmed local JSONL transcript (zero dependency on calling the rate-limited model), (4) park outgoing session with its native resume ID, (5) launch target runner in the same worktree seeded with the handoff bundle. |
| **FR-2.4** | **Failover Circuit Breaker & Alerting** | P0 | Enforces max 2 automatic failovers per hour per session. If both subscriptions are rate-limited, parks session in `rate_limited_all` (no ping-pong loop) and sends a redacted push notification. Every switch emits an audit event and non-intrusive status notice. |
| **FR-2.5** | **Stage Presets & Portable Repo Rules** | P1 | `.darkfactory/pipeline.yaml` can set preferred models per stage (e.g., `plan: gemini-ultra`, `implement: claude-max`), while canonical repo rules (`AGENTS.md` / `.darkfactory/rules/`) and MCP definitions stay synced across both harnesses. |

### 5.3 Remote Engineer Access & Defense-in-Depth Security

| ID | Requirement | Priority | Acceptance Criteria |
| :--- | :--- | :---: | :--- |
| **FR-3.1** | **Zero Public Ingress & Hardened Host** | P0 | Ansible/Terraform provisions Ubuntu 24.04 LTS with `ufw default deny incoming` (zero public ports, including port 22), per-engineer UIDs with `0700` homes, `loginctl enable-linger`, Rootless Docker/Podman, and `bwrap`. |
| **FR-3.2** | **Tailscale SSH + Check Mode + `tsrecorder`** | P0 | Human SSH runs strictly over Tailscale SSH with IdP-backed Grants, `action: "check"` (`12h` MFA cadence), and `tsrecorder` with `enforceRecorder: true`. Static `authorized_keys` and SSH `ForwardAgent` are disabled. |
| **FR-3.3** | **Bubblewrap (`bwrap`) + Rootless Container Isolation** | P0 | Agent shell commands execute inside `bwrap` with only the active worktree(s) bind-mounted read-write, system toolchains read-only, isolated `/tmp`, and zero access to `~/.claude`, `~/.gemini`, or other engineers' paths. Container builds run strictly against the user's Rootless Docker/Podman daemon. |
| **FR-3.4** | **GitHub App Branch-Scoped Git Auth** | P0 | `dfd` holds the darkfactory GitHub App private key (root/service-readable only) and mints short-lived (1h) installation tokens scoped to authorized repos for `dfd-user`'s git credential helper. Direct push to protected `main` and unapproved PR merges are blocked at both GitHub and harness hook levels. |
| **FR-3.5** | **Strict Owner RBAC + Opt-In Read-Only Share** | P0 | `dfd` verifies `Tailscale-User-Login` via local `tailscaled` WhoIs on every HTTP/WS call. Engineers can only mutate/attach to their own UID's sessions. Optional expiring read-only share links expose semantic timelines/diffs (never raw write PTY or env secrets) to teammates on the same tailnet. |
| **FR-3.6** | **Mandatory Approval Gates & Secret Separation** | P0 | Agents only see ephemeral dev/test env vars—never staging/prod secrets. Harness hooks (`PreToolUse` / `bwrap` policy wrapper) pause destructive shell commands, PR merges, and staging/prod deploys into `blocked_approval` requiring explicit human approval. |

### 5.4 Clean UX, Full-Lifecycle Phone Access & Live Service Status

| ID | Requirement | Priority | Acceptance Criteria |
| :--- | :--- | :---: | :--- |
| **FR-4.1** | **Full-Lifecycle Mobile-First PWA (`tailscale serve`)** | P0 | Embedded in `dfd` and served over `https://<host>.<tailnet>.ts.net`. Works natively on iOS/Android (Add to Home Screen) and desktop: launch new tasks, browse repos/worktrees, triage approvals, inspect diffs, switch models, and monitor Compose services without touching SSH. |
| **FR-4.2** | **Attention-First Triage Inbox** | P0 | Home screen surfaces items needing action first (`blocked_approval`, `blocked_input`, `rate_limited_all`, `service_degraded`) with 1-tap **Approve / Deny / Reply / Switch Model** and exact command or diff previews. |
| **FR-4.3** | **Semantic Timeline + 1-Tap Live PTY Drawer** | P0 | Session detail defaults to a readable mobile-native timeline (steps, tool calls, collapsible file diffs, failover badges, test results) with a 1-tap toggle to live raw PTY (`xterm.js` over WebSocket) + thumb toolbar (`Esc`, `Ctrl+C`, `Tab`, `↑`, `↓`, `Enter`). |
| **FR-4.4** | **Connected Compose Services & Live Previews Tab** | P0 | Shows all worktree preview Compose stacks and shared host staging Compose services: live health badge (`healthy`, `starting`, `degraded`, `stopped`), deployed branch/SHA, CPU/RAM indicators, 1-tap link to open the live preview URL over Tailscale, streaming log viewer, and approval-gated Restart/Rebuild controls. |
| **FR-4.5** | **Redacted Native PWA Web Push (VAPID) + Slack** | P0 | Delivers low-latency (<3s) push alerts on iOS 16.4+/Android/Desktop via VAPID Web Push with strictly redacted payloads (e.g., `"Approval needed · billing-api#42"`—zero code, diffs, or secrets sent via APNs/FCM). Tapping opens the exact card over Tailscale. Optional Slack webhook forwards redacted alerts to a team channel. |
| **FR-4.6** | **Power-User Escape Hatches** | P1 | Engineers can attach directly to the same `herdr-core` / `tmux` sessions via **Herdr Mobile** or **Blink Shell / Termius + Mosh over Tailscale** with live state reflected in the PWA. |

### 5.5 Shared AI-Native Task Management & Conflict-Free Agent Coordination

| ID | Requirement | Priority | Acceptance Criteria |
| :--- | :--- | :---: | :--- |
| **FR-5.1** | **Host-Resident Shared Task Store & Workflow Labels** | P0 | Shared SQLite WAL task registry in `dfd` accessible across all engineer sessions and visible in the PWA **Tasks / Board** tab and `df task` CLI. Every task tracks canonical workflow states and auto-maintained system labels (`planned`, `picked-up`, `in-progress`, `blocked`, `in-review`, `done`, `stale-claim`, `scope-drift`) plus runner badges (`runner:claude-max` / `runner:gemini-ultra`) and custom team labels (e.g. `p0`, `backend`, `needs-human`). |
| **FR-5.2** | **Atomic Cross-Session Claiming & Dependency DAG** | P0 | Claiming a task executes inside an atomic SQLite `BEGIN IMMEDIATE` transaction. A task can only be claimed if it is `planned` (unclaimed) and all `depends_on` tasks have completed. Double-claims across concurrent agents or different engineers fail deterministically with a structured conflict payload. |
| **FR-5.3** | **Optional File/Module Scope Locking & Drift Detection** | P0 | Tasks may declare repo-scoped path globs (`scope_paths`, e.g., `org/billing-api:internal/payments/**`). Claiming acquires active scope locks across all users on the host; any overlapping claim is rejected with the conflicting task ID, owner, and locked glob. `dfd-user` checks `git diff --name-only` on heartbeats/pre-PR and flags `scope-drift` if an agent edits files currently locked by another active task. |
| **FR-5.4** | **Built-In Authenticated MCP Server for Agents** | P0 | Every spawned `claude` and `agy` session is automatically wired to the local `darkfactory-tasks` MCP server (`tasks_list_ready`, `tasks_claim`, `tasks_heartbeat`, `tasks_transition`, `tasks_create_subtask`, `tasks_release`). `dfd-user` stamps the kernel-verified UID and `run_id` on every call so agents cannot spoof identity or release/mutate another session's task lease. |
| **FR-5.5** | **Approval-Safe TTL Leases & Failover Continuity** | P0 | Active runs renew task leases automatically via `dfd-user` heartbeats (15m TTL). Leases are bound to `run_id`—so automatic Claude Max <-> Gemini Ultra failovers preserve ownership and locks seamlessly without dropping the task. When a run enters `blocked_approval`, `blocked_input`, or `rate_limited_all`, the lease enters **approval hold** (TTL paused) so no other agent steals work awaiting human review. Only explicit release or a dead/unreconciled session triggers `stale-claim` alerting and cleanup. |
| **FR-5.6** | **Mobile & Desktop Task Board with 1-Tap Agent Launch** | P0 | The PWA includes a **Tasks** tab (Board & compact mobile List views) filterable by status, repo, owner, and label, showing active lock chips, dependency links, linked `run_id`/branch/preview URL, and a 1-tap **Spawn Agent** button to pick up any `planned` task directly from a phone. |

---

## 6. Non-Functional Requirements

- **Reliability & Recovery:** Zero session loss on client drop; WebSocket auto-reconnect replays missed events from SQLite (`since_event_id`); target daemon availability >99.9%.
- **Latency:** Mobile PWA load <1.5s over 4G + Tailscale; state change to Web Push delivery <3s; Compose health probe refresh <=5s.
- **Scale Targets:**
  - *Phase 1 (Single Host):* 1–8 engineers, up to 25 concurrent agent worktrees and 20+ Rootless Compose preview stacks (recommended host: 16–32 vCPU, 64–128 GB RAM, 1 TB NVMe).
  - *Phase 3 (Multi-Host Fleet):* Single `dfd` control plane federating `dfd-user` workers across Tailscale-tagged hosts (`tag:darkfactory-worker`).
- **Auditability:** Immutable JSONL + SQLite audit records of all approvals, denials, model switches/failovers, GitHub App token mints, and staging restarts (>=90-day retention), alongside `tsrecorder` `.cast` SSH archives.

---

## 7. Phased Delivery Roadmap

### Phase 1 — Hardened Single-Host MVP (Weeks 1–4)
- **Infra:** Ansible/Terraform provisioning for Ubuntu 24.04 host (Tailscale SSH + Grants + Check Mode + `tsrecorder`, per-engineer UIDs, Rootless Docker/Podman, `bwrap`, `herdr-core`, `tmux`).
- **Core Daemon (`dfd` + `dfd-user` + `df` CLI in Go):** Tailscale WhoIs auth + strict UID socket routing, SQLite WAL event store, **AI-Native Task & Scope-Lock Engine + MCP server**, `herdr-core` OpenRPC client + `tmux` adapter, worktree + port allocator + `.darkfactory/pipeline.yaml` parser, GitHub App 1h token minter.
- **Meta-Harness:** `claude` + `agy` adapters, `bwrap` execution wrapper, WIP checkpoint + deterministic local handoff + automatic rate-limit failover with circuit breaker (preserving task leases across failovers).
- **UX & Services:** Embedded Mobile-First PWA (**Tasks Board**, Task Launcher, Triage Inbox, Semantic Timeline + `xterm.js` drawer, Rootless Compose Services & Preview URLs tab, Opt-in Read-Only Share) + redacted VAPID Web Push + optional Slack webhook.

### Phase 2 — CI/CD Bridges, API Runners & Advanced Workflows (Weeks 5–8)
- Optional Track B API-backed runner (**OpenCode / Pi** via Anthropic/Vertex API keys) for unattended CI/overnight team jobs.
- GitHub Actions webhook ingestion & PR check correlation inside the Services/Pipelines tab.
- Quota telemetry & burn-rate visibility across Claude Pro Max & Gemini Ultra sessions.
- Multi-stage automated pipeline runner (`plan -> implement -> test -> security-review -> preview -> verify`).

### Phase 3 — Multi-Host Fleet & External Runtime Connectors (Weeks 9+)
- Multi-host worker federation over Tailscale (routing new worktrees to least-loaded compute nodes).
- Connectors for Kubernetes / Cloud Run / Fly.io staging & production service visibility.
- Optional Temporal/Restate durable workflow upgrade + PostgreSQL control plane for large engineering orgs.
