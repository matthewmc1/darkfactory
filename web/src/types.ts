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

export interface HarnessAuthProbe {
  runner_id: string;
  binary: string;
  binary_path?: string;
  installed: boolean;
  desktop_installed?: boolean;
  version?: string;
  authenticated: boolean;
  auth_method: 'subscription_oauth' | 'keychain_desktop' | 'api_key' | 'none' | 'unknown' | string;
  status: 'ready' | 'needs_login' | 'cli_missing_desktop_ready' | 'not_installed' | string;
  status_detail: string;
  conflicting_api_key_envs: string[];
  install_command?: string;
  login_command?: string;
  headless_login_command?: string;
  checked_at: string;
}

export interface HarnessLicenseStatus {
  runner_id: string;
  display_name: string;
  license_mode: 'subscription_oauth' | 'api_key' | string;
  plan_label: string;
  model_override: string;
  priority: number;
  enabled: boolean;
  strip_api_keys: boolean;
  auto_failover_target: string;
  custom_binary: string;
  updated_at: string;
  probe: HarnessAuthProbe;
}

export interface FactoryOpsConfig {
  keep_awake_mode: 'auto' | 'always' | 'off' | string;
  keep_awake_ttl_sec: number;
  stall_timeout_min: number;
  auto_nudge_on_stall: boolean;
  auto_failover_on_quota: boolean;
  auto_failover_on_stall: boolean;
  battery_warn_pct: number;
  autopilot_enabled: boolean;
  autopilot_max_parallel: number;
  ntfy_topic: string;
  slack_webhook_url: string;
  macos_notify_enabled: boolean;
  github_sync_interval_min: number;
  updated_at: string;
}

export interface KeepAwakeStatus {
  supported: boolean;
  tool: string;
  active: boolean;
  mode: string;
  pid?: number;
  reason: string;
  expires_at?: string;
  last_changed_at?: string;
}

export interface HostTelemetry {
  hostname: string;
  os: string;
  arch: string;
  power_source: 'ac' | 'battery' | 'unknown' | string;
  on_battery: boolean;
  battery_percent: number;
  battery_charging: boolean;
  disk_free_gb: number;
  disk_warn_gb: number;
  disk_low: boolean;
  worktree_count: number;
  captured_at: string;
}

export interface IntegrationStatus {
  id: string;
  name: string;
  category: string;
  installed: boolean;
  connected: boolean;
  binary_path?: string;
  identity?: string;
  endpoint?: string;
  status_detail: string;
  setup_command?: string;
}

export interface WatchdogEvent {
  id: number;
  kind: string;
  severity: 'info' | 'warn' | 'critical' | string;
  run_id?: string;
  repo?: string;
  summary: string;
  created_at: string;
}

export interface SupervisorReport {
  tick_at: string;
  active_runs: number;
  heartbeats_sent: number;
  drift_detected: string[];
  stalls_nudged: string[];
  stalls_detected: string[];
  auto_failovers: string[];
  autopilot_launched: string[];
  reconciled_runs: string[];
  stale_claims_swept: number;
  keep_awake: KeepAwakeStatus;
  errors?: string[];
}

export interface ReadinessCheckItem {
  id: string;
  label: string;
  ok: boolean;
  detail: string;
  command?: string;
}

export interface OpsStatusResponse {
  config: FactoryOpsConfig;
  host: HostTelemetry;
  keep_awake: KeepAwakeStatus;
  watchdog?: SupervisorReport;
  active_runs: number;
  blocked_runs: number;
  ready_tasks: number;
  licenses: HarnessLicenseStatus[];
  integrations: IntegrationStatus[];
  events: WatchdogEvent[];
  readiness_score: number;
  readiness_items: ReadinessCheckItem[];
}

export interface FactoryLoopConfig {
  enabled: boolean;
  poll_interval_sec: number;
  auto_merge_enabled: boolean;
  daily_auto_merge_cap: number;
  max_ci_retries: number;
  github_project_owner: string;
  github_project_number: number;
  planner_enabled: boolean;
  planner_interval_min: number;
  extra_sensitive_paths: string[];
  updated_at: string;
}

export interface FactoryPipelineFunnel {
  needs_human_issues: number;
  ai_ready_issues: number;
  queued_jobs: number;
  active_jobs: number;
  pending_pr_reviews: number;
  escalated_prs: number;
  auto_merged_today: number;
  auto_merged_total: number;
  open_incidents: number;
  sessions_awaiting_review?: number;
  sessions_delivered?: number;
  jira_needs_human?: number;
  jira_ai_ready?: number;
}

export interface AppKPI {
  id: string;
  label: string;
  target: number;
  current: number;
  unit?: string;
  direction?: string;
  workstream?: string;
}

