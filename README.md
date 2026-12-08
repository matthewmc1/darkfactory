# darkfactory

**darkfactory** is an always-on, zero-trust remote agent platform and AI-native task engine for building, verifying, and deploying services at scale—working cleanly across **remote Linux engineer hosts**, **macOS/Linux desktop workstations**, and **iOS/Android phones**.

## Quick Start (Desktop & Local Dev)

```bash
# 1. Install dependencies, build `df` (with embedded Desktop/Mobile PWA), and verify local tools
bash scripts/setup-desktop.sh

# 2. Launch zero-root local desktop mode (loopback-only on 127.0.0.1:8443)
make dev
# Open http://127.0.0.1:8443 (Desktop multi-pane or Mobile 390x844 responsive PWA)

# 3. Cross-compile single static Linux amd64 binary for remote Tailscale hosts (zero CGO)
make build-linux
```

## Documentation

- **[Setup Guide (Desktop + Remote Host + Phone)](./docs/SETUP.md)** — End-to-end onboarding for macOS/Linux desktops, hardened Ubuntu 24.04 + Tailscale hosts, and iOS/Android PWA install.
- **[Product Requirements Document (PRD)](./docs/PRD.md)** — Vision, locked v0.3 requirements, multi-model auto-failover, shared AI-native task coordination, and roadmap.
- **[Tool Selection & Architecture Matrix](./docs/TOOL_SELECTION.md)** — Technology comparisons, 2026 subscription compliance (Claude Pro Max + Google AI Ultra), reference Tailscale policy, and host security layout.
- **[Technical Architecture Blueprint](./docs/ARCHITECTURE.md)** — Two-tier `dfd`/`dfd-user` boundary, SQLite WAL schema, `df mcp-tasks` contract, failover sequence, and threat model.
- **[Exotherm Labs Blog Post Draft — The Modern Software Factory](./docs/blog/modern-software-factory.md)** — Publication-ready, secret-free technical essay for `exothermlabs.com`.

## Core Capabilities

- **Zero-Trust Remote Access:** Zero public ports; **Tailscale SSH** with Grants, **12h Check Mode MFA**, and enforced **`tsrecorder`**; private `.ts.net` HTTPS + WhoIs auth via **`tailscale serve`**.
- **Defense-in-Depth Host Isolation:** Per-engineer Linux UIDs (`0700` homes + linger), **Bubblewrap (`bwrap`)** command sandboxing, **Rootless Docker/Podman** (zero host `docker.sock`), and short-lived (1h) branch-scoped **GitHub App** tokens (zero `ForwardAgent`).
- **Persistent Sessions & State:** Single static Go binary (`dfd` gateway + `dfd-user` per-UID broker + `df` CLI + `df mcp-tasks`) over **`herdr-core`** (OpenRPC, primary) + **`tmux`** (secondary), backed by **SQLite (WAL)** event-sourced state.
- **Compliant Multi-Model Auto-Failover:** Orchestrates official **`claude` CLI** (Claude Pro Max) + **`agy` CLI** (Google AI Ultra) with **automatic unattended rate-limit failover** (reversible `wip(df)` Git checkpoints, deterministic local handoffs, and a 2/hr rolling circuit breaker).
- **Shared AI-Native Task & Scope-Lock Engine:** Built into shared `dfd` (SQLite `BEGIN IMMEDIATE` atomic claims + authenticated MCP server + PWA Board) preventing conflicts across user sessions via dependency DAGs, file/module scope locks + `scope-drift` checks, auto-labels, and approval-safe TTL leases.
- **Full-Lifecycle Mobile & Desktop PWA:** Embedded React/TypeScript/Tailwind/`xterm.js` app with Triage Inbox, Tasks Board, Semantic Timeline + live PTY drawer, Rootless Compose preview & staging status, opt-in read-only share links, and **strictly redacted native PWA Web Push (VAPID)**.
