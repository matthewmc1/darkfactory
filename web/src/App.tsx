import {
  Activity,
  Bell,
  Building2,
  Command,
  Cpu,
  FolderGit2,
  GitMerge,
  HardDrive,
  Inbox,
  KanbanSquare,
  Plus,
  Rocket,
  Server,
  ShieldCheck,
  Sun,
  Target,
  Wifi,
  WifiOff,
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, wsURL } from './api';
import { BrandMark } from './components/BrandMark';
import { CommandPalette } from './components/CommandPalette';
import { NewProjectWizard } from './components/NewProjectWizard';
import { NewTaskModal } from './components/NewTaskModal';
import type {
  ActionableInsight,
  Approval,
  ChangeUnit,
  ControlEvent,
  FactoryProject,
  FactoryStatusResponse,
  HarnessCatalog,
  MeResponse,
  MergeBatch,
  OpsStatusResponse,
  Rollout,
  RolloutEvent,
  Run,
  ScopeLock,
  ServiceStatus,
  TaskItem,
} from './types';
import { ChangesView } from './views/ChangesView';
import { FactoryLoopView } from './views/FactoryLoopView';
import { InboxView } from './views/InboxView';
import { OpsView } from './views/OpsView';
import { ProjectsView } from './views/ProjectsView';
import { ServicesView } from './views/ServicesView';
import { SessionDetailView } from './views/SessionDetailView';
import { SessionsView } from './views/SessionsView';
import { TasksBoardView } from './views/TasksBoardView';

type TabKey = 'projects' | 'factory' | 'train' | 'tasks' | 'sessions' | 'services' | 'ops' | 'inbox';