export interface AppObjective {
  id: string;
  repo_name: string;
  app_name: string;
  display_name: string;
  owner: string;
  mission: string;
  manifest_path: string;
  portfolio_weight: number;
  north_star_metric: string;
  north_star_target: number;
  north_star_current: number;
  north_star_unit: string;
  north_star_source: string;
  kpis: AppKPI[];
  slo_guardrails: {
    error_rate_max_pct: number;
    p95_latency_ms: number;
    uptime_min_pct: number;
    monthly_spend_cap_usd: number;
  };
  workstreams: string[];
  risk_overrides: {
    auto_merge_daily_cap?: number;
    extra_sensitive_paths?: string[];
  };
  observability: {
    gcp_service?: string;
    otel_service_name?: string;
    posthog_project_tag?: string;
    health_url?: string;
  };
  gap_score: number;
  updated_at: string;
}

export interface PRReviewFinding {
  severity: string;
  category: string;
  path?: string;
  message: string;
}

export interface PRCheckItem {
  name: string;
  workflow?: string;
  status: string;
  conclusion: string;
  details_url?: string;
}

export interface PRReview {
  id: string;
  repo_name: string;
  pr_number: number;
  pr_url: string;
  title: string;
  branch: string;
  head_sha: string;
  issue_number?: number;
  task_id?: string;
  app_name?: string;
  workstream: string;
  builder_runner: string;
  reviewer_runner: string;
  files_changed: number;
  lines_changed: number;
  touched_paths: string[];
  static_risk_floor: 'low' | 'medium' | 'high' | string;
  static_reasons: string[];
  ai_risk_level: string;
  ai_verdict: string;
  effective_risk: 'low' | 'medium' | 'high' | string;
  objective_score: number;
  findings: PRReviewFinding[];
  review_summary: string;
  ci_status: string;
  ci_checks?: PRCheckItem[];
  ci_retry_count: number;
  state: string;
  approval_id?: string;
  merged_at?: string;
  created_at: string;
  updated_at: string;
}

export interface SREIncident {
  id: string;
  repo_name: string;
  app_name: string;
  service_name: string;
  source: string;
  external_id?: string;
  severity: 'P0' | 'P1' | 'P2' | 'P3' | string;
  title: string;
  summary: string;
  logs_snippet?: string;
  stacktrace?: string;
  suspect_sha?: string;
  suspect_author?: string;
  github_issue_number?: number;
  github_issue_url?: string;
  fix_pr_number?: number;
  fix_pr_url?: string;
  status: string;
  triage_notes?: string;
  created_at: string;
  updated_at: string;
  resolved_at?: string;
}

export interface WorkerNode {
  id: string;
  hostname: string;
  os: string;
  arch: string;
  tailscale_ip?: string;
  capabilities: string[];
  max_slots: number;
  active_slots: number;
  status: string;
  last_heartbeat_at: string;
  registered_at: string;
}

export interface WorkerJob {
  id: string;
  repo_name: string;
  task_id?: string;
  github_issue_number?: number;
  app_name?: string;
  workstream: string;
  title: string;
  prompt: string;
  preferred_runner?: string;
  scope_paths: string[];
  worker_id?: string;
  run_id?: string;
  pr_number?: number;
  pr_url?: string;
  status: string;
  result_summary?: string;
  created_at: string;
  leased_at?: string;
  completed_at?: string;
  updated_at: string;
}

export interface WorkerChangedFile {
  status: string;
  path: string;
}

export interface VerifyCheckItem {
  name: string;
  status: 'running' | 'pass' | 'fail' | string;
  duration_sec?: number;
  log_file?: string;
  size_bytes?: number;
  updated_at?: string;
  failure_summary?: string;
  failure_excerpt?: string;
}

export interface VerifyAttemptSummary {
  attempt: number;
  max_attempts?: number;
  started_at?: string;
  command?: string;
  passed_count: number;
  failed_count: number;
  failed_checks?: string[];
  failure_excerpt?: string;
  agent_fix_note?: string;
}

export interface WorkerVerificationLive {
  command?: string;
  attempt?: number;
  max_attempts?: number;
  started_at?: string;
  elapsed_sec: number;
  passed_count: number;
  failed_count: number;
  running_count: number;
  total_seen: number;
  active_check?: string;
  active_sub_cmd?: string;
  active_progress?: string;
  active_log_tail?: string;
  prior_attempts?: VerifyAttemptSummary[];
  checks: VerifyCheckItem[];
  log_dir?: string;
}

export interface WorkerJobLiveResp {
  job: WorkerJob;
  session?: AutomationSession;
  stage: 'queued' | 'worktree' | 'coding' | 'verifying' | 'opening_pr' | 'completed' | 'failed' | 'cancelled' | string;
  elapsed_sec: number;
  worktree_path?: string;
  branch?: string;
  runner?: string;
  changed_files: WorkerChangedFile[];
  diff_stat?: string;
  live_diff?: string;
  live_log_tail?: string;
  verification?: WorkerVerificationLive;
  captured_at: string;
}

