import {
  Activity,
  Bell,
  Command,
  Cpu,
  HardDrive,
  Inbox,
  Rocket,
  ShieldCheck,
  SlidersHorizontal,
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
  Approval,
  ControlEvent,
  FactoryProject,
  FactoryStatusResponse,
  HarnessCatalog,
  MeResponse,
  OpsStatusResponse,
  OrcaRuntimeStatus,
  Run,
  ScopeLock,
  ServiceStatus,
} from './types';
import { AppsGoalsView } from './views/AppsGoalsView';
import { DecisionsView } from './views/DecisionsView';
import { FleetSREView } from './views/FleetSREView';
import { OpsView } from './views/OpsView';
import { SessionDetailView } from './views/SessionDetailView';

export type TabKey = 'decisions' | 'apps' | 'fleet' | 'ops';

export function App() {
  const [tab, setTab] = useState<TabKey>('decisions');
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [projectWizardOpen, setProjectWizardOpen] = useState(false);
  const [newRunModalOpen, setNewRunModalOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);

  const [me, setMe] = useState<MeResponse | null>(null);
  const [projects, setProjects] = useState<FactoryProject[]>([]);
  const [catalog, setCatalog] = useState<HarnessCatalog | null>(null);
  const [runs, setRuns] = useState<Run[]>([]);
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [locks, setLocks] = useState<ScopeLock[]>([]);
  const [services, setServices] = useState<ServiceStatus[]>([]);
  const [opsStatus, setOpsStatus] = useState<OpsStatusResponse | null>(null);
  const [factoryStatus, setFactoryStatus] = useState<FactoryStatusResponse | null>(null);
  const [orcaStatus, setOrcaStatus] = useState<OrcaRuntimeStatus | null>(null);
  const [wsConnected, setWsConnected] = useState(false);
  const [pushState, setPushState] = useState<'idle' | 'enabled' | 'unsupported'>('idle');
  const lastEventIdRef = useRef<number>(0);
  const lastSlowFetchRef = useRef<number>(0);
  const wsDebounceRef = useRef<number | null>(null);

  const refreshFast = useCallback(async () => {
    try {
      const [meData, runsData, approvalsData, locksData, factoryData] = await Promise.all([
        api.me(),
        api.listRuns().catch(() => [] as Run[]),
        api.listApprovals(false).catch(() => [] as Approval[]),
        api.listScopeLocks().catch(() => [] as ScopeLock[]),
        api.getFactoryStatus().catch(() => null),
      ]);
      setMe(meData);
      setRuns(runsData);
      setApprovals(approvalsData);
      setLocks(locksData);
      if (factoryData) setFactoryStatus(factoryData);
    } catch {
      // Specific view notices surface interactive errors.
    }
  }, []);

  const refreshSlow = useCallback(async () => {
    lastSlowFetchRef.current = Date.now();
    try {
      const [projectsData, svcData, opsData, orcaData] = await Promise.all([
        api.listProjects().catch(() => [] as FactoryProject[]),
        api.listServices(false).catch(() => [] as ServiceStatus[]),
        api.getOpsStatus().catch(() => null),
        api.getOrcaStatus(false).catch(() => null),
      ]);
      setProjects(projectsData);
      setServices(svcData);
      if (opsData) setOpsStatus(opsData);
      if (orcaData) setOrcaStatus(orcaData);
    } catch {
      // Specific view notices surface interactive errors.
    }
  }, []);

  const refreshAll = useCallback(async () => {
    await Promise.all([refreshFast(), refreshSlow()]);
  }, [refreshFast, refreshSlow]);

  // Load static harness catalog once on mount; poll fast/slow slices gently and pause while tab is hidden.
  useEffect(() => {
    void api
      .listHarnesses()
      .then((c) => {
        if (c) setCatalog(c);
      })
      .catch(() => null);
    void refreshAll();

    const fastTimer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void refreshFast();
      }
    }, 30000);
    const slowTimer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void refreshSlow();
      }
    }, 90000);
    const onVisChange = () => {
      if (document.visibilityState === 'visible') {
        void refreshFast();
        if (Date.now() - lastSlowFetchRef.current > 45000) {
          void refreshSlow();
        }
      }
    };
    document.addEventListener('visibilitychange', onVisChange);
    return () => {
      window.clearInterval(fastTimer);
      window.clearInterval(slowTimer);
      document.removeEventListener('visibilitychange', onVisChange);
    };
  }, [refreshAll, refreshFast, refreshSlow]);

  // Refresh slow telemetry when switching to Ops/Apps/Fleet if older than 30s.
  useEffect(() => {
    if ((tab === 'ops' || tab === 'apps' || tab === 'fleet') && Date.now() - lastSlowFetchRef.current > 30000) {
      void refreshSlow();
    }
  }, [tab, refreshSlow]);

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
      const url = wsURL(`/api/v1/events/ws?since=${lastEventIdRef.current}`);
      ws = new WebSocket(url);
      ws.onopen = () => setWsConnected(true);
      ws.onmessage = (ev) => {
        try {
          const parsed = JSON.parse(ev.data) as ControlEvent;
          if (parsed.id && parsed.id > lastEventIdRef.current) {
            lastEventIdRef.current = parsed.id;
          }
          // Debounce bursts of WebSocket control events and refresh only lightweight live endpoints.
          if (wsDebounceRef.current !== null) window.clearTimeout(wsDebounceRef.current);
          wsDebounceRef.current = window.setTimeout(() => {
            wsDebounceRef.current = null;
            if (document.visibilityState !== 'hidden') {
              void refreshFast();
            }
          }, 750);
        } catch {
          // ignore keepalive frames
        }
      };
      ws.onclose = () => {
        setWsConnected(false);
        if (active) {
          reconnectTimer = window.setTimeout(connect, 5000);
        }
      };
    };

    connect();
    return () => {
      active = false;
      if (reconnectTimer !== null) window.clearTimeout(reconnectTimer);
      if (wsDebounceRef.current !== null) window.clearTimeout(wsDebounceRef.current);
      ws?.close();
    };
  }, [refreshFast]);

  const readOnly = me?.principal.role === 'share_viewer';
  const diskLow = me ? me.disk_free_gb <= me.disk_warn_gb : false;

  const decisionsCount = useMemo(() => {
    const prs = (factoryStatus?.pr_reviews ?? []).filter(
      (p) => p.state === 'escalated_human' || p.state === 'pending_review',
    ).length;
    const issues = factoryStatus?.needs_human_issues.length ?? 0;
    const jiraPending = (factoryStatus?.jira_tickets ?? []).filter((t) => t.workflow_state === 'needs_human').length;
    const incidents = (factoryStatus?.incidents ?? []).filter((i) => i.status !== 'resolved').length;
    const guards = approvals.filter((a) => a.status === 'pending' && a.kind !== 'pr_merge').length;
    return prs + issues + jiraPending + incidents + guards;
  }, [factoryStatus, approvals]);

  const activeFleetCount = useMemo(() => {
    const liveRuns = runs.filter((r) => !r.id.startsWith('run_pr_') && (r.state === 'working' || r.state === 'starting')).length;
    return liveRuns + (factoryStatus?.funnel.active_jobs ?? 0);
  }, [runs, factoryStatus]);

  const enablePush = async () => {
    if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
      setPushState('unsupported');
      return;
    }
    try {
      const reg = await navigator.serviceWorker.ready;
      const { public_key } = await api.getVAPIDKey();
      const rawKey = atob(public_key.replace(/-/g, '+').replace(/_/g, '/'));
      const keyArray = new Uint8Array(rawKey.length);
      for (let i = 0; i < rawKey.length; i++) keyArray[i] = rawKey.charCodeAt(i);
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: keyArray,
      });
      await api.subscribePush(sub.toJSON(), navigator.userAgent.slice(0, 60));
      setPushState('enabled');
    } catch {
      setPushState('unsupported');
    }
  };

  const navItems: Array<{ key: TabKey; label: string; mobileLabel: string; icon: typeof Inbox; badge?: number; urgent?: boolean }> = [
    { key: 'decisions', label: 'Decisions', mobileLabel: 'Decisions', icon: Inbox, badge: decisionsCount, urgent: decisionsCount > 0 },
    { key: 'apps', label: 'Apps & Goals', mobileLabel: 'Apps', icon: Target, badge: factoryStatus?.objectives.length },
    { key: 'fleet', label: 'Live Fleet & SRE', mobileLabel: 'Fleet', icon: Cpu, badge: activeFleetCount },
    { key: 'ops', label: 'Ops & Setup', mobileLabel: 'Ops', icon: SlidersHorizontal, badge: opsStatus?.readiness_score },
  ];

  const openRun = (runId: string) => {
    setSelectedRunId(runId);
    setTab('fleet');
  };

  return (
    <div className="flex min-h-screen bg-[#faf9f6] text-[#111110]">
      {/* Clean 4-Item Desktop Left Navigation Rail */}
      <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r border-[#e5e3dc] bg-[#f4f3ee]/85 px-3.5 py-4 md:flex">
        <div className="px-1.5">
          <BrandMark />
        </div>

        <div className="mt-4 space-y-2">
          {!readOnly && (
            <button
              type="button"
              onClick={() => setProjectWizardOpen(true)}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg bg-[#111110] px-3 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28]"
            >
              <Rocket className="h-3.5 w-3.5 text-[#d9481e]" />
              Connect Repo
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

        <nav className="mt-5 flex-1 space-y-1" aria-label="Primary navigation">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.key;
            return (
              <button
                key={item.key}
                type="button"
                onClick={() => {
                  setTab(item.key);
                  setSelectedRunId(null);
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
                      item.urgent ? 'bg-[#d9481e] text-white' : 'bg-[#e9e7e0] text-[#57554e]'
                    }`}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        {/* Bottom Awake Shield, Licenses & Identity Strip */}
        <div className="space-y-2.5 border-t border-[#e5e3dc] pt-3 text-xs">
          {opsStatus && (
            <button
              type="button"
              onClick={() => setTab('ops')}
              className="w-full rounded-lg border border-[#e5e3dc] bg-white/90 px-2.5 py-2 text-left transition hover:border-[#111110]"
            >
              <div className="flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                <span className="inline-flex items-center gap-1">
                  <Sun className={`h-3 w-3 ${opsStatus.keep_awake.active ? 'text-[#0e6b44]' : 'text-[#8a877f]'}`} />
                  {opsStatus.keep_awake.active ? 'Awake Shield On' : `Awake: ${opsStatus.config.keep_awake_mode}`}
                </span>
                <span className="tabular-nums text-[#111110]">{opsStatus.readiness_score}%</span>
              </div>
              <div className="mt-1.5 flex items-center gap-2 text-[10px] text-[#57554e]">
                {opsStatus.licenses
                  .filter((l) => l.runner_id === 'claude-max' || l.runner_id === 'gemini-ultra')
                  .map((l) => (
                    <span key={l.runner_id} className="inline-flex items-center gap-1">
                      <span
                        className={`h-1.5 w-1.5 rounded-full ${
                          l.probe.status === 'ready'
                            ? 'bg-[#0e6b44]'
                            : l.probe.status === 'cli_missing_desktop_ready'
                              ? 'bg-[#d97706]'
                              : 'bg-[#b42318]'
                        }`}
                      />
                      {l.runner_id === 'claude-max' ? 'Claude' : 'AGY'}
                    </span>
                  ))}
              </div>
            </button>
          )}

          <div className="flex items-center justify-between text-[#57554e]">
            <span className="inline-flex items-center gap-1.5">
              {wsConnected ? <Wifi className="h-3.5 w-3.5 text-[#0e6b44]" /> : <WifiOff className="h-3.5 w-3.5 text-[#b42318]" />}
              {wsConnected ? 'Live' : 'Reconnecting'}
            </span>
            {me && (
              <span className={`inline-flex items-center gap-1 tabular-nums ${diskLow ? 'font-semibold text-[#b42318]' : 'text-[#8a877f]'}`}>
                <HardDrive className="h-3 w-3" />
                {me.disk_free_gb} GB
              </span>
            )}
          </div>

          {me && (
            <div className="flex items-center gap-1.5 truncate text-[11px] text-[#57554e]">
              <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
              <span className="truncate">{me.principal.tailscale_login}</span>
            </div>
          )}

          {me?.vapid_enabled && pushState === 'idle' && !readOnly && (
            <button
              type="button"
              onClick={() => void enablePush()}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#d4d1c7]"
            >
              <Bell className="h-3 w-3 text-[#d9481e]" />
              Enable Mobile Alerts
            </button>
          )}
        </div>
      </aside>

      {/* Main Content */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Compact Mobile Header */}
        <header className="sticky top-0 z-20 flex items-center justify-between border-b border-[#e5e3dc] bg-[#faf9f6]/95 px-4 py-3 backdrop-blur-md md:hidden">
          <BrandMark compact />
          <div className="flex items-center gap-2">
            {opsStatus && (
              <button
                type="button"
                onClick={() => setTab('ops')}
                className="inline-flex items-center gap-1 rounded-full border border-[#e5e3dc] bg-white px-2 py-0.5 text-[10px] font-medium text-[#57554e]"
              >
                <Activity className="h-3 w-3 text-[#0e6b44]" />
                {opsStatus.readiness_score}%
              </button>
            )}
            <span className={`h-2 w-2 rounded-full ${wsConnected ? 'bg-[#0e6b44]' : 'bg-[#b42318]'}`} />
          </div>
        </header>

        <main className="flex-1 px-4 pt-6 pb-24 sm:px-8 md:py-8">
          {tab === 'decisions' && (
            <DecisionsView
              factory={factoryStatus}
              orca={orcaStatus}
              approvals={approvals}
              runs={runs}
              projects={projects}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onSelectRun={openRun}
            />
          )}

          {tab === 'apps' && (
            <AppsGoalsView
              projects={projects}
              factory={factoryStatus}
              orca={orcaStatus}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onNewProject={() => setProjectWizardOpen(true)}
            />
          )}

          {tab === 'fleet' &&
            (selectedRunId ? (
              <SessionDetailView
                runId={selectedRunId}
                catalog={catalog}
                readOnly={Boolean(readOnly)}
                onBack={() => setSelectedRunId(null)}
                onRefresh={() => void refreshAll()}
              />
            ) : (
              <FleetSREView
                factory={factoryStatus}
                runs={runs}
                locks={locks}
                services={services}
                readOnly={Boolean(readOnly)}
                onSelectRun={setSelectedRunId}
                onNewRun={() => setNewRunModalOpen(true)}
                onRefresh={() => void refreshAll()}
              />
            ))}

          {tab === 'ops' && (
            <OpsView
              ops={opsStatus}
              factory={factoryStatus}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
            />
          )}
        </main>

        {/* Clean 4-Tab Mobile Bottom Bar (Zero Overflow Tabs!) */}
        <nav
          aria-label="Mobile navigation"
          className="safe-pb fixed right-0 bottom-0 left-0 z-30 grid grid-cols-4 border-t border-[#e5e3dc] bg-white/95 px-1.5 pt-1.5 backdrop-blur-md md:hidden"
        >
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = tab === item.key;
            return (
              <button
                key={item.key}
                type="button"
                onClick={() => {
                  setTab(item.key);
                  setSelectedRunId(null);
                }}
                className={`relative flex flex-col items-center gap-0.5 rounded-lg py-1.5 text-[11px] font-medium ${
                  active ? 'text-[#111110]' : 'text-[#8a877f]'
                }`}
              >
                <Icon className={`h-4 w-4 ${active ? 'text-[#111110]' : 'text-[#8a877f]'}`} />
                <span>{item.mobileLabel}</span>
                {item.urgent && item.badge !== undefined && item.badge > 0 && (
                  <span className="absolute top-0.5 right-4 rounded-full bg-[#d9481e] px-1 text-[9px] font-bold text-white">
                    {item.badge}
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
            setProjectWizardOpen(false);
            setTab('apps');
            void refreshAll();
          }}
        />
      )}

      {newRunModalOpen && (
        <NewTaskModal
          mode="run"
          onClose={() => setNewRunModalOpen(false)}
          onCreated={() => {
            setNewRunModalOpen(false);
            setTab('fleet');
            void refreshAll();
          }}
        />
      )}

      {paletteOpen && (
        <CommandPalette
          projects={projects}
          tasks={[]}
          runs={runs}
          services={services}
          readOnly={Boolean(readOnly)}
          onClose={() => setPaletteOpen(false)}
          onNavigate={(nextTab) => {
            setTab(nextTab);
            setSelectedRunId(null);
          }}
          onSelectTask={() => setTab('decisions')}
          onSelectRun={openRun}
          onNewProject={() => setProjectWizardOpen(true)}
          onNewTask={() => setTab('decisions')}
          onNewRun={() => setNewRunModalOpen(true)}
        />
      )}
    </div>
  );
}