export function App() {
  const [tab, setTab] = useState<TabKey>('projects');
  const [activeClient, setActiveClient] = useState<string>('');
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [projectWizardOpen, setProjectWizardOpen] = useState(false);
  const [modalState, setModalState] = useState<{
    mode: 'task' | 'run';
    parentId?: string;
    defaultRepo?: string;
    defaultBranch?: string;
    defaultRunner?: string;
  } | null>(null);
  const [paletteOpen, setPaletteOpen] = useState(false);

  const [me, setMe] = useState<MeResponse | null>(null);
  const [projects, setProjects] = useState<FactoryProject[]>([]);
  const [insights, setInsights] = useState<ActionableInsight[]>([]);
  const [catalog, setCatalog] = useState<HarnessCatalog | null>(null);
  const [changes, setChanges] = useState<ChangeUnit[]>([]);
  const [batches, setBatches] = useState<MergeBatch[]>([]);
  const [runs, setRuns] = useState<Run[]>([]);
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [locks, setLocks] = useState<ScopeLock[]>([]);
  const [services, setServices] = useState<ServiceStatus[]>([]);
  const [rollouts, setRollouts] = useState<Rollout[]>([]);
  const [rolloutEvents, setRolloutEvents] = useState<RolloutEvent[]>([]);
  const [opsStatus, setOpsStatus] = useState<OpsStatusResponse | null>(null);
  const [factoryStatus, setFactoryStatus] = useState<FactoryStatusResponse | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [pushState, setPushState] = useState<'idle' | 'enabled' | 'unsupported'>('idle');
  const lastEventIdRef = useRef<number>(0);

  const refreshAll = useCallback(async () => {
    try {
      const [
        meData,
        projectsData,
        insightsData,
        catalogData,
        changesData,
        batchesData,
        runsData,
        approvalsData,
        tasksData,
        locksData,
        svcData,
        rolloutsData,
        timelineData,
        opsData,
        factoryData,
      ] = await Promise.all([
        api.me(),
        api.listProjects().catch(() => [] as FactoryProject[]),
        api.listInsights().catch(() => [] as ActionableInsight[]),
        api.listHarnesses().catch(() => null),
        api.listChanges().catch(() => [] as ChangeUnit[]),
        api.listMergeBatches().catch(() => [] as MergeBatch[]),
        api.listRuns(),
        api.listApprovals(false),
        api.listTasks(),
        api.listScopeLocks(),
        api.listServices(false),
        api.listRollouts().catch(() => [] as Rollout[]),
        api.listRolloutTimeline().catch(() => [] as RolloutEvent[]),
        api.getOpsStatus().catch(() => null),
        api.getFactoryStatus().catch(() => null),
      ]);
      setMe(meData);
      setProjects(projectsData);
      setInsights(insightsData);
      if (catalogData) setCatalog(catalogData);
      setChanges(changesData);
      setBatches(batchesData);
      setRuns(runsData);
      setApprovals(approvalsData);
      setTasks(tasksData);
      setLocks(locksData);
      setServices(svcData);
      setRollouts(rolloutsData);
      setRolloutEvents(timelineData);
      if (opsData) setOpsStatus(opsData);
      if (factoryData) setFactoryStatus(factoryData);
    } catch {
      // Views show specific operational errors on interaction.
    }
  }, []);

  useEffect(() => {
    void refreshAll();
    const timer = window.setInterval(() => void refreshAll(), 15000);
    return () => window.clearInterval(timer);
  }, [refreshAll]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    if (typeof WebSocket === 'undefined') return;
    let active = true;
    let ws: WebSocket | null = null;
    let reconnectTimer: number | null = null;

    const connect = () => {
      if (!active) return;
      ws = new WebSocket(wsURL(`/api/v1/events/ws?since_event_id=${lastEventIdRef.current}`));
      ws.onopen = () => setWsConnected(true);
      ws.onmessage = (ev) => {
        try {
          const parsed = JSON.parse(String(ev.data)) as ControlEvent;
          if (parsed.id > lastEventIdRef.current) {
            lastEventIdRef.current = parsed.id;
          }
          void refreshAll();
        } catch {
          // ignore non-JSON frames
        }
      };
      ws.onclose = () => {
        setWsConnected(false);
        if (active) {
          reconnectTimer = window.setTimeout(connect, 2500);
        }
      };
    };
    connect();

    return () => {
      active = false;
      if (reconnectTimer !== null) window.clearTimeout(reconnectTimer);
      ws?.close();
    };
  }, [refreshAll]);

  const enablePush = async () => {
    if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
      setPushState('unsupported');
      return;
    }
    try {
      const perm = await Notification.requestPermission();
      if (perm !== 'granted') return;
      const { public_key } = await api.getVAPIDKey();
      if (!public_key) return;
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(public_key),
      });
      await api.subscribePush(sub.toJSON(), navigator.userAgent.slice(0, 48));
      setPushState('enabled');
    } catch {
      setPushState('unsupported');
    }
  };

  // Global Client Portfolio Scoping across every single screen
  const clients = useMemo(() => {
    const set = new Set<string>();
    projects.forEach((p) => set.add(p.client_name || 'Exotherm Platform'));
    return Array.from(set).sort();
  }, [projects]);

  const scopedProjects = useMemo(
    () =>
      activeClient
        ? projects.filter((p) => (p.client_name || 'Exotherm Platform') === activeClient)
        : projects,
    [projects, activeClient],
  );
  const scopedRepoSet = useMemo(() => new Set(scopedProjects.map((p) => p.name)), [scopedProjects]);

  const scopedInsights = useMemo(
    () =>
      activeClient
        ? insights.filter((i) => !i.repo || scopedRepoSet.has(i.repo) || i.client_name === activeClient)
        : insights,
    [insights, activeClient, scopedRepoSet],
  );
  const scopedChanges = useMemo(
    () => (activeClient ? changes.filter((c) => scopedRepoSet.has(c.repo_name)) : changes),
    [changes, activeClient, scopedRepoSet],
  );
  const scopedBatches = useMemo(
    () =>
      activeClient
        ? batches.filter((b) => b.repo_name === 'multi-repo' || scopedRepoSet.has(b.repo_name))
        : batches,
    [batches, activeClient, scopedRepoSet],
  );
  const scopedTasks = useMemo(
    () => (activeClient ? tasks.filter((t) => scopedRepoSet.has(t.repo)) : tasks),
    [tasks, activeClient, scopedRepoSet],
  );
  const scopedLocks = useMemo(
    () => (activeClient ? locks.filter((l) => scopedRepoSet.has(l.repo)) : locks),
    [locks, activeClient, scopedRepoSet],
  );
  const scopedRuns = useMemo(
    () => (activeClient ? runs.filter((r) => scopedRepoSet.has(r.repo)) : runs),
    [runs, activeClient, scopedRepoSet],
  );
  const scopedServices = useMemo(
    () => (activeClient ? services.filter((s) => !s.repo || scopedRepoSet.has(s.repo)) : services),
    [services, activeClient, scopedRepoSet],
  );
  const scopedRollouts = useMemo(
    () => (activeClient ? rollouts.filter((r) => scopedRepoSet.has(r.repo_name)) : rollouts),
    [rollouts, activeClient, scopedRepoSet],
  );
  const scopedRolloutEvents = useMemo(
    () => (activeClient ? rolloutEvents.filter((e) => scopedRepoSet.has(e.repo_name)) : rolloutEvents),
    [rolloutEvents, activeClient, scopedRepoSet],
  );

  const readOnly = me?.principal.role === 'share_viewer';
  const pendingCount =
    approvals.filter((a) => a.status === 'pending').length +
    scopedChanges.filter((c) => c.train_state === 'needs_architect').length +
    scopedRuns.filter((r) => r.state === 'rate_limited_all').length;
  const trainQueuedCount = scopedChanges.filter(
    (c) => c.train_state === 'queued' || c.train_state === 'needs_architect',
  ).length;

  const factoryAttentionCount = factoryStatus
    ? factoryStatus.funnel.escalated_prs + factoryStatus.funnel.open_incidents + factoryStatus.funnel.needs_human_issues
    : 0;

  const navItems: Array<{ key: TabKey; label: string; mobileLabel: string; icon: typeof Inbox; badge?: number }> = [
    { key: 'projects', label: 'Projects', mobileLabel: 'Projects', icon: FolderGit2, badge: scopedProjects.length },
    { key: 'factory', label: 'Factory Loop & SRE', mobileLabel: 'Loop', icon: Target, badge: factoryAttentionCount },
    { key: 'train', label: 'Merge Train', mobileLabel: 'Train', icon: GitMerge, badge: trainQueuedCount },
    { key: 'tasks', label: 'Tasks', mobileLabel: 'Tasks', icon: KanbanSquare, badge: scopedTasks.filter((t) => t.status === 'planned').length },
    { key: 'sessions', label: 'Sessions', mobileLabel: 'Sessions', icon: Cpu, badge: scopedRuns.filter((r) => r.state === 'working').length },
    { key: 'services', label: 'Services', mobileLabel: 'Services', icon: Server, badge: scopedServices.length },
    { key: 'ops', label: 'Ops & Licenses', mobileLabel: 'Ops', icon: Activity, badge: opsStatus ? opsStatus.readiness_score : undefined },
    { key: 'inbox', label: 'Oversight Inbox', mobileLabel: 'Inbox', icon: Inbox, badge: pendingCount },
  ];

  const mobileNavItems = navItems.slice(0, 5);

  const openRun = (runId: string) => {
    setSelectedRunId(runId);
    setTab('sessions');
  };

  const openTask = (taskId: string) => {
    setSelectedTaskId(taskId);
    setTab('tasks');
  };

  return (
    <div className="flex min-h-screen bg-[#faf9f6] text-[#111110]">
      {/* Desktop Left Navigation Rail */}
      <aside className="sticky top-0 hidden h-screen w-64 shrink-0 flex-col border-r border-[#e5e3dc] bg-[#f4f3ee]/85 px-3.5 py-4 md:flex">
        <div className="px-1.5">
          <BrandMark />
        </div>

        {/* Global Client Portfolio Switcher */}
        {clients.length > 0 && (
          <div className="mt-4">
            <label
              htmlFor="client-switcher"
              className="mb-1 flex items-center gap-1 px-1 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]"
            >
              <Building2 className="h-3 w-3" />
              Client Portfolio
            </label>
            <select
              id="client-switcher"
              aria-label="Filter by client portfolio"
              value={activeClient}
              onChange={(e) => setActiveClient(e.target.value)}
              className="w-full rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] focus:border-[#111110] focus:outline-none"
            >
              <option value="">All Clients ({projects.length} repos)</option>
              {clients.map((cl) => (
                <option key={cl} value={cl}>
                  {cl}
                </option>
              ))}
            </select>
          </div>
        )}

        {/* Primary Launchpad CTA + Command Palette Trigger */}
        <div className="mt-3 space-y-2">
          {!readOnly && (
            <button
              type="button"
              onClick={() => setProjectWizardOpen(true)}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg bg-[#111110] px-3 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28]"
            >
              <Rocket className="h-3.5 w-3.5 text-[#d9481e]" />
              New Project
            </button>
          )}
          <button
            type="button"
            onClick={() => setPaletteOpen(true)}
            className="flex w-full items-center justify-between rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#8a877f] transition hover:border-[#d4d1c7] hover:text-[#111110]"
          >
            <span className="inline-flex items-center gap-1.5">
              <Command className="h-3 w-3" /> Quick jump...
            </span>
            <kbd className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1 py-0.5 text-[10px] text-[#57554e]">
              ⌘K
            </kbd>
          </button>
        </div>

        <nav className="mt-4 flex-1 space-y-0.5" aria-label="Primary navigation">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.key;
            return (
              <button
                key={item.key}
                type="button"
                onClick={() => {
                  setTab(item.key);
                  if (item.key !== 'sessions') setSelectedRunId(null);
                }}
                className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-[13px] font-medium transition ${
                  active
                    ? 'bg-white text-[#111110] shadow-[0_1px_2px_rgba(17,17,16,0.06)] ring-1 ring-[#e5e3dc]'
                    : 'text-[#57554e] hover:bg-white/60 hover:text-[#111110]'
                }`}
              >
                <span className="flex items-center gap-2.5">
                  <Icon className={`h-4 w-4 ${active ? 'text-[#111110]' : 'text-[#8a877f]'}`} />
                  {item.label}
                </span>
                {item.badge !== undefined && item.badge > 0 && (
                  <span
                    className={`tabular-nums rounded-md px-1.5 py-0.5 text-[10px] font-semibold ${
                      item.key === 'inbox' && pendingCount > 0
                        ? 'bg-[#d9481e] text-white'
                        : 'bg-[#e9e7e0] text-[#57554e]'
                    }`}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        {/* Bottom Anti-Sleep Shield, Licensed Harness Ecosystem & Identity Strip */}
        <div className="space-y-2.5 border-t border-[#e5e3dc] pt-3 text-xs">
          {opsStatus && (
            <button
              type="button"
              onClick={() => setTab('ops')}
              className="w-full rounded-lg border border-[#e5e3dc] bg-white/90 px-2.5 py-2 text-left transition hover:border-[#111110]"
            >
              <div className="flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                <span className="inline-flex items-center gap-1">
                  <Sun
                    className={`h-3 w-3 ${
                      opsStatus.keep_awake.active ? 'text-[#0e6b44]' : 'text-[#8a877f]'
                    }`}
                  />
                  {opsStatus.keep_awake.active ? 'Awake Shield On' : `Awake: ${opsStatus.config.keep_awake_mode}`}
                </span>
                <span className="font-mono-code text-[#111110]">{opsStatus.readiness_score}%</span>
              </div>
              <div className="mt-1.5 flex flex-wrap gap-1">
                {opsStatus.licenses.map((lic) => {
                  const short =
                    lic.runner_id === 'claude-max'
                      ? 'Claude'
                      : lic.runner_id === 'gemini-ultra'
                        ? 'AGY'
                        : lic.runner_id === 'pi'
                          ? 'Pi'
                          : lic.runner_id === 'codex'
                            ? 'Codex'
                            : 'OpenCode';
                  const dot =
                    lic.probe.status === 'ready'
                      ? 'bg-[#10b981]'
                      : lic.probe.status === 'needs_login' || lic.probe.status === 'cli_missing_desktop_ready'
                        ? 'bg-[#f59e0b]'
                        : 'bg-[#d4d1c7]';
                  return (
                    <span
                      key={lic.runner_id}
                      title={`${lic.display_name}: ${lic.probe.status_detail}`}
                      className="font-mono-code inline-flex items-center gap-1 rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]"
                    >
                      <span className={`h-1.5 w-1.5 rounded-full ${dot}`} />
                      {short}
                    </span>
                  );
                })}
              </div>
            </button>
          )}
          {!opsStatus && catalog && (
            <div className="rounded-lg border border-[#e5e3dc] bg-white/80 px-2.5 py-2">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                Agent Harnesses
              </div>
              <div className="mt-1.5 flex flex-wrap gap-1">
                {catalog.harnesses.map((h) => (
                  <span
                    key={h.id}
                    title={h.installed ? `${h.name} installed on host` : `${h.name} (CLI handoff ready)`}
                    className="font-mono-code inline-flex items-center gap-1 rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]"
                  >
                    <span className={`h-1.5 w-1.5 rounded-full ${h.installed ? 'bg-[#10b981]' : 'bg-[#d4d1c7]'}`} />
                    {h.short_label}
                  </span>
                ))}
              </div>
            </div>
          )}

          {!readOnly && (
            <button
              type="button"
              onClick={enablePush}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#faf9f6]"
            >
              <Bell className="h-3.5 w-3.5 text-[#57554e]" />
              {pushState === 'enabled' ? 'Redacted Push On' : 'Enable Push Alerts'}
            </button>
          )}
          <div className="flex items-center justify-between px-1 text-[11px] text-[#57554e]">
            <span className="inline-flex items-center gap-1">
              {wsConnected ? (
                <Wifi className="h-3 w-3 text-[#0e6b44]" />
              ) : (
                <WifiOff className="h-3 w-3 text-[#b45309]" />
              )}
              {wsConnected ? 'Live' : 'Reconnecting'}
            </span>
            {me && (
              <span className="tabular-nums inline-flex items-center gap-1 text-[#8a877f]">
                <HardDrive className="h-3 w-3" />
                {me.disk_free_gb} GB
              </span>
            )}
          </div>
          {me && (
            <div className="flex items-center gap-1.5 truncate px-1 text-[11px] text-[#8a877f]">
              <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
              <span className="truncate">{me.principal.tailscale_login}</span>
            </div>
          )}
        </div>
      </aside>

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Clean Mobile Header with Oversight Inbox Bell */}
        <header className="sticky top-0 z-30 flex items-center justify-between border-b border-[#e5e3dc] bg-[#faf9f6]/95 px-4 py-2.5 backdrop-blur-md md:hidden">
          <BrandMark compact />
          <div className="flex items-center gap-1.5">
            {readOnly && (
              <span className="rounded border border-[#fde68a] bg-[#fffbeb] px-1.5 py-0.5 text-[10px] font-medium text-[#9a4d09]">
                Read-only
              </span>
            )}
            <button
              type="button"
              onClick={() => setTab('ops')}
              aria-label="Open Ops and Licenses"
              className="relative rounded-lg border border-[#d4d1c7] bg-white p-1.5 text-[#57554e]"
            >
              <Activity className={`h-4 w-4 ${opsStatus?.keep_awake.active ? 'text-[#0e6b44]' : ''}`} />
            </button>
            <button
              type="button"
              onClick={() => setTab('inbox')}
              aria-label="Open Oversight Inbox"
              className="relative rounded-lg border border-[#d4d1c7] bg-white p-1.5 text-[#57554e]"
            >
              <Inbox className="h-4 w-4" />
              {pendingCount > 0 && (
                <span className="absolute -top-1 -right-1 rounded-full bg-[#d9481e] px-1 text-[9px] font-bold text-white">
                  {pendingCount}
                </span>
              )}
            </button>
            <button
              type="button"
              onClick={() => setPaletteOpen(true)}
              aria-label="Open command palette"
              className="rounded-lg border border-[#d4d1c7] bg-white p-1.5 text-[#57554e]"
            >
              <Command className="h-4 w-4" />
            </button>
            {!readOnly && (
              <button
                type="button"
                onClick={() => setProjectWizardOpen(true)}
                className="inline-flex items-center gap-1 rounded-lg bg-[#111110] px-2.5 py-1.5 text-xs font-medium text-[#faf9f6]"
              >
                <Plus className="h-3.5 w-3.5" />
                Project
              </button>
            )}
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-7 pb-24 md:px-10 md:pb-10">
          {tab === 'projects' && (
            <ProjectsView
              projects={scopedProjects}
              insights={scopedInsights}
              tasks={scopedTasks}
              locks={scopedLocks}
              runs={scopedRuns}
              catalog={catalog}
              activeClient={activeClient}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onNewProject={() => setProjectWizardOpen(true)}
              onLaunchWorktree={(project, preferredRunner) =>
                setModalState({
                  mode: 'run',
                  defaultRepo: project.name,
                  defaultBranch: project.default_branch,
                  defaultRunner: preferredRunner || project.default_runner,
                })
              }
              onSelectRun={openRun}
              onSelectTask={openTask}
              onOpenInbox={() => setTab('inbox')}
              onOpenServices={() => setTab('services')}
              onOpenTrain={() => setTab('train')}
            />
          )}

          {tab === 'factory' && (
            <FactoryLoopView
              status={factoryStatus}
              projects={scopedProjects}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
            />
          )}

          {tab === 'train' && (
            <ChangesView
              changes={scopedChanges}
              batches={scopedBatches}
              projects={scopedProjects}
              catalog={catalog}
              activeClient={activeClient}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onSelectTask={openTask}
              onSelectRun={openRun}
            />
          )}

          {tab === 'inbox' && (
            <InboxView
              approvals={approvals}
              changes={scopedChanges}
              runs={scopedRuns}
              tasks={scopedTasks}
              services={scopedServices}
              catalog={catalog}
              activeClient={activeClient}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onSelectRun={openRun}
              onSelectTask={openTask}
              onOpenTrain={() => setTab('train')}
            />
          )}

          {tab === 'tasks' && (
            <TasksBoardView
              tasks={scopedTasks}
              locks={scopedLocks}
              projects={scopedProjects}
              catalog={catalog}
              activeClient={activeClient}
              readOnly={Boolean(readOnly)}
              selectedTaskId={selectedTaskId}
              onSelectTask={setSelectedTaskId}
              onRefresh={() => void refreshAll()}
              onNewTask={(parentId, defaultRepo) =>
                setModalState({ mode: 'task', parentId, defaultRepo })
              }
              onSelectRun={openRun}
              onOpenTrain={() => setTab('train')}
            />
          )}

          {tab === 'sessions' &&
            (selectedRunId ? (
              <SessionDetailView
                runId={selectedRunId}
                catalog={catalog}
                readOnly={Boolean(readOnly)}
                onBack={() => setSelectedRunId(null)}
                onRefresh={() => void refreshAll()}
              />
            ) : (
              <SessionsView
                runs={scopedRuns}
                catalog={catalog}
                activeClient={activeClient}
                readOnly={Boolean(readOnly)}
                onSelectRun={setSelectedRunId}
                onNewRun={() => setModalState({ mode: 'run' })}
                onRefresh={() => void refreshAll()}
              />
            ))}

          {tab === 'services' && (
            <ServicesView
              services={scopedServices}
              rollouts={scopedRollouts}
              rolloutEvents={scopedRolloutEvents}
              projects={scopedProjects}
              activeClient={activeClient}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
            />
          )}

          {tab === 'ops' && (
            <OpsView
              ops={opsStatus}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
            />
          )}
        </main>

        {/* Clean 5-Tab Mobile Bottom Bar */}
        <nav
          aria-label="Mobile navigation"
          className="safe-pb fixed right-0 bottom-0 left-0 z-30 grid grid-cols-5 border-t border-[#e5e3dc] bg-white/95 px-1.5 pt-1.5 backdrop-blur-md md:hidden"
        >
          {mobileNavItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.key;
            return (
              <button
                key={item.key}
                type="button"
                onClick={() => {
                  setTab(item.key);
                  if (item.key !== 'sessions') setSelectedRunId(null);
                }}
                className={`relative flex flex-col items-center gap-0.5 rounded-lg py-1.5 text-[11px] font-medium ${
                  active ? 'text-[#111110]' : 'text-[#8a877f]'
                }`}
              >
                <Icon className={`h-4 w-4 ${active ? 'text-[#111110]' : 'text-[#8a877f]'}`} />
                <span>{item.mobileLabel}</span>
                {item.key === 'train' && trainQueuedCount > 0 && (
                  <span className="absolute top-0.5 right-3 rounded-full bg-[#111110] px-1 text-[9px] font-bold text-[#faf9f6]">
                    {trainQueuedCount}
                  </span>
                )}
              </button>
            );
          })}
        </nav>
      </div>

      {projectWizardOpen && (
        <NewProjectWizard
          onClose={() => setProjectWizardOpen(false)}
          onCreated={() => {
            setTab('projects');
            void refreshAll();
          }}
        />
      )}

      {modalState && (
        <NewTaskModal
          mode={modalState.mode}
          parentId={modalState.parentId}
          defaultRepo={modalState.defaultRepo}
          defaultBranch={modalState.defaultBranch}
          defaultRunner={modalState.defaultRunner}
          repos={projects}
          onClose={() => setModalState(null)}
          onCreated={() => void refreshAll()}
        />
      )}

      {paletteOpen && (
        <CommandPalette
          projects={scopedProjects}
          changes={scopedChanges}
          tasks={scopedTasks}
          runs={scopedRuns}
          services={scopedServices}
          readOnly={Boolean(readOnly)}
          onClose={() => setPaletteOpen(false)}
          onNavigate={(nextTab) => {
            setTab(nextTab);
            if (nextTab !== 'sessions') setSelectedRunId(null);
          }}
          onSelectTask={openTask}
          onSelectRun={openRun}
          onNewProject={() => setProjectWizardOpen(true)}
          onNewTask={() => setModalState({ mode: 'task' })}
          onNewRun={() => setModalState({ mode: 'run' })}
        />
      )}
    </div>
  );
}

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
  const rawData = window.atob(base64);
  const buffer = new ArrayBuffer(rawData.length);
  const outputArray = new Uint8Array(buffer);
  for (let i = 0; i < rawData.length; ++i) {
    outputArray[i] = rawData.charCodeAt(i);
  }
  return outputArray;
}
