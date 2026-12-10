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
  display_name?: string;
  github_repo?: string;
  blueprint?: string;
  direction_markdown?: string;
  design_standards?: string;
  guardrail_profile?: 'strict' | 'standard' | 'exploratory' | string;
  preferred_backend?: 'herdr' | 'tmux' | string;
  max_parallel_runs?: number;
  rollout_stages?: string[];
  updated_at?: string;
  client_name?: string;
  oversight_tier?: 'architectural' | 'managed' | 'standard' | string;
  vcs_mode?: 'jj-colocated' | 'git-worktree' | string;
  git_valid: boolean;
  has_pipeline: boolean;
  head_sha?: string;
  current_branch?: string;
  active_runs: number;
  linked_repos: string[];
  guardrail_count: number;
  compose_file?: string;
}

export interface BlueprintSpec {
  id: string;
  label: string;
  summary: string;
  design_standards: string;
  adr_title: string;
  adr_context: string;
  adr_decision: string;
  adr_guardrails: string[];
  adr_design_rules: string[];
  compose_file?: string;
  starter_tasks: Array<{
    title: string;
    spec_markdown: string;
    priority: number;
    labels: string[];
    scope_paths: string[];
  }>;
}

export interface ProjectADR {
  id: string;
  repo_id: string;
  repo_name: string;
  number: number;
  title: string;
  status: 'proposed' | 'accepted' | 'superseded' | string;
  context_markdown: string;
  decision_markdown: string;
  guardrails: string[];
  design_rules: string[];
  author_login: string;
  created_at: string;
  updated_at: string;
}

export interface ProjectIssue {
  id: string;
  repo_id: string;
  repo_name: string;
  github_number: number;
  title: string;
  body_markdown: string;
  state: 'open' | 'closed' | string;
  priority: number;
  labels: string[];
  html_url?: string;
  linked_task_id?: string;
  source: 'github' | 'manual' | string;
  updated_at: string;
}

export interface Rollout {
  id: string;
  repo_name: string;
  version: string;
  stage: 'preview' | 'staging' | 'production' | string;
  status: 'planned' | 'rolling_out' | 'verifying' | 'live' | 'degraded' | 'rolled_back' | string;
  commit_sha?: string;
  summary: string;
  linked_task_ids: string[];
  pr_urls: string[];
  health_snapshot: {
    healthy_services?: number;
    degraded_services?: number;
    avg_latency_ms?: number;
    captured_at?: string;
  };
  created_by_login: string;
  created_at: string;
  updated_at: string;
}

export interface RolloutEvent {
  id: number;
  rollout_id: string;
  repo_name: string;
  stage: string;
  event_type: string;
  actor_login: string;
  note: string;
  metrics: {
    healthy_services?: number;
    degraded_services?: number;
    avg_latency_ms?: number;
  };
  created_at: string;
}

export interface HarnessDescriptor {
  id: string;
  name: string;
  short_label: string;
  binary: string;
  installed: boolean;
  default_model: string;
  category: string;
  description: string;
  supports_mcp: boolean;
  supports_agents_md: boolean;
  deep_link_scheme?: string;
  managed_runnable: boolean;
}

export interface HarnessCatalog {
  harnesses: HarnessDescriptor[];
  multiplexers: Array<{ id: string; name: string; binary: string; installed: boolean }>;
  github_cli_installed: boolean;
  jj_installed: boolean;
}

export interface HandoffBundle {
  recommended_harness: string;
  workdir?: string;
  prompt_brief: string;
  commands: Record<string, string>;
  deep_links: Record<string, string>;
}

export interface ChangeUnit {
  id: string;
  change_id: string;
  stack_id?: string;
  parent_change_id?: string;
  repo_name: string;
  task_id?: string;
  run_id?: string;
  title: string;
  intent_summary: string;
  author_harness: string;
  reviewer_harness?: string;
  scope_paths: string[];
  vcs_mode: 'jj-colocated' | 'git-worktree' | string;
  risk_tier: 'tier0_auto' | 'tier1_adversarial' | 'tier2_architect' | string;
  risk_reasons: string[];
  conflict_state: 'clean' | 'first_class_conflict' | 'resolved' | string;
  train_state:
    | 'draft'
    | 'needs_architect'
    | 'verifying'
    | 'queued'
    | 'batch_testing'
    | 'landed'
    | 'evicted'
    | string;
  batch_id?: string;
  verification: Record<string, unknown>;
  commit_sha?: string;
  created_at: string;
  updated_at: string;
  landed_at?: string;
}

export interface MergeBatch {
  id: string;
  repo_name: string;
  change_ids: string[];
  status: 'testing' | 'landed' | 'partial_landed' | 'bisecting' | string;
  evicted_change_id?: string;
  bisect_steps: number;
  throughput_per_day_est: number;
  note: string;
  created_at: string;
  completed_at?: string;
}

export interface FactoryProject extends RegisteredRepo {
  has_architecture_md: boolean;
  adr_total: number;
  adr_accepted: number;
  adr_proposed: number;
  open_issues: number;
  tasks_total: number;
  tasks_planned: number;
  tasks_in_progress: number;
  tasks_done: number;
  ready_wave_task_ids: string[];
  latest_rollout?: Rollout;
  healthy_services: number;
  total_services: number;
  oversight_score: number;
  queued_changes: number;
  landed_changes: number;
  handoff?: HandoffBundle;
}

export interface ActionableInsight {
  id: string;
  severity: 'critical' | 'opportunity' | 'warning' | 'info' | string;
  category: string;
  repo?: string;
  client_name?: string;
  title: string;
  detail: string;
  action_kind:
    | 'open_inbox'
    | 'open_train'
    | 'run_merge_train'
    | 'launch_wave'
    | 'promote_rollout'
    | 'promote_issue'
    | 'accept_adr'
    | 'sync_architecture'
    | 'open_services'
    | 'open_task'
    | string;
  action_label: string;
  action_payload?: Record<string, unknown>;
  handoff?: HandoffBundle;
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
  github_issue_number?: number;
  github_issue_url?: string;
  adr_ids?: string[];
  preferred_harness?: string;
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
