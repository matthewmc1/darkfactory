import type {
  Approval,
  MeResponse,
  Run,
  ScopeLock,
  ServiceStatus,
  SessionInspectResp,
  TaskItem,
} from './types';

function shareQuery(): string {
  const params = new URLSearchParams(window.location.search);
  const tok = params.get('share');
  return tok ? `share=${encodeURIComponent(tok)}` : '';
}

function withShare(url: string): string {
  const sq = shareQuery();
  if (!sq) return url;
  return url.includes('?') ? `${url}&${sq}` : `${url}?${sq}`;
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(withShare(url), {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  const text = await resp.text();
  let parsed: unknown = {};
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = { error: text };
    }
  }
  if (!resp.ok) {
    const errObj = parsed as { error?: string; message?: string };
    throw new Error(errObj.message || errObj.error || `HTTP ${resp.status}`);
  }
  return parsed as T;
}

export const api = {
  me: () => request<MeResponse>('/api/v1/me'),
  listRuns: () => request<{ runs: Run[] }>('/api/v1/runs').then((r) => r.runs),
  inspectRun: (id: string) => request<SessionInspectResp>(`/api/v1/runs/${encodeURIComponent(id)}`),
  spawnRun: (payload: {
    task_id?: string;
    repo: string;
    title: string;
    prompt: string;
    runner: string;
    simulate_only?: boolean;
  }) => request<Run>('/api/v1/runs', { method: 'POST', body: JSON.stringify(payload) }),
  sendInput: (id: string, text: string) =>
    request<{ ok: boolean }>(`/api/v1/runs/${encodeURIComponent(id)}/input`, {
      method: 'POST',
      body: JSON.stringify({ text }),
    }),
  interruptRun: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/runs/${encodeURIComponent(id)}/interrupt`, { method: 'POST' }),
  stopRun: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/runs/${encodeURIComponent(id)}/stop`, { method: 'POST' }),
  switchModel: (id: string, targetRunner?: string, reason?: string) =>
    request<{ to_runner: string; checkpoint_sha?: string; handoff_path: string }>(
      `/api/v1/runs/${encodeURIComponent(id)}/switch-model`,
      {
        method: 'POST',
        body: JSON.stringify({ target_runner: targetRunner, reason }),
      },
    ),
  createShare: (id: string) =>
    request<{ share_url: string; expires_at: string; mode: string }>(
      `/api/v1/runs/${encodeURIComponent(id)}/share`,
      { method: 'POST' },
    ),

  listApprovals: (pendingOnly = false) =>
    request<{ approvals: Approval[] }>(`/api/v1/approvals?pending=${pendingOnly}`).then(
      (r) => r.approvals,
    ),
  resolveApproval: (id: string, decision: 'approved' | 'denied', note = '') =>
    request<Approval>(`/api/v1/approvals/${encodeURIComponent(id)}/resolve`, {
      method: 'POST',
      body: JSON.stringify({ decision, note }),
    }),

  listTasks: () => request<{ tasks: TaskItem[] }>('/api/v1/tasks').then((r) => r.tasks),
  listScopeLocks: () => request<{ locks: ScopeLock[] }>('/api/v1/scope-locks').then((r) => r.locks),
  createTask: (payload: {
    repo: string;
    title: string;
    spec_markdown: string;
    priority: number;
    labels: string[];
    scope_paths: string[];
    depends_on: string[];
  }) => request<TaskItem>('/api/v1/tasks', { method: 'POST', body: JSON.stringify(payload) }),
  transitionTask: (id: string, status: TaskItem['status'], summary?: string) =>
    request<TaskItem>(`/api/v1/tasks/${encodeURIComponent(id)}/transition`, {
      method: 'POST',
      body: JSON.stringify({ status, summary }),
    }),
  releaseTask: (id: string, reason: string) =>
    request<TaskItem>(`/api/v1/tasks/${encodeURIComponent(id)}/release`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),

  listServices: () => request<{ services: ServiceStatus[] }>('/api/v1/services').then((r) => r.services),
  serviceLogs: (project: string) =>
    request<{ project: string; logs: string }>(`/api/v1/services/${encodeURIComponent(project)}/logs`),
  restartService: (project: string) =>
    request<{ ok: boolean }>(`/api/v1/services/${encodeURIComponent(project)}/restart`, {
      method: 'POST',
    }),

  getVAPIDKey: () => request<{ public_key: string }>('/api/v1/push/vapid-key'),
  subscribePush: (sub: PushSubscriptionJSON, deviceLabel: string) =>
    request<{ ok: boolean }>('/api/v1/push/subscribe', {
      method: 'POST',
      body: JSON.stringify({
        endpoint: sub.endpoint,
        device_label: deviceLabel,
        keys: sub.keys,
      }),
    }),
};

export function wsURL(path: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}${withShare(path)}`;
}
