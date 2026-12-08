# darkfactory — Tool Selection & Architecture Decision Matrix

- **Status:** Aligned v0.3 (Includes AI-Native Host Task & Lease Engine)
- **Companion Documents:** [PRD.md](./PRD.md) · [ARCHITECTURE.md](./ARCHITECTURE.md)
- **Objective:** Lock in battle-tested, composable, open-standard tools across every layer of darkfactory—delivering defense-in-depth multi-engineer security, native zero-friction phone UX, and ToS-compliant orchestration of **Claude Pro Max** and **Google AI Ultra**.

---

## Executive Stack Summary (Locked Phase 1 Bill of Materials)

| Layer | Locked Phase 1 Selection | Companion / Fallback | Upgrade Path (Phase 2–3) |
| :--- | :--- | :--- | :--- |
| **Provisioning & Hardening** | **Ansible + Terraform** (Ubuntu 24.04 LTS, `ufw` zero public ports, per-engineer UIDs, `systemd --user` linger) | Cloud-init bootstrap | Multi-node worker fleet provisioning |
| **Network & Auth** | **Tailscale** (WireGuard Mesh + Tailscale SSH + Grants + 12h Check Mode MFA + `tsrecorder` enforced + `tailscale serve` WhoIs) | **Mosh** over Tailscale UDP (flaky cellular SSH) | Multi-region Tailscale tagged compute workers |
| **Git & Secret Auth** | **Dedicated darkfactory GitHub App** (1h short-lived, branch-scoped installation tokens via `dfd` git credential helper; zero `ForwardAgent`) | GitHub branch protection rules on `main` | Short-lived secret manager injection for approved deploys |
| **Sandbox & Container Runtime** | **Per-engineer UID (`0700`)** + **Bubblewrap (`bwrap`)** command sandbox + **Rootless Docker / Podman** (zero host `docker.sock`) | Per-worktree deterministic Port & `COMPOSE_PROJECT_NAME` allocator | Firecracker / Kata microVMs for untrusted multi-tenant workloads |
| **Session Runtime** | **`herdr-core`** (Rust headless daemon, OpenRPC socket, semantic states, native Git worktrees) | **`tmux`** adapter (long-lived service logs, ops shells, fallback) | `herdr` multi-machine federation |
| **Multi-Model Meta-Harness** | **Go `dfd-user` Meta-Harness** orchestrating native **`claude` CLI** (Claude Pro Max) + **`agy` CLI** (Google AI Ultra) with **auto-failover** (WIP Git checkpoint + deterministic handoff + circuit breaker) | 1-tap manual switch in PWA / `df switch` | Phase 2: API-backed **OpenCode / Pi** runner for unattended CI |
| **Control Plane & CLI** | **Go single static binary** (`dfd` gateway + `dfd-user` per-UID broker + `df` CLI) with native `tailscale.com` localapi/WhoIs + **SQLite (WAL)** event log | JSONL immutable audit trail | PostgreSQL + Temporal / Restate for multi-host durable DAGs |
| **Mobile & Desktop UX** | **Embedded React + TypeScript + Tailwind + `xterm.js` Mobile-First PWA** (`embed.FS` inside `dfd`, served over `tailscale serve`) | **Herdr Mobile** (iOS/Android) & **Blink/Termius + Mosh** | Multi-host fleet switcher |
| **Push Notifications** | **Native PWA Web Push (VAPID)** with strictly **redacted payloads** (zero code/secrets leave Tailscale; zero extra apps on iOS/Android) | Optional **Slack Webhook** (redacted alerts + deep links) | PagerDuty / Linear integrations |
| **Connected Services (Phase 1)** | **Rootless Docker Compose** per-worktree preview stacks + host staging Compose services (auto-discovered health, Tailscale preview proxy, streaming logs) | `.darkfactory/pipeline.yaml` (single + linked sibling repos) | Phase 2: GitHub Actions; Phase 3: K8s / Cloud Run / Fly.io |
| **AI-Native Task & Lease Engine** | **Built into `dfd`** (shared SQLite WAL atomic claims + built-in MCP server + `df task` CLI + PWA Board tab + file/module scope locks + DAG + auto-labels + approval-safe leases) | Optional `.darkfactory/tasks.jsonl` export | Phase 2: Optional GitHub Issues / Linear bi-directional sync |

---

## Layer 1: Remote Access, Networking & SSH Security

### Comparison Matrix

