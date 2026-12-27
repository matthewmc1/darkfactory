import type {
  ActionableInsight,
  Approval,
  AuditFinding,
  AuditRunReport,
  AutomationSession,
  BlueprintSpec,
  ChangeUnit,
  CheckpointResp,
  DriftCheckResp,
  FactoryLoopConfig,
  FactoryOpsConfig,
  FactoryProject,
  FactoryStatusResponse,
  HarnessCatalog,
  HarnessLicenseStatus,
  JiraConfig,
  JiraConnectionStatus,
  JiraTicket,
  MeResponse,
  MergeBatch,
  OpsStatusResponse,
  OrcaHandoffResult,
  OrcaRuntimeStatus,
  OrcaSyncResult,
  PlannedTicketProposal,
  PolicyCheckResp,
  PRReview,
  ProductUsageEvolution,
  ProjectADR,
  ProjectIssue,
  RegisteredRepo,
  Rollout,
  RolloutEvent,
  Run,
  ScopeLock,
  ServiceStatus,
  SessionInspectResp,
  ShareLinkRecord,
  SREIncident,
  SupervisorReport,
  TaskActivityEntry,
  TaskItem,
  TeardownResp,
  UsageMetricSnapshot,
  WorkerJob,
  WorkerJobLiveResp,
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
    preferred_harness?: string;
    github_issue_number?: number;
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

  // Factory Projects, Architecture Decisions, GitHub Sync, Parallel Waves, Rollouts & Insights
  listBlueprints: () =>
    request<{ blueprints: BlueprintSpec[] }>('/api/v1/projects/blueprints').then((r) => r.blueprints),
  listProjects: () =>
    request<{ projects: FactoryProject[] }>('/api/v1/projects').then((r) => r.projects),
  createProject: (payload: {
    create_new: boolean;
    name: string;
    display_name?: string;
    client_name?: string;
    oversight_tier?: string;
    vcs_mode?: string;
    github_repo?: string;
    local_path?: string;
    default_branch?: string;
    default_runner?: string;
    blueprint?: string;
    direction_markdown?: string;
    design_standards?: string;
    guardrail_profile?: string;
    preferred_backend?: string;
    max_parallel_runs?: number;
    rollout_stages?: string[];
    compose_file?: string;
    initial_adr_title?: string;
    initial_adr_context?: string;
    initial_adr_decision?: string;
    seed_starter_tasks?: boolean;
    create_initial_rollout?: boolean;
    health_url?: string;
  }) =>
    request<{
      project: FactoryProject;
      scaffold: { created: string[]; skipped: string[] };
      created_tasks?: TaskItem[];
      rollout?: Rollout;
    }>('/api/v1/projects', { method: 'POST', body: JSON.stringify(payload) }),
  updateProject: (
    id: string,
    payload: {
      display_name?: string;
      client_name?: string;
      oversight_tier?: string;
      vcs_mode?: string;
      github_repo?: string;
      direction_markdown?: string;
      design_standards?: string;
      guardrail_profile?: string;
      preferred_backend?: string;
      max_parallel_runs?: number;
      sync_files?: boolean;
    },
  ) =>
    request<RegisteredRepo>(`/api/v1/projects/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  syncProjectArchitecture: (id: string) =>
    request<{ ok: boolean; updated: string[]; repo: string }>(
      `/api/v1/projects/${encodeURIComponent(id)}/sync-architecture`,
      { method: 'POST', body: JSON.stringify({}) },
    ),
  launchParallelWave: (
    projectId: string,
    payload: {
      task_ids?: string[];
      max_tasks?: number;
      backend?: string;
      runner_strategy?: 'balanced' | 'multi-harness' | 'claude-max' | 'gemini-ultra' | 'pi' | 'codex' | 'opencode';
      isolate_network?: boolean;
    },
  ) =>
    request<{
      launched: Run[];
      skipped: Array<{ task_id: string; reason: string }>;
      backend: string;
      strategy: string;
    }>(`/api/v1/projects/${encodeURIComponent(projectId)}/waves/launch`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listProjectADRs: (projectId: string) =>
    request<{ adrs: ProjectADR[] }>(`/api/v1/projects/${encodeURIComponent(projectId)}/adrs`).then(
      (r) => r.adrs,
    ),
  createProjectADR: (
    projectId: string,
    payload: {
      title: string;
      status?: string;
      context_markdown?: string;
      decision_markdown?: string;
      guardrails?: string[];
      design_rules?: string[];
      sync_files?: boolean;
    },
  ) =>
    request<ProjectADR>(`/api/v1/projects/${encodeURIComponent(projectId)}/adrs`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateADR: (
    id: string,
    payload: {
      status?: string;
      title?: string;
      decision_markdown?: string;
      guardrails?: string[];
      design_rules?: string[];
      sync_files?: boolean;
    },
  ) =>
    request<{ adr: ProjectADR; synced_files?: string[] }>(`/api/v1/adrs/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteADR: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/adrs/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  listProjectIssues: (projectId: string) =>
    request<{ issues: ProjectIssue[] }>(`/api/v1/projects/${encodeURIComponent(projectId)}/issues`).then(
      (r) => r.issues,
    ),
  createProjectIssue: (
    projectId: string,
    payload: {
      github_number?: number;
      title: string;
      body_markdown?: string;
      priority?: number;
      labels?: string[];
      html_url?: string;
    },
  ) =>
    request<ProjectIssue>(`/api/v1/projects/${encodeURIComponent(projectId)}/issues`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteProjectIssue: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/issues/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  syncGitHubIssues: (projectId: string) =>
    request<{ synced: number; repo: string; issues: ProjectIssue[] }>(
      `/api/v1/projects/${encodeURIComponent(projectId)}/github/sync`,
      { method: 'POST', body: JSON.stringify({}) },
    ),
  promoteIssueToTask: (issueId: string, scopePaths?: string[]) =>
    request<{ task: TaskItem; issue_id: string }>(`/api/v1/issues/${encodeURIComponent(issueId)}/promote-task`, {
      method: 'POST',
      body: JSON.stringify({ scope_paths: scopePaths }),
    }),

  listRollouts: (repo?: string) =>
    request<{ rollouts: Rollout[] }>(
      repo ? `/api/v1/rollouts?repo=${encodeURIComponent(repo)}` : '/api/v1/rollouts',
    ).then((r) => r.rollouts),
  createRollout: (payload: {
    repo_name: string;
    version: string;
    stage?: string;
    commit_sha?: string;
    summary?: string;
    linked_task_ids?: string[];
    pr_urls?: string[];
  }) => request<Rollout>('/api/v1/rollouts', { method: 'POST', body: JSON.stringify(payload) }),
  advanceRollout: (id: string, targetStage?: string, note?: string) =>
    request<Rollout>(`/api/v1/rollouts/${encodeURIComponent(id)}/advance`, {
      method: 'POST',
      body: JSON.stringify({ target_stage: targetStage, note }),
    }),
  rollbackRollout: (id: string, note?: string) =>
    request<Rollout>(`/api/v1/rollouts/${encodeURIComponent(id)}/rollback`, {
      method: 'POST',
      body: JSON.stringify({ note }),
    }),
  listRolloutTimeline: (repo?: string) =>
    request<{ events: RolloutEvent[] }>(
      repo ? `/api/v1/rollouts/timeline?repo=${encodeURIComponent(repo)}` : '/api/v1/rollouts/timeline',
    ).then((r) => r.events),

  listInsights: (repo?: string) =>
    request<{ insights: ActionableInsight[] }>(
      repo ? `/api/v1/insights?repo=${encodeURIComponent(repo)}` : '/api/v1/insights',
    ).then((r) => r.insights),

  // Multi-Harness Catalog & Speculative Merge Train (Change-ID Stacks)
  listHarnesses: () => request<HarnessCatalog>('/api/v1/harnesses'),
  listChanges: (repo?: string) =>
    request<{ changes: ChangeUnit[] }>(
      repo ? `/api/v1/changes?repo=${encodeURIComponent(repo)}` : '/api/v1/changes',
    ).then((r) => r.changes),
  createChange: (payload: {
    repo_name?: string;
    task_id?: string;
    run_id?: string;
    stack_id?: string;
    parent_change_id?: string;
    title?: string;
    intent_summary?: string;
    author_harness?: string;
    scope_paths?: string[];
    simulate_conflict?: boolean;
  }) => request<ChangeUnit>('/api/v1/changes', { method: 'POST', body: JSON.stringify(payload) }),
  reviewChange: (
    id: string,
    payload: { mode?: 'adversarial' | 'architect_approve' | 'reject'; reviewer_harness?: string; note?: string },
  ) =>
    request<ChangeUnit>(`/api/v1/changes/${encodeURIComponent(id)}/review`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  resolveChangeConflict: (id: string) =>
    request<ChangeUnit>(`/api/v1/changes/${encodeURIComponent(id)}/resolve-conflict`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  runMergeTrain: (repoName?: string) =>
    request<{
      batch: MergeBatch;
      outcome: {
        landed_ids: string[];
        evicted_change_id?: string;
        bisect_steps: number;
        status: string;
        estimated_per_day: number;
        summary: string;
      };
      landed: ChangeUnit[];
    }>('/api/v1/changes/train/run', {
      method: 'POST',
      body: JSON.stringify({ repo_name: repoName || '' }),
    }),
  listMergeBatches: (repo?: string) =>
    request<{ batches: MergeBatch[] }>(
      repo ? `/api/v1/changes/batches?repo=${encodeURIComponent(repo)}` : '/api/v1/changes/batches',
    ).then((r) => r.batches),

  // Factory Ops: Anti-Sleep Shield, Licenses, Watchdog, Autopilot & Integrations
  getOpsStatus: () => request<OpsStatusResponse>('/api/v1/ops/status'),
  updateOpsConfig: (patch: Partial<FactoryOpsConfig>) =>
    request<OpsStatusResponse>('/api/v1/ops/config', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  updateHarnessLicense: (
    runner: string,
    patch: Partial<{
      license_mode: string;
      plan_label: string;
      model_override: string;
      priority: number;
      enabled: boolean;
      strip_api_keys: boolean;
      auto_failover_target: string;
      custom_binary: string;
    }>,
  ) =>
    request<HarnessLicenseStatus>(`/api/v1/ops/licenses/${encodeURIComponent(runner)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  verifyHarnessLicense: (runner: string) =>
    request<HarnessLicenseStatus>(`/api/v1/ops/licenses/${encodeURIComponent(runner)}/verify`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  triggerWatchdogTick: () =>
    request<{ ok: boolean; report?: SupervisorReport; status: OpsStatusResponse }>('/api/v1/ops/watchdog/tick', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  sendTestAlert: () =>
    request<{ ok: boolean; channels: Record<string, string> }>('/api/v1/ops/alerts/test', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  syncAllGitHub: () =>
    request<{ ok: boolean; total_synced: number; results: Array<{ repo: string; synced: number; error?: string }> }>(
      '/api/v1/ops/integrations/github/sync-all',
      { method: 'POST', body: JSON.stringify({}) },
    ),

  // Autonomous Factory Loop, Adversarial PR Reviews, Objectives, SRE & Worker Fleet
  getFactoryStatus: () => request<FactoryStatusResponse>('/api/v1/factory/status'),
  updateFactoryConfig: (patch: Partial<FactoryLoopConfig>) =>
    request<FactoryStatusResponse>('/api/v1/factory/config', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  triggerFactoryTick: (repo?: string) =>
    request<{
      ok: boolean;
      report: {
        tick_at: string;
        objectives_scanned: number;
        ai_ready_queued: string[];
        prs_reviewed: string[];
        prs_auto_merged: string[];
        prs_escalated: string[];
        prs_reconciled?: string[];
        issues_reconciled?: number;
        errors: string[];
      };
      status: FactoryStatusResponse;
    }>('/api/v1/factory/tick', {
      method: 'POST',
      body: JSON.stringify({ repo: repo || '' }),
    }),
  initFactoryLabels: (repo: string) =>
    request<{ ok: boolean; repo: string; labels: number }>('/api/v1/factory/labels/init', {
      method: 'POST',
      body: JSON.stringify({ repo }),
    }),
  approveIssueAIReady: (repo: string, issueNumber: number) =>
    request<{ ok: boolean; job: WorkerJob; status: FactoryStatusResponse }>('/api/v1/factory/issues/approve-ai-ready', {
      method: 'POST',
      body: JSON.stringify({ repo, issue_number: issueNumber }),
    }),
  reviewSinglePR: (repo: string, prNumber: number) =>
    request<{ ok: boolean; pr_review: PRReview; status: FactoryStatusResponse }>('/api/v1/factory/prs/review', {
      method: 'POST',
      body: JSON.stringify({ repo, pr_number: prNumber }),
    }),
  refreshPRChecks: (id: string) =>
    request<{ ok: boolean; pr_review: PRReview; status: FactoryStatusResponse }>(
      `/api/v1/factory/prs/${encodeURIComponent(id)}/refresh-checks`,
      { method: 'POST', body: JSON.stringify({}) },
    ),
  getPRDiff: (id: string) =>
    request<{ pr_review: PRReview; diff: string; truncated: boolean; orca_worktree_url: string }>(
      `/api/v1/factory/prs/${encodeURIComponent(id)}/diff`,
    ),
  approveAndMergePR: (id: string) =>
    request<{ ok: boolean; pr_review: PRReview; status: FactoryStatusResponse }>(
      `/api/v1/factory/prs/${encodeURIComponent(id)}/approve-merge`,
      { method: 'POST', body: JSON.stringify({}) },
    ),
  scanObjectives: (repo?: string) =>
    request<{ objectives: FactoryStatusResponse['objectives'] }>('/api/v1/factory/objectives/scan', {
      method: 'POST',
      body: JSON.stringify({ repo: repo || '' }),
    }),
  runObjectivePlanner: (repo?: string, createGitHub = false, app?: string) =>
    request<{ ok: boolean; proposals: PlannedTicketProposal[]; status: FactoryStatusResponse }>(
      '/api/v1/factory/planner/run',
      { method: 'POST', body: JSON.stringify({ repo: repo || '', app: app || '', create_github: createGitHub }) },
    ),
  dispatchPlannerProposal: (proposal: PlannedTicketProposal, aiReady: boolean) =>
    request<{
      ok: boolean;
      proposal: PlannedTicketProposal;
      job?: WorkerJob;
      session?: AutomationSession;
      status: FactoryStatusResponse;
    }>('/api/v1/factory/planner/dispatch', {
      method: 'POST',
      body: JSON.stringify({ proposal, ai_ready: aiReady }),
    }),
  getProductUsageEvolution: (repo: string, app: string) =>
    request<{ ok: boolean; evolution: ProductUsageEvolution }>(
      `/api/v1/factory/usage/evolution?repo=${encodeURIComponent(repo)}&app=${encodeURIComponent(app)}`,
    ),
  recordUsageSignal: (payload: {
    repo_name: string;
    app_name: string;
    metric_id: string;
    metric_label?: string;
    value: number;
    target?: number;
    unit?: string;
    direction?: string;
    source?: string;
    note?: string;
  }) =>
    request<{
      ok: boolean;
      snapshot: UsageMetricSnapshot;
      evolution: ProductUsageEvolution;
      status: FactoryStatusResponse;
    }>('/api/v1/factory/usage/signals', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  requeueWorkerJob: (jobId: string) =>
    request<{ ok: boolean; job: WorkerJob; status: FactoryStatusResponse }>(
      `/api/v1/workers/jobs/${encodeURIComponent(jobId)}/requeue`,
      { method: 'POST', body: JSON.stringify({}) },
    ),
  getWorkerJobLive: (jobId: string, includeDiff = false) =>
    request<WorkerJobLiveResp>(
      `/api/v1/workers/jobs/${encodeURIComponent(jobId)}/live${includeDiff ? '?diff=1' : ''}`,
    ),
  cancelWorkerJob: (jobId: string) =>
    request<{ ok: boolean; job: WorkerJob; status: FactoryStatusResponse }>(
      `/api/v1/workers/jobs/${encodeURIComponent(jobId)}/cancel`,
      { method: 'POST', body: JSON.stringify({}) },
    ),
  simulateGCPIncident: (serviceName: string, title: string, severity = 'P1') =>
    request<{ ok: boolean; incident: SREIncident }>('/api/v1/sre/webhooks/gcp', {
      method: 'POST',
      body: JSON.stringify({
        incident: {
          incident_id: `sim-${Date.now()}`,
          policy_name: title,
          condition_name: 'Error rate exceeded SLO guardrail',
          severity,
          summary: `Simulated GCP Cloud Monitoring alert on ${serviceName}`,
          state: 'open',
          resource: { labels: { service_name: serviceName } },
        },
      }),
    }),
  triageSREIncident: (id: string, createGitHub = true) =>
    request<{ ok: boolean; incident: SREIncident }>(`/api/v1/sre/incidents/${encodeURIComponent(id)}/triage`, {
      method: 'POST',
      body: JSON.stringify({ create_github: createGitHub }),
    }),
  resolveSREIncident: (id: string) =>
    request<{ ok: boolean; incident: SREIncident }>(`/api/v1/sre/incidents/${encodeURIComponent(id)}/resolve`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),

  // Unified Automation Context Sessions & Delivery Review Trail (Desktop + Mobile)
  listAutomationSessions: (filters?: {
    repo?: string;
    app?: string;
    delivery_status?: string;
    review_state?: string;
    limit?: number;
  }) => {
    const q = new URLSearchParams();
    if (filters?.repo) q.set('repo', filters.repo);
    if (filters?.app) q.set('app', filters.app);
    if (filters?.delivery_status) q.set('delivery_status', filters.delivery_status);
    if (filters?.review_state) q.set('review_state', filters.review_state);
    if (filters?.limit) q.set('limit', String(filters.limit));
    const qs = q.toString();
    return request<{ sessions: AutomationSession[] }>(`/api/v1/factory/sessions${qs ? `?${qs}` : ''}`).then(
      (r) => r.sessions,
    );
  },
  getAutomationSession: (id: string) =>
    request<{ session: AutomationSession }>(`/api/v1/factory/sessions/${encodeURIComponent(id)}`).then(
      (r) => r.session,
    ),
  reviewAutomationSession: (
    id: string,
    payload: {
      decision: 'approved' | 'delivered' | 'changes_requested';
      note?: string;
      merge_pr?: boolean;
      close_issue?: boolean;
    },
  ) =>
    request<{
      ok: boolean;
      session: AutomationSession;
      closed_issue_number?: number;
      status: FactoryStatusResponse;
    }>(`/api/v1/factory/sessions/${encodeURIComponent(id)}/review`, { method: 'POST', body: JSON.stringify(payload) }),

  // Periodic Pillar Audits (Performance, Security & Auth, Cost & Billing, Goals) & Goal-Gap Backlog Promotion
  runPillarAudits: (repo?: string, createBacklogTickets = false) =>
    request<{ ok: boolean; report: AuditRunReport; status: FactoryStatusResponse }>('/api/v1/factory/audits/run', {
      method: 'POST',
      body: JSON.stringify({ repo: repo || '', create_backlog_tickets: createBacklogTickets }),
    }),
  promoteAuditGap: (payload: { repo_name: string; app_name?: string; finding_id: string; finding_title?: string; ai_ready: boolean }) =>
    request<{
      ok: boolean;
      finding: AuditFinding;
      job?: WorkerJob;
      session?: AutomationSession;
      status: FactoryStatusResponse;
    }>('/api/v1/factory/audits/promote-gap', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  // Unified Jira <-> GitHub PR Ticket Workflow (Orca Jira + Jira Cloud REST v3 + Direct Key Import)
  getJiraStatus: () =>
    request<{ config: JiraConfig; status: JiraConnectionStatus; tickets: JiraTicket[] }>('/api/v1/factory/jira/status'),
  updateJiraConfig: (patch: Partial<JiraConfig>) =>
    request<{ ok: boolean; config: JiraConfig; status: FactoryStatusResponse }>('/api/v1/factory/jira/config', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  syncJiraTickets: () =>
    request<{ ok: boolean; mode: string; synced: number; status: FactoryStatusResponse }>('/api/v1/factory/jira/sync', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  importJiraTicket: (payload: {
    key: string;
    title: string;
    repo_name?: string;
    app_name?: string;
    workstream?: string;
    priority?: string;
    body_markdown?: string;
    html_url?: string;
    move_ai_ready?: boolean;
  }) =>
    request<{
      ok: boolean;
      ticket: JiraTicket;
      job?: WorkerJob;
      session?: AutomationSession;
      status: FactoryStatusResponse;
    }>('/api/v1/factory/jira/tickets', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  promoteJiraTicketAIReady: (key: string, repoName?: string, appName?: string) =>
    request<{
      ok: boolean;
      ticket: JiraTicket;
      job: WorkerJob;
      session: AutomationSession;
      status: FactoryStatusResponse;
    }>(`/api/v1/factory/jira/tickets/${encodeURIComponent(key)}/ai-ready`, {
      method: 'POST',
      body: JSON.stringify({ repo_name: repoName || '', app_name: appName || '' }),
    }),

  // Native Orca Runtime Bridge (per-app workspaces, repo sync & thread-continuing handoffs)
  getOrcaStatus: (fresh = false) =>
    request<OrcaRuntimeStatus>(`/api/v1/orca/status${fresh ? '?fresh=1' : ''}`),
  syncOrcaWorkspaces: () =>
    request<{ ok: boolean; sync: OrcaSyncResult; status: OrcaRuntimeStatus }>('/api/v1/orca/sync', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  orcaHandoff: (payload: {
    kind: 'pr' | 'issue' | 'app' | 'task' | 'audit_finding' | 'proposal';
    id?: string;
    repo_name?: string;
    app_name?: string;
    pr_number?: number;
    issue_number?: number;
    agent?: string;
    focus_pillar?: string;
    finding_id?: string;
    proposal_title?: string;
    proposal_context?: string;
  }) =>
    request<OrcaHandoffResult>('/api/v1/orca/handoff', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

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
