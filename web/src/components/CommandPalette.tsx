import { Activity, Cpu, FolderGit2, GitMerge, Inbox, KanbanSquare, Plus, Rocket, Search, Server, Target, X } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { ChangeUnit, FactoryProject, Run, ServiceStatus, TaskItem } from '../types';

interface CommandPaletteProps {
  projects: FactoryProject[];
  changes?: ChangeUnit[];
  tasks: TaskItem[];
  runs: Run[];
  services: ServiceStatus[];
  readOnly: boolean;
  onClose: () => void;
  onNavigate: (tab: 'projects' | 'factory' | 'train' | 'inbox' | 'tasks' | 'sessions' | 'services' | 'ops') => void;
  onSelectTask: (taskId: string) => void;
  onSelectRun: (runId: string) => void;
  onNewProject: () => void;
  onNewTask: () => void;
  onNewRun: () => void;
}

interface PaletteItem {
  id: string;
  section: string;
  title: string;
  subtitle?: string;
  icon: typeof Inbox;
  action: () => void;
}

export function CommandPalette({
  projects,
  changes = [],
  tasks,
  runs,
  services,
  readOnly,
  onClose,
  onNavigate,
  onSelectTask,
  onSelectRun,
  onNewProject,
  onNewTask,
  onNewRun,
}: CommandPaletteProps) {
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    inputRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const items = useMemo<PaletteItem[]>(() => {
    const base: PaletteItem[] = [
      { id: 'nav-projects', section: 'Navigate', title: 'Go to Factory Projects & Oversight', icon: FolderGit2, action: () => { onNavigate('projects'); onClose(); } },
      { id: 'nav-factory', section: 'Navigate', title: 'Go to Factory Loop, Objectives & SRE Plane', icon: Target, action: () => { onNavigate('factory'); onClose(); } },
      { id: 'nav-train', section: 'Navigate', title: 'Go to Speculative Merge Train (Change-ID Stacks)', icon: GitMerge, action: () => { onNavigate('train'); onClose(); } },
      { id: 'nav-tasks', section: 'Navigate', title: 'Go to Shared Agentic Tasks', icon: KanbanSquare, action: () => { onNavigate('tasks'); onClose(); } },
      { id: 'nav-sessions', section: 'Navigate', title: 'Go to Multi-Harness Sessions', icon: Cpu, action: () => { onNavigate('sessions'); onClose(); } },
      { id: 'nav-services', section: 'Navigate', title: 'Go to Services & Rollouts Over Time', icon: Server, action: () => { onNavigate('services'); onClose(); } },
      { id: 'nav-ops', section: 'Navigate', title: 'Go to Ops, Licenses & Anti-Sleep Monitoring', icon: Activity, action: () => { onNavigate('ops'); onClose(); } },
      { id: 'nav-inbox', section: 'Navigate', title: 'Go to Triage Oversight Inbox', icon: Inbox, action: () => { onNavigate('inbox'); onClose(); } },
    ];
    if (!readOnly) {
      base.unshift(
        { id: 'act-project', section: 'Actions', title: 'Start new factory project', subtitle: 'Bootstrap repo, ADRs, guardrails & parallel waves', icon: Rocket, action: () => { onClose(); onNewProject(); } },
        { id: 'act-task', section: 'Actions', title: 'Create planned shared task', subtitle: 'Assign repo, scope locks & DAG dependencies', icon: Plus, action: () => { onClose(); onNewTask(); } },
        { id: 'act-run', section: 'Actions', title: 'Launch isolated agent session', subtitle: 'Start Claude Pro Max or Gemini Ultra worktree run', icon: Plus, action: () => { onClose(); onNewRun(); } },
      );
    }
    for (const p of projects) {
      base.push({
        id: `proj-${p.id}`,
        section: 'Projects',
        title: p.display_name || p.name,
        subtitle: `${p.github_repo || p.name} · ${p.adr_accepted} ADRs · ${p.ready_wave_task_ids.length} wave-ready`,
        icon: FolderGit2,
        action: () => {
          onNavigate('projects');
          onClose();
        },
      });
    }
    for (const t of tasks) {
      base.push({
        id: `task-${t.id}`,
        section: 'Tasks',
        title: `${t.id} · ${t.title}`,
        subtitle: `${t.repo} · ${t.status}`,
        icon: KanbanSquare,
        action: () => {
          onNavigate('tasks');
          onSelectTask(t.id);
          onClose();
        },
      });
    }
    for (const r of runs) {
      base.push({
        id: `run-${r.id}`,
        section: 'Sessions',
        title: r.title,
        subtitle: `${r.repo} · ${r.branch} · ${r.active_runner}`,
        icon: Cpu,
        action: () => {
          onSelectRun(r.id);
          onClose();
        },
      });
    }
    for (const s of services) {
      base.push({
        id: `svc-${s.id}`,
        section: 'Services',
        title: s.name,
        subtitle: `${s.status} · ${s.compose_project || s.health_url || ''}`,
        icon: Server,
        action: () => {
          onNavigate('services');
          onClose();
        },
      });
    }
    for (const c of changes) {
      base.push({
        id: `chg-${c.id}`,
        section: 'Merge Train',
        title: `${c.change_id} · ${c.title}`,
        subtitle: `${c.repo_name} · ${c.risk_tier} · ${c.train_state}`,
        icon: GitMerge,
        action: () => {
          onNavigate('train');
          onClose();
        },
      });
    }
    const q = query.trim().toLowerCase();
    if (!q) return base.slice(0, 12);
    return base
      .filter((it) => `${it.title} ${it.subtitle ?? ''} ${it.section}`.toLowerCase().includes(q))
      .slice(0, 12);
  }, [projects, changes, tasks, runs, services, readOnly, query, onNavigate, onSelectTask, onSelectRun, onNewProject, onNewTask, onNewRun, onClose]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-[#111110]/25 px-4 pt-20 backdrop-blur-[2px]"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl overflow-hidden rounded-xl border border-[#d4d1c7] bg-white shadow-[0_20px_50px_rgba(17,17,16,0.14)]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 border-b border-[#e5e3dc] px-4 py-3">
          <Search className="h-4 w-4 text-[#8a877f]" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setActiveIndex((i) => Math.min(i + 1, Math.max(0, items.length - 1)));
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setActiveIndex((i) => Math.max(i - 1, 0));
              } else if (e.key === 'Enter' && items[activeIndex]) {
                e.preventDefault();
                items[activeIndex].action();
              }
            }}
            placeholder="Search tasks, sessions, services, or commands..."
            className="w-full bg-transparent text-sm text-[#111110] placeholder:text-[#8a877f] focus:outline-none"
          />
          <button
            type="button"
            onClick={onClose}
            className="rounded p-1 text-[#8a877f] hover:bg-[#f3f2ec] hover:text-[#111110]"
            aria-label="Close command palette"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="max-h-80 overflow-y-auto py-1.5">
          {items.map((item, idx) => {
            const Icon = item.icon;
            const selected = idx === activeIndex;
            return (
              <button
                key={item.id}
                type="button"
                onMouseEnter={() => setActiveIndex(idx)}
                onClick={item.action}
                className={`flex w-full items-center justify-between gap-3 px-4 py-2 text-left text-sm transition ${
                  selected ? 'bg-[#f3f2ec] text-[#111110]' : 'text-[#57554e] hover:bg-[#faf9f6]'
                }`}
              >
                <span className="flex min-w-0 items-center gap-2.5">
                  <Icon className="h-3.5 w-3.5 shrink-0 text-[#8a877f]" />
                  <span className="truncate font-medium text-[#111110]">{item.title}</span>
                  {item.subtitle && (
                    <span className="font-mono-code hidden truncate text-[11px] text-[#8a877f] sm:inline">
                      {item.subtitle}
                    </span>
                  )}
                </span>
                <span className="shrink-0 text-[10px] font-medium uppercase tracking-wider text-[#8a877f]">
                  {item.section}
                </span>
              </button>
            );
          })}
          {items.length === 0 && (
            <p className="px-4 py-6 text-center text-xs text-[#8a877f]">No matching items.</p>
          )}
        </div>

        <div className="flex items-center justify-between border-t border-[#e5e3dc] bg-[#faf9f6] px-4 py-2 text-[11px] text-[#8a877f]">
          <span>↑↓ navigate · ↵ select · esc close</span>
          <span className="font-mono-code">darkfactory</span>
        </div>
      </div>
    </div>
  );
}