| Option | Zero Public Ports | Identity-Based SSH (No Key Sprawl) | Step-Up MFA & Recording | Mobile Web HTTPS + Auth | Operational Overhead |
| :--- | :---: | :---: | :---: | :---: | :---: |
| **Tailscale (SSH + Grants + Serve + `tsrecorder`)** | Yes | Yes (IdP/SSO) | Yes (`check` 12h + `.cast` enforced) | Yes (`tailscale serve` + `Tailscale-User-Login` WhoIs) | **Low** |
| **Raw WireGuard + OpenSSH + Caddy** | Yes | No (manual keys/CA) | Manual (PAM/OATH + tlog) | Manual OIDC proxy | High |
| **Teleport** | Optional | Yes | Yes | Yes | Medium–High |
| **Cloudflare Tunnel + Access** | Yes | Partial | Yes | Yes | Medium (extra friction for SSH/Mosh) |

### Decision: **Tailscale Stack (Locked)**
- Zero public inbound ports (`ufw default deny incoming`).
- **Tailscale SSH** replaces static `authorized_keys`, enforcing IdP-backed Grants, **12h Check Mode MFA**, and **`tsrecorder` (`enforceRecorder: true`)** so unrecorded SSH access fails closed.
- **`tailscale serve`** exposes the embedded darkfactory PWA privately over `.ts.net` HTTPS; `dfd` verifies the caller via the local `tailscaled` WhoIs API on every request and WebSocket upgrade.

#### Reference Tailscale Policy (Grants + Check Mode + Enforced `tsrecorder`)
```json
{
  "grants": [
    {
      "src": ["group:engineers"],
      "dst": ["tag:darkfactory-host"],
      "ip": ["tcp:22", "tcp:443", "udp:60000-61000"]
    }
  ],
  "ssh": [
    {
      "action": "check",
      "src": ["group:engineers"],
      "dst": ["tag:darkfactory-host"],
      "users": ["autogroup:nonroot"],
      "checkPeriod": "12h",
      "recorder": ["tag:tsrecorder"],
      "enforceRecorder": true
    }
  ]
}
```

---

## Layer 2: Execution Sandboxing, Container Runtime & Git Auth

### Why Two Classic Shared-Host Traps Are Explicitly Blocked

1. **No Host `docker.sock` Exposure:** Granting an engineer or agent access to `/var/run/docker.sock` on a shared Linux host is equivalent to root privilege escalation. **Fix:** Every engineer runs **Rootless Docker (or Rootless Podman)** scoped to their own UID, plus **`bwrap` (Bubblewrap)** around agent tool commands so only the active worktree(s) are mounted read-write—preventing accidental or prompt-injected reads of `~/.claude`, `~/.gemini`, or other host paths.
2. **No SSH `ForwardAgent` for Background Agents:** `ForwardAgent` dies the moment a laptop SSH connection drops (breaking overnight and phone-launched agent runs) and exposes personal laptop keys (potentially including `main`/prod access). **Fix:** Provision a dedicated **darkfactory GitHub App** installed on approved repos. `dfd` mints short-lived (1h), branch-scoped installation tokens on demand for `dfd-user`'s git credential helper, working 24/7 while GitHub branch protection and harness hooks block direct pushes to `main`.

### Isolation Comparison Matrix

| Isolation Approach | Spin-up Latency | Closes `docker.sock` Escalation | Protects `~/.claude` / `~/.gemini` from Agent Shell | Works with Native `claude`/`agy` CLIs | Selected |
| :--- | :---: | :---: | :---: | :---: | :---: |
| **Per-UID (`0700`) + `bwrap` + Rootless Docker/Podman** | <100ms (`bwrap`) | **Yes** | **Yes** (omitted from bwrap mount namespace) | **Yes** | **Locked (Phase 1)** |
| Per-UID + Git worktrees only | <10ms | No (if using host Docker) | No | Yes | Rejected (insufficient blast-radius isolation) |
| Full Devcontainer per worktree | 5–15s | Yes | Yes | Extra OAuth mount friction | Deferred (optional per-repo profile) |
| Firecracker / Kata MicroVM | 1–5s | Yes | Yes | Heavier host management | Phase 3 (untrusted fleet workloads) |

---

## Layer 3: Agent Multiplexing & Two-Tier Session Architecture

### Comparison Matrix

| Option | Headless Persistence | Semantic Agent States | Native Worktrees | Programmatic API | Selected Role |
| :--- | :---: | :---: | :---: | :---: | :--- |
| **`herdr-core`** | **Yes (Rust daemon)** | **Yes (`working/blocked/idle/done`)** | **Yes (`worktree.create/open`)** | **OpenRPC socket + live events** | **Primary AI Agent Runtime** |
| **`tmux`** | **Yes (C daemon)** | Manual | Manual | CLI / control mode | **Secondary Adapter** (dev logs, ops shells, fallback) |
| **`zellij`** | Yes | No | Manual | WASM plugins | Not selected |
| **Superset / Paradev** | Desktop-oriented | Yes | Yes | App-oriented | Not selected for headless server |

