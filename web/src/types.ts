export interface Principal {
  uid: number;
  username: string;
  tailscale_login: string;
  role: 'engineer' | 'admin' | 'share_viewer';
  share_run_id?: string;
}

export interface MeResponse {
  principal: Principal;
  disk_free_gb: number;
  disk_warn_gb: number;
  vapid_enabled: boolean;
}

export interface Run {
  id: string;
  task_id?: string;
  owner_uid: number;
  owner_login: string;
  repo: string;
  branch: string;
  worktree_path: string;
  linked_worktrees: string[];
  title: string;
  prompt: string;
  backend: string;
  backend_session_id: string;
  active_runner: 'claude-max' | 'gemini-ultra' | string;
  active_model: string;
  resume_ids: Record<string, string>;
  state: string;
  port_base: number;
  compose_project: string;
  preview_url?: string;
  failover_timestamps: string[];
  created_at: string;
  updated_at: string;
}

export interface SemanticTurn {
  ts: string;
  role: string;
  runner: string;
  summary: string;
  tool_name?: string;
  exit_code?: number;
}

export interface CommitInfo {
  sha: string;
  subject: string;
  author: string;
  timestamp: string;
  is_wip: boolean;
}

export interface IsolationManifest {
  run_id: string;
  owner_uid: number;
  runtime_os: string;
  sandbox_engine: string;
  sandboxed: boolean;
  pid_isolated: boolean;
  tmpfs_isolated: boolean;
  network_mode: 'isolated' | 'shared' | string;
  worktree_path: string;
  base_branch: string;
  branch: string;
  linked_worktrees: string[];
  read_only_mounts: string[];
  excluded_secret_paths: string[];
  port_base: number;
  port_end: number;
  compose_project: string;
  compose_file?: string;
  rootless_docker_host?: string;
  scrubbed_env_keys: string[];
  approval_patterns: string[];
  guard_hook_path?: string;
  scope_drift_files: string[];
  last_drift_check_at?: string;
  created_at: string;
}

export interface PolicyDecision {
  allowed: boolean;
  requires_approval: boolean;
  matched_pattern?: string;
  reason?: string;
  checked_at: string;
}

export interface PolicyCheckResp {
  decision: PolicyDecision;
  approval?: Approval;
}

export interface DriftCheckResp {
  changed_files: string[];
  scope_drift_files: string[];
  checked_at: string;
}

export interface CheckpointResp {
  sha: string;
  created: boolean;
}

export interface TeardownResp {
  run_id: string;
  worktree_removed: boolean;
  compose_stopped: boolean;
  state: string;
}

export interface RegisteredRepo {
  id: string;
  name: string;
  local_path: string;
  default_branch: string;
  default_runner: 'claude-max' | 'gemini-ultra' | string;
  owner_uid: number;
  created_at: string;
  git_valid: boolean;
  has_pipeline: boolean;
  head_sha?: string;
  current_branch?: string;
  active_runs: number;
  linked_repos: string[];
  guardrail_count: number;
  compose_file?: string;
}

export interface SessionInspectResp {
  run: Run;
  turns: SemanticTurn[];
  diff_stat: string;
  unified_diff: string;
  commits: CommitInfo[];
  handoff_markdown?: string;
  changed_files: string[];
  scope_drift_files?: string[];
  isolation?: IsolationManifest;
  snapshot: string;
}

export interface ShareLinkRecord {
  token_hash: string;
  run_id: string;
  created_by_uid: number;
  expires_at: string;
  revoked_at?: string;
}

export interface Approval {
  id: string;
  run_id: string;
  owner_uid: number;
  kind: string;
  summary: string;
  command_preview?: string;
  diff_stat?: string;
  status: 'pending' | 'approved' | 'denied' | 'expired';
  decision_note?: string;
  created_at: string;
  resolved_at?: string;
}

export interface ScopeLock {
  id: number;
  task_id: string;
  run_id: string;
  owner_uid: number;
  repo: string;
  path_glob: string;
  acquired_at: string;
}

export interface TaskActivityEntry {
  id: number;
  task_id: string;
  actor_login: string;
  kind: string;
  body: string;
  created_at: string;
}

export interface TaskItem {
  id: string;
  parent_id?: string;
  repo: string;
  title: string;
  spec_markdown: string;
  status: 'planned' | 'picked_up' | 'in_progress' | 'blocked' | 'in_review' | 'done' | 'cancelled';
  priority: number;
  labels: string[];
  scope_paths: string[];
  depends_on: string[];
  active_locks?: ScopeLock[];
  claimed_by_uid?: number;
  claimed_by_login?: string;
  claimed_by_run_id?: string;
  lease_mode: 'none' | 'active' | 'approval_hold' | 'stale';
  lease_expires_at?: string;
  branch?: string;
  pr_url?: string;
  created_by_login: string;
  created_at: string;
  updated_at: string;
}

export interface ContainerInfo {
  name: string;
  service: string;
  image?: string;
  state: string;
  health?: string;
  ports?: string;
}

export interface ProbeSample {
  id: number;
  service_id: string;
  status: 'healthy' | 'degraded' | 'stopped' | string;
  http_code: number;
  latency_ms: number;
  checked_at: string;
}

export interface ServiceStatus {
  id: string;
  name: string;
  kind: 'preview' | 'staging' | 'external';
  removable?: boolean;
  run_id?: string;
  owner_login?: string;
  repo?: string;
  branch?: string;
  compose_project: string;
  status: 'healthy' | 'starting' | 'degraded' | 'stopped';
  http_code?: number;
  latency_ms?: number;
  containers: number;
  container_list?: ContainerInfo[];
  history?: ProbeSample[];
  preview_url?: string;
  health_url?: string;
  checked_at: string;
}

export interface ControlEvent {
  id: number;
  ts: string;
  owner_uid: number;
  run_id?: string;
  kind: string;
  payload: unknown;
}
