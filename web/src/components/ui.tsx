import type { ReactNode } from 'react';

export function PageHeader({
  eyebrow,
  title,
  subtitle,
  actions,
}: {
  eyebrow?: string;
  title: string;
  subtitle: string;
  actions?: ReactNode;
}) {
  return (
    <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
      <div className="min-w-0 space-y-1">
        {eyebrow && (
          <div className="font-mono-code text-[10px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            {eyebrow}
          </div>
        )}
        <h1 className="text-[22px] leading-tight font-semibold tracking-[-0.03em] text-[#111110]">
          {title}
        </h1>
        <p className="max-w-2xl text-[13px] leading-relaxed text-[#57554e]">{subtitle}</p>
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </header>
  );
}

export interface KpiItem {
  label: string;
  value: string | number;
  caption?: string;
  tone?: 'default' | 'emerald' | 'ember' | 'amber';
}

export function KpiStrip({ items }: { items: KpiItem[] }) {
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {items.map((item) => (
        <div
          key={item.label}
          className="rounded-xl border border-[#e5e3dc] bg-white px-4 py-3.5 transition hover:border-[#d4d1c7]"
        >
          <div className="text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
            {item.label}
          </div>
          <div
            className={`tabular-nums mt-1 text-xl font-semibold tracking-[-0.02em] ${
              item.tone === 'emerald'
                ? 'text-[#0e6b44]'
                : item.tone === 'ember'
                  ? 'text-[#d9481e]'
                  : item.tone === 'amber'
                    ? 'text-[#9a4d09]'
                    : 'text-[#111110]'
            }`}
          >
            {item.value}
          </div>
          {item.caption && <div className="mt-0.5 text-[11px] text-[#8a877f]">{item.caption}</div>}
        </div>
      ))}
    </div>
  );
}

export function HarnessBadge({ harness }: { harness: string }) {
  const meta = harnessMeta(harness);
  return (
    <span
      className={`font-mono-code inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[10px] font-medium ${meta.cls}`}
    >
      <span className={`h-1.5 w-1.5 rounded-full ${meta.dot}`} />
      {meta.label}
    </span>
  );
}

export function harnessMeta(id: string): { label: string; dot: string; cls: string } {
  switch ((id || '').toLowerCase()) {
    case 'gemini-ultra':
    case 'agy':
      return {
        label: 'AGY · Gemini',
        dot: 'bg-[#2563eb]',
        cls: 'border-[#bfdbfe] bg-[#eff6ff] text-[#1d4ed8]',
      };
    case 'pi':
      return {
        label: 'Pi',
        dot: 'bg-[#0e6b44]',
        cls: 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]',
      };
    case 'codex':
      return {
        label: 'Codex',
        dot: 'bg-[#4f46e5]',
        cls: 'border-[#c7d2fe] bg-[#eef2ff] text-[#3730a3]',
      };
    case 'opencode':
      return {
        label: 'OpenCode',
        dot: 'bg-[#7c3aed]',
        cls: 'border-[#ddd6fe] bg-[#f5f3ff] text-[#5b21b6]',
      };
    default:
      return {
        label: 'Claude Max',
        dot: 'bg-[#111110]',
        cls: 'border-[#d4d1c7] bg-[#f5f4ef] text-[#111110]',
      };
  }
}

export const ALL_HARNESS_OPTIONS: Array<{ id: string; label: string; short: string }> = [
  { id: 'claude-max', label: 'Claude Pro Max (claude)', short: 'Claude Max' },
  { id: 'gemini-ultra', label: 'Antigravity · Gemini Ultra (agy)', short: 'AGY · Gemini' },
  { id: 'pi', label: 'Pi Coding Agent (pi)', short: 'Pi' },
  { id: 'codex', label: 'Codex CLI (codex)', short: 'Codex' },
  { id: 'opencode', label: 'OpenCode (opencode)', short: 'OpenCode' },
];
