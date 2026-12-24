import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

describe('darkfactory v0.15.0 Product-Builder Autonomous Studio (4 screens)', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'WebSocket',
      class {
        onopen: (() => void) | null = null;
        onmessage: ((ev: { data: string }) => void) | null = null;
        onclose: (() => void) | null = null;
        close() {}
      },
    );

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        const ok = (data: unknown) =>
          new Response(JSON.stringify(data), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });

        if (url.includes('/api/v1/me')) {
          return ok({
            principal: { uid: 501, username: 'eng1', tailscale_login: 'eng1@local.dev', role: 'admin' },
            disk_free_gb: 82,
            disk_warn_gb: 15,
            vapid_enabled: true,
          });
        }
        if (url.includes('/api/v1/factory/jira/tickets/EXO-101/ai-ready')) {
          return ok({
            ok: true,
            ticket: {
              key: 'EXO-101',
              project_key: 'EXO',
              repo_name: 'matthewmc1/darkfactory',
              app_name: 'constellation',
              workstream: 'product',
              title: 'Harden OAuth callback token validation',
              body_markdown: 'Validate nonce and expiry.',
              status: 'In Progress',
              priority: 'High',
              labels: ['ai-ready', 'jira', 'app:constellation'],
              source: 'orca_jira',
              workflow_state: 'ai_ready',
              github_issue_number: 99,
              worker_job_id: 'wjob_jira1',
              updated_at: '2026-12-23T21:30:00Z',
            },
            job: { id: 'wjob_jira1', title: '[EXO-101] Harden OAuth callback token validation' },
            session: { id: 'asess_jira1', title: '[EXO-101] Harden OAuth callback token validation' },
          });
        }
        if (url.includes('/api/v1/factory/sessions/asess_1/review')) {
          return ok({
            ok: true,
            session: {
              id: 'asess_1',
              kind: 'worker_job',
              repo_name: 'matthewmc1/darkfactory',
              app_name: 'constellation',
              title: 'Add nightly streak banner',
              trigger_source: 'worker',
              delivery_status: 'delivered',
              review_state: 'approved',
              transcript: [],
              delivery_artifacts: [],
              started_at: '2026-12-23T20:00:00Z',
              updated_at: '2026-12-23T20:05:00Z',
            },
          });
        }
        if (url.includes('/api/v1/orca/status')) {
          return ok({
            installed: true,
            app_running: true,
            runtime_ready: true,
            graph_ready: true,
            repos: [{ id: 'r1', path: '/repo', display_name: 'darkfactory', kind: 'git' }],
            workspaces: [
              {
                id: 'r1::/wt/app-constellation',
                repo_id: 'r1',
                path: '/wt/app-constellation',
                branch: 'app-constellation',
                display_name: 'AstraSign · apps/constellation',
                is_main_worktree: false,
                is_archived: false,
              },
            ],
            installed_agents: [{ id: 'claude', name: 'Claude', default: true }],
            checked_at: '2026-12-23T20:00:00Z',
          });
        }
        if (url.includes('/api/v1/orca/handoff')) {
          return ok({
            ok: true,
            action: 'continued_thread',
            workspace_name: 'PR #42',
            fallback_deeplink: 'orca://worktree/create?repo=%2Frepo&name=pr-42',
            message: 'Continued existing Orca thread in workspace "PR #42" (claude).',
          });
        }
        if (url.includes('/api/v1/factory/prs/prr_1/diff')) {
          return ok({
            diff: 'diff --git a/apps/constellation/src/Banner.tsx b/apps/constellation/src/Banner.tsx\n+export const Banner = () => null;\n',
            truncated: false,
            orca_worktree_url: 'orca://worktree/create?repo=matthewmc1%2Fdarkfactory&name=pr-42',
          });
        }
        if (url.includes('/api/v1/factory/status')) {
          return ok({
            config: {
              enabled: true,
              poll_interval_sec: 60,
              auto_merge_enabled: true,
              daily_auto_merge_cap: 8,
              max_ci_retries: 2,
              github_project_owner: '',
              github_project_number: 0,
              planner_enabled: true,
              planner_interval_min: 60,
              extra_sensitive_paths: [],
              updated_at: '2026-12-23T21:00:00Z',
            },
            funnel: {
              needs_human_issues: 1,
              ai_ready_issues: 1,
              queued_jobs: 1,
              active_jobs: 1,
              pending_pr_reviews: 0,
              escalated_prs: 2,
              auto_merged_today: 3,
              auto_merged_total: 12,
              open_incidents: 0,
            },
            project_v2_ready: false,
            project_v2_detail: 'stub',
            objectives: [
              {
                id: 'obj_1',
                repo_name: 'matthewmc1/darkfactory',
                app_name: 'constellation',
                display_name: 'AstraSign',
                owner: 'matthewmc1',
                mission: 'Deliver a 2-minute nightly constellation puzzle.',
                manifest_path: 'apps/constellation/objective.yaml',
                portfolio_weight: 40,
                north_star_metric: 'd7_retention',
                north_star_target: 15,
                north_star_current: 12,
                north_star_unit: '%',
                north_star_source: 'bigquery',
                kpis: [
                  { id: 'activation_rate', label: '24h Activation', target: 40, current: 28, unit: '%', workstream: 'growth' },
                ],
                slo_guardrails: { error_rate_max_pct: 0.5, p95_latency_ms: 400, uptime_min_pct: 99.9, monthly_spend_cap_usd: 150 },
                workstreams: ['product', 'platform', 'sre', 'growth'],
                risk_overrides: {},
                observability: { gcp_service: 'web', otel_service_name: 'apps-constellation' },
                gap_score: 25,
                updated_at: '2026-12-23T21:00:00Z',
              },
            ],
            pr_reviews: [
              {
                id: 'prr_1',
                repo_name: 'matthewmc1/darkfactory',
                pr_number: 42,
                pr_url: 'https://github.com/matthewmc1/darkfactory/pull/42',
                title: 'Add nightly streak celebration banner',
                branch: 'agent/streak-banner',
                head_sha: 'abc1234',
                app_name: 'constellation',
                workstream: 'product',
                builder_runner: 'claude-max',
                reviewer_runner: 'gemini-ultra',
                files_changed: 2,
                lines_changed: 44,
                touched_paths: ['apps/constellation/src/Banner.tsx'],
                static_risk_floor: 'medium',
                static_reasons: [],
                ai_risk_level: 'low',
                ai_verdict: 'approve',
                effective_risk: 'medium',
                objective_score: 92,
                findings: [],
                review_summary: 'Adds a celebratory banner after completing 3 nightly puzzles.',
                ci_status: 'passing',
                ci_retry_count: 0,
                state: 'escalated_human',
                created_at: '2026-12-23T21:00:00Z',
                updated_at: '2026-12-23T21:00:00Z',
              },
              {
                id: 'prr_dep',
                repo_name: 'matthewmc1/darkfactory',
                pr_number: 503,
                pr_url: 'https://github.com/matthewmc1/darkfactory/pull/503',
                title: 'Build(deps): Bump requirements group',
                branch: 'dependabot/pip/all',
                head_sha: 'def5678',
                workstream: 'platform',
                builder_runner: 'dependabot',
                reviewer_runner: 'claude-max',
                files_changed: 1,
                lines_changed: 12,
                touched_paths: ['requirements.txt'],
                static_risk_floor: 'medium',
                static_reasons: [],
                ai_risk_level: 'medium',
                ai_verdict: 'approve',
                effective_risk: 'medium',
                objective_score: 70,
                findings: [],
                review_summary: 'Dependency update.',
                ci_status: 'passing',
                ci_retry_count: 0,
                state: 'escalated_human',
                created_at: '2026-12-23T21:00:00Z',
                updated_at: '2026-12-23T21:00:00Z',
              },
            ],
            needs_human_issues: [
              {
                id: 'iss_1',
                repo_id: 'repo_1',
                repo_name: 'matthewmc1/darkfactory',
                github_number: 17,
                title: 'Approve AstraSign Plus billing copy',
                body_markdown: 'Review pricing table.',
                state: 'open',
                priority: 1,
                labels: ['needs-human', 'app:constellation'],
                source: 'github',
                updated_at: '2026-12-23T21:00:00Z',
              },
            ],
            ai_ready_issues: [],
            incidents: [],
            workers: [
              {
                id: 'mac-mini',
                hostname: 'mac-studio-worker.local',
                os: 'darwin',
                arch: 'arm64',
                capabilities: ['claude-max', 'gemini-ultra', 'tmux'],
                max_slots: 3,
                active_slots: 1,
                status: 'online',
                last_heartbeat_at: '2026-12-23T21:00:00Z',
                registered_at: '2026-12-23T21:00:00Z',
              },
            ],
            jobs: [],
            automation_sessions: [
              {
                id: 'asess_1',
                kind: 'worker_job',
                repo_name: 'matthewmc1/darkfactory',
                app_name: 'constellation',
                title: 'Add nightly streak banner',
                trigger_source: 'worker',
                runner: 'claude-max',
                pr_number: 42,
                pr_url: 'https://github.com/matthewmc1/darkfactory/pull/42',
                branch: 'agent/streak-banner',
                orca_workspace_id: 'r1::/wt/app-constellation',
                context_prompt: 'Implement streak banner inside apps/constellation',
                transcript: [
                  { ts: '2026-12-23T20:01:00Z', stage: 'execution', actor: 'claude-max', summary: 'Edited StreakBanner.tsx' },
                ],
                delivery_status: 'awaiting_review',
                delivery_summary: 'Opened PR #42; awaiting human review',
                delivery_artifacts: [{ kind: 'pr', label: 'matthewmc1/darkfactory#42', url: 'https://github.com/matthewmc1/darkfactory/pull/42' }],
                review_state: 'pending',
                started_at: '2026-12-23T20:00:00Z',
                updated_at: '2026-12-23T20:02:00Z',
              },
            ],
            audits: [
              {
                id: 'matthewmc1/darkfactory::constellation',
                repo_name: 'matthewmc1/darkfactory',
                app_name: 'constellation',
                performance_score: 88,
                performance_summary: 'p95 SLO <=400ms',
                security_auth_score: 84,
                security_auth_summary: 'AGENTS.md guardrails',
                cost_billing_score: 92,
                cost_billing_summary: 'BYOS API-key scrubbing on',
                goal_alignment_score: 75,
                goal_alignment_summary: 'D7 Retention 12% / 15%',
                overall_score: 85,
                findings: [
                  {
                    id: 'security_auth-constellation-1',
                    pillar: 'security_auth',
                    severity: 'medium',
                    title: 'Declare auth & billing sensitive paths',
                    detail: 'Protect auth and billing paths.',
                    workstream: 'platform',
                    recommended_ticket_title: '[constellation] Declare auth sensitive paths',
                    scope_paths: ['apps/constellation/**'],
                  },
                ],
                audited_at: '2026-12-23T21:20:00Z',
              },
            ],
            jira_tickets: [
              {
                key: 'EXO-101',
                project_key: 'EXO',
                repo_name: 'matthewmc1/darkfactory',
                app_name: 'constellation',
                workstream: 'product',
                title: 'Harden OAuth callback token validation',
                body_markdown: 'Validate nonce and expiry.',
                status: 'To Do',
                priority: 'High',
                labels: ['needs-human', 'jira'],
                source: 'orca_jira',
                workflow_state: 'needs_human',
                updated_at: '2026-12-23T21:20:00Z',
              },
            ],
            jira_config: {
              enabled: true,
              mode: 'auto',
              base_url: 'https://example.atlassian.net',
              email: '',
              project_keys: ['EXO'],
              default_repo: 'matthewmc1/darkfactory',
              jql_filter: 'statusCategory != Done',
              ai_ready_label: 'ai-ready',
              ai_ready_status: '',
              mirror_to_github: true,
              sync_interval_min: 15,
              updated_at: '2026-12-23T21:20:00Z',
            },
            jira_status: {
              connected: true,
              mode: 'orca_jira',
              site_url: 'https://example.atlassian.net',
              detail: 'Connected via Orca Jira integration.',
            },
          });
        }
        if (url.includes('/api/v1/ops/status')) {
          return ok({
            config: {
              keep_awake_mode: 'auto',
              keep_awake_ttl_sec: 420,
              stall_timeout_min: 15,
              auto_nudge_on_stall: true,
              auto_failover_on_quota: true,
              auto_failover_on_stall: true,
              battery_warn_pct: 30,
              autopilot_enabled: true,
              autopilot_max_parallel: 2,
              ntfy_topic: '',
              slack_webhook_url: '',
              macos_notify_enabled: true,
              github_sync_interval_min: 5,
              updated_at: '2026-12-23T21:00:00Z',
            },
            host: {
              hostname: 'mac-studio-worker',
              os: 'darwin',
              arch: 'arm64',
              power_source: 'ac',
              on_battery: false,
              battery_percent: 100,
              battery_charging: false,
              disk_free_gb: 82,
              disk_warn_gb: 15,
              disk_low: false,
              worktree_count: 1,
              captured_at: '2026-12-23T21:00:00Z',
            },
            keep_awake: { supported: true, tool: 'caffeinate', active: true, mode: 'auto', reason: 'protecting active agent' },
            active_runs: 1,
            blocked_runs: 0,
            ready_tasks: 1,
            licenses: [
              {
                runner_id: 'claude-max',
                display_name: 'Claude Code (Pro Max)',
                license_mode: 'subscription_oauth',
                plan_label: 'Claude Pro / Max',
                model_override: 'opus',
                priority: 1,
                enabled: true,
                strip_api_keys: true,
                auto_failover_target: 'gemini-ultra',
                custom_binary: '',
                updated_at: '2026-12-23T21:00:00Z',
                probe: {
                  runner_id: 'claude-max',
                  binary: 'claude',
                  installed: true,
                  authenticated: true,
                  auth_method: 'subscription_oauth',
                  status: 'ready',
                  status_detail: 'Signed in.',
                  conflicting_api_key_envs: [],
                  checked_at: '2026-12-23T21:00:00Z',
                },
              },
            ],
            integrations: [],
            events: [],
            readiness_score: 93,
            readiness_items: [
              { id: 'primary_license', label: 'Licensed Agent CLI Authenticated', ok: true, detail: 'Ready.' },
            ],
          });
        }
        if (url.includes('/api/v1/projects')) {
          return ok({
            projects: [
              {
                id: 'repo_1',
                name: 'matthewmc1/darkfactory',
                display_name: 'darkfactory',
                github_repo: 'matthewmc1/darkfactory',
                default_branch: 'main',
                default_runner: 'claude-max',
                blueprint: 'go-react-service',
                guardrail_profile: 'strict',
                preferred_backend: 'tmux',
                max_parallel_runs: 3,
                adr_total: 2,
                adr_accepted: 2,
                adr_proposed: 0,
                open_issues: 1,
                tasks_total: 0,
                tasks_planned: 0,
                tasks_in_progress: 0,
                tasks_done: 0,
                ready_wave_task_ids: [],
                healthy_services: 1,
                total_services: 1,
                oversight_score: 92,
                queued_changes: 0,
                landed_changes: 0,
                handoff: { repo: 'matthewmc1/darkfactory', workdir: '/repo', branch: 'main', commands: [] },
              },
            ],
          });
        }
        if (url.includes('/api/v1/runs')) return ok({ runs: [] });
        if (url.includes('/api/v1/approvals')) return ok({ approvals: [] });
        if (url.includes('/api/v1/services')) return ok({ services: [] });
        if (url.includes('/api/v1/harnesses')) return ok({ harnesses: [], mux: [], vcs: [] });
        return ok({});
      }),
    );
  });

  it('opens on Products Studio, drills into Product Detail, separates Maintenance PRs in Review, moves Jira -> ai-ready, and navigates Autopilot & Settings', async () => {
    render(<App />);

    // 1. Default screen is Products Studio with humanized metric labels & Actionable Audit Recommendations.
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Products' })).toBeInTheDocument();
      expect(screen.getByRole('heading', { name: 'AstraSign' })).toBeInTheDocument();
      expect(screen.getByText('D7 Retention')).toBeInTheDocument();
      expect(screen.getByText('Actionable Audit Recommendations (1)')).toBeInTheDocument();
    });

    // 1b. Click Open Studio -> full Product Detail Studio view with Actionable Audit Reviews & 1-click actions.
    fireEvent.click(screen.getByRole('button', { name: /Open Studio/i }));
    await waitFor(() => {
      expect(screen.getByText('North Star & Product Goals')).toBeInTheDocument();
      expect(screen.getByText('24h Activation')).toBeInTheDocument();
      expect(screen.getByText('4-Pillar Product Health')).toBeInTheDocument();
      expect(screen.getByText('Actionable Audit Reviews (1)')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Create GH Issue/i })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Pick Up Now \(ai-ready\)/i })).toBeInTheDocument();
    });

    // 2. Navigate to Review: Product Feature PR on top, Dependabot separated cleanly into Maintenance group.
    fireEvent.click(screen.getAllByRole('button', { name: /Review/i })[0]!);
    await waitFor(() => {
      expect(screen.getByText('Add nightly streak celebration banner')).toBeInTheDocument();
      expect(screen.getByText(/Maintenance & Dependency Updates \(1\)/i)).toBeInTheDocument();
    });

    // 2b. Switch to Backlog & Jira tab and move Jira EXO-101 -> ai-ready.
    fireEvent.click(screen.getByRole('button', { name: /Backlog & Jira/i }));
    await waitFor(() => {
      expect(screen.getByText('Harden OAuth callback token validation')).toBeInTheDocument();
      expect(screen.getByText('Approve AstraSign Plus billing copy')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /Move → ai-ready/i }));
    await waitFor(() => {
      expect(screen.getByText(/Moved Jira EXO-101 -> ai-ready/i)).toBeInTheDocument();
    });

    // 3. Navigate to Autopilot: sees worker capacity, automation context session & clean Production Health.
    fireEvent.click(screen.getAllByRole('button', { name: /Autopilot/i })[0]!);
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Autopilot' })).toBeInTheDocument();
      expect(screen.getByText(/mac-studio-worker/i)).toBeInTheDocument();
      expect(screen.getByText('Add nightly streak banner')).toBeInTheDocument();
    });

    // 4. Navigate to Settings: tabbed Engine Room (Autopilot & Loop -> AI Licenses).
    fireEvent.click(screen.getAllByRole('button', { name: /Settings/i })[0]!);
    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Settings' })).toBeInTheDocument();
      expect(screen.getByText('Readiness 93%')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /AI Licenses/i }));
    await waitFor(() => {
      expect(screen.getByText('Claude Code (Pro Max)')).toBeInTheDocument();
    });
  });
});
