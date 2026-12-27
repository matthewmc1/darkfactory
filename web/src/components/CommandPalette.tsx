import {
  CheckCircle2,
  FolderGit2,
  Layers,
  Plus,
  Rocket,
  Search,
  Settings,
  Sparkles,
  Target,
  X,
} from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { AppObjective, FactoryProject, Run, ServiceStatus, TaskItem } from '../types';

export type NavTabKey = 'products' | 'review' | 'autopilot' | 'settings';

interface CommandPaletteProps {
  projects: FactoryProject[];
  objectives?: AppObjective[];
  tasks: TaskItem[];
  runs: Run[];
  services: ServiceStatus[];
  readOnly: boolean;
  onClose: () => void;
  onNavigate: (tab: NavTabKey) => void;
  onSelectProduct?: (objectiveId: string) => void;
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
  icon: typeof Target;
  action: () => void;
}

export function CommandPalette({
  projects,
  objectives = [],
  runs,
  readOnly,
  onClose,
  onNavigate,
  onSelectProduct,
  onSelectRun,
  onNewProject,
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
      { id: 'nav-products', section: 'Navigate', title: 'Products Studio', subtitle: 'Portfolio goals, health & challenges', icon: Layers, action: () => { onNavigate('products'); onClose(); } },
      { id: 'nav-review', section: 'Navigate', title: 'Review & Outputs', subtitle: 'Shippable PRs, Jira/GitHub backlog & session reviews', icon: CheckCircle2, action: () => { onNavigate('review'); onClose(); } },
      { id: 'nav-autopilot', section: 'Navigate', title: 'Autopilot & Activity', subtitle: 'Self-planning, active builds & shipped log', icon: Sparkles, action: () => { onNavigate('autopilot'); onClose(); } },
      { id: 'nav-settings', section: 'Navigate', title: 'Settings & Engine Room', subtitle: 'AI licenses, integrations, host shield & alerts', icon: Settings, action: () => { onNavigate('settings'); onClose(); } },
    ];
    if (!readOnly) {
      base.unshift(
        { id: 'act-project', section: 'Actions', title: 'Connect a repository', subtitle: 'Add a product repo & auto-discover apps', icon: Rocket, action: () => { onClose(); onNewProject(); } },
        { id: 'act-run', section: 'Actions', title: 'Launch manual agent session', subtitle: 'Start an isolated build run in a worktree', icon: Plus, action: () => { onClose(); onNewRun(); } },
      );
    }
    for (const obj of objectives) {
      base.push({
        id: `obj-${obj.id}`,
        section: 'Products',
        title: obj.display_name,
        subtitle: obj.mission,
        icon: Target,
        action: () => {
          onNavigate('products');
          onSelectProduct?.(obj.id);
          onClose();
        },
      });
    }
    for (const p of projects.filter((x) => !x.name.startsWith('org/'))) {
      base.push({
        id: `proj-${p.id}`,
        section: 'Repos',
        title: p.display_name || p.name,
        subtitle: p.name,
        icon: FolderGit2,
        action: () => {
          onNavigate('products');
          onClose();
        },
      });
    }
    for (const r of runs.filter((x) => !x.repo.startsWith('org/') && !x.id.startsWith('run_pr_'))) {
      base.push({
        id: `run-${r.id}`,
        section: 'Live Builds',
        title: r.title,
        subtitle: `${r.repo} · ${r.state}`,
        icon: Sparkles,
        action: () => {
          onSelectRun(r.id);
          onClose();
        },
      });
    }
    const q = query.trim().toLowerCase();
    if (!q) return base.slice(0, 12);
    return base
      .filter((it) => `${it.title} ${it.subtitle ?? ''} ${it.section}`.toLowerCase().includes(q))
      .slice(0, 12);
  }, [projects, objectives, runs, readOnly, query, onNavigate, onSelectProduct, onSelectRun, onNewProject, onNewRun, onClose]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-[#111110]/25 px-4 pt-16 sm:pt-20 backdrop-blur-[2px]"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl overflow-hidden rounded-2xl border border-[#d4d1c7] bg-white shadow-[0_20px_50px_rgba(17,17,16,0.14)]"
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
            placeholder="Jump to a product, review, build, or command…"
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
                className={`flex w-full items-center justify-between gap-3 px-4 py-2.5 text-left text-sm transition ${
                  selected ? 'bg-[#f4f3ee] text-[#111110]' : 'text-[#57554e] hover:bg-[#faf9f6]'
                }`}
              >
                <span className="flex min-w-0 items-center gap-2.5">
                  <Icon className="h-3.5 w-3.5 shrink-0 text-[#8a877f]" />
                  <span className="truncate font-medium text-[#111110]">{item.title}</span>
                  {item.subtitle && (
                    <span className="hidden truncate text-xs text-[#8a877f] sm:inline">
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
            <p className="px-4 py-6 text-center text-xs text-[#8a877f]">No matching products or commands.</p>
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
