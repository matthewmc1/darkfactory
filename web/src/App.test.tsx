import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

describe('darkfactory PWA', () => {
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
                containers: 3,
                latency_ms: 12,
                checked_at: '2026-12-08T21:00:00Z',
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

  it('renders Triage Inbox approval, Tasks Board with scope locks, and live Services', async () => {
    render(<App />);

    await waitFor(() => {
      expect(screen.getByText('Apply checkout migration')).toBeInTheDocument();
    });
    expect(screen.getByText(/prisma migrate deploy/)).toBeInTheDocument();

    // Switch to Tasks Board tab and verify shared task + scope lock chip render.
    const tasksButtons = screen.getAllByRole('button', { name: /Tasks/i });
    fireEvent.click(tasksButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('DF-101')).toBeInTheDocument();
      expect(screen.getByText('org/billing-api:internal/payments/**')).toBeInTheDocument();
    });

    // Switch to Services tab and verify staging Compose status renders.
    const svcButtons = screen.getAllByRole('button', { name: /Services/i });
    fireEvent.click(svcButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('api-gateway (staging)')).toBeInTheDocument();
      expect(screen.getByText('healthy')).toBeInTheDocument();
    });
  });
});
