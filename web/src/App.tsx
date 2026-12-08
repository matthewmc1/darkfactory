import {
  Bell,
  Command,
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
import { BrandMark } from './components/BrandMark';
import { CommandPalette } from './components/CommandPalette';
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
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [modalState, setModalState] = useState<{
    mode: 'task' | 'run';
    parentId?: string;
    defaultRepo?: string;
  } | null>(null);
  const [paletteOpen, setPaletteOpen] = useState(false);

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
        api.listServices(false),
      ]);
      setMe(meData);
      setRuns(runsData);
      setApprovals(approvalsData);
      setTasks(tasksData);
      setLocks(locksData);
      setServices(svcData);
    } catch {
      // Views show specific operational errors on interaction.
    }
  }, []);

  useEffect(() => {
    void refreshAll();
    const timer = window.setInterval(() => void refreshAll(), 15000);
    return () => window.clearInterval(timer);
  }, [refreshAll]);

  // Global Cmd+K / Ctrl+K command palette shortcut.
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

  const openTask = (taskId: string) => {
    setSelectedTaskId(taskId);
    setTab('tasks');
  };

  return (
    <div className="flex min-h-screen bg-[#faf9f6] text-[#111110]">
      {/* Desktop Left Navigation Rail */}
      <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r border-[#e5e3dc] bg-[#f4f3ee]/80 px-3.5 py-4 md:flex">
        <div className="px-1.5">
          <BrandMark />
        </div>

        {/* Command Palette Trigger */}
        <button
          type="button"
          onClick={() => setPaletteOpen(true)}
          className="mt-4 flex w-full items-center justify-between rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#8a877f] transition hover:border-[#d4d1c7] hover:text-[#111110]"
        >
          <span className="inline-flex items-center gap-1.5">
            <Command className="h-3 w-3" /> Quick jump...
          </span>
          <kbd className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1 py-0.5 text-[10px] text-[#57554e]">
            ⌘K
          </kbd>
        </button>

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

        {/* Bottom Telemetry & Identity Strip */}
        <div className="space-y-2 border-t border-[#e5e3dc] pt-3 text-xs">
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
        {/* Clean Mobile Header */}
        <header className="sticky top-0 z-30 flex items-center justify-between border-b border-[#e5e3dc] bg-[#faf9f6]/95 px-4 py-2.5 backdrop-blur-md md:hidden">
          <BrandMark compact />
          <div className="flex items-center gap-2">
            {readOnly && (
              <span className="rounded border border-[#fde68a] bg-[#fffbeb] px-1.5 py-0.5 text-[10px] font-medium text-[#9a4d09]">
                Read-only
              </span>
            )}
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
                onClick={() => setModalState({ mode: 'run' })}
                className="inline-flex items-center gap-1 rounded-lg bg-[#111110] px-2.5 py-1.5 text-xs font-medium text-[#faf9f6]"
              >
                <Plus className="h-3.5 w-3.5" />
                Run
              </button>
            )}
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 pb-24 md:px-8 md:pb-8">
          {tab === 'inbox' && (
            <InboxView
              approvals={approvals}
              runs={runs}
              tasks={tasks}
              services={services}
              readOnly={Boolean(readOnly)}
              onRefresh={() => void refreshAll()}
              onSelectRun={openRun}
              onSelectTask={openTask}
            />
          )}

          {tab === 'tasks' && (
            <TasksBoardView
              tasks={tasks}
              locks={locks}
              readOnly={Boolean(readOnly)}
              selectedTaskId={selectedTaskId}
              onSelectTask={setSelectedTaskId}
              onRefresh={() => void refreshAll()}
              onNewTask={(parentId, defaultRepo) =>
                setModalState({ mode: 'task', parentId, defaultRepo })
              }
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
                <div className="flex flex-wrap items-end justify-between gap-3 border-b border-[#e5e3dc] pb-4">
                  <div>
                    <h1 className="text-xl font-semibold tracking-[-0.03em] text-[#111110]">Sessions</h1>
                    <p className="mt-0.5 text-xs text-[#57554e]">
                      Persistent herdr-core / tmux worktree runs with automatic Claude Pro Max ↔ Gemini Ultra failover.
                    </p>
                  </div>
                  {!readOnly && (
                    <button
                      type="button"
                      onClick={() => setModalState({ mode: 'run' })}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28]"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      New Run
                    </button>
                  )}
                </div>

                <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
                  {runs.map((run) => (
                    <button
                      key={run.id}
                      type="button"
                      onClick={() => setSelectedRunId(run.id)}
                      className="flex w-full flex-col justify-between gap-2 px-4 py-3.5 text-left transition hover:bg-[#faf9f6] sm:flex-row sm:items-center"
                    >
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <span
                            className={`h-2 w-2 rounded-full ${
                              run.state === 'working'
                                ? 'bg-[#10b981]'
                                : run.state === 'blocked_approval'
                                  ? 'bg-[#d9481e]'
                                  : run.state === 'rate_limited_all'
                                    ? 'bg-[#dc2626]'
                                    : 'bg-[#a8a59d]'
                            }`}
                          />
                          <span className="truncate text-sm font-semibold text-[#111110]">
                            {run.title}
                          </span>
                          {run.task_id && (
                            <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] font-medium text-[#57554e]">
                              {run.task_id}
                            </span>
                          )}
                        </div>
                        <p className="font-mono-code mt-1 truncate text-xs text-[#8a877f]">
                          {run.repo} @ {run.branch} · {run.backend} · port {run.port_base}
                        </p>
                      </div>

                      <div className="flex shrink-0 items-center gap-2">
                        <span
                          className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${
                            run.active_runner === 'claude-max'
                              ? 'border-[#d4d1c7] bg-[#f3f2ec] text-[#111110]'
                              : 'border-[#bfdbfe] bg-[#eff6ff] text-[#1d4ed8]'
                          }`}
                        >
                          {run.active_runner}
                        </span>
                        <span className="rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 text-[11px] text-[#57554e]">
                          {run.state}
                        </span>
                      </div>
                    </button>
                  ))}

                  {runs.length === 0 && (
                    <div className="bg-paper-dots px-6 py-12 text-center text-xs text-[#8a877f]">
                      No agent sessions yet. Launch a run or spawn one directly from the Tasks tab.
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
          className="safe-pb fixed right-0 bottom-0 left-0 z-30 grid grid-cols-4 border-t border-[#e5e3dc] bg-white/95 px-2 pt-1.5 backdrop-blur-md md:hidden"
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
                className={`relative flex flex-col items-center gap-0.5 rounded-lg py-1.5 text-[11px] font-medium ${
                  active ? 'text-[#111110]' : 'text-[#8a877f]'
                }`}
              >
                <Icon className={`h-4 w-4 ${active ? 'text-[#111110]' : 'text-[#8a877f]'}`} />
                <span>{item.label}</span>
                {item.key === 'inbox' && pendingCount > 0 && (
                  <span className="absolute top-0.5 right-4 rounded-full bg-[#d9481e] px-1.5 text-[9px] font-bold text-white">
                    {pendingCount}
                  </span>
                )}
              </button>
            );
          })}
        </nav>
      </div>

      {modalState && (
        <NewTaskModal
          mode={modalState.mode}
          parentId={modalState.parentId}
          defaultRepo={modalState.defaultRepo}
          onClose={() => setModalState(null)}
          onCreated={() => void refreshAll()}
        />
      )}

      {paletteOpen && (
        <CommandPalette
          tasks={tasks}
          runs={runs}
          services={services}
          readOnly={Boolean(readOnly)}
          onClose={() => setPaletteOpen(false)}
          onNavigate={(nextTab) => {
            setTab(nextTab);
            if (nextTab !== 'sessions') setSelectedRunId(null);
          }}
          onSelectTask={openTask}
          onSelectRun={openRun}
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