### Decision: **Per-UID `dfd-user` Broker Over `herdr-core` (Primary) + `tmux` (Secondary)**
- Each engineer has their own `systemd --user` (`loginctl enable-linger`) stack running `herdr-core`, `tmux`, Rootless Docker, and `dfd-user` listening on `/run/user/<uid>/darkfactory/broker.sock`.
- The shared `dfd` gateway authenticates Tailscale WhoIs -> maps the caller's email/login to their Linux UID -> proxies session calls *strictly* to that UID's socket (unless serving an explicitly minted, expiring read-only share token).

---

## Layer 4: Multi-Model Meta-Harness & Automatic Failover

### 2026 Provider Policy & Auth Compliance

| Subscription | Compliant CLI | OAuth Credential Boundary | Phase 1 Role |
| :--- | :--- | :--- | :--- |
| **Claude Pro Max** | Official **`claude`** (Claude Code CLI) | Per-engineer `~eng-<user>/.claude` (`0700`), logged in manually once; never proxied through third-party harnesses | Primary native Claude runner |
| **Google AI Ultra** | Official **`agy`** (Antigravity CLI) | Per-engineer `~eng-<user>/.gemini` (`0700`), logged in manually once *(note: consumer OAuth on legacy `gemini-cli` was deprecated June 2026)* | Primary native Gemini runner |
| **API Keys (Anthropic / Vertex)** | **OpenCode / Pi** | Team CI/service secrets | Deferred to **Phase 2** for unattended CI pipelines |

### Automatic Unattended Failover Mechanics (Zero Ping-Pong, Zero Lost Context)
When a running model hits a rolling quota cap or 429 rate limit, **you cannot ask the rate-limited model to summarize its own session**. darkfactory solves this deterministically:
1. **Clean Stop:** `dfd-user` signals the active runner and reaps any active child commands inside the worktree's `bwrap` cgroup/process group.
2. **Reversible WIP Checkpoint:** If the worktree has dirty edits, `dfd-user` creates a temporary commit `wip(df): checkpoint [<from>-><to>] <timestamp>` (tagged for clean 1-tap squashing before PR).
3. **Deterministic Local Handoff:** `dfd-user` builds `.darkfactory/state/<run-id>/handoff.md` purely locally from:
   - Original task prompt & `.darkfactory/pipeline.yaml` stage context
   - `git log` (branch commits) + `git diff --stat` + targeted diff excerpt
   - Last failing/passing test output + recent tool calls & assistant turns parsed from the local JSONL transcript
4. **Circuit Breaker:** Checks failover count (`<= 2` automatic switches per session per rolling hour). If both subscriptions are rate-limited, parks session in `rate_limited_all` and sends a redacted Web Push alert.
5. **Resume on Alternate Runner:** Parks the outgoing session (saving its `--resume` ID) and boots the alternate runner (`agy` <-> `claude`) in the **exact same Git worktree** with the handoff bundle injected.

---

## Layer 5: Mobile UX, Native Web Push & Connected Compose Services

### Why Native PWA Web Push (VAPID) Beat `ntfy` & Pushover

| Option | Extra App Required? | Works Reliably on iOS with Tailscale-Only Host? | Zero Code/Secrets Sent Outside Tailscale? | Selected |
| :--- | :---: | :---: | :---: | :---: |
| **Native PWA Web Push (VAPID) — Redacted Payloads** | **No** (Add to Home Screen once) | **Yes** (APNs wakes installed PWA -> tap opens `.ts.net` URL over Tailscale) | **Yes** (payload is strictly `"Approval needed · repo#id"`, never diffs/commands) | **Locked (Phase 1)** |
| Self-hosted `ntfy` over Tailscale | Yes (`ntfy` app) | Requires public `ntfy.sh` poll-wakeup bridge for iOS | Yes (if using poll-wakeup) | Optional power-user add-on |
| Pushover | Yes (paid per platform) | Yes | Yes (if redacted) | Optional |
| **Slack Webhook** | Uses existing team Slack | Yes | Yes (redacted summary + `.ts.net` deep link) | **Locked Optional Companion** |

### Why Go Single Binary + Embedded React PWA Beat Alternatives

| Option | Tailscale WhoIs / `tsnet` Fit | Deployment Footprint on Shared Host | Concurrency (PTY WS + OpenRPC + Health Probes) | Selected |
| :--- | :---: | :---: | :---: | :---: |
| **Go (`dfd` + `dfd-user` + `df`) + Embedded React/TS/Tailwind/`xterm.js` PWA** | **First-class** (Tailscale itself is written in Go; native `localapi` client) | **1 static binary** deployed via Ansible | Excellent (goroutines, low RAM per connection) | **Locked** |
| Rust + React PWA | Manual HTTP over Unix socket | 1 static binary | Excellent (higher iteration friction for rapid v1 control plane) | Runner-up |
| TypeScript / Bun | Manual HTTP over Unix socket | Runtime + `node_modules` | Good | Runner-up |
| Python (FastAPI) | Manual HTTP over Unix socket | Venv/runtime per service | Moderate for high-concurrency PTY streams | Not selected |

