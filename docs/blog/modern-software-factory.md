---
title: "Building the Modern Software Factory"
subtitle: "How we run continuous, zero-trust multi-model coding agents across isolated worktrees—and supervise them from a phone."
category: "Engineering"
status: "Draft — Ready for Exotherm Labs Landing Page"
security_audit: "Verified free of internal project IDs, hostnames, dataset/table names, personal emails, and credentials."
---

# Building the Modern Software Factory

Most teams still run AI coding agents the same way developers ran compilers in 2005: interactively on a single laptop, one terminal tab at a time, inside a single Git checkout.

The moment you close your laptop lid, long-running refactors die. The moment you launch four agents in parallel on the same repository, they overwrite each other's files, collide on local ports, and deadlock on dirty Git state. And the moment an agent pauses for a migration approval while you step away from your desk, throughput drops to zero.

At Exotherm Labs, building multiple vertical software products with a small, high-density engineering team required rethinking the development loop from first principles. We needed a **modern software factory**—a continuous, remote, zero-trust platform where parallel coding agents build, verify, and preview services around the clock while engineers supervise and steer them effortlessly from a desktop or a phone.

Here is the technical architecture behind that system, and the failure modes we engineered out along the way.

---

## 1. Decouple Compute from the Laptop, Never Expose a Public Port

The first shift is moving agent execution off individual laptops onto dedicated, hardened remote Linux hosts—while treating network security as a non-negotiable invariant rather than an afterthought.

Our remote factory hosts expose **zero public inbound ports**—not even public port 22. Every connection between an engineer's workstation, phone, and remote host traverses a private WireGuard mesh via **Tailscale**:

- **Identity-first SSH:** Static `authorized_keys` files are eliminated. Engineers connect through Tailscale SSH governed by least-privilege Grants tied to our identity provider, with periodic step-up MFA re-authentication (Check Mode) and mandatory session recording (`tsrecorder` configured to fail closed).
- **Private Control Plane:** Rather than exposing a web UI to the public internet behind password forms, our control plane is served exclusively inside the private tailnet over automatic `.ts.net` TLS (`tailscale serve`), verifying caller identity directly against the local Tailscale daemon on every request and WebSocket upgrade.

When an engineer leaves or a laptop is lost, revoking identity in one place cuts off both terminal and control-plane access instantaneously.

---

## 2. Two-Tier Isolation: Shared Visibility, Strict Per-Engineer Boundaries

Running autonomous shell commands on a shared remote host surfaces two classic security traps that catch teams off guard:

1. **The `docker.sock` Trap:** Granting a user or agent access to a shared host Docker socket is effectively equivalent to granting root access on Linux.
2. **The Credential Exposure Trap:** Coding agents need to invoke language toolchains and test suites, but a prompt-injected shell command must never be able to read an engineer's personal model credentials or another engineer's workspace.

Our architecture separates the control plane into two tiers:

- **Shared Gateway (`dfd`):** A single static Go binary handles Tailscale identity verification, shared team visibility (the task queue, service health, and audit log), and routes all session commands strictly to the matching engineer's isolated Unix domain socket.
- **Per-Engineer Broker (`dfd-user`):** Each engineer runs under an unprivileged Linux UID with a strict `0700` home directory and `systemd --user` persistence (`loginctl enable-linger`). Every tool command executed by an agent runs inside a **Bubblewrap (`bwrap`)** mount and PID namespace—bind-mounting *only* the active Git worktree read-write while keeping personal OAuth directories and host configs completely invisible. Container builds and preview environments execute exclusively against **Rootless Docker/Podman** scoped to that engineer's UID.

And for Git authentication, we deliberately avoid SSH `ForwardAgent`. Forwarding a laptop's SSH agent both breaks detached overnight/phone runs the moment the laptop sleeps *and* risks exposing broad personal keys to the remote host. Instead, the gateway mints short-lived (1-hour), repository- and branch-scoped GitHub App installation tokens on demand—refusing direct pushes to protected branches while keeping detached runs pushing feature branches 24/7.

---

## 3. Persistent Agent Multiplexing & Deterministic Isolation

Plain `tmux` keeps processes alive across disconnects, but it has no semantic awareness of whether an AI agent is actively thinking, finished, or blocked waiting for a confirmation prompt.

We combine **`herdr-core`**—a Rust headless terminal multiplexer built specifically for coding agents with a structured OpenRPC event socket and native Git worktree support—as our primary agent runtime, paired with a **`tmux` adapter** for long-lived service logs and fallback shells.

