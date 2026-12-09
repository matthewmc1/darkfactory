import type {
  Approval,
  CheckpointResp,
  DriftCheckResp,
  MeResponse,
  PolicyCheckResp,
  RegisteredRepo,
  Run,
  ScopeLock,
  ServiceStatus,
  SessionInspectResp,
  ShareLinkRecord,
  TaskActivityEntry,
  TaskItem,
  TeardownResp,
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

  // Runs & Sessions
  listRuns: () => request<{ runs: Run[] }>('/api/v1/runs').then((r) => r.runs),
  inspectRun: (id: string) => request<SessionInspectResp>(`/api/v1/runs/${encodeURIComponent(id)}`),
  spawnRun: (payload: {
    task_id?: string;
    repo: string;
    base_branch?: string;
    backend?: string;
    isolate_network?: boolean;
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
  resumeRun: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/runs/${encodeURIComponent(id)}/resume`, { method: 'POST' }),
  stopRun: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/runs/${encodeURIComponent(id)}/stop`, { method: 'POST' }),
  deleteRun: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/runs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  switchModel: (id: string, targetRunner?: string, reason?: string) =>
    request<{ to_runner: string; checkpoint_sha?: string; handoff_path: string }>(
      `/api/v1/runs/${encodeURIComponent(id)}/switch-model`,
      {
        method: 'POST',
        body: JSON.stringify({ target_runner: targetRunner, reason }),
      },
    ),
  squashWIP: (id: string, finalMessage: string, baseBranch = 'main') =>
    request<{ sha: string }>(`/api/v1/runs/${encodeURIComponent(id)}/squash`, {
      method: 'POST',
      body: JSON.stringify({ final_message: finalMessage, base_branch: baseBranch }),
    }),
  checkPolicy: (id: string, command: string, enforceGate = false) =>
    request<PolicyCheckResp>(`/api/v1/runs/${encodeURIComponent(id)}/policy-check`, {
      method: 'POST',
      body: JSON.stringify({ command, enforce_gate: enforceGate }),
    }),
  checkDrift: (id: string) =>
    request<DriftCheckResp>(`/api/v1/runs/${encodeURIComponent(id)}/drift-check`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  checkpointRun: (id: string, note = 'manual') =>
    request<CheckpointResp>(`/api/v1/runs/${encodeURIComponent(id)}/checkpoint`, {
      method: 'POST',
      body: JSON.stringify({ note }),
    }),
  teardownRun: (id: string, force = false) =>
    request<TeardownResp>(`/api/v1/runs/${encodeURIComponent(id)}/teardown`, {
      method: 'POST',
      body: JSON.stringify({ force }),
    }),
  listShares: (id: string) =>
    request<{ shares: ShareLinkRecord[] }>(`/api/v1/runs/${encodeURIComponent(id)}/shares`).then(
      (r) => r.shares,
    ),
  createShare: (id: string) =>
    request<{ share_url: string; expires_at: string; mode: string }>(
      `/api/v1/runs/${encodeURIComponent(id)}/share`,
      { method: 'POST' },
    ),
  revokeShare: (runId: string, hash: string) =>
    request<{ ok: boolean }>(
      `/api/v1/runs/${encodeURIComponent(runId)}/shares/${encodeURIComponent(hash)}`,
      { method: 'DELETE' },
    ),

  // Approvals
  listApprovals: (pendingOnly = false) =>
    request<{ approvals: Approval[] }>(`/api/v1/approvals?pending=${pendingOnly}`).then(
      (r) => r.approvals,
    ),
  resolveApproval: (id: string, decision: 'approved' | 'denied', note = '') =>
    request<Approval>(`/api/v1/approvals/${encodeURIComponent(id)}/resolve`, {
      method: 'POST',
      body: JSON.stringify({ decision, note }),
    }),

  // Shared AI-Native Tasks
  listTasks: () => request<{ tasks: TaskItem[] }>('/api/v1/tasks').then((r) => r.tasks),
  listReadyTasks: () => request<{ tasks: TaskItem[] }>('/api/v1/tasks/ready').then((r) => r.tasks),
  getTask: (id: string) => request<TaskItem>(`/api/v1/tasks/${encodeURIComponent(id)}`),
  listScopeLocks: () => request<{ locks: ScopeLock[] }>('/api/v1/scope-locks').then((r) => r.locks),
  createTask: (payload: {
    parent_id?: string;
    repo: string;
    title: string;
    spec_markdown: string;
    priority: number;
    labels: string[];
    scope_paths: string[];
    depends_on: string[];
  }) => request<TaskItem>('/api/v1/tasks', { method: 'POST', body: JSON.stringify(payload) }),
  updateTask: (
    id: string,
    payload: {
      title?: string;
      spec_markdown?: string;
      priority?: number;
      labels?: string[];
      scope_paths?: string[];
      depends_on?: string[];
      update_labels?: boolean;
      update_scopes?: boolean;
      update_deps?: boolean;
    },
  ) =>
    request<TaskItem>(`/api/v1/tasks/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteTask: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/tasks/${encodeURIComponent(id)}`, { method: 'DELETE' }),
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
  taskActivity: (id: string) =>
    request<{ activity: TaskActivityEntry[] }>(`/api/v1/tasks/${encodeURIComponent(id)}/activity`).then(
      (r) => r.activity,
    ),
  addTaskComment: (id: string, body: string) =>
    request<TaskActivityEntry>(`/api/v1/tasks/${encodeURIComponent(id)}/comments`, {
      method: 'POST',
      body: JSON.stringify({ body }),
    }),
  listSubtasks: (id: string) =>
    request<{ subtasks: TaskItem[] }>(`/api/v1/tasks/${encodeURIComponent(id)}/subtasks`).then(
      (r) => r.subtasks,
    ),

  // Services & Probes
  listServices: (probe = true) =>
    request<{ services: ServiceStatus[] }>(`/api/v1/services?probe=${probe}`).then((r) => r.services),
  createServiceProbe: (payload: {
    name: string;
    kind: 'staging' | 'preview' | 'external';
    compose_project?: string;
    health_url: string;
    preview_url?: string;
    repo?: string;
  }) => request<ServiceStatus>('/api/v1/services/probes', { method: 'POST', body: JSON.stringify(payload) }),
  deleteServiceProbe: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/services/probes/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Registered Repositories
  listRepos: () => request<{ repos: RegisteredRepo[] }>('/api/v1/repos').then((r) => r.repos),
  registerRepo: (payload: {
    name: string;
    local_path: string;
    default_branch?: string;
    default_runner?: string;
  }) => request<RegisteredRepo>('/api/v1/repos', { method: 'POST', body: JSON.stringify(payload) }),
  deleteRepo: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/repos/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  initRepo: (id: string, force = false) =>
    request<{ scaffold: { created: string[]; skipped: string[] }; repo: RegisteredRepo }>(
      `/api/v1/repos/${encodeURIComponent(id)}/init`,
      { method: 'POST', body: JSON.stringify({ force }) },
    ),
  serviceLogs: (project: string) =>
    request<{ project: string; logs: string }>(`/api/v1/services/${encodeURIComponent(project)}/logs`),
  serviceUp: (project: string) =>
    request<{ ok: boolean }>(`/api/v1/services/${encodeURIComponent(project)}/up`, { method: 'POST' }),
  serviceDown: (project: string) =>
    request<{ ok: boolean }>(`/api/v1/services/${encodeURIComponent(project)}/down`, { method: 'POST' }),
  restartService: (project: string) =>
    request<{ ok: boolean }>(`/api/v1/services/${encodeURIComponent(project)}/restart`, { method: 'POST' }),

  // Push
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
