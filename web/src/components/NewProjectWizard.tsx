import {
  ArrowLeft,
  ArrowRight,
  Check,
  FolderGit2,
  GitBranch,
  Layers,
  Rocket,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { api } from '../api';
import type { BlueprintSpec, FactoryProject } from '../types';

interface Props {
  onClose: () => void;
  onCreated: (project: FactoryProject, createdTaskCount: number) => void;
}

const FALLBACK_BLUEPRINTS: BlueprintSpec[] = [
  {
    id: 'go-react-service',
    label: 'Go Control Plane + React Web App',
    summary: 'Zero-CGO Go HTTP API & worker with a clean warm-paper React/TypeScript frontend.',
    design_standards:
      'Keep Go packages small with explicit interfaces and `-race` tests. UI follows light-mode editorial surfaces (#FAF9F6 / #FFFFFF / #111110) with semantic typography.',
    adr_title: 'Single static binary with strict API boundary & editorial UI tokens',
    adr_context: 'Multiple parallel agents modify backend and UI concurrently; explicit module boundaries prevent drift.',
    adr_decision: 'Expose versioned JSON APIs under `/api/v1/*` and embed the TypeScript SPA as static assets.',
    adr_guardrails: ['Every handler change requires `go test -race`.', 'Stay strictly within declared `scope_paths`.'],
    adr_design_rules: ['Use warm paper canvas (#FAF9F6), crisp hairline borders (#E5E3DC), and monospace metrics.'],
    compose_file: 'docker-compose.dev.yml',
    starter_tasks: [
      { title: 'Scaffold core HTTP API health & version contract', spec_markdown: '', priority: 1, labels: ['backend'], scope_paths: ['internal/api/**'] },
      { title: 'Build responsive light-mode UI shell & navigation', spec_markdown: '', priority: 1, labels: ['frontend'], scope_paths: ['web/src/**'] },
      { title: 'Configure CI verification & rollout smoke probe', spec_markdown: '', priority: 2, labels: ['infra'], scope_paths: ['.github/**', 'scripts/**'] },
    ],
  },
  {
    id: 'ts-fullstack',
    label: 'TypeScript Full-Stack Service',
    summary: 'Typed API + React UI monorepo with shared schema validation and preview deployments.',
    design_standards: 'Strict TypeScript, shared schemas in `packages/contracts`, accessible primitives, and lean initial bundles.',
    adr_title: 'Shared typed contracts & modular package boundaries',
    adr_context: 'Parallel feature branches break client/server payloads when types are duplicated.',
    adr_decision: 'Centralize API request/response schemas in `packages/contracts` and enforce typecheck + Vitest.',
    adr_guardrails: ['Run `npm run typecheck && npm test` before marking tasks `in_review`.'],
    adr_design_rules: ['Consistent spacing scale, mobile-first layouts, explicit loading/error states.'],
    compose_file: 'docker-compose.dev.yml',
    starter_tasks: [
      { title: 'Define shared API contracts & validation schemas', spec_markdown: '', priority: 1, labels: ['contracts'], scope_paths: ['packages/contracts/**'] },
      { title: 'Implement frontend workspace views & design tokens', spec_markdown: '', priority: 1, labels: ['frontend'], scope_paths: ['apps/web/**'] },
    ],
  },
  {
    id: 'python-ai-pipeline',
    label: 'Python AI & Data Pipeline',
    summary: 'Deterministic async workers, typed Pydantic schemas, eval harnesses, and reproducible runs.',
    design_standards: 'Strict type annotations, Pydantic v2 models, idempotent stages, and offline deterministic pytest fixtures.',
    adr_title: 'Idempotent pipeline stages with deterministic evaluation harness',
    adr_context: 'AI workflows degrade silently unless prompts and schemas are versioned and evaluated automatically.',
    adr_decision: 'Isolate ingestion, transformation, and evals with versioned templates and pytest fixtures.',
    adr_guardrails: ['Never hardcode API keys in source or tests.', 'All writes must be idempotent.'],
    adr_design_rules: ['Emit structured latency and error telemetry per stage.'],
    starter_tasks: [
      { title: 'Implement typed ingestion contracts & schema validation', spec_markdown: '', priority: 1, labels: ['pipeline'], scope_paths: ['src/schemas/**'] },
      { title: 'Add offline evaluation harness & regression fixtures', spec_markdown: '', priority: 1, labels: ['evals'], scope_paths: ['tests/evals/**'] },
    ],
  },
  {
    id: 'multi-service-monorepo',
    label: 'Multi-Service Platform Monorepo',
    summary: 'Multiple deployable services orchestrated with linked worktrees & staged rollout gates.',
    design_standards: 'Clear service ownership under `services/<name>/`, backward-compatible migrations, and staged rollout verification.',
    adr_title: 'Service isolation boundaries & backward-compatible rollout contract',
    adr_context: 'Running 4+ parallel agents requires strict module roots and expand-and-contract migrations.',
    adr_decision: 'Isolate each service behind its own `scope_paths` root and require staging health verification.',
    adr_guardrails: ['Database migrations must be backward compatible with N-1 replicas.'],
    adr_design_rules: ['Every service exposes `/healthz` and structured readiness metrics.'],
    compose_file: 'docker-compose.dev.yml',
    starter_tasks: [
      { title: 'Establish gateway API & service discovery contract', spec_markdown: '', priority: 1, labels: ['platform'], scope_paths: ['services/gateway/**'] },
      { title: 'Configure worker queue & retry policy module', spec_markdown: '', priority: 1, labels: ['worker'], scope_paths: ['services/worker/**'] },
      { title: 'Create shared observability & rollout verification scripts', spec_markdown: '', priority: 2, labels: ['rollout'], scope_paths: ['infra/**'] },
    ],
  },
  {
    id: 'custom',
    label: 'Custom Architecture',
    summary: 'Tailored setup with darkfactory guardrails, scope locks, and MCP tasks.',
    design_standards: 'Small cohesive modules, automated verification tests, and explicit error handling.',
    adr_title: 'Establish darkfactory parallel worktree & guardrail conventions',
    adr_context: 'Multiple isolated sessions will collaborate via herdr/tmux worktrees.',
    adr_decision: 'Use darkfactory-tasks MCP scope locks, native PreToolUse hooks, and staged rollout verification.',
    adr_guardrails: ['Claim tasks atomically before editing files and stay inside `scope_paths`.'],
    adr_design_rules: ['Document key architectural choices as ADRs synced to `AGENTS.md`.'],
    starter_tasks: [],
  },
];

export function NewProjectWizard({ onClose, onCreated }: Props) {
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [blueprints, setBlueprints] = useState<BlueprintSpec[]>(FALLBACK_BLUEPRINTS);

  // Step 1: Identity, Client & GitHub
  const [createNew, setCreateNew] = useState(true);
  const [clientName, setClientName] = useState('Exotherm Platform');
  const [oversightTier, setOversightTier] = useState<'architectural' | 'managed' | 'standard'>('architectural');
  const [githubRepo, setGithubRepo] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [localPath, setLocalPath] = useState('');
  const [branch, setBranch] = useState('main');
  const [direction, setDirection] = useState('');

  // Step 2: Architecture & Guardrails
  const [blueprintId, setBlueprintId] = useState('go-react-service');
  const [guardrailProfile, setGuardrailProfile] = useState<'strict' | 'standard' | 'exploratory'>('strict');
  const [designStandards, setDesignStandards] = useState(FALLBACK_BLUEPRINTS[0]!.design_standards);
  const [adrTitle, setAdrTitle] = useState(FALLBACK_BLUEPRINTS[0]!.adr_title);
  const [adrDecision, setAdrDecision] = useState(FALLBACK_BLUEPRINTS[0]!.adr_decision);

  // Step 3: Isolation, Rollouts & Starter Wave
  const [backend, setBackend] = useState<'herdr' | 'tmux'>('herdr');
  const [vcsMode, setVcsMode] = useState<'jj-colocated' | 'git-worktree'>('jj-colocated');
  const [runner, setRunner] = useState<string>('claude-max');
  const [maxParallel, setMaxParallel] = useState(4);
  const [healthURL, setHealthURL] = useState('');
  const [seedStarterTasks, setSeedStarterTasks] = useState(true);
  const [createInitRollout, setCreateInitRollout] = useState(true);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    void api
      .listBlueprints()
      .then((list) => {
        if (list.length > 0) setBlueprints(list);
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const activeBlueprint = blueprints.find((b) => b.id === blueprintId) ?? blueprints[0]!;

  const selectBlueprint = (bp: BlueprintSpec) => {
    setBlueprintId(bp.id);
    setDesignStandards(bp.design_standards);
    setAdrTitle(bp.adr_title);
    setAdrDecision(bp.adr_decision);
  };

  const canProceedStep1 =
    githubRepo.trim().length > 0 && (createNew || localPath.trim().length > 0);

  const handleSubmit = async () => {
    setSubmitting(true);
    setError('');
    try {
      const canonical = githubRepo.trim().replace(/^https?:\/\/github\.com\//i, '').replace(/\.git$/i, '');
      const res = await api.createProject({
        create_new: createNew,
        name: canonical,
        display_name: displayName.trim() || canonical.split('/').pop() || canonical,
        client_name: clientName.trim() || 'Exotherm Platform',
        oversight_tier: oversightTier,
        vcs_mode: vcsMode,
        github_repo: canonical.includes('/') ? canonical : undefined,
        local_path: localPath.trim() || undefined,
        default_branch: branch.trim() || 'main',
        default_runner: runner,
        blueprint: blueprintId,
        direction_markdown: direction.trim() || activeBlueprint.summary,
        design_standards: designStandards.trim(),
        guardrail_profile: guardrailProfile,
        preferred_backend: backend,
        max_parallel_runs: maxParallel,
        rollout_stages: ['preview', 'staging', 'production'],
        compose_file: activeBlueprint.compose_file,
        initial_adr_title: adrTitle.trim(),
        initial_adr_context: activeBlueprint.adr_context,
        initial_adr_decision: adrDecision.trim(),
        seed_starter_tasks: seedStarterTasks,
        create_initial_rollout: createInitRollout,
        health_url: healthURL.trim() || undefined,
      });
      onCreated(res.project, res.created_tasks?.length ?? 0);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create project');
    } finally {
      setSubmitting(false);
    }
  };

  const steps = [
    { num: 1 as const, label: 'Project & GitHub' },
    { num: 2 as const, label: 'Architecture & Guardrails' },
    { num: 3 as const, label: 'Parallel Isolation & Rollout' },
  ];

  return (
    <div
      className="fixed inset-0 z-50 flex items-end justify-center bg-[#111110]/30 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="New Factory Project Wizard"
        className="flex max-h-[92vh] w-full max-w-2xl flex-col overflow-hidden rounded-t-2xl border border-[#d4d1c7] bg-white shadow-[0_24px_60px_rgba(17,17,16,0.18)] sm:rounded-xl"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Top Header */}
        <div className="flex items-start justify-between border-b border-[#e5e3dc] bg-[#faf9f6] px-5 py-4">
          <div>
            <div className="flex items-center gap-2">
              <span className="inline-flex h-6 w-6 items-center justify-center rounded-md bg-[#111110] text-[#faf9f6]">
                <Sparkles className="h-3.5 w-3.5" />
              </span>
              <h2 className="text-[15px] font-semibold tracking-[-0.02em] text-[#111110]">
                Start Factory Project
              </h2>
            </div>
            <p className="mt-1 text-xs text-[#57554e]">
              Configure direction, consistent ADRs &amp; guardrails, GitHub tracking, and isolated herdr/tmux worktrees.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close project wizard"
            className="rounded-md p-1.5 text-[#8a877f] hover:bg-[#e9e7e0] hover:text-[#111110]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* Stepper Bar */}
        <div className="grid grid-cols-3 border-b border-[#e5e3dc] bg-white px-5 py-2.5 text-xs">
          {steps.map((s) => {
            const active = step === s.num;
            const done = step > s.num;
            return (
              <button
                key={s.num}
                type="button"
                onClick={() => {
                  if (s.num === 1 || canProceedStep1) setStep(s.num);
                }}
                className={`flex items-center gap-2 text-left transition ${
                  active ? 'font-semibold text-[#111110]' : done ? 'text-[#0e6b44]' : 'text-[#8a877f]'
                }`}
              >
                <span
                  className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[10px] font-semibold ${
                    active
                      ? 'bg-[#111110] text-[#faf9f6]'
                      : done
                        ? 'bg-[#ecfdf5] text-[#0e6b44] ring-1 ring-[#bbf7d0]'
                        : 'bg-[#f3f2ec] text-[#8a877f]'
                  }`}
                >
                  {done ? <Check className="h-3 w-3" /> : s.num}
                </span>
                <span className="truncate">{s.label}</span>
              </button>
            );
          })}
        </div>

        {/* Scrollable Body */}
        <div className="flex-1 space-y-4 overflow-y-auto px-5 py-4">
          {step === 1 && (
            <>
              <div className="grid grid-cols-2 gap-2.5">
                <button
                  type="button"
                  onClick={() => setCreateNew(true)}
                  className={`rounded-xl border p-3 text-left transition ${
                    createNew
                      ? 'border-[#111110] bg-[#faf9f6] ring-1 ring-[#111110]'
                      : 'border-[#e5e3dc] bg-white hover:border-[#d4d1c7]'
                  }`}
                >
                  <div className="flex items-center gap-2 text-xs font-semibold text-[#111110]">
                    <Rocket className="h-3.5 w-3.5 text-[#d9481e]" />
                    Start New Project
                  </div>
                  <p className="mt-1 text-[11px] leading-relaxed text-[#57554e]">
                    Initializes a clean Git repo, initial commit, pipeline.yaml, AGENTS.md, .mcp.json, and ADR-001.
                  </p>
                </button>
                <button
                  type="button"
                  onClick={() => setCreateNew(false)}
                  className={`rounded-xl border p-3 text-left transition ${
                    !createNew
                      ? 'border-[#111110] bg-[#faf9f6] ring-1 ring-[#111110]'
                      : 'border-[#e5e3dc] bg-white hover:border-[#d4d1c7]'
                  }`}
                >
                  <div className="flex items-center gap-2 text-xs font-semibold text-[#111110]">
                    <FolderGit2 className="h-3.5 w-3.5 text-[#111110]" />
                    Import Existing Repo
                  </div>
                  <p className="mt-1 text-[11px] leading-relaxed text-[#57554e]">
                    Links an existing local checkout, preserves code, and layers factory guardrails &amp; tracking.
                  </p>
                </button>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-client">
                    Client / Portfolio
                  </label>
                  <input
                    id="wiz-client"
                    placeholder="e.g. Exotherm Platform or Client · Acme"
                    value={clientName}
                    onChange={(e) => setClientName(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-oversight">
                    Oversight Model
                  </label>
                  <select
                    id="wiz-oversight"
                    value={oversightTier}
                    onChange={(e) => setOversightTier(e.target.value as 'architectural' | 'managed' | 'standard')}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="architectural">Architectural Oversight (Tier-2 ADRs &amp; Gates)</option>
                    <option value="managed">Managed Delivery (Full Factory Ops)</option>
                    <option value="standard">Standard Self-Serve</option>
                  </select>
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-gh-repo">
                    GitHub Repository / Canonical Name
                  </label>
                  <input
                    id="wiz-gh-repo"
                    required
                    placeholder="e.g. exotherm/payments-core"
                    value={githubRepo}
                    onChange={(e) => setGithubRepo(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-display-name">
                    Project Display Name
                  </label>
                  <input
                    id="wiz-display-name"
                    placeholder="e.g. Payments Core"
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-direction">
                  Overall Direction &amp; Outcomes
                </label>
                <textarea
                  id="wiz-direction"
                  rows={3}
                  placeholder="What is this project delivering, what invariants matter most, and how do services evolve?"
                  value={direction}
                  onChange={(e) => setDirection(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs leading-relaxed text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>

              <div className="grid gap-3 sm:grid-cols-3">
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-local-path">
                    {createNew ? 'Local Path (leave blank for factory workspace)' : 'Existing Local Git Path'}
                  </label>
                  <input
                    id="wiz-local-path"
                    required={!createNew}
                    placeholder={createNew ? 'Auto: <workdir>/projects/<slug>' : '/path/to/local/checkout'}
                    value={localPath}
                    onChange={(e) => setLocalPath(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-branch">
                    Base Branch
                  </label>
                  <div className="relative">
                    <GitBranch className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-[#8a877f]" />
                    <input
                      id="wiz-branch"
                      value={branch}
                      onChange={(e) => setBranch(e.target.value)}
                      className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] py-2 pr-3 pl-8 text-xs text-[#111110]"
                    />
                  </div>
                </div>
              </div>
            </>
          )}

          {step === 2 && (
            <>
              <div>
                <div className="mb-2 flex items-center justify-between">
                  <label className="text-xs font-medium text-[#57554e]">Architecture Blueprint</label>
                  <span className="text-[11px] text-[#8a877f]">
                    Pre-seeds ADRs, design standards &amp; parallel starter scopes
                  </span>
                </div>
                <div className="grid gap-2 sm:grid-cols-2">
                  {blueprints.map((bp) => {
                    const selected = bp.id === blueprintId;
                    return (
                      <button
                        key={bp.id}
                        type="button"
                        onClick={() => selectBlueprint(bp)}
                        className={`rounded-xl border p-3 text-left transition ${
                          selected
                            ? 'border-[#111110] bg-[#faf9f6] ring-1 ring-[#111110]'
                            : 'border-[#e5e3dc] bg-white hover:border-[#d4d1c7]'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-xs font-semibold text-[#111110]">{bp.label}</span>
                          {bp.starter_tasks.length > 0 && (
                            <span className="font-mono-code rounded bg-[#e9e7e0] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                              {bp.starter_tasks.length} tasks
                            </span>
                          )}
                        </div>
                        <p className="mt-1 text-[11px] leading-snug text-[#57554e]">{bp.summary}</p>
                      </button>
                    );
                  })}
                </div>
              </div>

              <div>
                <label className="mb-1.5 block text-xs font-medium text-[#57554e]">
                  Consistent Guardrail Profile (synced to pipeline.yaml &amp; PreToolUse hook)
                </label>
                <div className="grid grid-cols-3 gap-2">
                  {(
                    [
                      ['strict', 'Strict Production', 'Gates force-push, main push, migrations, Terraform/K8s'],
                      ['standard', 'Standard Factory', 'Gates destructive commands & direct main push'],
                      ['exploratory', 'Exploratory', 'Core safety gates for rapid prototyping'],
                    ] as const
                  ).map(([val, label, hint]) => (
                    <button
                      key={val}
                      type="button"
                      onClick={() => setGuardrailProfile(val)}
                      className={`rounded-lg border p-2.5 text-left transition ${
                        guardrailProfile === val
                          ? 'border-[#0e6b44] bg-[#ecfdf5]/60 ring-1 ring-[#0e6b44]'
                          : 'border-[#e5e3dc] bg-white hover:border-[#d4d1c7]'
                      }`}
                    >
                      <div className="flex items-center gap-1 text-xs font-semibold text-[#111110]">
                        <ShieldCheck className="h-3.5 w-3.5 text-[#0e6b44]" />
                        {label}
                      </div>
                      <p className="mt-0.5 text-[10px] leading-snug text-[#57554e]">{hint}</p>
                    </button>
                  ))}
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-design-std">
                  Consistent Design &amp; Engineering Standards (auto-injected into AGENTS.md &amp; worktrees)
                </label>
                <textarea
                  id="wiz-design-std"
                  rows={2}
                  value={designStandards}
                  onChange={(e) => setDesignStandards(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>

              <div className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6] p-3 space-y-2">
                <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-[#57554e]">
                  <Layers className="h-3.5 w-3.5" /> Initial Accepted ADR (ADR-001)
                </div>
                <input
                  value={adrTitle}
                  onChange={(e) => setAdrTitle(e.target.value)}
                  placeholder="ADR-001 title"
                  className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110]"
                />
                <textarea
                  rows={2}
                  value={adrDecision}
                  onChange={(e) => setAdrDecision(e.target.value)}
                  placeholder="Core architectural decision every parallel session must honor"
                  className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs text-[#111110]"
                />
              </div>
            </>
          )}

          {step === 3 && (
            <>
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-backend">
                    Session Isolation Backend
                  </label>
                  <select
                    id="wiz-backend"
                    value={backend}
                    onChange={(e) => setBackend(e.target.value as 'herdr' | 'tmux')}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="herdr">herdr (primary + tmux fallback)</option>
                    <option value="tmux">tmux isolated sockets</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-vcs-mode">
                    Source Control Mode
                  </label>
                  <select
                    id="wiz-vcs-mode"
                    value={vcsMode}
                    onChange={(e) => setVcsMode(e.target.value as 'jj-colocated' | 'git-worktree')}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="jj-colocated">Jujutsu (jj) Colocated · Stable Change IDs</option>
                    <option value="git-worktree">Git Sibling Worktrees</option>
                  </select>
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-runner">
                    Default Agent Harness
                  </label>
                  <select
                    id="wiz-runner"
                    value={runner}
                    onChange={(e) => setRunner(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="claude-max">Claude Pro Max (claude)</option>
                    <option value="gemini-ultra">Antigravity · Gemini Ultra (agy)</option>
                    <option value="pi">Pi Coding Agent (pi)</option>
                    <option value="codex">Codex CLI (codex)</option>
                    <option value="opencode">OpenCode (opencode)</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-max-parallel">
                    Parallel Wave Size
                  </label>
                  <select
                    id="wiz-max-parallel"
                    value={maxParallel}
                    onChange={(e) => setMaxParallel(Number(e.target.value))}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value={2}>2 concurrent worktrees</option>
                    <option value={4}>4 concurrent worktrees</option>
                    <option value={6}>6 concurrent worktrees</option>
                    <option value={8}>8 concurrent worktrees</option>
                  </select>
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="wiz-health">
                  Optional Service Health Probe URL (tracked over time in Services &amp; Rollouts)
                </label>
                <input
                  id="wiz-health"
                  placeholder="e.g. internal://healthz or http://127.0.0.1:8080/healthz"
                  value={healthURL}
                  onChange={(e) => setHealthURL(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>

              <div className="space-y-2 rounded-xl border border-[#e5e3dc] bg-[#faf9f6] p-3.5 text-xs">
                <div className="font-semibold text-[#111110]">Launchpad Initialization</div>
                <label className="flex cursor-pointer items-start gap-2.5">
                  <input
                    type="checkbox"
                    checked={seedStarterTasks}
                    onChange={(e) => setSeedStarterTasks(e.target.checked)}
                    className="mt-0.5 rounded border-[#d4d1c7]"
                  />
                  <span>
                    <span className="font-medium text-[#111110]">
                      Seed {activeBlueprint.starter_tasks.length} conflict-free starter tasks
                    </span>
                    <span className="block text-[11px] text-[#57554e]">
                      Pre-declares disjoint <code className="font-mono-code">scope_paths</code> linked to ADR-001 so you can immediately click Launch Parallel Wave.
                    </span>
                  </span>
                </label>
                <label className="flex cursor-pointer items-start gap-2.5">
                  <input
                    type="checkbox"
                    checked={createInitRollout}
                    onChange={(e) => setCreateInitRollout(e.target.checked)}
                    className="mt-0.5 rounded border-[#d4d1c7]"
                  />
                  <span>
                    <span className="font-medium text-[#111110]">
                      Initialize staged rollout track (v0.1.0 · preview → staging → production)
                    </span>
                    <span className="block text-[11px] text-[#57554e]">
                      Starts chronological rollout tracking and health-gate snapshots from day one.
                    </span>
                  </span>
                </label>
              </div>
            </>
          )}

          {error && (
            <div
              role="alert"
              className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3 py-2 text-xs font-medium text-[#b91c1c]"
            >
              {error}
            </div>
          )}
        </div>

        {/* Footer Actions */}
        <div className="flex items-center justify-between border-t border-[#e5e3dc] bg-[#faf9f6] px-5 py-3">
          <div className="text-[11px] text-[#8a877f]">
            Step {step} of 3 · Escape to cancel
          </div>
          <div className="flex items-center gap-2">
            {step > 1 && (
              <button
                type="button"
                onClick={() => setStep((s) => (s === 3 ? 2 : 1))}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                Back
              </button>
            )}
            {step < 3 ? (
              <button
                type="button"
                disabled={step === 1 && !canProceedStep1}
                onClick={() => setStep((s) => (s === 1 ? 2 : 3))}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg bg-[#111110] px-4 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-40 sm:min-h-0"
              >
                Continue
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
            ) : (
              <button
                type="button"
                disabled={submitting || !canProceedStep1}
                onClick={() => void handleSubmit()}
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#d9481e] px-4 py-1.5 text-xs font-medium text-white hover:bg-[#bf3c16] disabled:opacity-50 sm:min-h-0"
              >
                <Rocket className="h-3.5 w-3.5" />
                {submitting
                  ? 'Bootstrapping...'
                  : createNew
                    ? 'Bootstrap Project & Guardrails'
                    : 'Import & Sync Project'}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
