import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

describe('darkfactory v0.6.0 clean editorial PWA', () => {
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
        if (url.includes('/api/v1/factory/status')) {
          return ok({
            config: {
              enabled: true,
              poll_interval_sec: 60,
              auto_merge_enabled: true,
              daily_auto_merge_cap: 8,
              max_ci_retries: 2,
              github_project_owner: 'matthewmc1',
              github_project_number: 1,
              planner_enabled: true,
              planner_interval_min: 60,
              extra_sensitive_paths: [],
              updated_at: '2026-12-17T19:00:00Z',
            },
            funnel: {
              needs_human_issues: 1,
              ai_ready_issues: 2,
              queued_jobs: 1,
              active_jobs: 0,
              pending_pr_reviews: 0,
              escalated_prs: 1,
              auto_merged_today: 2,
              auto_merged_total: 14,
              open_incidents: 1,
            },
            project_v2_ready: false,
            project_v2_detail: 'Project v2 mirror ready once granted: run `gh auth refresh -s project`',
            objectives: [
              {
                id: 'obj_1',
                repo_name: 'matthewmc1/darkfactory',
                app_name: 'darkfactory',
                display_name: 'darkfactory Control Plane',
                owner: 'matthewmc1',
                mission: 'Automate continuous risk-gated engineering.',
                manifest_path: '.darkfactory/objective.yaml',
                portfolio_weight: 100,
                north_star_metric: 'autonomous_pr_merge_rate_pct',
                north_star_target: 85,
                north_star_current: 45,
                north_star_unit: '%',
                north_star_source: 'manual',
                kpis: [],
                slo_guardrails: { error_rate_max_pct: 0.5, p95_latency_ms: 250, uptime_min_pct: 99.9, monthly_spend_cap_usd: 100 },
                workstreams: ['product', 'platform', 'sre', 'growth'],
                risk_overrides: {},
                observability: { gcp_service: 'darkfactory-hub', otel_service_name: 'darkfactory-gateway' },
                gap_score: 47,
                updated_at: '2026-12-17T19:00:00Z',
              },
            ],
            pr_reviews: [
              {
                id: 'prr_1',
                repo_name: 'matthewmc1/darkfactory',
                pr_number: 99,
                pr_url: 'https://github.com/matthewmc1/darkfactory/pull/99',
                title: 'Harden terraform VPC firewall',
                branch: 'agent/tf-fw',
                head_sha: 'abc1234',
                workstream: 'platform',
                builder_runner: 'claude-max',
                reviewer_runner: 'gemini-ultra',
                files_changed: 1,
                lines_changed: 18,
                touched_paths: ['infra/terraform/main.tf'],
                static_risk_floor: 'high',
                static_reasons: ['touches Terraform (.tf/.tfvars) infrastructure'],
                ai_risk_level: 'low',
                ai_verdict: 'approve',
                effective_risk: 'high',
                objective_score: 90,
                findings: [],
                review_summary: 'Escalated by defense-in-depth static floor.',
                ci_status: 'passing',
                ci_retry_count: 0,
                state: 'escalated_human',
                created_at: '2026-12-17T19:00:00Z',
                updated_at: '2026-12-17T19:00:00Z',
              },
            ],
            needs_human_issues: [],
            ai_ready_issues: [],
            incidents: [
              {
                id: 'inc_1',
                repo_name: 'matthewmc1/darkfactory',
                app_name: 'darkfactory',
                service_name: 'darkfactory-hub',
                source: 'gcp_monitoring',
                severity: 'P1',
                title: 'Cloud Run 5xx Spike',
                summary: '502 responses on /api',
                status: 'triaging',
                triage_notes: 'Correlated to recent commit.',
                created_at: '2026-12-17T19:00:00Z',
                updated_at: '2026-12-17T19:00:00Z',
              },
            ],
            workers: [
              {
                id: 'local-mac',
                hostname: 'factory-mac',
                os: 'darwin',
                arch: 'arm64',
                capabilities: ['claude-max', 'gemini-ultra', 'tmux'],
                max_slots: 3,
                active_slots: 1,
                status: 'online',
                last_heartbeat_at: '2026-12-17T19:00:00Z',
                registered_at: '2026-12-17T19:00:00Z',
              },
            ],
            jobs: [],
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
              autopilot_enabled: false,
              autopilot_max_parallel: 2,
              ntfy_topic: 'exotherm-ops',
              slack_webhook_url: '',
              macos_notify_enabled: true,
              github_sync_interval_min: 5,
              updated_at: '2026-12-16T11:00:00Z',
            },
            host: {
              hostname: 'factory-mac',
              os: 'darwin',
              arch: 'arm64',
              power_source: 'ac',
              on_battery: false,
              battery_percent: 100,
              battery_charging: false,
              disk_free_gb: 84,
              disk_warn_gb: 15,
              disk_low: false,
              worktree_count: 2,
              captured_at: '2026-12-16T11:00:00Z',
            },
            keep_awake: {
              supported: true,
              tool: 'caffeinate',
              active: true,
              mode: 'auto',
              pid: 4242,
              reason: 'protecting 1 active agent workload(s) from host sleep',
            },
            active_runs: 1,
            blocked_runs: 1,
            ready_tasks: 2,
            licenses: [
              {
                runner_id: 'claude-max',
                display_name: 'Claude Code (Pro Max)',
                license_mode: 'subscription_oauth',
                plan_label: 'Claude Pro / Max Subscription',
                model_override: 'opus',
                priority: 1,
                enabled: true,
                strip_api_keys: true,
                auto_failover_target: 'gemini-ultra',
                custom_binary: '',
                updated_at: '2026-12-16T11:00:00Z',
                probe: {
                  runner_id: 'claude-max',
                  binary: 'claude',
                  binary_path: '/Users/eng/.local/bin/claude',
                  installed: true,
                  version: '2.1.311 (Claude Code)',
                  authenticated: true,
                  auth_method: 'subscription_oauth',
                  status: 'ready',
                  status_detail: 'Authenticated via Claude Pro Max subscription.',
                  conflicting_api_key_envs: [],
                  checked_at: '2026-12-16T11:00:00Z',
                },
              },
              {
                runner_id: 'gemini-ultra',
                display_name: 'Antigravity (AGY · Google AI Ultra)',
                license_mode: 'subscription_oauth',
                plan_label: 'Google AI Ultra Subscription',
                model_override: '',
                priority: 2,
                enabled: true,
                strip_api_keys: true,
                auto_failover_target: 'claude-max',
                custom_binary: '',
                updated_at: '2026-12-16T11:00:00Z',
                probe: {
                  runner_id: 'gemini-ultra',
                  binary: 'agy',
                  installed: false,
                  desktop_installed: true,
                  authenticated: true,
                  auth_method: 'keychain_desktop',
                  status: 'cli_missing_desktop_ready',
                  status_detail: 'Antigravity Desktop is signed in; install agy CLI for unattended runs.',
                  conflicting_api_key_envs: [],
                  install_command: 'curl -fsSL https://antigravity.google/cli/install.sh | bash',
                  checked_at: '2026-12-16T11:00:00Z',
                },
              },
            ],
            integrations: [
              {
                id: 'github',
                name: 'GitHub (gh CLI)',
                category: 'vcs',
                installed: true,
                connected: true,
                identity: 'matthewmc1',
                status_detail: 'Authenticated as matthewmc1.',
              },
            ],
            events: [
              {
                id: 1,
                kind: 'keep_awake',
                severity: 'info',
                summary: 'Keep-awake (caffeinate): active=true',
                created_at: '2026-12-16T11:00:00Z',
              },
            ],
            readiness_score: 85,
            readiness_items: [
              {
                id: 'primary_license',
                label: 'Licensed Agent CLI Authenticated (Claude / AGY)',
                ok: true,
                detail: 'Claude Pro Max authenticated.',
              },
            ],
          });
        }
        if (url.includes('/api/v1/me')) {
          return ok({
            principal: {
              uid: 1001,
              username: 'eng-one',
              tailscale_login: 'eng1@example.invalid',
              role: 'admin',
            },
            disk_free_gb: 84,
            disk_warn_gb: 15,
            vapid_enabled: true,
          });
        }
        if (url.includes('/api/v1/harnesses')) {
          return ok({
            harnesses: [
              { id: 'gemini-ultra', name: 'Antigravity (AGY)', short_label: 'AGY', binary: 'agy', installed: true, default_model: 'gemini-ultra', category: 'ide_agent', description: 'AGY', supports_mcp: true, supports_agents_md: true, managed_runnable: true },
              { id: 'claude-max', name: 'Claude Code', short_label: 'Claude', binary: 'claude', installed: true, default_model: 'claude-opus', category: 'cli_harness', description: 'Claude', supports_mcp: true, supports_agents_md: true, managed_runnable: true },
              { id: 'pi', name: 'Pi Coding Agent', short_label: 'Pi', binary: 'pi', installed: true, default_model: 'multi-provider', category: 'terminal_harness', description: 'Pi', supports_mcp: true, supports_agents_md: true, managed_runnable: true },
            ],
            multiplexers: [
              { id: 'herdr', name: 'herdr', binary: 'herdr', installed: true },
              { id: 'tmux', name: 'tmux', binary: 'tmux', installed: true },
            ],
            github_cli_installed: true,
            jj_installed: true,
          });
        }
        if (url.includes('/api/v1/changes/batches')) {
          return ok({
            batches: [
              {
                id: 'bat_1',
                repo_name: 'matthewmc1/darkfactory',
                change_ids: ['kxyr4m8n', 'mnqp7z2v'],
                status: 'landed',
                bisect_steps: 0,
                throughput_per_day_est: 7200,
                note: 'Speculative batch landed atomically.',
                created_at: '2026-12-10T21:00:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/changes')) {
          return ok({
            changes: [
              {
                id: 'chg_1',
                change_id: 'kxyr4m8n',
                stack_id: 'stk_1',
                repo_name: 'matthewmc1/darkfactory',
                task_id: 'DF-101',
                title: 'Add latency percentiles rollup',
                intent_summary: 'Compute p50/p95 rollups across ring buffer.',
                author_harness: 'pi',
                reviewer_harness: 'claude-max',
                scope_paths: ['matthewmc1/darkfactory:internal/services/**'],
                vcs_mode: 'jj-colocated',
                risk_tier: 'tier1_adversarial',
                risk_reasons: ['Service module change'],
                conflict_state: 'clean',
                train_state: 'queued',
                verification: { adversarial_verdict: 'passed' },
                created_at: '2026-12-10T21:00:00Z',
                updated_at: '2026-12-10T21:00:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/projects/blueprints')) {
          return ok({ blueprints: [] });
        }
        if (url.includes('/api/v1/projects/repo_1/adrs')) {
          return ok({
            adrs: [
              {
                id: 'adr_1',
                repo_id: 'repo_1',
                repo_name: 'matthewmc1/darkfactory',
                number: 1,
                title: 'Two-tier isolated worktree broker',
                status: 'accepted',
                context_markdown: 'Isolate parallel runs cleanly.',
                decision_markdown: 'Use sibling worktrees + herdr/tmux.',
                guardrails: ['Stay inside scope_paths.'],
                design_rules: ['Warm paper light mode.'],
                author_login: 'eng1@example.invalid',
                created_at: '2026-12-09T20:00:00Z',
                updated_at: '2026-12-09T20:00:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/projects/repo_1/issues')) {
          return ok({
            issues: [
              {
                id: 'iss_1',
                repo_id: 'repo_1',
                repo_name: 'matthewmc1/darkfactory',
                github_number: 14,
                title: 'Add herdr session watchdog metrics',
                body_markdown: 'Expose reconnect latency.',
                state: 'open',
                priority: 1,
                labels: ['herdr', 'p1'],
                html_url: 'https://github.com/matthewmc1/darkfactory/issues/14',
                source: 'github',
                updated_at: '2026-12-09T20:00:00Z',
              },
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
                client_name: 'Exotherm Platform',
                oversight_tier: 'architectural',
                vcs_mode: 'jj-colocated',
                github_repo: 'matthewmc1/darkfactory',
                local_path: '/tmp/darkfactory',
                default_branch: 'main',
                default_runner: 'claude-max',
                blueprint: 'go-react-service',
                direction_markdown: 'Zero-trust parallel software factory.',
                design_standards: 'Editorial light mode + race-tested Go.',
                guardrail_profile: 'strict',
                preferred_backend: 'herdr',
                max_parallel_runs: 4,
                rollout_stages: ['preview', 'staging', 'production'],
                owner_uid: 1001,
                created_at: '2026-12-09T21:00:00Z',
                git_valid: true,
                has_pipeline: true,
                has_architecture_md: true,
                head_sha: '5c2d535',
                current_branch: 'main',
                active_runs: 1,
                linked_repos: [],
                guardrail_count: 4,
                adr_total: 1,
                adr_accepted: 1,
                adr_proposed: 0,
                open_issues: 1,
                tasks_total: 2,
                tasks_planned: 1,
                tasks_in_progress: 1,
                tasks_done: 0,
                ready_wave_task_ids: ['DF-101'],
                oversight_score: 95,
                queued_changes: 1,
                landed_changes: 6,
                latest_rollout: {
                  id: 'rel_1',
                  repo_name: 'matthewmc1/darkfactory',
                  version: 'v0.6.0-rc1',
                  stage: 'staging',
                  status: 'verifying',
                  summary: 'Merge train & multi-harness UX',
                  linked_task_ids: ['DF-101'],
                  pr_urls: [],
                  health_snapshot: { healthy_services: 1, avg_latency_ms: 12 },
                  created_by_login: 'eng1@example.invalid',
                  created_at: '2026-12-09T20:00:00Z',
                  updated_at: '2026-12-09T20:00:00Z',
                },
                healthy_services: 1,
                total_services: 1,
              },
            ],
          });
        }
        if (url.includes('/api/v1/insights')) {
          return ok({
            insights: [
              {
                id: 'ins_wave_1',
                severity: 'opportunity',
                category: 'parallelism',
                repo: 'matthewmc1/darkfactory',
                client_name: 'Exotherm Platform',
                title: '2 conflict-free tasks ready for parallel herdr wave',
                detail: 'Tasks declare disjoint scope_paths.',
                action_kind: 'launch_wave',
                action_label: 'Launch 2 in Parallel',
                action_payload: { repo_id: 'repo_1', task_ids: ['DF-101'] },
                handoff: {
                  recommended_harness: 'gemini-ultra',
                  workdir: '/tmp/darkfactory',
                  prompt_brief: 'Coordinate parallel wave in matthewmc1/darkfactory.',
                  commands: {
                    agy: 'cd "/tmp/darkfactory" && agy --prompt "Coordinate"',
                    pi: 'cd "/tmp/darkfactory" && pi "Coordinate"',
                    claude: 'cd "/tmp/darkfactory" && claude "Coordinate"',
                  },
                  deep_links: { agy: 'antigravity://file/tmp/darkfactory' },
                },
              },
            ],
          });
        }
        if (url.includes('/api/v1/rollouts/timeline')) {
          return ok({
            events: [
              {
                id: 1,
                rollout_id: 'rel_1',
                repo_name: 'matthewmc1/darkfactory',
                stage: 'staging',
                event_type: 'promoted',
                actor_login: 'eng1@example.invalid',
                note: 'Promoted v0.6.0-rc1 to staging',
                metrics: { avg_latency_ms: 12 },
                created_at: '2026-12-09T20:10:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/rollouts')) {
          return ok({
            rollouts: [
              {
                id: 'rel_1',
                repo_name: 'matthewmc1/darkfactory',
                version: 'v0.6.0-rc1',
                stage: 'staging',
                status: 'verifying',
                commit_sha: '5c2d535',
                summary: 'Merge train & multi-harness UX',
                linked_task_ids: ['DF-101'],
                pr_urls: [],
                health_snapshot: { healthy_services: 1, avg_latency_ms: 12 },
                created_by_login: 'eng1@example.invalid',
                created_at: '2026-12-09T20:00:00Z',
                updated_at: '2026-12-09T20:00:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/approvals')) {
          return ok({
            approvals: [
              {
                id: 'apr_1',
                run_id: 'run_1',
                owner_uid: 1001,
                kind: 'destructive_cmd',
                summary: 'Apply checkout migration',
                command_preview: 'prisma migrate deploy',
                status: 'pending',
                created_at: '2026-12-08T21:00:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/tasks/DF-101/activity')) {
          return ok({
            activity: [
              {
                id: 1,
                task_id: 'DF-101',
                actor_login: 'eng1@example.invalid',
                kind: 'comment',
                body: 'Keep 24h TTL index on replay table.',
                created_at: '2026-12-08T21:01:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/tasks/DF-101/subtasks')) {
          return ok({ subtasks: [] });
        }
        if (url.includes('/api/v1/tasks/DF-101')) {
          return ok({
            id: 'DF-101',
            repo: 'matthewmc1/darkfactory',
            title: 'Add idempotency middleware',
            spec_markdown: 'Implement idempotency header',
            status: 'planned',
            priority: 1,
            labels: ['planned', 'backend'],
            scope_paths: ['matthewmc1/darkfactory:internal/payments/**'],
            depends_on: [],
            github_issue_number: 42,
            preferred_harness: 'pi',
            lease_mode: 'none',
            created_by_login: 'eng1@example.invalid',
            created_at: '2026-12-08T21:00:00Z',
            updated_at: '2026-12-08T21:00:00Z',
          });
        }
        if (url.includes('/api/v1/tasks')) {
          return ok({
            tasks: [
              {
                id: 'DF-101',
                repo: 'matthewmc1/darkfactory',
                title: 'Add idempotency middleware',
                spec_markdown: 'Implement idempotency header',
                status: 'planned',
                priority: 1,
                labels: ['planned', 'backend'],
                scope_paths: ['matthewmc1/darkfactory:internal/payments/**'],
                depends_on: [],
                github_issue_number: 42,
                preferred_harness: 'pi',
                lease_mode: 'none',
                created_by_login: 'eng1@example.invalid',
                created_at: '2026-12-08T21:00:00Z',
                updated_at: '2026-12-08T21:00:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/scope-locks')) {
          return ok({ locks: [] });
        }
        if (url.includes('/api/v1/services')) {
          return ok({
            services: [
              {
                id: 'stg-1',
                name: 'api-gateway (staging)',
                kind: 'staging',
                compose_project: 'staging-api-gateway',
                status: 'healthy',
                http_code: 200,
                containers: 3,
                latency_ms: 12,
                history: [
                  { id: 1, service_id: 'stg-1', status: 'healthy', http_code: 200, latency_ms: 11, checked_at: '2026-12-08T21:00:00Z' },
                  { id: 2, service_id: 'stg-1', status: 'healthy', http_code: 200, latency_ms: 12, checked_at: '2026-12-08T21:01:00Z' },
                ],
                checked_at: '2026-12-08T21:01:00Z',
              },
            ],
          });
        }
        if (url.includes('/api/v1/runs')) {
          return ok({
            runs: [
              {
                id: 'run_1',
                task_id: 'DF-101',
                owner_uid: 1001,
                owner_login: 'eng1@example.invalid',
                repo: 'matthewmc1/darkfactory',
                branch: 'df/idempotency',
                worktree_path: '/tmp/wt1',
                linked_worktrees: [],
                title: 'Add idempotency middleware',
                prompt: 'Implement idempotency',
                backend: 'herdr',
                backend_session_id: 't1',
                active_runner: 'pi',
                active_model: 'multi-provider',
                resume_ids: {},
                state: 'blocked_approval',
                port_base: 20000,
                compose_project: 'df-eng1-1',
                failover_timestamps: [],
                created_at: '2026-12-08T21:00:00Z',
                updated_at: '2026-12-08T21:00:00Z',
              },
            ],
          });
        }
        return ok({});
      }),
    );
  });

  it('renders Projects + Open-in-AGY/Pi popover, Merge Train, Tasks, Sessions, Services, and Oversight Inbox', async () => {
    render(<App />);

    // Default Projects Hub renders Oversight Score, Actionable Insights & Open in AGY popover.
    await waitFor(() => {
      expect(screen.getByText('Factory Projects')).toBeInTheDocument();
      expect(screen.getByText('2 conflict-free tasks ready for parallel herdr wave')).toBeInTheDocument();
      expect(screen.getAllByText('95/100').length).toBeGreaterThan(0);
    });

    // Open embedded "Open in AGY" tooling popover directly from an insight row & verify Pi + AGY options.
    const openBtns = screen.getAllByRole('button', { name: /Open in AGY, Pi, or agent harness/i });
    fireEvent.click(openBtns[0]!);
    await waitFor(() => {
      expect(screen.getByText('Antigravity (AGY)')).toBeInTheDocument();
      expect(screen.getByText('Pi Coding Agent (pi)')).toBeInTheDocument();
      expect(screen.getByText('Claude Code (claude)')).toBeInTheDocument();
    });

    // Navigate to Speculative Merge Train and verify Change-ID stack & velocity render.
    const trainButtons = screen.getAllByRole('button', { name: /Merge Train/i });
    fireEvent.click(trainButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Speculative Merge Train')).toBeInTheDocument();
      expect(screen.getByText('kxyr4m8n')).toBeInTheDocument();
      expect(screen.getByText('Add latency percentiles rollup')).toBeInTheDocument();
    });

    // Switch to Tasks tab, verify GitHub badge & Task Detail Drawer.
    const tasksButtons = screen.getAllByRole('button', { name: /Tasks/i });
    fireEvent.click(tasksButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('DF-101')).toBeInTheDocument();
      expect(screen.getByText('internal/payments/**')).toBeInTheDocument();
      expect(screen.getByText('GH #42')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByText('Add idempotency middleware'));
    await waitFor(() => {
      expect(screen.getByText('Keep 24h TTL index on replay table.')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /Close task drawer/i }));

    // Switch to Sessions tab and verify multi-harness Pi session renders.
    const sessButtons = screen.getAllByRole('button', { name: /Sessions/i });
    fireEvent.click(sessButtons[0]!);
    await waitFor(() => {
      expect(screen.getByPlaceholderText(/Filter sessions by title/i)).toBeInTheDocument();
      expect(screen.getByText('Add idempotency middleware')).toBeInTheDocument();
    });

    // Switch to Services & Rollouts tab.
    const svcButtons = screen.getAllByRole('button', { name: /Services/i });
    fireEvent.click(svcButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Services & Rollouts')).toBeInTheDocument();
      expect(screen.getByText('v0.6.0-rc1')).toBeInTheDocument();
      expect(screen.getByText('api-gateway (staging)')).toBeInTheDocument();
    });

    // Switch to Ops & Licenses tab and verify Anti-Sleep Shield, Claude Pro Max & AGY license cards.
    const opsButtons = screen.getAllByRole('button', { name: /Ops & Licenses/i });
    fireEvent.click(opsButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Ops, Licenses & Monitoring')).toBeInTheDocument();
      expect(screen.getByText('Prevent Host & Agent Sleep')).toBeInTheDocument();
      expect(screen.getByText('Claude Code (Pro Max)')).toBeInTheDocument();
      expect(screen.getByText('Antigravity (AGY · Google AI Ultra)')).toBeInTheDocument();
      expect(screen.getByText('Factory Autopilot')).toBeInTheDocument();
    });

    // Switch to Factory Loop & SRE tab and verify defense-in-depth PR queue, objectives & SRE incidents.
    const loopButtons = screen.getAllByRole('button', { name: /Factory Loop & SRE/i });
    fireEvent.click(loopButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Autonomous Factory Loop & SRE Plane')).toBeInTheDocument();
      expect(screen.getByText('Harden terraform VPC firewall')).toBeInTheDocument();
      expect(screen.getByText('darkfactory Control Plane')).toBeInTheDocument();
      expect(screen.getByText('Cloud Run 5xx Spike')).toBeInTheDocument();
    });

    // Switch to Oversight Inbox and verify pending approval renders.
    const inboxButtons = screen.getAllByRole('button', { name: /Oversight Inbox/i });
    fireEvent.click(inboxButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Apply checkout migration')).toBeInTheDocument();
    });
  });
});
