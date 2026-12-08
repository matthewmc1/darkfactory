import {
  Activity,
  Bell,
  Cpu,
  HardDrive,
  Inbox,
  KanbanSquare,
  Plus,
  Server,
  ShieldCheck,
  Wifi,
  WifiOff,
} from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, wsURL } from './api';
import { NewTaskModal } from './components/NewTaskModal';
import type {
  Approval,
  ControlEvent,
  MeResponse,
  Run,
  ScopeLock,
  ServiceStatus,
  TaskItem,
} from './types';
import { InboxView } from './views/InboxView';
import { ServicesView } from './views/ServicesView';
import { SessionDetailView } from './views/SessionDetailView';
import { TasksBoardView } from './views/TasksBoardView';

type TabKey = 'inbox' | 'tasks' | 'sessions' | 'services';

export function App() {
  const [tab, setTab] = useState<TabKey>('inbox');
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null);
  const [modalMode, setModalMode] = useState<'task' | 'run' | null>(null);

  const [me, setMe] = useState<MeResponse | null>(null);
  const [runs, setRuns] = useState<Run[]>([]);
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [locks, setLocks] = useState<ScopeLock[]>([]);
  const [services, setServices] = useState<ServiceStatus[]>([]);
  const [wsConnected, setWsConnected] = useState(false);
  const [pushState, setPushState] = useState<'idle' | 'enabled' | 'unsupported'>('idle');
  const lastEventIdRef = useRef<number>(0);

  const refreshAll = useCallback(async () => {
    try {
      const [meData, runsData, approvalsData, tasksData, locksData, svcData] = await Promise.all([
        api.me(),
        api.listRuns(),
        api.listApprovals(false),
        api.listTasks(),
        api.listScopeLocks(),
        api.listServices(),
      ]);
      setMe(meData);
      setRuns(runsData);
      setApprovals(approvalsData);
      setTasks(tasksData);
      setLocks(locksData);
      setServices(svcData);
    } catch {
      // Errors render gracefully in views on user action.
    }
  }, []);

  useEffect(() => {
    void refreshAll();
    const timer = window.setInterval(() => void refreshAll(), 15000);
    return () => window.clearInterval(timer);
  }, [refreshAll]);

  // Auto-reconnecting WebSocket with since_event_id replay across cellular/Wi-Fi handoffs.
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

  const readOnly = me?.principal.role === 'share_viewer';
  const pendingCount =
    approvals.filter((a) => a.status === 'pending').length +
    runs.filter((r) => r.state === 'rate_limited_all').length;

  const navItems: Array<{ key: TabKey; label: string; icon: typeof Inbox; badge?: number }> = [
    { key: 'inbox', label: 'Inbox', icon: Inbox, badge: pendingCount },
    { key: 'tasks', label: 'Tasks', icon: KanbanSquare, badge: tasks.filter((t) => t.status === 'planned').length },
    { key: 'sessions', label: 'Sessions', icon: Cpu, badge: runs.filter((r) => r.state === 'working').length },
    { key: 'services', label: 'Services', icon: Server, badge: services.length },
  ];

  const openRun = (runId: string) => {
    setSelectedRunId(runId);
    setTab('sessions');
  };

  return (
    <div className="flex min-h-screen bg-[#0b0d11] text-[#eceff4]">
      {/* Desktop Sidebar */}
      <aside className="sticky top-0 hidden h-screen w-64 shrink-0 flex-col border-r border-[#242b3a] bg-[#0f131b] p-4 md:flex">
        <div className="flex items-center gap-2.5 px-2 py-1">
          <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-500/20 text-indigo-300 ring-1 ring-indigo-500/40">
            <Activity className="h-4 w-4" />
          </div>
          <div>
            <div className="text-sm font-bold tracking-tight">darkfactory</div>
            <div className="font-mono-code text-[10px] text-slate-400">zero-trust agent plane</div>
          </div>
        </div>

        <nav className="mt-6 flex-1 space-y-1" aria-label="Primary navigation">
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
                className={`flex w-full items-center justify-between rounded-xl px-3 py-2.5 text-sm font-medium transition ${
                  active
                    ? 'bg-indigo-500/15 text-white ring-1 ring-indigo-500/35'
                    : 'text-slate-400 hover:bg-[#171c26] hover:text-slate-100'
                }`}
              >
                <span className="flex items-center gap-2.5">
                  <Icon className="h-4 w-4" />
                  {item.label}
                </span>
                {item.badge !== undefined && item.badge > 0 && (
                  <span
                    className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                      item.key === 'inbox' && pendingCount > 0
                        ? 'bg-amber-500/25 text-amber-200'
                        : 'bg-[#1c2332] text-slate-300'
                    }`}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        <div className="space-y-2 border-t border-[#242b3a] pt-3 text-xs">
          {!readOnly && (
            <button
              type="button"
              onClick={enablePush}
              className="flex w-full items-center justify-center gap-1.5 rounded-xl border border-[#2c3547] bg-[#161b26] px-3 py-2 text-xs font-medium text-slate-200 hover:bg-[#1e2534]"
            >
              <Bell className="h-3.5 w-3.5 text-indigo-300" />
              {pushState === 'enabled' ? 'Redacted Push Active' : 'Enable Mobile Push'}
            </button>
          )}
          <div className="flex items-center justify-between px-1 text-[11px] text-slate-400">
            <span className="inline-flex items-center gap-1">
              {wsConnected ? (
                <Wifi className="h-3.5 w-3.5 text-emerald-400" />
              ) : (
                <WifiOff className="h-3.5 w-3.5 text-amber-400" />
              )}
              {wsConnected ? 'Live stream' : 'Reconnecting'}
            </span>
            {me && (
              <span className="inline-flex items-center gap-1">
                <HardDrive className="h-3 w-3" />
                {me.disk_free_gb} GB
              </span>
            )}
          </div>
          {me && (
            <div className="flex items-center gap-1.5 truncate px-1 text-[11px] text-slate-400">
              <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-emerald-400" />
              <span className="truncate">{me.principal.tailscale_login}</span>
            </div>
          )}
        </div>
      </aside>

      {/* Main Content */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Mobile Header */}
        <header className="sticky top-0 z-30 flex items-center justify-between border-b border-[#242b3a] bg-[#0b0d11]/90 px-4 py-3 backdrop-blur-md md:hidden">
          <div className="flex items-center gap-2">
            <Activity className="h-4 w-4 text-indigo-400" />
            <span className="text-sm font-bold tracking-tight">darkfactory</span>
            {readOnly && (
              <span className="rounded bg-amber-500/20 px-1.5 py-0.5 text-[10px] text-amber-200">
                Read-only
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            {!readOnly && (
              <button
                type="button"
                onClick={() => setModalMode('run')}
                className="inline-flex items-center gap-1 rounded-lg bg-indigo-500 px-2.5 py-1.5 text-xs font-semibold text-white"
              >
                <Plus className="h-3.5 w-3.5" />
                Run
              </button>
            )}
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-5 pb-24 md:px-8 md:pb-8">
          {tab === 'inbox' && (
            <InboxView
              approvals={approvals}
              runs={runs}
              tasks={tasks}
              services={services}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onSelectRun={openRun}
            />
          )}

          {tab === 'tasks' && (
            <TasksBoardView
              tasks={tasks}
              locks={locks}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onNewTask={() => setModalMode('task')}
              onSelectRun={openRun}
            />
          )}

          {tab === 'sessions' &&
            (selectedRunId ? (
              <SessionDetailView
                runId={selectedRunId}
                readOnly={Boolean(readOnly)}
                onBack={() => setSelectedRunId(null)}
                onRefresh={() => void refreshAll()}
              />
            ) : (
              <div className="space-y-4">
                <div className="flex items-center justify-between">
                  <div>
                    <h1 className="text-lg font-semibold tracking-tight">Agent Sessions</h1>
                    <p className="text-xs text-slate-400">
                      Persistent herdr-core / tmux runs with automatic Claude Pro Max ↔ Gemini Ultra failover.
                    </p>
                  </div>
                  {!readOnly && (
                    <button
                      type="button"
                      onClick={() => setModalMode('run')}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white hover:bg-indigo-400"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      New Run
                    </button>
                  )}
                </div>

                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                  {runs.map((run) => (
                    <button
                      key={run.id}
                      type="button"
                      onClick={() => setSelectedRunId(run.id)}
                      className="rounded-2xl border border-[#242b3a] bg-[#12161f] p-4 text-left transition hover:border-indigo-500/50"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span
                          className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                            run.active_runner === 'claude-max'
                              ? 'bg-indigo-500/20 text-indigo-200'
                              : 'bg-cyan-500/20 text-cyan-200'
                          }`}
                        >
                          {run.active_runner}
                        </span>
                        <span className="rounded-full bg-[#1a202d] px-2.5 py-0.5 text-[11px] text-slate-300">
                          {run.state}
                        </span>
                      </div>
                      <h2 className="mt-2 text-sm font-semibold text-white">{run.title}</h2>
                      <p className="font-mono-code mt-1 text-xs text-slate-400">
                        {run.repo} · {run.branch}
                      </p>
                      <div className="font-mono-code mt-2.5 flex items-center justify-between text-[11px] text-slate-500">
                        <span>{run.backend} · port {run.port_base}</span>
                        {run.task_id && <span className="text-indigo-300">{run.task_id}</span>}
                      </div>
                    </button>
                  ))}

                  {runs.length === 0 && (
                    <div className="col-span-full rounded-2xl border border-[#242b3a] bg-[#12161f] p-8 text-center text-xs text-slate-400">
                      No agent sessions yet. Launch a run or pick up a planned task from the Tasks tab.
                    </div>
                  )}
                </div>
              </div>
            ))}

          {tab === 'services' && (
            <ServicesView
              services={services}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
            />
          )}
        </main>

        {/* Mobile Bottom Tab Bar */}
        <nav
          aria-label="Mobile navigation"
          className="safe-pb fixed right-0 bottom-0 left-0 z-30 grid grid-cols-4 border-t border-[#242b3a] bg-[#0f131b]/95 px-2 pt-2 backdrop-blur-md md:hidden"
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
                  if (item.key !== 'sessions') setSelectedRunId(null);
                }}
                className={`relative flex flex-col items-center gap-1 rounded-xl py-1.5 text-[11px] font-medium ${
                  active ? 'text-indigo-300' : 'text-slate-400'
                }`}
              >
                <Icon className="h-4 w-4" />
                <span>{item.label}</span>
                {item.key === 'inbox' && pendingCount > 0 && (
                  <span className="absolute top-0.5 right-4 rounded-full bg-amber-500 px-1.5 text-[9px] font-bold text-slate-950">
                    {pendingCount}
                  </span>
                )}
              </button>
            );
          })}
        </nav>
      </div>

      {modalMode && (
        <NewTaskModal
          mode={modalMode}
          onClose={() => setModalMode(null)}
          onCreated={() => void refreshAll()}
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