export interface PlannedTicketProposal {
  repo_name: string;
  app_name: string;
  workstream: string;
  category?: 'growth_marketing' | 'product_improve' | 'product_prune' | 'engineering_ops' | string;
  evolution_action?: 'distribute' | 'add' | 'improve' | 'simplify' | 'remove' | string;
  execution_mode?: 'autonomous' | 'co_pilot' | string;
  evidence?: string;
  phase?: string;
  pattern_kind?: string;
  trend_label?: string;
  value_hypothesis?: string;
  funnel_events?: string[];
  action_steps?: string[];
  title: string;
  body_markdown: string;
  expected_impact: string;
  scope_paths: string[];
  predicted_risk: string;
  labels: string[];
  github_number?: number;
  github_url?: string;
  created: boolean;
}

export interface ProductToolAudit {
  framework: string;
  audience_kind: string;
  route_count: number;
  component_count: number;
  source_file_count: number;
  test_file_count: number;
  has_demo_or_video: boolean;
  has_growth_playbook: boolean;
  has_social_meta: boolean;
  has_sitemap_or_robots: boolean;
  known_gaps?: string[];
  unused_modules?: string[];
  unused_dependencies?: string[];
  oversized_files?: string[];
  deprecated_files?: string[];
  todo_count: number;
}

export interface UsageMetricSnapshot {
  id: number;
  repo_name: string;
  app_name: string;
  metric_id: string;
  metric_label: string;
  value: number;
  target: number;
  unit?: string;
  direction?: string;
  source: string;
  note?: string;
  captured_at: string;
}

export interface UsageMetricTrend {
  metric_id: string;
  label: string;
  workstream?: string;
  current: number;
  previous?: number;
  target: number;
  unit?: string;
  direction: string;
  delta: number;
  delta_text: string;
  trend: 'improving' | 'regressing' | 'stagnant' | 'uninstrumented' | 'on_target' | string;
  history: number[];
  sample_count: number;
  funnel_events?: string[];
  meaning?: string;
  latest_source?: string;
  latest_note?: string;
  updated_at?: string;
}

export interface UsagePatternInsight {
  id: string;
  kind:
    | 'regression'
    | 'emerging_traction'
    | 'instrumentation_gap'
    | 'activation_dropoff'
    | 'retention_decay'
    | 'conversion_friction'
    | 'operator_observation'
    | string;
  severity: 'high' | 'medium' | 'opportunity' | string;
  metric_id?: string;
  title: string;
  summary: string;
  trend_label: string;
  funnel_events?: string[];
  recommended_action: string;
}

export interface ProductUsageEvolution {
  repo_name: string;
  app_name: string;
  display_name: string;
  analyzed_at: string;
  summary: string;
  value_delivered_count: number;
  improving_metrics_count: number;
  regressing_count: number;
  uninstrumented_count: number;
  tool_audit?: ProductToolAudit;
  metric_trends: UsageMetricTrend[];
  patterns: UsagePatternInsight[];
  recent_observations: UsageMetricSnapshot[];
  proposals: PlannedTicketProposal[];
}

export interface OrcaRepoInfo {
  id: string;
  path: string;
  display_name: string;
  kind: string;
}

export interface OrcaWorkspaceInfo {
  id: string;
  repo_id: string;
  path: string;
  branch?: string;
  display_name: string;
  comment?: string;
  linked_issue?: number;
  linked_pr?: number;
  parent_worktree_id?: string;
  is_main_worktree: boolean;
  is_archived: boolean;
  workspace_status?: string;
}

export interface OrcaRuntimeStatus {
  installed: boolean;
  binary_path?: string;
  app_running: boolean;
  runtime_ready: boolean;
  graph_ready: boolean;
  runtime_id?: string;
  repos: OrcaRepoInfo[];
  workspaces: OrcaWorkspaceInfo[];
  installed_agents: Array<{ id: string; name: string; default: boolean }>;
  detail?: string;
  checked_at: string;
}

export interface OrcaHandoffResult {
  ok: boolean;
  action: string;
  workspace_id?: string;
  workspace_name?: string;
  workspace_path?: string;
  app_workspace_id?: string;
  app_workspace_name?: string;
  product_name?: string;
  product_dir?: string;
  context_sections?: string[];
  repo_id?: string;
  session_id?: string;
  agent_id?: string;
  fallback_deeplink: string;
  message: string;
}

export interface OrcaSyncResult {
  ok: boolean;
  repos_ensured: string[];
  workspaces_ensured: string[];
  errors: string[];
}

