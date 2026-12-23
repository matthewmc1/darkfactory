# darkfactory + Orca Hybrid Operating Guide

**Option A Architecture (`v0.11.0+`)** pairs **darkfactory** (your autonomous software factory control plane & SRE observability hub) with **Orca** (`https://orca.dev` / `stablyai/orca`, MIT open-source Agent Development Environment + native iOS/Android mobile companion).

Neither tool duplicates the other: each owns the exact layer it is strongest at.

---

## 1. Division of Responsibilities

| Layer | Owner | Why |
|---|---|---|
| **GitHub `needs-human` ↔ `ai-ready` Loop** | `darkfactory` | Deterministic human approval queue, GitHub labels, and Project v2 board mirroring. |
| **Risk-Gated PR Review & Auto-Merge** | `darkfactory` | Static security/infra risk floor + cross-harness adversarial review (Claude builds → Gemini reviews) + daily auto-merge cap. |
| **Per-App KPIs & Objective Planner** | `darkfactory` | Parses `apps/*/objective.yaml`, computes KPI gap scores, and opens `needs-human` proposals automatically. |
| **Autonomous Background Execution** | `darkfactory` (`df worker`) | Continuous headless worktree execution with `caffeinate` anti-sleep shield, stall watchdog, and subscription-only BYOS license guard. |
| **GCP SRE Observability Hub** | `darkfactory` (`df sre-hub`) | Zero-public-IP GCP VM receiving Cloud Monitoring / OTel / SLO alerts, auto-triaging P0/P1 incidents, and enforcing Engineer vs SRE RBAC. |
| **Interactive Desktop IDE & Monaco Diff** | **Orca Desktop** | Rich multi-agent worktree canvas, side-by-side Monaco diff editor, and live Chromium Design Mode for hands-on steering. |
| **Native iOS / Android Terminal Supervision** | **Orca Mobile** | Native mobile terminal companion for steering interactive agent sessions away from your desk. |

---

## 2. One-Time Local Setup (macOS)

### Step 1 — Install Orca Desktop & Enable CLI
```bash
brew install --cask stablyai/orca/orca
```
Open `/Applications/Orca.app` once, then enable:
1. **Settings → General → Orca CLI** (installs `orca` into PATH).
2. **Mobile Companion Pairing** (scan the QR code from the Orca iOS/Android app).
3. **BYOS Harnesses**: Orca automatically reuses your local `claude` (Claude Pro Max) and `gemini` / `agy` (Google AI Ultra) OAuth logins—zero extra API keys needed.

### Step 2 — Verify in darkfactory `Ops & Setup`
Start (or refresh) your local hub:
```bash
./bin/df dev --lan
```
Open **Ops & Setup** (`http://127.0.0.1:8443/`) or run:
```bash
./bin/df ops status
```
The **Orca ADE & Mobile Companion** integration card flips green as soon as `/Applications/Orca.app` or `orca` CLI is detected.

---

## 3. Daily Hybrid Workflow

### Autonomous Path (Hands-Off — 80% of Work)
1. **Objective Planner** scans `apps/*/objective.yaml` and opens prioritized `needs-human` GitHub tickets.
2. You open **Decisions** in `darkfactory` (desktop or phone over Tailscale/LAN) and click **Approve → `ai-ready`**.
3. `df worker` claims the job in an isolated `git worktree` + `tmux` session, runs Claude Pro Max or Gemini Ultra under subscription OAuth (`strip_api_keys=true`), runs verification checks, and opens a PR.
4. `darkfactory` runs the static risk floor + opposite-harness adversarial reviewer.
   - **Low risk + CI green + adversarial approve**: auto-merged automatically (bounded by daily cap).
   - **Medium / High risk** (Terraform, IAM, auth, billing, migrations, >400 LOC): escalated to **Decisions** with phone push alert.

### Interactive Escalation Path (`darkfactory` → Orca in 1 Click)
Whenever a ticket or escalated PR needs hands-on steering, visual design iteration, or deep diff editing:

1. **Quick Triage Right Inside `darkfactory` Decisions**
   - Click **Inspect Diff** on any escalated PR card to expand the color-coded live unified diff (`GET /api/v1/factory/prs/{id}/diff`, 64 KiB cap) without leaving your browser or phone.
   - If the change looks clean, click **Approve & Merge** immediately.
2. **Deep Interactive Handoff via `orca://` Deep Links**
   - On any **Escalated PR** in **Decisions**: click **Open in Orca** → launches:
     ```text
     orca://worktree/create?repo=<local_path>&name=pr-<number>&branch=<branch>
     ```
     Orca opens the PR branch directly in its Monaco diff editor & live terminal, synced to your Orca iOS/Android app.
   - On any **`needs-human` Ticket** in **Decisions**: click **Orca** → launches:
     ```text
     orca://orchestration/new?title=...&repo=<local_path>&prompt=...
     ```
   - On any **`apps/*/objective.yaml` Card** in **Apps & Goals**: click **Open in Orca** → opens an orchestration pre-seeded with the app's North Star metric and mission.

---

## 4. Security & Subscription Hygiene

- **Private Network Only**: `darkfactory` binds loopback (`127.0.0.1:8443`) by default or private LAN + Tailscale CGNAT (`df dev --lan`). Public internet IPs are rejected at the gateway middleware.
- **Zero Accidental API Billing**: `df worker` strips `ANTHROPIC_API_KEY`, `GEMINI_API_KEY`, and `GOOGLE_API_KEY` whenever `subscription_oauth` mode is active, ensuring autonomous runs stay on your Claude Pro Max and Google AI Ultra plans.
- **Isolated Worktrees**: Autonomous `df worker` worktrees live under `.darkfactory/worktrees/` and never collide with interactive Orca worktrees or your main checkout.
