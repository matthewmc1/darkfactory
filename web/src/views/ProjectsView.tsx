import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Compass,
  Cpu,
  ExternalLink,
  FileCode2,
  FolderGit2,
  GitBranch,
  Github,
  Layers,
  Lock,
  Play,
  Plus,
  RefreshCw,
  Rocket,
  ShieldCheck,
  Sparkles,
  Trash2,
  Wrench,
  Zap,
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { api } from '../api';
import { OpenInHarnessPopover } from '../components/OpenInHarnessPopover';
import { HarnessBadge, KpiStrip, PageHeader } from '../components/ui';
import type {
  ActionableInsight,
  FactoryProject,
  HarnessCatalog,
  ProjectADR,
  ProjectIssue,
  Run,
  ScopeLock,
  TaskItem,
} from '../types';

interface Props {
  projects: FactoryProject[];
  insights: ActionableInsight[];
  tasks: TaskItem[];
  locks: ScopeLock[];
  runs: Run[];
  catalog: HarnessCatalog | null;
  activeClient: string;
  readOnly: boolean;
  onRefresh: () => void;
  onNewProject: () => void;
  onLaunchWorktree: (project: FactoryProject, preferredRunner?: string) => void;
  onSelectRun: (runId: string) => void;
  onSelectTask: (taskId: string) => void;
  onOpenInbox: () => void;
  onOpenServices: () => void;
  onOpenTrain: () => void;
}

type ProjectSubTab = 'overview' | 'architecture' | 'github' | 'waves';