Every agent run receives:
- An isolated Git worktree and dedicated feature branch (with optional linked sibling worktrees for cross-service features).
- A deterministic, collision-free 10-port allocation block (`DF_PORT_0..9`) and unique Rootless Compose project name so ten parallel worktrees of the same service can run live preview stacks simultaneously.
- An authenticated reverse-proxy preview route (`/preview/<run_id>/`) so engineers can open and test a running feature branch directly in their phone browser before approving a pull request.

---

## 4. Multi-Model Continuity Without Violating Subscription Boundaries

High-throughput agentic engineering quickly runs into rolling rate limits—and different frontier models have complementary strengths across deep refactoring, long-context architectural reasoning, and cross-vendor code review.

Crucially, we chose **100% compliant orchestration** of official first-party harnesses (such as Claude Code and Antigravity CLI) rather than routing consumer subscription credentials through unauthorized proxies.

To make mid-task model switching and **automatic unattended rate-limit failover** seamless across separate first-party CLIs, we designed a deterministic handoff protocol that avoids a subtle failure mode: *when a model hits a rate limit, you cannot ask that rate-limited model to summarize its own context.*

When a rolling limit triggers (or an engineer taps **Switch Model**):
1. A rolling hourly **circuit breaker** ensures dual exhaustion never creates an infinite ping-pong loop—pausing cleanly and alerting the engineer instead.
2. Active child processes inside the sandbox are reaped cleanly.
3. Any dirty edits are safely preserved in a reversible `wip(df)` Git checkpoint commit (squashed cleanly into a single feature commit before merge).
4. A **deterministic local handoff bundle** is assembled directly on disk from the original task spec, branch commits, `git diff --stat`, recent test results, and trimmed local transcript turns.
5. The alternate model boots inside the **exact same Git worktree**, inheriting the task lease and active locks without losing a single line of progress.

---

## 5. Preventing Multi-Agent Collisions with an AI-Native Task & Scope-Lock Engine

Isolated Git worktrees prevent agents from corrupting each other's working directories, but they do not prevent two parallel agents—possibly launched by two different engineers—from implementing conflicting changes to the same module and colliding hours later at merge time.

Traditional human issue trackers lack atomic agent leases and file-scope awareness, while pure Git-file trackers introduce merge races when concurrent branches claim work simultaneously.

Our solution embeds a lightweight, **AI-native Task & Lease Engine** directly inside the shared host daemon's SQLite (WAL) database, exposed to every running agent via an authenticated **Model Context Protocol (MCP)** server:

- **Atomic Cross-Session Claims:** Claiming a task runs inside a serialized `BEGIN IMMEDIATE` transaction checking that the task is `planned`, all DAG dependencies (`depends_on`) are `done`, and zero active **file/module scope locks** (e.g., `internal/payments/**`) overlap across any user session on the host.
- **Zero-Spoof Identity:** Agents call the MCP server over a local bridge routed through their engineer's broker, which stamps the kernel-verified UID and `run_id`—so an agent can never spoof another identity or release someone else's lock.
- **Approval-Safe Leases & Scope-Drift Detection:** Active runs renew TTL leases automatically while working, seamlessly retain ownership across model failovers, and enter **approval hold** (pausing TTL expiration) whenever waiting on a human review so nobody steals in-flight work. Meanwhile, runtime `git diff` checks flag `scope-drift` before push if an agent touches files locked by a peer task.

---

## 6. Mobile-First Supervision with Strictly Redacted Push Alerts

Managing remote coding agents from a phone shouldn't mean squinting at 80-column raw ANSI terminal wraps over flaky cellular networks.

We ship a single **Mobile-First Progressive Web App (PWA)** embedded directly inside the Go gateway binary (`embed.FS`):
- **Attention-First Triage Inbox:** Surfaces only what needs a human decision—destructive command approvals with exact command and diff previews, circuit-breaker pauses, and degraded services—with 1-tap **Approve** or **Deny**.
- **Semantic Timeline + Escape Hatch:** Sessions default to a structured, readable mobile timeline with a 1-tap drawer to a live `xterm.js` PTY equipped with a single-thumb toolbar (`Esc`, `Ctrl+C`, `Tab`, arrows, `Enter`).
- **Strictly Redacted Native Web Push:** To solve iOS push reachability over private Tailscale networks *without* sending proprietary code through third-party push relays, notifications use native PWA Web Push (VAPID) carrying strictly redacted metadata—just the repository name, status, and run identifier. Tapping the alert opens the installed PWA over Tailscale to load the full diff privately.

---

## Closing Thought

The software factory of the next decade is not a chatbot bolted onto an IDE—it is an always-on, defense-in-depth operating layer where isolated worktrees, deterministic state machines, atomic multi-agent task coordination, multi-model resilience, and human-in-the-loop governance compound together.

By investing in that shared foundation once, a small engineering team can build, verify, and operate an entire portfolio of software products at a pace that previously required ten times the headcount.
