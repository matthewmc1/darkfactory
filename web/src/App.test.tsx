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
        if (url.includes('/api/v1/repos')) {
          return ok({
            repos: [
              {
                id: 'repo_1',
                name: 'matthewmc1/darkfactory',
                local_path: '/tmp/darkfactory',
                default_branch: 'main',
                default_runner: 'claude-max',
                owner_uid: 1001,
                created_at: '2026-12-09T21:00:00Z',
                git_valid: true,
                has_pipeline: true,
                head_sha: '5255d59',
                current_branch: 'main',
                active_runs: 1,
                linked_repos: [],
                guardrail_count: 4,
              },
            ],
          });
        }
        return ok({});
      }),
    );
  });

  it('renders Inbox, Task List + Detail Drawer, and Services with sparklines', async () => {
    render(<App />);

    await waitFor(() => {
      expect(screen.getByText('Apply checkout migration')).toBeInTheDocument();
    });

    // Switch to Tasks tab, open Task Detail Drawer, verify comment renders.
    const tasksButtons = screen.getAllByRole('button', { name: /Tasks/i });
    fireEvent.click(tasksButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('DF-101')).toBeInTheDocument();
      expect(screen.getByText('internal/payments/**')).toBeInTheDocument();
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

    // Switch to Services tab, verify live healthy telemetry + sparkline.
    const svcButtons = screen.getAllByRole('button', { name: /Services/i });
    fireEvent.click(svcButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('api-gateway (staging)')).toBeInTheDocument();
      expect(screen.getByText('healthy')).toBeInTheDocument();
      expect(screen.getByLabelText('Latency trend')).toBeInTheDocument();
    });

    // Switch to Repos tab, verify registered repository & pipeline badge render.
    const repoButtons = screen.getAllByRole('button', { name: /Repos/i });
    fireEvent.click(repoButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('matthewmc1/darkfactory')).toBeInTheDocument();
      expect(screen.getByText('pipeline.yaml')).toBeInTheDocument();
    });
  });
});
