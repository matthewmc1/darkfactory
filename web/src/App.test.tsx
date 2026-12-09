import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

describe('darkfactory light-mode PWA', () => {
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
                head_sha: '3fe1577',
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
                latest_rollout: {
                  id: 'rel_1',
                  repo_name: 'matthewmc1/darkfactory',
                  version: 'v0.5.0-rc1',
                  stage: 'staging',
                  status: 'verifying',
                  summary: 'Factory projects & rollout tracker',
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
                title: '2 conflict-free tasks ready for parallel herdr wave',
                detail: 'Tasks declare disjoint scope_paths.',
                action_kind: 'launch_wave',
                action_label: 'Launch 2 in Parallel',
                action_payload: { repo_id: 'repo_1', task_ids: ['DF-101'] },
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
                note: 'Promoted v0.5.0-rc1 to staging',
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
                version: 'v0.5.0-rc1',
                stage: 'staging',
                status: 'verifying',
                commit_sha: '3fe1577',
                summary: 'Factory projects & rollout tracker',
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
            repo: 'org/billing-api',
            title: 'Add idempotency middleware',
            spec_markdown: 'Implement idempotency header',
            status: 'planned',
            priority: 1,
            labels: ['planned', 'backend'],
            scope_paths: ['org/billing-api:internal/payments/**'],
            depends_on: [],
            github_issue_number: 42,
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
                repo: 'org/billing-api',
                title: 'Add idempotency middleware',
                spec_markdown: 'Implement idempotency header',
                status: 'planned',
                priority: 1,
                labels: ['planned', 'backend'],
                scope_paths: ['org/billing-api:internal/payments/**'],
                depends_on: [],
                github_issue_number: 42,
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
                repo: 'org/billing-api',
                branch: 'df/idempotency',
                worktree_path: '/tmp/wt1',
                linked_worktrees: [],
                title: 'Add idempotency middleware',
                prompt: 'Implement idempotency',
                backend: 'herdr',
                backend_session_id: 't1',
                active_runner: 'claude-max',
                active_model: 'claude-opus',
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

  it('renders Projects hub with insights/ADRs/issues, Inbox, Tasks, Sessions, and Services & Rollouts', async () => {
    render(<App />);

    // Default Projects Hub renders Actionable Insights + Project Overview.
    await waitFor(() => {
      expect(screen.getByText('Factory Projects')).toBeInTheDocument();
      expect(screen.getByText('2 conflict-free tasks ready for parallel herdr wave')).toBeInTheDocument();
      expect(screen.getAllByText('matthewmc1/darkfactory').length).toBeGreaterThan(0);
    });

    // Open Architecture & ADRs sub-tab and verify ADR renders.
    fireEvent.click(screen.getByRole('button', { name: /Architecture & ADRs/i }));
    await waitFor(() => {
      expect(screen.getByText('Two-tier isolated worktree broker')).toBeInTheDocument();
    });

    // Open GitHub & Key Issues sub-tab and verify issue renders.
    fireEvent.click(screen.getByRole('button', { name: /GitHub & Key Issues/i }));
    await waitFor(() => {
      expect(screen.getByText('Add herdr session watchdog metrics')).toBeInTheDocument();
    });

    // Open New Project Wizard and verify step 1 dialog opens cleanly.
    const newProjectBtns = screen.getAllByRole('button', { name: /New Project/i });
    fireEvent.click(newProjectBtns[0]!);
    await waitFor(() => {
      expect(screen.getByRole('dialog', { name: /New Factory Project Wizard/i })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /Close project wizard/i }));

    // Switch to Inbox tab, verify approval card renders.
    const inboxButtons = screen.getAllByRole('button', { name: /Inbox/i });
    fireEvent.click(inboxButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Apply checkout migration')).toBeInTheDocument();
    });

    // Switch to Tasks tab, open Task Detail Drawer, verify GitHub badge & comment.
    const tasksButtons = screen.getAllByRole('button', { name: /Tasks/i });
    fireEvent.click(tasksButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('DF-101')).toBeInTheDocument();
      expect(screen.getByText('internal/payments/**')).toBeInTheDocument();
      expect(screen.getByText('GH #42')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByText('Add idempotency middleware'));
    await waitFor(() => {
      expect(screen.getByText('org/billing-api:internal/payments/**')).toBeInTheDocument();
      expect(screen.getByText('Keep 24h TTL index on replay table.')).toBeInTheDocument();
    });

    // Close drawer, switch to Sessions tab, verify filterable Sessions workbench.
    fireEvent.click(screen.getByRole('button', { name: /Close task drawer/i }));
    const sessButtons = screen.getAllByRole('button', { name: /Sessions/i });
    fireEvent.click(sessButtons[0]!);
    await waitFor(() => {
      expect(screen.getByPlaceholderText(/Filter sessions by title/i)).toBeInTheDocument();
      expect(screen.getByText('Add idempotency middleware')).toBeInTheDocument();
    });

    // Switch to Services & Rollouts tab, verify live healthy telemetry, rollout pipeline & ledger.
    const svcButtons = screen.getAllByRole('button', { name: /Services/i });
    fireEvent.click(svcButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Services & Rollouts')).toBeInTheDocument();
      expect(screen.getByText('v0.5.0-rc1')).toBeInTheDocument();
      expect(screen.getByText('Promoted v0.5.0-rc1 to staging')).toBeInTheDocument();
      expect(screen.getByText('api-gateway (staging)')).toBeInTheDocument();
      expect(screen.getByLabelText('Latency trend')).toBeInTheDocument();
    });
  });
});