export function ProjectsView({
  projects,
  insights,
  tasks,
  locks,
  runs,
  catalog,
  activeClient,
  readOnly,
  onRefresh,
  onNewProject,
  onLaunchWorktree,
  onSelectRun,
  onSelectTask,
  onOpenInbox,
  onOpenServices,
  onOpenTrain,
}: Props) {
  const [selectedId, setSelectedId] = useState<string>('');
  const [subTab, setSubTab] = useState<ProjectSubTab>('overview');
  const [showAllInsights, setShowAllInsights] = useState(false);

  const [adrs, setAdrs] = useState<ProjectADR[]>([]);
  const [issues, setIssues] = useState<ProjectIssue[]>([]);
  const [loadingDetail, setLoadingDetail] = useState(false);

  // Editable Direction, Client & Standards state for selected project
  const [editClient, setEditClient] = useState('Exotherm Platform');
  const [editVcsMode, setEditVcsMode] = useState('jj-colocated');
  const [editDirection, setEditDirection] = useState('');
  const [editDesign, setEditDesign] = useState('');
  const [editGitHub, setEditGitHub] = useState('');
  const [editGuardrail, setEditGuardrail] = useState('standard');
  const [editBackend, setEditBackend] = useState('herdr');
  const [editMaxParallel, setEditMaxParallel] = useState(4);

  // New ADR inline form
  const [newADROpen, setNewADROpen] = useState(false);
  const [adrTitle, setAdrTitle] = useState('');
  const [adrContext, setAdrContext] = useState('');
  const [adrDecision, setAdrDecision] = useState('');
  const [adrGuardrailLine, setAdrGuardrailLine] = useState('');
  const [adrDesignLine, setAdrDesignLine] = useState('');

  // New Issue inline form
  const [newIssueOpen, setNewIssueOpen] = useState(false);
  const [issueNum, setIssueNum] = useState('');
  const [issueTitle, setIssueTitle] = useState('');
  const [issueBody, setIssueBody] = useState('');
  const [issuePriority, setIssuePriority] = useState(1);

  // Parallel Wave Launcher controls
  const [waveBackend, setWaveBackend] = useState<'herdr' | 'tmux'>('herdr');
  const [waveStrategy, setWaveStrategy] = useState<
    'balanced' | 'multi-harness' | 'claude-max' | 'gemini-ultra' | 'pi' | 'codex' | 'opencode'
  >('multi-harness');
  const [waveIsolateNet, setWaveIsolateNet] = useState(false);
  const [selectedWaveIds, setSelectedWaveIds] = useState<string[]>([]);
  const [lastLaunchedRuns, setLastLaunchedRuns] = useState<Run[]>([]);

  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');

  const selectedProject = useMemo(() => {
    if (projects.length === 0) return null;
    return projects.find((p) => p.id === selectedId) ?? projects[0]!;
  }, [projects, selectedId]);

  useEffect(() => {
    if (selectedProject && selectedProject.id !== selectedId) {
      setSelectedId(selectedProject.id);
    }
  }, [selectedProject, selectedId]);

  useEffect(() => {
    if (!selectedProject) return;
    setEditClient(selectedProject.client_name || 'Exotherm Platform');
    setEditVcsMode(selectedProject.vcs_mode || 'git-worktree');
    setEditDirection(selectedProject.direction_markdown || '');
    setEditDesign(selectedProject.design_standards || '');
    setEditGitHub(selectedProject.github_repo || '');
    setEditGuardrail(selectedProject.guardrail_profile || 'standard');
    setEditBackend(selectedProject.preferred_backend || 'herdr');
    setEditMaxParallel(selectedProject.max_parallel_runs || 4);
    setWaveBackend(selectedProject.preferred_backend === 'tmux' ? 'tmux' : 'herdr');
    setSelectedWaveIds(selectedProject.ready_wave_task_ids || []);
    setLastLaunchedRuns([]);
  }, [selectedProject]);

  const loadProjectDetails = useCallback(async (projectId: string) => {
    setLoadingDetail(true);
    try {
      const [adrData, issueData] = await Promise.all([
        api.listProjectADRs(projectId).catch(() => [] as ProjectADR[]),
        api.listProjectIssues(projectId).catch(() => [] as ProjectIssue[]),
      ]);
      setAdrs(adrData);
      setIssues(issueData);
    } finally {
      setLoadingDetail(false);
    }
  }, []);

  useEffect(() => {
    if (selectedProject) {
      void loadProjectDetails(selectedProject.id);
    }
  }, [selectedProject, loadProjectDetails]);

  const projectTasks = useMemo(
    () => (selectedProject ? tasks.filter((t) => t.repo === selectedProject.name) : []),
    [selectedProject, tasks],
  );
  const projectRuns = useMemo(
    () => (selectedProject ? runs.filter((r) => r.repo === selectedProject.name) : []),
    [selectedProject, runs],
  );
  const projectLocks = useMemo(
    () => (selectedProject ? locks.filter((l) => l.repo === selectedProject.name) : []),
    [selectedProject, locks],
  );

  const readyWaveTasks = useMemo(() => {
    if (!selectedProject) return [];
    const idSet = new Set(selectedProject.ready_wave_task_ids || []);
    return projectTasks.filter((t) => idSet.has(t.id));
  }, [selectedProject, projectTasks]);

  const blockedOrContendedTasks = useMemo(() => {
    const readySet = new Set(readyWaveTasks.map((t) => t.id));
    return projectTasks.filter((t) => t.status === 'planned' && !readySet.has(t.id));
  }, [projectTasks, readyWaveTasks]);

  const visibleInsights = showAllInsights ? insights : insights.slice(0, 3);

  const handleSaveDirection = async (syncFiles: boolean) => {
    if (!selectedProject) return;
    setBusyKey('save-dir');
    setError('');
    setNotice('');
    try {
      await api.updateProject(selectedProject.id, {
        client_name: editClient.trim() || 'Exotherm Platform',
        vcs_mode: editVcsMode,
        github_repo: editGitHub.trim(),
        direction_markdown: editDirection.trim(),
        design_standards: editDesign.trim(),
        guardrail_profile: editGuardrail,
        preferred_backend: editBackend,
        max_parallel_runs: editMaxParallel,
        sync_files: syncFiles,
      });
      setNotice(
        syncFiles
          ? `Saved governance & synced .darkfactory/architecture.md + AGENTS.md for ${selectedProject.name}.`
          : `Updated project governance for ${selectedProject.name}.`,
      );
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update project');
    } finally {
      setBusyKey(null);
    }
  };

  const handleSyncArchitecture = async (projectId: string, projectName: string) => {
    setBusyKey('sync-arch-' + projectId);
    setError('');
    setNotice('');
    try {
      const res = await api.syncProjectArchitecture(projectId);
      setNotice(`Synced ${res.updated.join(', ')} in ${projectName}. Future worktrees automatically inherit these rules.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Architecture sync failed');
    } finally {
      setBusyKey(null);
    }
  };

  const handleCreateADR = async (e: FormEvent) => {
    e.preventDefault();
    if (!selectedProject || !adrTitle.trim()) return;
    setBusyKey('create-adr');
    setError('');
    setNotice('');
    try {
      const guardrails = adrGuardrailLine
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean);
      const designRules = adrDesignLine
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean);
      const created = await api.createProjectADR(selectedProject.id, {
        title: adrTitle.trim(),
        status: 'proposed',
        context_markdown: adrContext.trim(),
        decision_markdown: adrDecision.trim(),
        guardrails,
        design_rules: designRules,
      });
      setNotice(`Proposed ADR-${String(created.number).padStart(3, '0')}: ${created.title}.`);
      setAdrTitle('');
      setAdrContext('');
      setAdrDecision('');
      setAdrGuardrailLine('');
      setAdrDesignLine('');
      setNewADROpen(false);
      await loadProjectDetails(selectedProject.id);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create ADR');
    } finally {
      setBusyKey(null);
    }
  };

  const handleADRStatus = async (adr: ProjectADR, nextStatus: 'accepted' | 'superseded', syncFiles: boolean) => {
    setBusyKey('adr-' + adr.id);
    setError('');
    setNotice('');
    try {
      const res = await api.updateADR(adr.id, { status: nextStatus, sync_files: syncFiles });
      const syncedNote =
        res.synced_files && res.synced_files.length > 0
          ? ` Synced ${res.synced_files.join(', ')}.`
          : '';
      setNotice(`ADR-${String(adr.number).padStart(3, '0')} marked ${nextStatus}.${syncedNote}`);
      if (selectedProject) await loadProjectDetails(selectedProject.id);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update ADR');
    } finally {
      setBusyKey(null);
    }
  };

  const handleCreateIssue = async (e: FormEvent) => {
    e.preventDefault();
    if (!selectedProject || !issueTitle.trim()) return;
    setBusyKey('create-issue');
    setError('');
    setNotice('');
    try {
      await api.createProjectIssue(selectedProject.id, {
        github_number: issueNum.trim() ? Number(issueNum.trim()) : 0,
        title: issueTitle.trim(),
        body_markdown: issueBody.trim(),
        priority: issuePriority,
        labels: ['key-issue'],
      });
      setIssueNum('');
      setIssueTitle('');
      setIssueBody('');
      setNewIssueOpen(false);
      setNotice('Tracked key issue on project.');
      await loadProjectDetails(selectedProject.id);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add issue');
    } finally {
      setBusyKey(null);
    }
  };

  const handleSyncGitHub = async () => {
    if (!selectedProject) return;
    setBusyKey('gh-sync');
    setError('');
    setNotice('');
    try {
      const res = await api.syncGitHubIssues(selectedProject.id);
      setNotice(`Synced ${res.synced} open issues from github.com/${res.repo}.`);
      setIssues(res.issues);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'GitHub sync failed');
    } finally {
      setBusyKey(null);
    }
  };

  const handlePromoteIssue = async (issueId: string) => {
    setBusyKey('promote-' + issueId);
    setError('');
    setNotice('');
    try {
      const res = await api.promoteIssueToTask(issueId);
      setNotice(`Created scoped task ${res.task.id} (${res.task.title}) linked to GitHub issue.`);
      if (selectedProject) await loadProjectDetails(selectedProject.id);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to promote issue');
    } finally {
      setBusyKey(null);
    }
  };

  const handleLaunchWave = async (projectId: string, taskIds?: string[], backendOverride?: string) => {
    setBusyKey('wave-' + projectId);
    setError('');
    setNotice('');
    try {
      const res = await api.launchParallelWave(projectId, {
        task_ids: taskIds && taskIds.length > 0 ? taskIds : undefined,
        backend: backendOverride || waveBackend,
        runner_strategy: waveStrategy,
        isolate_network: waveIsolateNet,
      });
      setLastLaunchedRuns(res.launched);
      setNotice(
        `Launched ${res.launched.length} isolated ${res.backend} worktree${res.launched.length === 1 ? '' : 's'} (${res.strategy} model routing)${
          res.skipped.length > 0 ? ` · ${res.skipped.length} skipped` : ''
        }.`,
      );
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Parallel wave launch failed');
    } finally {
      setBusyKey(null);
    }
  };

  const handleInsightAction = async (ins: ActionableInsight) => {
    setError('');
    setNotice('');
    const payload = ins.action_payload ?? {};
    switch (ins.action_kind) {
      case 'open_inbox':
        onOpenInbox();
        return;
      case 'open_services':
        onOpenServices();
        return;
      case 'open_train':
        onOpenTrain();
        return;
      case 'run_merge_train': {
        const repoArg = typeof payload.repo === 'string' ? payload.repo : undefined;
        setBusyKey('ins-' + ins.id);
        try {
          const res = await api.runMergeTrain(repoArg);
          setNotice(res.outcome.summary);
          onRefresh();
        } catch (err) {
          setError(err instanceof Error ? err.message : 'Speculative batch failed');
        } finally {
          setBusyKey(null);
        }
        return;
      }
      case 'open_task':
        if (typeof payload.task_id === 'string') onSelectTask(payload.task_id);
        return;
      case 'launch_wave': {
        const repoId = typeof payload.repo_id === 'string' ? payload.repo_id : '';
        const targetProj = projects.find((p) => p.id === repoId || p.name === ins.repo);
        if (!targetProj) return;
        const taskIds = Array.isArray(payload.task_ids) ? (payload.task_ids as string[]) : undefined;
        const be = typeof payload.backend === 'string' ? payload.backend : targetProj.preferred_backend;
        setSelectedId(targetProj.id);
        setSubTab('waves');
        await handleLaunchWave(targetProj.id, taskIds, be);
        return;
      }
      case 'promote_rollout': {
        const rid = typeof payload.rollout_id === 'string' ? payload.rollout_id : '';
        if (!rid) return;
        setBusyKey('ins-' + ins.id);
        try {
          const updated = await api.advanceRollout(rid);
          setNotice(`Promoted ${updated.repo_name} ${updated.version} to ${updated.stage} (${updated.status}).`);
          onRefresh();
        } catch (err) {
          setError(err instanceof Error ? err.message : 'Rollout promotion failed');
        } finally {
          setBusyKey(null);
        }
        return;
      }
      case 'promote_issue': {
        const iid = typeof payload.issue_id === 'string' ? payload.issue_id : '';
        if (!iid) return;
        await handlePromoteIssue(iid);
        return;
      }
      case 'accept_adr': {
        const aid = typeof payload.adr_id === 'string' ? payload.adr_id : '';
        if (!aid) return;
        setBusyKey('ins-' + ins.id);
        try {
          const res = await api.updateADR(aid, { status: 'accepted', sync_files: true });
          setNotice(
            `Accepted ADR-${String(res.adr.number).padStart(3, '0')} & synced architecture to ${res.adr.repo_name}.`,
          );
          if (selectedProject) await loadProjectDetails(selectedProject.id);
          onRefresh();
        } catch (err) {
          setError(err instanceof Error ? err.message : 'ADR accept failed');
        } finally {
          setBusyKey(null);
        }
        return;
      }
      case 'sync_architecture': {
        const rid = typeof payload.repo_id === 'string' ? payload.repo_id : '';
        if (rid) await handleSyncArchitecture(rid, ins.repo || 'project');
        return;
      }
    }
  };

  const handleRemoveProject = async (proj: FactoryProject) => {
    setBusyKey('del-' + proj.id);
    setError('');
    setNotice('');
    try {
      await api.deleteRepo(proj.id);
      setNotice(`Removed ${proj.name} from factory registry.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Remove failed');
    } finally {
      setBusyKey(null);
    }
  };

  const avgOversight = useMemo(() => {
    if (projects.length === 0) return 0;
    const sum = projects.reduce((acc, p) => acc + (p.oversight_score || 70), 0);
    return Math.round(sum / projects.length);
  }, [projects]);
  const totalWaveReady = useMemo(
    () => projects.reduce((acc, p) => acc + (p.ready_wave_task_ids?.length || 0), 0),
    [projects],
  );
  const totalQueuedChanges = useMemo(
    () => projects.reduce((acc, p) => acc + (p.queued_changes || 0), 0),
    [projects],
  );
  const clientCount = useMemo(() => {
    const s = new Set(projects.map((p) => p.client_name || 'Exotherm Platform'));
    return s.size;
  }, [projects]);

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={activeClient ? `Client Portfolio · ${activeClient}` : 'Exotherm Software Factory · Architectural Control Plane'}
        title="Factory Projects"
        subtitle="Architectural oversight across client repositories, ADRs synced to AGENTS.md, multi-harness parallel waves (AGY, Claude, Pi), and speculative merge trains."
        actions={
          !readOnly && (
            <>
              <button
                type="button"
                onClick={onOpenTrain}
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
              >
                <Zap className="h-3.5 w-3.5 text-[#d9481e]" />
                Merge Train ({totalQueuedChanges})
              </button>
              <button
                type="button"
                onClick={onNewProject}
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
              >
                <Plus className="h-3.5 w-3.5" />
                New Project
              </button>
            </>
          )
        }
      />

      <KpiStrip
        items={[
          {
            label: 'Managed Portfolio',
            value: `${projects.length} repo${projects.length === 1 ? '' : 's'}`,
            caption: `${clientCount} client${clientCount === 1 ? '' : 's'} · ${runs.length} active workload${runs.length === 1 ? '' : 's'}`,
          },
          {
            label: 'Architectural Oversight',
            value: `${avgOversight}/100`,
            caption: 'ADRs, AGENTS.md, PreToolUse hooks & gates',
            tone: avgOversight >= 80 ? 'emerald' : 'amber',
          },
          {
            label: 'Parallel Wave Capacity',
            value: `${totalWaveReady} ready`,
            caption: 'Disjoint scope-locked tasks across AGY / Claude / Pi',
          },
          {
            label: 'Speculative Train',
            value: `${totalQueuedChanges} queued`,
            caption: 'Change-ID stacks ready for batch landing',
            tone: totalQueuedChanges > 0 ? 'ember' : 'default',
          },
        ]}
      />

      {/* Actionable Insights Strip with Embedded Open in AGY / Pi / Tooling */}
      {insights.length > 0 && (
        <section aria-label="Actionable Insights" className="space-y-2.5">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-[0.08em] text-[#57554e]">
              <Sparkles className="h-3.5 w-3.5 text-[#d9481e]" />
              Actionable Insights
              <span className="font-mono-code rounded bg-[#e9e7e0] px-1.5 py-0.5 text-[10px] text-[#111110]">
                {insights.length}
              </span>
            </div>
            {insights.length > 3 && (
              <button
                type="button"
                onClick={() => setShowAllInsights((v) => !v)}
                className="text-xs font-medium text-[#57554e] hover:text-[#111110]"
              >
                {showAllInsights ? 'Show top 3' : `Show all ${insights.length}`}
              </button>
            )}
          </div>

          <div className="divide-y divide-[#e5e3dc] overflow-visible rounded-xl border border-[#e5e3dc] bg-white">
            {visibleInsights.map((ins) => {
              const targetProj = projects.find((p) => p.name === ins.repo);
              return (
                <div
                  key={ins.id}
                  className="flex flex-col justify-between gap-3 px-4 py-3.5 lg:flex-row lg:items-center"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold uppercase ${insightBadge(ins.severity)}`}>
                        {ins.category.replace('_', ' ')}
                      </span>
                      {ins.client_name && (
                        <span className="text-[11px] font-medium text-[#57554e]">{ins.client_name}</span>
                      )}
                      {ins.repo && (
                        <span className="font-mono-code text-[11px] text-[#8a877f]">{ins.repo}</span>
                      )}
                    </div>
                    <div className="mt-1 text-[13px] font-semibold text-[#111110]">{ins.title}</div>
                    <p className="mt-0.5 text-xs leading-relaxed text-[#57554e]">{ins.detail}</p>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <OpenInHarnessPopover
                      compact
                      label="Open in AGY"
                      handoff={ins.handoff}
                      catalog={catalog}
                      repo={ins.repo}
                      workdir={targetProj?.local_path}
                      title={ins.title}
                      promptBrief={ins.detail}
                      onDispatchManaged={
                        !readOnly && targetProj
                          ? (runnerId) => onLaunchWorktree(targetProj, runnerId)
                          : undefined
                      }
                    />
                    {!readOnly && (
                      <button
                        type="button"
                        disabled={busyKey === 'ins-' + ins.id || busyKey === 'wave-' + String(ins.action_payload?.repo_id ?? '')}
                        onClick={() => void handleInsightAction(ins)}
                        className={`inline-flex min-h-[34px] shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-lg px-3 py-1.5 text-xs font-medium transition disabled:opacity-50 sm:min-h-0 ${
                          ins.severity === 'critical'
                            ? 'bg-[#d9481e] text-white hover:bg-[#bf3c16]'
                            : ins.action_kind === 'launch_wave' || ins.action_kind === 'run_merge_train'
                              ? 'bg-[#111110] text-[#faf9f6] hover:bg-[#2a2a28]'
                              : 'border border-[#d4d1c7] bg-white text-[#111110] hover:bg-[#f3f2ec]'
                        }`}
                      >
                        {ins.action_label}
                        <ArrowRight className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {notice && (
        <div className="rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-3.5 py-2 text-xs text-[#0e6b44]">
          {notice}
        </div>
      )}
      {error && (
        <div
          role="alert"
          className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2 text-xs font-medium text-[#b91c1c]"
        >
          {error}
        </div>
      )}

      {/* Project Selector Cards */}
      {projects.length > 0 ? (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {projects.map((p) => {
            const active = selectedProject?.id === p.id;
            return (
              <button
                key={p.id}
                type="button"
                onClick={() => setSelectedId(p.id)}
                className={`flex flex-col justify-between rounded-xl border p-4 text-left transition ${
                  active
                    ? 'border-[#111110] bg-white shadow-[0_2px_8px_rgba(17,17,16,0.06)] ring-1 ring-[#111110]'
                    : 'border-[#e5e3dc] bg-white hover:border-[#d4d1c7]'
                }`}
              >
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
                        {p.client_name || 'Exotherm Platform'}
                      </div>
                      <div className="mt-0.5 flex items-center gap-1.5">
                        <FolderGit2 className="h-4 w-4 shrink-0 text-[#111110]" />
                        <span className="truncate text-sm font-semibold text-[#111110]">
                          {p.display_name || p.name}
                        </span>
                      </div>
                      <div className="font-mono-code mt-0.5 truncate text-[11px] text-[#8a877f]">
                        {p.github_repo || p.name}
                      </div>
                    </div>
                    <div className="flex shrink-0 flex-col items-end gap-1">
                      <span className="font-mono-code rounded border border-[#bbf7d0] bg-[#ecfdf5] px-1.5 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                        {p.oversight_score ?? 85}/100
                      </span>
                      {p.latest_rollout && (
                        <span
                          className={`rounded border px-1.5 py-0.5 font-mono-code text-[10px] font-medium ${rolloutPill(p.latest_rollout.status)}`}
                        >
                          {p.latest_rollout.stage} · {p.latest_rollout.version}
                        </span>
                      )}
                    </div>
                  </div>
                  <p className="mt-2 line-clamp-2 text-xs leading-relaxed text-[#57554e]">
                    {p.direction_markdown || 'Registered Git project ready for isolated parallel worktrees.'}
                  </p>
                </div>

                <div className="font-mono-code mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-[#f0eee8] pt-2.5 text-[10px] text-[#57554e]">
                  <span>{p.adr_accepted} ADRs</span>
                  <span>{p.open_issues} issues</span>
                  <span className={p.ready_wave_task_ids.length >= 2 ? 'font-semibold text-[#0e6b44]' : ''}>
                    {p.ready_wave_task_ids.length} wave-ready
                  </span>
                  <span>{p.active_runs} active</span>
                  <span className="ml-auto uppercase text-[#8a877f]">{p.preferred_backend || 'herdr'}</span>
                </div>
              </button>
            );
          })}
        </div>
      ) : (
        <div className="bg-paper-dots rounded-xl border border-[#e5e3dc] bg-white px-6 py-12 text-center">
          <div className="mx-auto flex h-10 w-10 items-center justify-center rounded-xl bg-[#111110] text-[#faf9f6]">
            <Rocket className="h-5 w-5" />
          </div>
          <h2 className="mt-3 text-sm font-semibold text-[#111110]">Start your first Factory Project</h2>
          <p className="mx-auto mt-1 max-w-md text-xs text-[#57554e]">
            Bootstrap a new Git-backed project or import an existing repository with consistent ADRs, AGENTS.md guardrails, GitHub tracking, and parallel herdr/tmux waves.
          </p>
          {!readOnly && (
            <button
              type="button"
              onClick={onNewProject}
              className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28]"
            >
              <Plus className="h-3.5 w-3.5" />
              New Project
            </button>
          )}
        </div>
      )}

      {/* Selected Project Workbench */}
      {selectedProject && (
        <section className="overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
          {/* Workbench Header */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#e5e3dc] bg-[#faf9f6] px-5 py-4">
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-base font-semibold tracking-[-0.02em] text-[#111110]">
                  {selectedProject.display_name || selectedProject.name}
                </h2>
                <span className="font-mono-code rounded border border-[#e5e3dc] bg-white px-2 py-0.5 text-[11px] text-[#57554e]">
                  {selectedProject.name}
                </span>
                <span className="inline-flex items-center gap-1 rounded border border-[#bbf7d0] bg-[#ecfdf5] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                  <ShieldCheck className="h-3 w-3" />
                  {selectedProject.guardrail_profile || 'standard'} guardrails
                </span>
                <span className="font-mono-code rounded border border-[#e5e3dc] bg-white px-1.5 py-0.5 text-[10px] text-[#57554e]">
                  {selectedProject.preferred_backend || 'herdr'} · up to {selectedProject.max_parallel_runs || 4}x
                </span>
              </div>
              <div className="font-mono-code mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-[#8a877f]">
                {selectedProject.local_path && (
                  <span className="truncate">{selectedProject.local_path}</span>
                )}
                <span className="inline-flex items-center gap-1">
                  <GitBranch className="h-3 w-3" />
                  {selectedProject.current_branch || selectedProject.default_branch}
                  {selectedProject.head_sha ? ` @ ${selectedProject.head_sha}` : ''}
                </span>
                {selectedProject.github_repo && (
                  <a
                    href={`https://github.com/${selectedProject.github_repo}`}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 text-[#111110] hover:underline"
                  >
                    <Github className="h-3 w-3" />
                    {selectedProject.github_repo}
                    <ExternalLink className="h-2.5 w-2.5" />
                  </a>
                )}
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              <OpenInHarnessPopover
                label="Open in AGY"
                handoff={selectedProject.handoff}
                catalog={catalog}
                repo={selectedProject.name}
                workdir={selectedProject.local_path}
                title={selectedProject.display_name || selectedProject.name}
                onDispatchManaged={
                  !readOnly && selectedProject.git_valid
                    ? (runnerId) => onLaunchWorktree(selectedProject, runnerId)
                    : undefined
                }
              />
              {!readOnly && (
                <>
                  {selectedProject.ready_wave_task_ids.length > 0 && (
                    <button
                      type="button"
                      onClick={() => setSubTab('waves')}
                      className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#d9481e] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#bf3c16] sm:min-h-0"
                    >
                      <Zap className="h-3.5 w-3.5" />
                      Parallel Wave ({selectedProject.ready_wave_task_ids.length})
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={!selectedProject.git_valid}
                    onClick={() => onLaunchWorktree(selectedProject)}
                    className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-40 sm:min-h-0"
                  >
                    <Play className="h-3 w-3" />
                    Single Worktree
                  </button>
                  {selectedProject.git_valid && (
                    <button
                      type="button"
                      disabled={busyKey === 'sync-arch-' + selectedProject.id}
                      onClick={() => void handleSyncArchitecture(selectedProject.id, selectedProject.name)}
                      className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
                    >
                      <Wrench className="h-3 w-3" />
                      Sync AGENTS.md
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={busyKey === 'del-' + selectedProject.id}
                    onClick={() => void handleRemoveProject(selectedProject)}
                    aria-label="Remove project"
                    title="Unregister project"
                    className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-lg border border-transparent p-1.5 text-[#8a877f] hover:border-[#fecaca] hover:bg-[#fef2f2] hover:text-[#b91c1c] sm:min-h-0 sm:min-w-0"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </>
              )}
            </div>
          </div>

          {/* 4-Stage Interactive Factory Flow Bar */}
          <div className="grid grid-cols-2 border-b border-[#e5e3dc] bg-white lg:grid-cols-4">
            <button
              type="button"
              onClick={() => setSubTab('architecture')}
              className="flex flex-col border-r border-b border-[#f0eee8] px-4 py-3 text-left transition hover:bg-[#faf9f6] lg:border-b-0"
            >
              <span className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                1 · Architecture
              </span>
              <span className="mt-0.5 text-xs font-semibold text-[#111110]">
                {selectedProject.adr_accepted} Accepted · {selectedProject.adr_proposed} Proposed
              </span>
              <span className="mt-0.5 text-[11px] text-[#57554e]">
                {selectedProject.has_architecture_md ? 'Synced to AGENTS.md' : 'Ready to sync'}
              </span>
            </button>
            <button
              type="button"
              onClick={() => setSubTab('github')}
              className="flex flex-col border-b border-[#f0eee8] px-4 py-3 text-left transition hover:bg-[#faf9f6] lg:border-r lg:border-b-0"
            >
              <span className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                2 · GitHub &amp; Tasks
              </span>
              <span className="mt-0.5 text-xs font-semibold text-[#111110]">
                {selectedProject.open_issues} Key Issues · {selectedProject.tasks_total} Tasks
              </span>
              <span className="mt-0.5 text-[11px] text-[#57554e]">
                {selectedProject.tasks_done} done · {selectedProject.tasks_in_progress} active
              </span>
            </button>
            <button
              type="button"
              onClick={() => setSubTab('waves')}
              className="flex flex-col border-r border-[#f0eee8] px-4 py-3 text-left transition hover:bg-[#faf9f6]"
            >
              <span className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                3 · Parallel Worktrees
              </span>
              <span className="mt-0.5 text-xs font-semibold text-[#111110]">
                {selectedProject.active_runs} Running · {selectedProject.ready_wave_task_ids.length} Wave-Ready
              </span>
              <span className="mt-0.5 text-[11px] text-[#57554e]">
                {selectedProject.preferred_backend || 'herdr'} / tmux · {projectLocks.length} scope locks
              </span>
            </button>
            <button
              type="button"
              onClick={onOpenServices}
              className="flex flex-col px-4 py-3 text-left transition hover:bg-[#faf9f6]"
            >
              <span className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                4 · Services &amp; Rollout
              </span>
              <span className="mt-0.5 text-xs font-semibold text-[#111110]">
                {selectedProject.latest_rollout
                  ? `${selectedProject.latest_rollout.version} · ${selectedProject.latest_rollout.stage}`
                  : 'No active rollout'}
              </span>
              <span className="mt-0.5 text-[11px] text-[#57554e]">
                {selectedProject.total_services > 0
                  ? `${selectedProject.healthy_services}/${selectedProject.total_services} probes healthy`
                  : 'View rollout timeline'}
              </span>
            </button>
          </div>

          {/* Sub-tab Strip */}
          <div className="flex flex-wrap items-center gap-1 border-b border-[#e5e3dc] bg-[#faf9f6] px-4 py-2">
            {(
              [
                ['overview', 'Overview & Direction', Compass],
                ['architecture', `Architecture & ADRs (${adrs.length})`, Layers],
                ['github', `GitHub & Key Issues (${issues.length})`, Github],
                ['waves', `Parallel Waves (${readyWaveTasks.length})`, Cpu],
              ] as const
            ).map(([key, label, Icon]) => {
              const active = subTab === key;
              return (
                <button
                  key={key}
                  type="button"
                  onClick={() => setSubTab(key)}
                  className={`inline-flex min-h-[36px] items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition sm:min-h-0 ${
                    active
                      ? 'bg-white text-[#111110] shadow-[0_1px_2px_rgba(17,17,16,0.06)] ring-1 ring-[#e5e3dc]'
                      : 'text-[#57554e] hover:bg-white/70 hover:text-[#111110]'
                  }`}
                >
                  <Icon className="h-3.5 w-3.5" />
                  {label}
                </button>
              );
            })}
          </div>

          {/* Sub-tab Content */}
          <div className="p-5">
            {subTab === 'overview' && (
              <div className="grid gap-5 lg:grid-cols-3">
                <div className="space-y-4 lg:col-span-2">
                  <div>
                    <label className="mb-1 block text-xs font-semibold text-[#111110]" htmlFor="proj-dir-edit">
                      Overall Project Direction
                    </label>
                    <textarea
                      id="proj-dir-edit"
                      rows={3}
                      disabled={readOnly}
                      value={editDirection}
                      onChange={(e) => setEditDirection(e.target.value)}
                      className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs leading-relaxed text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none disabled:opacity-70"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-semibold text-[#111110]" htmlFor="proj-design-edit">
                      Consistent Design &amp; Architecture Standards
                    </label>
                    <textarea
                      id="proj-design-edit"
                      rows={3}
                      disabled={readOnly}
                      value={editDesign}
                      onChange={(e) => setEditDesign(e.target.value)}
                      className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs leading-relaxed text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none disabled:opacity-70"
                    />
                  </div>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="proj-client-edit">
                        Client / Portfolio
                      </label>
                      <input
                        id="proj-client-edit"
                        disabled={readOnly}
                        value={editClient}
                        onChange={(e) => setEditClient(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="proj-vcs-edit">
                        Source Control Engine
                      </label>
                      <select
                        id="proj-vcs-edit"
                        disabled={readOnly}
                        value={editVcsMode}
                        onChange={(e) => setEditVcsMode(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
                      >
                        <option value="jj-colocated">Jujutsu (jj) Colocated · Stable Change IDs</option>
                        <option value="git-worktree">Git Sibling Worktrees</option>
                      </select>
                    </div>
                  </div>
                  <div className="grid gap-3 sm:grid-cols-3">
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="proj-gh-edit">
                        GitHub Repo
                      </label>
                      <input
                        id="proj-gh-edit"
                        disabled={readOnly}
                        value={editGitHub}
                        onChange={(e) => setEditGitHub(e.target.value)}
                        placeholder="owner/repo"
                        className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
                      />
                    </div>
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="proj-guard-edit">
                        Guardrail Profile
                      </label>
                      <select
                        id="proj-guard-edit"
                        disabled={readOnly}
                        value={editGuardrail}
                        onChange={(e) => setEditGuardrail(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
                      >
                        <option value="strict">Strict Production</option>
                        <option value="standard">Standard Factory</option>
                        <option value="exploratory">Exploratory</option>
                      </select>
                    </div>
                    <div>
                      <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="proj-be-edit">
                        Isolation Backend
                      </label>
                      <select
                        id="proj-be-edit"
                        disabled={readOnly}
                        value={editBackend}
                        onChange={(e) => setEditBackend(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
                      >
                        <option value="herdr">herdr (tmux fallback)</option>
                        <option value="tmux">tmux</option>
                      </select>
                    </div>
                  </div>
                  {!readOnly && (
                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <button
                        type="button"
                        disabled={busyKey === 'save-dir'}
                        onClick={() => void handleSaveDirection(true)}
                        className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                      >
                        <FileCode2 className="h-3.5 w-3.5" />
                        Save &amp; Sync to AGENTS.md
                      </button>
                      <button
                        type="button"
                        disabled={busyKey === 'save-dir'}
                        onClick={() => void handleSaveDirection(false)}
                        className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#57554e] hover:bg-[#f3f2ec] hover:text-[#111110] sm:min-h-0"
                      >
                        Save Metadata Only
                      </button>
                    </div>
                  )}
                </div>

                {/* Right Sidebar: Live Parallel Worktrees & Guardrail Status */}
                <div className="space-y-3">
                  <div className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6] p-3.5">
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-[#57554e]">
                      Consistent Guardrails Active
                    </div>
                    <ul className="mt-2 space-y-1.5 text-xs text-[#111110]">
                      <li className="flex items-center gap-2">
                        <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
                        <span>Native <code className="font-mono-code">PreToolUse</code> hook per worktree</span>
                      </li>
                      <li className="flex items-center gap-2">
                        <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
                        <span>Atomic MCP scope locks ({projectLocks.length} active)</span>
                      </li>
                      <li className="flex items-center gap-2">
                        <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
                        <span>ADR brief auto-injected into <code className="font-mono-code">prompt.md</code></span>
                      </li>
                      <li className="flex items-center gap-2">
                        <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
                        <span>{selectedProject.guardrail_count || 4} repo approval rules enforced</span>
                      </li>
                    </ul>
                  </div>

                  <div className="rounded-xl border border-[#e5e3dc] bg-white p-3.5">
                    <div className="flex items-center justify-between">
                      <span className="text-[11px] font-semibold uppercase tracking-wider text-[#57554e]">
                        Project Sessions ({projectRuns.length})
                      </span>
                    </div>
                    {projectRuns.length > 0 ? (
                      <div className="mt-2 space-y-2">
                        {projectRuns.slice(0, 4).map((r) => (
                          <button
                            key={r.id}
                            type="button"
                            onClick={() => onSelectRun(r.id)}
                            className="flex w-full items-center justify-between gap-2 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-2 text-left transition hover:border-[#111110]"
                          >
                            <div className="min-w-0">
                              <div className="truncate text-xs font-medium text-[#111110]">{r.title}</div>
                              <div className="mt-1 flex items-center gap-1.5">
                                <HarnessBadge harness={r.active_runner} />
                                <span className="font-mono-code truncate text-[10px] text-[#8a877f]">
                                  {r.backend} · {r.state}
                                </span>
                              </div>
                            </div>
                            <ArrowRight className="h-3.5 w-3.5 shrink-0 text-[#8a877f]" />
                          </button>
                        ))}
                      </div>
                    ) : (
                      <p className="mt-2 text-xs text-[#8a877f]">
                        No active worktrees yet. Open Parallel Waves to dispatch isolated agents.
                      </p>
                    )}
                  </div>
                </div>
              </div>
            )}

            {subTab === 'architecture' && (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-sm font-semibold text-[#111110]">Architecture Decision Records (ADRs)</h3>
                    <p className="text-xs text-[#57554e]">
                      Accepted ADRs are synced to <code className="font-mono-code">.darkfactory/architecture.md</code> &amp; <code className="font-mono-code">AGENTS.md</code> and automatically injected into every spawned Claude &amp; Gemini worktree.
                    </p>
                  </div>
                  {!readOnly && (
                    <button
                      type="button"
                      onClick={() => setNewADROpen((v) => !v)}
                      className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      Propose ADR
                    </button>
                  )}
                </div>

                {newADROpen && (
                  <form
                    onSubmit={handleCreateADR}
                    className="space-y-3 rounded-xl border border-[#d4d1c7] bg-[#faf9f6] p-4"
                  >
                    <div className="text-xs font-semibold text-[#111110]">New Architecture Decision Record</div>
                    <input
                      required
                      placeholder="ADR Title (e.g. Enforce strict OpenTelemetry propagation across handlers)"
                      value={adrTitle}
                      onChange={(e) => setAdrTitle(e.target.value)}
                      className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs text-[#111110]"
                    />
                    <div className="grid gap-3 sm:grid-cols-2">
                      <textarea
                        rows={2}
                        placeholder="Context — why is this decision needed?"
                        value={adrContext}
                        onChange={(e) => setAdrContext(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs text-[#111110]"
                      />
                      <textarea
                        rows={2}
                        required
                        placeholder="Decision — what must every parallel agent do?"
                        value={adrDecision}
                        onChange={(e) => setAdrDecision(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs text-[#111110]"
                      />
                    </div>
                    <div className="grid gap-3 sm:grid-cols-2">
                      <textarea
                        rows={2}
                        placeholder="Guardrail rules (one per line)"
                        value={adrGuardrailLine}
                        onChange={(e) => setAdrGuardrailLine(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs text-[#111110]"
                      />
                      <textarea
                        rows={2}
                        placeholder="Design / interface rules (one per line)"
                        value={adrDesignLine}
                        onChange={(e) => setAdrDesignLine(e.target.value)}
                        className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs text-[#111110]"
                      />
                    </div>
                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setNewADROpen(false)}
                        className="rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs text-[#57554e]"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        disabled={busyKey === 'create-adr'}
                        className="rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6]"
                      >
                        Save Proposal
                      </button>
                    </div>
                  </form>
                )}

                {loadingDetail ? (
                  <div className="py-8 text-center text-xs text-[#8a877f]">Loading ADRs...</div>
                ) : adrs.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-[#d4d1c7] px-6 py-10 text-center text-xs text-[#8a877f]">
                    No ADRs recorded yet. Propose ADR-001 to lock in consistent architecture and design rules across parallel sessions.
                  </div>
                ) : (
                  <div className="space-y-3">
                    {adrs.map((adr) => (
                      <div key={adr.id} className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 p-4">
                        <div className="flex flex-wrap items-start justify-between gap-2">
                          <div>
                            <div className="flex flex-wrap items-center gap-2">
                              <span className="font-mono-code text-xs font-semibold text-[#57554e]">
                                ADR-{String(adr.number).padStart(3, '0')}
                              </span>
                              <span className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold uppercase ${adrStatusBadge(adr.status)}`}>
                                {adr.status}
                              </span>
                            </div>
                            <h4 className="mt-1 text-sm font-semibold text-[#111110]">{adr.title}</h4>
                          </div>
                          {!readOnly && (
                            <div className="flex flex-wrap items-center gap-1.5">
                              {adr.status !== 'accepted' && (
                                <button
                                  type="button"
                                  disabled={busyKey === 'adr-' + adr.id}
                                  onClick={() => void handleADRStatus(adr, 'accepted', true)}
                                  className="inline-flex min-h-[36px] items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1 text-xs font-medium text-white hover:bg-[#0b5636] sm:min-h-0"
                                >
                                  <CheckCircle2 className="h-3 w-3" />
                                  Accept &amp; Sync
                                </button>
                              )}
                              {adr.status === 'accepted' && (
                                <button
                                  type="button"
                                  disabled={busyKey === 'adr-' + adr.id}
                                  onClick={() => void handleADRStatus(adr, 'superseded', false)}
                                  className="rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1 text-xs text-[#57554e] hover:bg-[#f3f2ec]"
                                >
                                  Supersede
                                </button>
                              )}
                            </div>
                          )}
                        </div>
                        {adr.context_markdown && (
                          <p className="mt-2 text-xs text-[#57554e]">
                            <strong className="text-[#111110]">Context:</strong> {adr.context_markdown}
                          </p>
                        )}
                        {adr.decision_markdown && (
                          <p className="mt-1 text-xs text-[#111110]">
                            <strong>Decision:</strong> {adr.decision_markdown}
                          </p>
                        )}
                        {(adr.guardrails.length > 0 || adr.design_rules.length > 0) && (
                          <div className="mt-2.5 grid gap-2 sm:grid-cols-2">
                            {adr.guardrails.length > 0 && (
                              <div className="rounded-lg border border-[#e5e3dc] bg-white p-2.5">
                                <div className="text-[10px] font-semibold uppercase tracking-wider text-[#0e6b44]">
                                  Guardrails
                                </div>
                                <ul className="mt-1 list-disc space-y-0.5 pl-4 text-[11px] text-[#57554e]">
                                  {adr.guardrails.map((g, idx) => (
                                    <li key={idx}>{g}</li>
                                  ))}
                                </ul>
                              </div>
                            )}
                            {adr.design_rules.length > 0 && (
                              <div className="rounded-lg border border-[#e5e3dc] bg-white p-2.5">
                                <div className="text-[10px] font-semibold uppercase tracking-wider text-[#57554e]">
                                  Design Standards
                                </div>
                                <ul className="mt-1 list-disc space-y-0.5 pl-4 text-[11px] text-[#57554e]">
                                  {adr.design_rules.map((d, idx) => (
                                    <li key={idx}>{d}</li>
                                  ))}
                                </ul>
                              </div>
                            )}
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {subTab === 'github' && (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-sm font-semibold text-[#111110]">GitHub &amp; Key Issues</h3>
                    <p className="text-xs text-[#57554e]">
                      Track critical GitHub issues and convert them in one click into scope-locked tasks for parallel worktrees.
                    </p>
                  </div>
                  {!readOnly && (
                    <div className="flex flex-wrap items-center gap-2">
                      {selectedProject.github_repo && (
                        <button
                          type="button"
                          disabled={busyKey === 'gh-sync'}
                          onClick={() => void handleSyncGitHub()}
                          className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
                        >
                          <RefreshCw className={`h-3.5 w-3.5 ${busyKey === 'gh-sync' ? 'animate-spin' : ''}`} />
                          Sync GitHub (gh)
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => setNewIssueOpen((v) => !v)}
                        className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        Track Key Issue
                      </button>
                    </div>
                  )}
                </div>

                {newIssueOpen && (
                  <form
                    onSubmit={handleCreateIssue}
                    className="space-y-2.5 rounded-xl border border-[#d4d1c7] bg-[#faf9f6] p-4"
                  >
                    <div className="grid gap-2.5 sm:grid-cols-4">
                      <input
                        placeholder="GH # (e.g. 48)"
                        value={issueNum}
                        onChange={(e) => setIssueNum(e.target.value)}
                        className="font-mono-code rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs text-[#111110]"
                      />
                      <input
                        required
                        placeholder="Issue title"
                        value={issueTitle}
                        onChange={(e) => setIssueTitle(e.target.value)}
                        className="rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs text-[#111110] sm:col-span-2"
                      />
                      <select
                        value={issuePriority}
                        onChange={(e) => setIssuePriority(Number(e.target.value))}
                        className="rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
                      >
                        <option value={0}>P0 · Critical</option>
                        <option value={1}>P1 · High</option>
                        <option value={2}>P2 · Normal</option>
                      </select>
                    </div>
                    <textarea
                      rows={2}
                      placeholder="Key context or acceptance criteria..."
                      value={issueBody}
                      onChange={(e) => setIssueBody(e.target.value)}
                      className="w-full rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs text-[#111110]"
                    />
                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setNewIssueOpen(false)}
                        className="rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs text-[#57554e]"
                      >
                        Cancel
                      </button>
                      <button
                        type="submit"
                        disabled={busyKey === 'create-issue'}
                        className="rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6]"
                      >
                        Add Issue
                      </button>
                    </div>
                  </form>
                )}

                {issues.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-[#d4d1c7] px-6 py-10 text-center text-xs text-[#8a877f]">
                    No key issues tracked yet. Click “Sync GitHub (gh)” or “Track Key Issue”.
                  </div>
                ) : (
                  <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc]">
                    {issues.map((iss) => (
                      <div
                        key={iss.id}
                        className="flex flex-col justify-between gap-3 bg-white px-4 py-3.5 sm:flex-row sm:items-center"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span
                              className={`font-mono-code rounded border px-1.5 py-0.5 text-[10px] font-semibold ${
                                iss.priority === 0
                                  ? 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]'
                                  : iss.priority === 1
                                    ? 'border-[#fed7aa] bg-[#fff7ed] text-[#c2410c]'
                                    : 'border-[#e5e3dc] bg-[#faf9f6] text-[#57554e]'
                              }`}
                            >
                              P{iss.priority}
                            </span>
                            {iss.github_number > 0 && (
                              <span className="font-mono-code text-xs font-semibold text-[#57554e]">
                                #{iss.github_number}
                              </span>
                            )}
                            <span className="text-sm font-medium text-[#111110]">{iss.title}</span>
                            {iss.html_url && (
                              <a
                                href={iss.html_url}
                                target="_blank"
                                rel="noreferrer"
                                className="inline-flex items-center gap-0.5 text-[11px] text-[#8a877f] hover:text-[#111110]"
                              >
                                GitHub <ExternalLink className="h-2.5 w-2.5" />
                              </a>
                            )}
                          </div>
                          {iss.body_markdown && (
                            <p className="mt-1 line-clamp-2 text-xs text-[#57554e]">{iss.body_markdown}</p>
                          )}
                          {iss.labels.length > 0 && (
                            <div className="mt-1.5 flex flex-wrap gap-1">
                              {iss.labels.map((l) => (
                                <span
                                  key={l}
                                  className="rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]"
                                >
                                  {l}
                                </span>
                              ))}
                            </div>
                          )}
                        </div>

                        <div className="flex shrink-0 items-center gap-2">
                          {iss.linked_task_id ? (
                            <button
                              type="button"
                              onClick={() => onSelectTask(iss.linked_task_id!)}
                              className="font-mono-code inline-flex min-h-[36px] items-center gap-1 rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-2.5 py-1 text-xs font-medium text-[#0e6b44] hover:bg-[#dcfce7] sm:min-h-0"
                            >
                              <CheckCircle2 className="h-3 w-3" />
                              {iss.linked_task_id}
                            </button>
                          ) : (
                            !readOnly && (
                              <button
                                type="button"
                                disabled={busyKey === 'promote-' + iss.id}
                                onClick={() => void handlePromoteIssue(iss.id)}
                                className="inline-flex min-h-[36px] items-center gap-1 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                              >
                                <Plus className="h-3 w-3" />
                                Create Scoped Task
                              </button>
                            )
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}

            {subTab === 'waves' && (
              <div className="space-y-4">
                <div className="flex flex-wrap items-end justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-[#faf9f6] p-4">
                  <div className="space-y-1">
                    <h3 className="text-sm font-semibold text-[#111110]">
                      Conflict-Free Parallel Wave Orchestrator
                    </h3>
                    <p className="text-xs text-[#57554e]">
                      Dispatches multiple isolated Git worktrees simultaneously with disjoint <code className="font-mono-code">scope_paths</code>, automatic ADR brief injection, and native PreToolUse hooks.
                    </p>
                  </div>
                  {!readOnly && (
                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        aria-label="Wave session backend"
                        value={waveBackend}
                        onChange={(e) => setWaveBackend(e.target.value as 'herdr' | 'tmux')}
                        className="rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
                      >
                        <option value="herdr">herdr (primary)</option>
                        <option value="tmux">tmux</option>
                      </select>
                      <select
                        aria-label="Wave model strategy"
                        value={waveStrategy}
                        onChange={(e) =>
                          setWaveStrategy(
                            e.target.value as
                              | 'balanced'
                              | 'multi-harness'
                              | 'claude-max'
                              | 'gemini-ultra'
                              | 'pi'
                              | 'codex'
                              | 'opencode',
                          )
                        }
                        className="rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
                      >
                        <option value="multi-harness">Multi-Harness (Claude + AGY + Pi)</option>
                        <option value="balanced">Balanced (Claude Max + AGY)</option>
                        <option value="pi">Pi Coding Agent (pi)</option>
                        <option value="claude-max">Claude Pro Max (claude)</option>
                        <option value="gemini-ultra">Antigravity · Gemini Ultra (agy)</option>
                        <option value="codex">Codex CLI (codex)</option>
                        <option value="opencode">OpenCode (opencode)</option>
                      </select>
                      <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#57554e]">
                        <input
                          type="checkbox"
                          checked={waveIsolateNet}
                          onChange={(e) => setWaveIsolateNet(e.target.checked)}
                        />
                        <span className="font-mono-code">--unshare-net</span>
                      </label>
                      <button
                        type="button"
                        disabled={
                          busyKey === 'wave-' + selectedProject.id ||
                          readyWaveTasks.length === 0 ||
                          selectedWaveIds.length === 0
                        }
                        onClick={() => void handleLaunchWave(selectedProject.id, selectedWaveIds)}
                        className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#d9481e] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#bf3c16] disabled:opacity-40 sm:min-h-0"
                      >
                        <Zap className="h-3.5 w-3.5" />
                        {busyKey === 'wave-' + selectedProject.id
                          ? 'Launching...'
                          : `Launch Parallel Wave (${selectedWaveIds.length})`}
                      </button>
                    </div>
                  )}
                </div>

                {lastLaunchedRuns.length > 0 && (
                  <div className="rounded-xl border border-[#bbf7d0] bg-[#ecfdf5] p-3.5">
                    <div className="text-xs font-semibold text-[#0e6b44]">
                      Dispatched {lastLaunchedRuns.length} isolated worktree{lastLaunchedRuns.length === 1 ? '' : 's'}
                    </div>
                    <div className="mt-2 flex flex-wrap gap-2">
                      {lastLaunchedRuns.map((r) => (
                        <button
                          key={r.id}
                          type="button"
                          onClick={() => onSelectRun(r.id)}
                          className="font-mono-code inline-flex items-center gap-1.5 rounded-lg border border-[#bbf7d0] bg-white px-2.5 py-1 text-xs font-medium text-[#111110] hover:border-[#0e6b44]"
                        >
                          {r.task_id || r.id} · {r.active_runner} ({r.backend})
                          <ArrowRight className="h-3 w-3 text-[#0e6b44]" />
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                {readyWaveTasks.length > 0 ? (
                  <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc]">
                    {readyWaveTasks.map((tk) => {
                      const checked = selectedWaveIds.includes(tk.id);
                      return (
                        <label
                          key={tk.id}
                          className="flex cursor-pointer flex-wrap items-center justify-between gap-3 bg-white px-4 py-3 hover:bg-[#faf9f6]"
                        >
                          <div className="flex min-w-0 items-start gap-3">
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={() =>
                                setSelectedWaveIds((prev) =>
                                  prev.includes(tk.id) ? prev.filter((x) => x !== tk.id) : [...prev, tk.id],
                                )
                              }
                              className="mt-1 rounded border-[#d4d1c7]"
                            />
                            <div className="min-w-0">
                              <div className="flex flex-wrap items-center gap-2">
                                <span className="font-mono-code text-xs font-semibold text-[#111110]">{tk.id}</span>
                                <span className="text-sm font-medium text-[#111110]">{tk.title}</span>
                                {tk.github_issue_number ? (
                                  <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                                    GH #{tk.github_issue_number}
                                  </span>
                                ) : null}
                              </div>
                              <div className="mt-1 flex flex-wrap gap-1.5">
                                {tk.scope_paths.map((sp) => (
                                  <span
                                    key={sp}
                                    className="font-mono-code rounded border border-[#bbf7d0] bg-[#ecfdf5]/70 px-1.5 py-0.5 text-[10px] text-[#0e6b44]"
                                  >
                                    {sp.includes(':') ? sp.split(':').slice(1).join(':') : sp}
                                  </span>
                                ))}
                              </div>
                            </div>
                          </div>
                          <span className="rounded border border-[#bbf7d0] bg-[#ecfdf5] px-2 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                            Disjoint · Ready
                          </span>
                        </label>
                      );
                    })}
                  </div>
                ) : (
                  <div className="rounded-xl border border-dashed border-[#d4d1c7] px-6 py-8 text-center text-xs text-[#8a877f]">
                    All ready tasks for {selectedProject.name} are currently claimed or completed. Create new scoped tasks or promote a GitHub issue to assemble the next wave.
                  </div>
                )}

                {blockedOrContendedTasks.length > 0 && (
                  <div className="space-y-2">
                    <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-[#9a4d09]">
                      <AlertTriangle className="h-3.5 w-3.5" />
                      Queued Behind Scope Locks or Dependencies ({blockedOrContendedTasks.length})
                    </div>
                    <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#fde68a] bg-[#fffbeb]/40">
                      {blockedOrContendedTasks.map((tk) => (
                        <button
                          key={tk.id}
                          type="button"
                          onClick={() => onSelectTask(tk.id)}
                          className="flex w-full items-center justify-between gap-3 px-4 py-2.5 text-left hover:bg-[#fffbeb]"
                        >
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <Lock className="h-3.5 w-3.5 shrink-0 text-[#9a4d09]" />
                              <span className="font-mono-code text-xs font-semibold text-[#111110]">{tk.id}</span>
                              <span className="truncate text-xs font-medium text-[#111110]">{tk.title}</span>
                            </div>
                            <div className="font-mono-code mt-0.5 text-[11px] text-[#9a4d09]">
                              {tk.depends_on.length > 0
                                ? `Waiting on dependencies: ${tk.depends_on.join(', ')}`
                                : `Scope overlaps active lock (${tk.scope_paths.join(', ')})`}
                            </div>
                          </div>
                          <ArrowRight className="h-3.5 w-3.5 shrink-0 text-[#9a4d09]" />
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        </section>
      )}
    </div>
  );
}

function insightBadge(sev: string): string {
  switch (sev) {
    case 'critical':
      return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
    case 'opportunity':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'warning':
      return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
    default:
      return 'border-[#e5e3dc] bg-[#faf9f6] text-[#57554e]';
  }
}

function adrStatusBadge(status: string): string {
  switch (status) {
    case 'accepted':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'superseded':
      return 'border-[#e5e3dc] bg-[#f3f2ec] text-[#8a877f]';
    default:
      return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
  }
}

function rolloutPill(status: string): string {
  switch (status) {
    case 'live':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'rolled_back':
    case 'degraded':
      return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
    default:
      return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
  }
}