---

## Layer 6: Shared AI-Native Task Management & Conflict-Free Coordination

### Comparison Matrix

| Option | Atomic Cross-User Claiming (Zero Races) | File/Module Scope Locks | Native MCP Server for Agents | Approval-Safe TTL Leases | Extra Infra Overhead | Selected |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| **Built into `dfd` (SQLite WAL + MCP + PWA Board)** | **Yes (`BEGIN IMMEDIATE`)** | **Yes (repo/glob overlap check + `scope-drift` warnings)** | **Yes (`df mcp-tasks` with kernel-verified UID/`run_id`)** | **Yes (paused TTL during `blocked_approval`)** | **Zero** (reuses `state.db` + Tailscale WhoIs) | **Locked (Phase 1)** |
| **Beads (`bd`) / Git-JSONL Only** | No (branch merge races across concurrent worktrees) | Manual | Partial / CLI-first | No | Low (but cross-branch JSONL merge conflicts) | Rejected as live lock store (good inspiration for DAG & handoff design) |
| **Self-Hosted Plane / Vikunja / Kanboard** | Eventual (human UI-oriented) | No | Requires custom adapter | No | Medium–High (extra Postgres/Redis/containers + separate auth) | Rejected for MVP |
| **GitHub Issues / Linear SaaS** | Rate-limited / eventual | No | External MCP | No | External SaaS latency & API caps | Deferred to Phase 2 as optional sync target |

### Decision: **Built-In `dfd` AI-Native Task & Scope-Lock Engine (Locked)**
- **Shared Host Truth, Isolated Execution:** While each engineer's agent execution stays isolated in `dfd-user` / `bwrap`, task state and scope locks live in `dfd`'s shared SQLite WAL database—giving instant host-wide visibility and conflict prevention across every engineer and every active agent session.
- **Zero-Spoof Agent MCP Bridge:** Agents (`claude` and `agy`) invoke the local `darkfactory-tasks` MCP server (`df mcp-tasks`), which proxies through `dfd-user` so the kernel-verified UID and `run_id` are stamped outside the agent's control.
- **Workflow Progression Labels:** Tasks move cleanly across `planned` -> `picked-up` -> `in-progress` -> `blocked` -> `in-review` -> `done`, automatically maintaining system labels (`runner:claude-max`, `runner:gemini-ultra`, `stale-claim`, `scope-drift`, `needs-human`) alongside custom labels.

---

## Reference Host Spec & Filesystem Layout (Phase 1)

### Recommended Starting Host (1–8 Engineers)
- **Hardware:** Dedicated Linux bare-metal or VM (e.g., Hetzner AX52 / CCX43 or GCP `c3-standard-16`) — **16–32 vCPU, 64–128 GB RAM, 1 TB NVMe SSD**, Ubuntu 24.04 LTS.
- **Installed Base Packages (Ansible):** `tailscale`, `mosh`, `bubblewrap`, `uidmap` + Rootless Docker (or Podman + `podman-compose`), `git`, `herdr-core`, `tmux`, `dfd` / `df` binary, `claude`, `agy`.

### Filesystem & Socket Security Layout
```text
/etc/darkfactory/
  config.yaml                     # Root-owned (0640 root:dfd): Tailscale user->UID map, staging services, GitHub App config
  github-app.pem                  # Strictly 0600 dfd:dfd (never readable by engineer UIDs or agents!)
  vapid-keys.json                 # Strictly 0600 dfd:dfd (Web Push VAPID keypair)

/var/lib/darkfactory/
  state.db                        # SQLite (WAL): runs, events, approvals, port allocations, push subscriptions
  audit.jsonl                     # Immutable append-only audit log (approvals, failovers, token mints, restarts)

/run/user/<eng-uid>/darkfactory/
  broker.sock                     # Per-engineer dfd-user Unix socket (0660 eng-<user>:dfd-gateway)
  herdr.sock                      # Per-engineer herdr-core OpenRPC socket (0600 eng-<user>)
  docker.sock                     # Per-engineer Rootless Docker/Podman socket (0600 eng-<user>)

/home/eng-<user>/                 # Mode 0700 (strictly isolated per engineer)
  .claude/                        # Personal Claude Pro Max OAuth (never bind-mounted inside bwrap!)
  .gemini/                        # Personal Google AI Ultra / agy OAuth (never bind-mounted inside bwrap!)
  repos/<repo>.git/               # Bare/primary git clones
  worktrees/<repo>/<task-id>/     # Active isolated worktrees (+ .darkfactory/state/<run-id>/handoff.md)
```
