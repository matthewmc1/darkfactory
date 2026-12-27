# Open Product Objective Standard (`objective.yaml` · v1)

> **Status:** Proposed Standard (v1.0 live in `darkfactory` + v1.1 extensions for Distribution, Pruning, and ADE Handoff)  
> **Machine Schema:** [`schemas/objective.v1.schema.json`](../../schemas/objective.v1.schema.json)

## 1. Why a Machine-Readable Product Objective Standard?

Modern AI coding agents can open pull requests faster than any human team can manually author Jira tickets. Without a version-controlled, machine-readable definition of **product success, operational guardrails, risk boundaries, and pruning rules**, autonomous factories optimize the wrong thing: they ship endless features while active users stay at zero, inflate bundle weights, and leave orphaned code behind.

`objective.yaml` solves this by placing a single declarative contract beside every product (`apps/<product>/objective.yaml` in a monorepo, or `.darkfactory/objective.yaml` in a single-product repository). Every control plane, planner, auditor, adversarial reviewer, and Agentic Development Environment (ADE) reads the exact same source of truth.

### Design Principles
1. **Human as Architect, Agents as Builders:** Humans own the mission, targets, risk ceilings, and final approval on medium/high-risk changes. Autonomous fleets break objectives into scoped work, build, verify, and review continuously.
2. **Product Outcomes Over Raw Output:** Tickets are generated from measurable gaps against a North Star metric, leading KPIs, longitudinal usage trends, and real codebase inspection — never busywork.
3. **Code Alone Does Not Fix Zero Traffic:** First-class `distribution` hooks let planners emit go-to-market outreach playbooks, launch video scripts, demo modes, and SEO improvements alongside engineering tasks.
4. **Build *and* Prune:** First-class `pruning_policy` rules ensure products get cleaner over time — deleting archived/unused modules, unused dependencies, and pre-PMF UI friction instead of monotonically accruing complexity.
5. **Harness- and ADE-Agnostic:** Works identically across Claude Code, Antigravity (`agy`), Orca, Codex, Pi, and GitHub Actions without vendor lock-in.

---

## 2. Repository Layout Convention

### Multi-Product Monorepo
```text
.darkfactory/
  portfolio.yaml            # Portfolio-wide goal, app weights, global sensitive path globs
  pipeline.yaml             # Worktree setup commands, model failover presets, guardrails
apps/
  <product-a>/
    objective.yaml          # Product A ObjectiveSpec v1 contract
  <product-b>/
    objective.yaml          # Product B ObjectiveSpec v1 contract
analytics/
  kpis.yaml                 # Optional funnel event contracts & warehouse SQL definitions
```

### Single-Product Repository
```text
.darkfactory/
  objective.yaml            # Product ObjectiveSpec v1 contract
  pipeline.yaml             # Worktree setup, verification & failover rules
```

---

## 3. Canonical `objective.yaml` Specification

```yaml
version: 1
app: verifund
display_name: Verifund
owner: engineering-lead
stage: pre_pmf # pre_pmf | growth | scale
mission: >-
  Protect e-commerce merchants from refund fraud with frictionless live-capture
  verification, storefront integration, and end-to-end revenue attribution.

north_star:
  metric: weekly_active_merchants
  target: 25.0
  current: 0.0
  unit: merchants
  direction: higher_is_better # higher_is_better | lower_is_better
  source: bigquery            # bigquery | posthog | gcp_monitoring | prometheus | manual
  query: "marts.fct_app_kpi_latest:verifund:weekly_active_merchants"

kpis:
  - id: activation_rate
    label: "24h Merchant Activation"
    target: 40.0
    current: 0.0
    unit: "%"
    direction: higher_is_better
    workstream: growth        # product | platform | sre | growth
    funnel_events: [app_first_opened, verification_result]
  - id: server_errors_per_check
    label: "Server Errors per Verification Check"
    target: 0.5
    current: 1.0
    unit: "%"
    direction: lower_is_better
    workstream: sre

slo_guardrails:
  error_rate_max_pct: 0.5
  p95_latency_ms: 400
  uptime_min_pct: 99.9
  monthly_spend_cap_usd: 150
  max_initial_js_kib: 150     # Optional Core Web Vitals / bundle budget ceiling

workstreams:
  - product
  - platform
  - sre
  - growth

risk_overrides:
  auto_merge_daily_cap: 4
  extra_sensitive_paths:
    - "apps/verifund/src/auth/**"
    - "apps/verifund/src/billing/**"
    - "apps/verifund/nginx.conf"

observability:
  gcp_service: verifund-web
  otel_service_name: verifund-web
  posthog_project_tag: verifund
  health_url: "https://verifund.example.com/healthz"

# --- v1.1 Extensions: Distribution, Pruning & ADE Context ---

distribution:
  audience_kind: b2b_merchant # b2b_merchant | b2c_consumer | studio_storefront | developer_tool
  primary_channels:
    - direct_outreach
    - youtube_demo
    - organic_seo
  demo_route: "/sandbox"
  launch_video_url: ""
  playbook_path: "docs/growth/verifund-outreach-playbook.md"

pruning_policy:
  max_file_lines: 600
  prune_unused_modules: true
  prune_unused_deps: true
  archive_ttl_days: 30
  pre_pmf_max_routes: 8

ade_context:
  workspace_name: "apps/verifund"
  open_files:
    - "apps/verifund/objective.yaml"
    - "apps/verifund/README.md"
  preferred_harnesses:
    - claude-max
    - gemini-ultra
  verification_command: "npm --prefix apps/verifund test && npm --prefix apps/verifund run build"
```