export interface AutomationSessionEntry {
  ts: string;
  stage: 'context_seeded' | 'execution' | 'verification' | 'adversarial_review' | 'orca_handoff' | 'delivery' | 'human_review' | 'error' | string;
  actor: string;
  summary: string;
  detail?: string;
}

export interface DeliveryArtifact {
  kind: 'pr' | 'issue' | 'orca_workspace' | 'branch' | 'commit' | 'incident' | string;
  label: string;
  url?: string;
  ref?: string;
}

export interface AutomationSession {
  id: string;
  kind: 'worker_job' | 'pr_review' | 'planner' | 'sre_triage' | 'orca_handoff' | 'pillar_audit' | string;
  repo_name: string;
  app_name?: string;
  title: string;
  trigger_source: string;
  runner?: string;
  worker_id?: string;
  job_id?: string;
  pr_review_id?: string;
  pr_number?: number;
  pr_url?: string;
  issue_number?: number;
  issue_url?: string;
  branch?: string;
  orca_workspace_id?: string;
  orca_session_id?: string;
  context_prompt?: string;
  objective_snapshot?: string;
  transcript: AutomationSessionEntry[];
  delivery_status: 'in_progress' | 'awaiting_review' | 'changes_requested' | 'delivered' | 'failed' | string;
  delivery_summary?: string;
  delivery_artifacts: DeliveryArtifact[];
  review_state: 'pending' | 'approved' | 'changes_requested' | 'auto_delivered' | string;
  reviewed_by?: string;
  review_note?: string;
  reviewed_at?: string;
  started_at: string;
  completed_at?: string;
  updated_at: string;
}

export interface AuditFinding {
  id: string;
  pillar: 'performance' | 'security_auth' | 'cost_billing' | 'backlog_gap' | string;
  severity: 'low' | 'medium' | 'high' | 'critical' | string;
  title: string;
  detail: string;
  evidence?: string;
  recommendation?: string;
  expected_impact?: string;
  action_steps?: string[];
  workstream: string;
  recommended_ticket_title: string;
  scope_paths: string[];
  ticket_created?: boolean;
  github_issue_number?: number;
  github_issue_url?: string;
  workflow_state?: 'open' | 'needs_human' | 'ai_ready' | 'building' | 'delivered' | string;
  worker_job_id?: string;
  jira_key?: string;
}

export interface WorkstreamAudit {
  id: string;
  repo_name: string;
  app_name: string;
  performance_score: number;
  performance_summary: string;
  security_auth_score: number;
  security_auth_summary: string;
  cost_billing_score: number;
  cost_billing_summary: string;
  goal_alignment_score: number;
  goal_alignment_summary: string;
  overall_score: number;
  findings: AuditFinding[];
  audited_at: string;
}

export interface AuditRunReport {
  audited_at: string;
  audits: WorkstreamAudit[];
  tickets_created: string[];
  session_id?: string;
}

export interface JiraConfig {
  enabled: boolean;
  mode: 'auto' | 'orca' | 'rest' | string;
  base_url: string;
  email: string;
  project_keys: string[];
  default_repo: string;
  jql_filter: string;
  ai_ready_label: string;
  ai_ready_status: string;
  mirror_to_github: boolean;
  sync_interval_min: number;
  updated_at: string;
}

export interface JiraConnectionStatus {
  connected: boolean;
  mode: 'orca_jira' | 'jira_rest' | 'unconfigured' | string;
  site_url?: string;
  detail: string;
  setup_hint?: string;
}

export interface JiraTicket {
  key: string;
  project_key: string;
  repo_name: string;
  app_name?: string;
  workstream: string;
  title: string;
  body_markdown: string;
  status: string;
  priority: string;
  labels: string[];
  assignee?: string;
  html_url?: string;
  source: 'orca_jira' | 'jira_rest' | 'manual' | string;
  workflow_state: 'needs_human' | 'ai_ready' | 'in_progress' | 'in_review' | 'delivered' | string;
  github_issue_number?: number;
  github_issue_url?: string;
  pr_number?: number;
  pr_url?: string;
  worker_job_id?: string;
  session_id?: string;
  updated_at: string;
}

export interface FactoryStatusResponse {
  config: FactoryLoopConfig;
  funnel: FactoryPipelineFunnel;
  last_tick?: {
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
  github_webhook_configured?: boolean;
  orca_installed?: boolean;
  project_v2_ready: boolean;
  project_v2_detail: string;
  objectives: AppObjective[];
  pr_reviews: PRReview[];
  needs_human_issues: ProjectIssue[];
  ai_ready_issues: ProjectIssue[];
  incidents: SREIncident[];
  workers: WorkerNode[];
  jobs: WorkerJob[];
  automation_sessions?: AutomationSession[];
  audits?: WorkstreamAudit[];
  jira_tickets?: JiraTicket[];
  jira_config?: JiraConfig;
  jira_status?: JiraConnectionStatus;
}