---

## 4. How the Product Factory Consumes `objective.yaml`

| Stage | How `objective.yaml` Drives Behavior |
| :--- | :--- |
| **1. Longitudinal Usage Tracking** | Baselines and live telemetry snapshots are keyed by `(repo, app, metric_id)` to detect traction, stagnation, blind spots, and regressions over time. |
| **2. Multi-Track Breakdown** | Planners inspect `north_star`, `kpis`, `distribution`, `pruning_policy`, `README.md`, and live source files to propose balanced work across **Growth & Outreach**, **Product & UX**, **Simplify & Prune**, and **Reliability & Ops**. |
| **3. Continuous 4-Pillar Audits** | Every product is scored `0–100` across **Performance**, **Security & Auth**, **Cost & Billing**, and **Goal Alignment** using `slo_guardrails`, `risk_overrides`, bundle/Lighthouse checks, and live incidents. |
| **4. Human-as-Architect Gate** | Proposals start as `needs-human`. The architect reviews priorities, edits strategy, or flips high-leverage items to `ai-ready` (or clicks **Pick Up Now**). |
| **5. Isolated Build & Scope Lock** | Workers create an isolated Git worktree, acquire atomic scope locks (`apps/<app>/**`), inject the product's objective & guardrails into the agent prompt, and run verification checks. |
| **6. Cross-Harness Adversarial Review** | A different vendor model reviews the PR against `objective.yaml` mission/SLOs and `risk_overrides.extra_sensitive_paths`. Low-risk verified PRs auto-merge within `auto_merge_daily_cap`; medium/high-risk PRs escalate to human one-tap approval. |
| **7. Product-Scoped ADE Handoff** | Opening any product, finding, issue, or PR in an ADE (Orca, Antigravity, Claude Code) nests inside the product's workspace, opens `ade_context.open_files`, and seeds the live prompt with objectives, trends, health scores, and open work. |

---

## 5. Portfolio Rollup Contract (`.darkfactory/portfolio.yaml`)

For multi-product studios, a root `.darkfactory/portfolio.yaml` coordinates fleet allocation and shared risk floors:

```yaml
version: 1
portfolio_goal: "Ship focused vertical products that pass weekly retention and active-customer studio gates."
default_max_slots: 2
app_weights:
  verifund: 35
  constellation: 35
  exotherm: 20
  web-template: 10
sensitive_globs:
  - "infra/**"
  - ".github/workflows/**"
  - "**/auth/**"
  - "**/billing/**"
```

---

## 6. Conformance & Evolution

- Any valid v1.0 `objective.yaml` (without the v1.1 `distribution`, `pruning_policy`, or `ade_context` blocks) MUST remain backward-compatible; engines infer sensible defaults from `mission`, `north_star`, and workspace layout.
- Validation MUST fail fast in CI if `north_star.metric`, `mission`, or `slo_guardrails.monthly_spend_cap_usd` are missing on production-stage products (`stage: growth | scale`).
