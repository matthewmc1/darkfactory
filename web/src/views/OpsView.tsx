import {
  Activity,
  AlertTriangle,
  BatteryCharging,
  BatteryWarning,
  Bell,
  Bot,
  Check,
  CheckCircle2,
  Copy,
  HardDrive,
  KeyRound,
  Moon,
  Plug,
  RefreshCw,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Sun,
  Terminal,
  Zap,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { api } from '../api';
import { ALL_HARNESS_OPTIONS, HarnessBadge, KpiStrip, PageHeader } from '../components/ui';
import type { FactoryStatusResponse, HarnessLicenseStatus, OpsStatusResponse } from '../types';

interface OpsViewProps {
  ops: OpsStatusResponse | null;
  factory?: FactoryStatusResponse | null;
  readOnly: boolean;
  onRefresh: () => void;
}

export function OpsView({ ops, factory, readOnly, onRefresh }: OpsViewProps) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  // Editable channel / threshold form state synced from server config
  const [ntfyTopic, setNtfyTopic] = useState(ops?.config.ntfy_topic ?? '');
  const [slackWebhook, setSlackWebhook] = useState(ops?.config.slack_webhook_url ?? '');
  const [macosNotify, setMacosNotify] = useState(ops?.config.macos_notify_enabled ?? true);
  const [stallMin, setStallMin] = useState(ops?.config.stall_timeout_min ?? 15);
  const [batteryPct, setBatteryPct] = useState(ops?.config.battery_warn_pct ?? 30);
  const [autopilotMax, setAutopilotMax] = useState(ops?.config.autopilot_max_parallel ?? 2);

  useEffect(() => {
    if (!ops) return;
    setNtfyTopic(ops.config.ntfy_topic || '');
    setSlackWebhook(ops.config.slack_webhook_url || '');
    setMacosNotify(ops.config.macos_notify_enabled);
    setStallMin(ops.config.stall_timeout_min);
    setBatteryPct(ops.config.battery_warn_pct);
    setAutopilotMax(ops.config.autopilot_max_parallel);
  }, [ops]);

  const copyCmd = async (key: string, cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedKey(key);
      window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1800);
    } catch {
      setNotice(`Run in terminal: ${cmd}`);
    }
  };

  const runAction = async (key: string, fn: () => Promise<string | void>) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      const msg = await fn();
      if (msg) setNotice(msg);
      onRefresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Action failed');
    } finally {
      setBusy(null);
    }
  };

  if (!ops) {
    return (
      <div className="space-y-6">
        <PageHeader
          eyebrow="Factory Operations"
          title="Ops, Licenses & Monitoring"
          subtitle="Loading live host telemetry, anti-sleep shield, and licensed harness status..."
        />
      </div>
    );
  }

  const readyLicenses = ops.licenses.filter((l) => l.enabled && l.probe.installed && l.probe.authenticated).length;
  const connectedIntegrations = ops.integrations.filter((i) => i.connected).length;
  const awakeTone: 'emerald' | 'amber' | 'ember' = ops.keep_awake.active
    ? 'emerald'
    : ops.config.keep_awake_mode === 'off'
      ? 'ember'
      : 'amber';

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow="Factory Operations · Anti-Sleep · Subscription Licenses"
        title="Ops, Licenses & Monitoring"
        subtitle="Keep agents awake, enforce Claude Pro Max & AGY Google AI Ultra subscriptions (zero accidental API billing), and monitor host power, stalls, and integrations."
        actions={
          !readOnly && (
            <>
              <button
                type="button"
                disabled={busy === 'tick'}
                onClick={() =>
                  void runAction('tick', async () => {
                    const res = await api.triggerWatchdogTick();
                    const r = res.report;
                    if (!r) return 'Watchdog sync requested.';
                    return `Watchdog tick complete · active=${r.active_runs}, heartbeats=${r.heartbeats_sent}, nudges=${r.stalls_nudged.length}, autopilot=${r.autopilot_launched.length}`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:bg-[#f4f3ee] disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${busy === 'tick' ? 'animate-spin' : ''}`} />
                Run Watchdog Now
              </button>
              <button
                type="button"
                disabled={busy === 'alert'}
                onClick={() =>
                  void runAction('alert', async () => {
                    const res = await api.sendTestAlert();
                    const summary = Object.entries(res.channels)
                      .map(([k, v]) => `${k}: ${v}`)
                      .join(' · ');
                    return `Test alert dispatched (${summary})`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-2 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50"
              >
                <Bell className="h-3.5 w-3.5 text-[#d9481e]" />
                Send Test Alert
              </button>
            </>
          )
        }
      />

      {notice && (
        <div className="flex items-center justify-between rounded-xl border border-[#bbf7d0] bg-[#ecfdf5] px-4 py-2.5 text-xs text-[#0e6b44]">
          <span className="inline-flex items-center gap-2">
            <CheckCircle2 className="h-4 w-4 shrink-0" />
            {notice}
          </span>
          <button type="button" onClick={() => setNotice(null)} className="text-[11px] underline">
            Dismiss
          </button>
        </div>
      )}
      {error && (
        <div className="flex items-center justify-between rounded-xl border border-[#fecaca] bg-[#fef2f2] px-4 py-2.5 text-xs text-[#b91c1c]">
          <span className="inline-flex items-center gap-2">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            {error}
          </span>
          <button type="button" onClick={() => setError(null)} className="text-[11px] underline">
            Dismiss
          </button>
        </div>
      )}

      {/* Top KPI Strip */}
      <KpiStrip
        items={[
          {
            label: 'Factory Readiness',
            value: `${ops.readiness_score}/100`,
            caption: `${readyLicenses} licensed CLI(s) signed in · ${ops.ready_tasks} ready task(s)`,
            tone: ops.readiness_score >= 85 ? 'emerald' : ops.readiness_score >= 60 ? 'amber' : 'ember',
          },
          {
            label: 'Anti-Sleep Shield',
            value: ops.keep_awake.active ? 'Awake' : ops.config.keep_awake_mode === 'off' ? 'Off' : 'Standby',
            caption: ops.keep_awake.active
              ? `${ops.keep_awake.tool} PID ${ops.keep_awake.pid ?? ''} · ${ops.active_runs} active`
              : ops.keep_awake.reason,
            tone: awakeTone,
          },
          {
            label: 'Host Power & Disk',
            value:
              ops.host.battery_percent >= 0
                ? `${ops.host.on_battery ? 'Battery' : 'AC'} ${ops.host.battery_percent}%`
                : ops.host.power_source.toUpperCase(),
            caption: `${ops.host.disk_free_gb} GB free · ${ops.host.worktree_count} worktree(s)`,
            tone: ops.host.on_battery && ops.host.battery_percent <= ops.config.battery_warn_pct ? 'ember' : ops.host.disk_low ? 'amber' : 'default',
          },
          {
            label: 'Autopilot & Integrations',
            value: ops.config.autopilot_enabled ? `Live (${ops.config.autopilot_max_parallel}x)` : 'Manual',
            caption: `${connectedIntegrations}/${ops.integrations.length} integrations connected`,
            tone: ops.config.autopilot_enabled ? 'emerald' : 'default',
          },
        ]}
      />

      {/* Quick Setup Readiness Checklist (always surfaces exact 1-liner for anything incomplete) */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-[#111110]">Quick Setup & Factory Readiness</h2>
            <p className="text-xs text-[#57554e]">
              Green checks confirm unattended software factory readiness. Copy any remaining command once in your terminal.
            </p>
          </div>
          <span className="font-mono-code rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-xs font-semibold text-[#111110]">
            {ops.readiness_score}% Ready
          </span>
        </div>
        <div className="mt-4 divide-y divide-[#efede7]">
          {ops.readiness_items.map((item) => (
            <div key={item.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
              <div className="flex min-w-0 items-start gap-2.5">
                {item.ok ? (
                  <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-[#0e6b44]" />
                ) : (
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-[#d9481e]" />
                )}
                <div className="min-w-0">
                  <div className="text-xs font-semibold text-[#111110]">{item.label}</div>
                  <div className="text-xs text-[#57554e]">{item.detail}</div>
                </div>
              </div>
              {item.command && (
                <button
                  type="button"
                  onClick={() => void copyCmd(`ready-${item.id}`, item.command!)}
                  className="font-mono-code inline-flex max-w-full items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] text-[#111110] hover:border-[#111110]"
                  title="Copy command"
                >
                  <Terminal className="h-3 w-3 shrink-0 text-[#8a877f]" />
                  <span className="truncate">{item.command}</span>
                  {copiedKey === `ready-${item.id}` ? (
                    <Check className="h-3 w-3 shrink-0 text-[#0e6b44]" />
                  ) : (
                    <Copy className="h-3 w-3 shrink-0 text-[#8a877f]" />
                  )}
                </button>
              )}
            </div>
          ))}
        </div>
      </section>

      {/* Anti-Sleep Shield, Stall Watchdog & Factory Autopilot */}
      <section className="grid gap-4 lg:grid-cols-2">
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex items-start justify-between gap-3">
            <div>
              <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
                {ops.keep_awake.active ? <Sun className="h-3.5 w-3.5 text-[#0e6b44]" /> : <Moon className="h-3.5 w-3.5" />}
                Anti-Sleep Shield ({ops.keep_awake.tool})
              </div>
              <h2 className="mt-1 text-sm font-semibold text-[#111110]">Prevent Host & Agent Sleep</h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                Holds a self-expiring <code className="font-mono-code">{ops.keep_awake.tool || 'caffeinate'}</code> assertion so macOS/Linux never sleeps mid-task and stalls running sessions.
              </p>
            </div>
            <span
              className={`rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                ops.keep_awake.active
                  ? 'bg-[#ecfdf5] text-[#0e6b44] ring-1 ring-[#bbf7d0]'
                  : 'bg-[#f4f3ee] text-[#57554e] ring-1 ring-[#e5e3dc]'
              }`}
            >
              {ops.keep_awake.active ? `Active (PID ${ops.keep_awake.pid})` : 'Standby'}
            </span>
          </div>

          <div className="mt-4 grid grid-cols-3 gap-2">
            {(
              [
                { mode: 'auto', label: 'Auto (Active Runs)', desc: 'Awake whenever agents run' },
                { mode: 'always', label: 'Always Awake', desc: 'Never sleep between waves' },
                { mode: 'off', label: 'Off', desc: 'Allow OS sleep' },
              ] as const
            ).map((opt) => {
              const selected = ops.config.keep_awake_mode === opt.mode;
              return (
                <button
                  key={opt.mode}
                  type="button"
                  disabled={readOnly || busy === `awake-${opt.mode}`}
                  onClick={() =>
                    void runAction(`awake-${opt.mode}`, async () => {
                      await api.updateOpsConfig({ keep_awake_mode: opt.mode });
                      return `Keep-awake mode set to "${opt.mode}".`;
                    })
                  }
                  className={`rounded-lg border px-3 py-2 text-left transition ${
                    selected
                      ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                      : 'border-[#e5e3dc] bg-[#faf9f6] text-[#111110] hover:border-[#d4d1c7]'
                  }`}
                >
                  <div className="text-xs font-semibold">{opt.label}</div>
                  <div className={`mt-0.5 text-[10px] ${selected ? 'text-[#d4d1c7]' : 'text-[#8a877f]'}`}>
                    {opt.desc}
                  </div>
                </button>
              );
            })}
          </div>

          {/* Stall Detection & Auto-Recovery Settings */}
          <div className="mt-5 space-y-3 border-t border-[#efede7] pt-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-semibold text-[#111110]">Sleeping Agent Stall Guard</span>
              <div className="flex items-center gap-2 text-xs">
                <label htmlFor="stall-timeout" className="text-[#57554e]">
                  Stall threshold:
                </label>
                <select
                  id="stall-timeout"
                  disabled={readOnly}
                  value={stallMin}
                  onChange={(e) => {
                    const val = Number(e.target.value);
                    setStallMin(val);
                    void runAction('stall-min', async () => {
                      await api.updateOpsConfig({ stall_timeout_min: val });
                      return `Stall threshold updated to ${val} minutes.`;
                    });
                  }}
                  className="rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-xs text-[#111110]"
                >
                  <option value={5}>5 min</option>
                  <option value={10}>10 min</option>
                  <option value={15}>15 min</option>
                  <option value={30}>30 min</option>
                  <option value={45}>45 min</option>
                </select>
              </div>
            </div>

            <div className="grid gap-2 sm:grid-cols-3">
              {[
                {
                  key: 'auto_nudge_on_stall' as const,
                  label: 'Wake Nudge on Stall',
                  active: ops.config.auto_nudge_on_stall,
                },
                {
                  key: 'auto_failover_on_quota' as const,
                  label: 'Quota Failover (Claude↔AGY)',
                  active: ops.config.auto_failover_on_quota,
                },
                {
                  key: 'auto_failover_on_stall' as const,
                  label: 'Failover After Stall',
                  active: ops.config.auto_failover_on_stall,
                },
              ].map((tog) => (
                <button
                  key={tog.key}
                  type="button"
                  disabled={readOnly || busy === tog.key}
                  onClick={() =>
                    void runAction(tog.key, async () => {
                      await api.updateOpsConfig({ [tog.key]: !tog.active });
                      return `${tog.label}: ${!tog.active ? 'Enabled' : 'Disabled'}.`;
                    })
                  }
                  className={`flex items-center justify-between rounded-lg border px-2.5 py-2 text-left text-[11px] font-medium transition ${
                    tog.active
                      ? 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]'
                      : 'border-[#e5e3dc] bg-[#faf9f6] text-[#57554e]'
                  }`}
                >
                  <span>{tog.label}</span>
                  <span className="font-mono-code text-[10px] uppercase">{tog.active ? 'ON' : 'OFF'}</span>
                </button>
              ))}
            </div>
          </div>
        </div>

        {/* Factory Autopilot & Host Power Card */}
        <div className="flex flex-col justify-between rounded-xl border border-[#e5e3dc] bg-white p-5">
          <div>
            <div className="flex items-start justify-between gap-3">
              <div>
                <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
                  <Bot className="h-3.5 w-3.5 text-[#d9481e]" />
                  Unattended Automation
                </div>
                <h2 className="mt-1 text-sm font-semibold text-[#111110]">Factory Autopilot</h2>
                <p className="mt-0.5 text-xs text-[#57554e]">
                  Continuously claims conflict-free ready tasks (disjoint <code className="font-mono-code">scope_paths</code>), launches isolated worktrees on verified licensed harnesses, and keeps your host awake.
                </p>
              </div>
              <button
                type="button"
                disabled={readOnly || busy === 'autopilot'}
                onClick={() =>
                  void runAction('autopilot', async () => {
                    const next = !ops.config.autopilot_enabled;
                    await api.updateOpsConfig({ autopilot_enabled: next });
                    return next
                      ? 'Factory Autopilot ENABLED — ready tasks will dispatch on verified licensed CLIs.'
                      : 'Factory Autopilot paused (active runs continue unaffected).';
                  })
                }
                className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-semibold transition ${
                  ops.config.autopilot_enabled
                    ? 'bg-[#0e6b44] text-white hover:bg-[#0b5637]'
                    : 'bg-[#111110] text-[#faf9f6] hover:bg-[#2a2a28]'
                }`}
              >
                <Zap className="h-3.5 w-3.5" />
                {ops.config.autopilot_enabled ? 'Autopilot Live' : 'Enable Autopilot'}
              </button>
            </div>

            <div className="mt-4 grid grid-cols-2 gap-3">
              <div className="rounded-lg border border-[#efede7] bg-[#faf9f6] p-3">
                <label htmlFor="autopilot-parallel" className="text-[11px] font-medium text-[#57554e]">
                  Max Parallel Autopilot Agents
                </label>
                <div className="mt-1.5 flex items-center gap-2">
                  <select
                    id="autopilot-parallel"
                    disabled={readOnly}
                    value={autopilotMax}
                    onChange={(e) => {
                      const val = Number(e.target.value);
                      setAutopilotMax(val);
                      void runAction('autopilot-max', async () => {
                        await api.updateOpsConfig({ autopilot_max_parallel: val });
                        return `Autopilot concurrency set to ${val} parallel agent(s).`;
                      });
                    }}
                    className="rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-xs font-medium text-[#111110]"
                  >
                    {[1, 2, 3, 4, 6].map((n) => (
                      <option key={n} value={n}>
                        {n} concurrent worktree{n > 1 ? 's' : ''}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div className="rounded-lg border border-[#efede7] bg-[#faf9f6] p-3">
                <label htmlFor="battery-warn" className="text-[11px] font-medium text-[#57554e]">
                  Low-Battery Alert Threshold
                </label>
                <div className="mt-1.5 flex items-center gap-2">
                  <select
                    id="battery-warn"
                    disabled={readOnly}
                    value={batteryPct}
                    onChange={(e) => {
                      const val = Number(e.target.value);
                      setBatteryPct(val);
                      void runAction('battery-warn', async () => {
                        await api.updateOpsConfig({ battery_warn_pct: val });
                        return `Low-battery alert threshold set to ${val}%.`;
                      });
                    }}
                    className="rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-xs font-medium text-[#111110]"
                  >
                    {[15, 20, 30, 40, 50].map((p) => (
                      <option key={p} value={p}>
                        Alert below {p}%
                      </option>
                    ))}
                  </select>
                </div>
              </div>
            </div>
          </div>

          <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[#efede7] pt-3 text-[11px] text-[#57554e]">
            <span className="inline-flex items-center gap-1.5">
              {ops.host.on_battery ? (
                <BatteryWarning className="h-3.5 w-3.5 text-[#d9481e]" />
              ) : (
                <BatteryCharging className="h-3.5 w-3.5 text-[#0e6b44]" />
              )}
              {ops.host.hostname} ({ops.host.os}/{ops.host.arch}) · {ops.host.on_battery ? 'Battery' : 'AC Power'}
              {ops.host.battery_percent >= 0 ? ` ${ops.host.battery_percent}%` : ''}
            </span>
            <span className="inline-flex items-center gap-1.5 font-mono-code">
              <HardDrive className="h-3.5 w-3.5 text-[#8a877f]" />
              {ops.host.disk_free_gb} GB free
            </span>
          </div>
        </div>
      </section>

      {/* Licensed Agent Harnesses (Claude Pro Max, Antigravity Google AI Ultra, Pi, Codex, OpenCode) */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
              <KeyRound className="h-3.5 w-3.5 text-[#111110]" />
              Subscription License Guard
            </div>
            <h2 className="mt-1 text-sm font-semibold text-[#111110]">
              Agent Licenses & Auth Mode (Claude Pro Max · AGY Google AI Ultra)
            </h2>
            <p className="mt-0.5 text-xs text-[#57554e]">
              In <strong className="font-semibold text-[#111110]">Subscription OAuth</strong> mode, darkfactory actively strips{' '}
              <code className="font-mono-code">ANTHROPIC_API_KEY</code> and{' '}
              <code className="font-mono-code">GEMINI_API_KEY</code> inside every spawned worktree so agents run strictly on your existing tool licenses with zero surprise API spend.
            </p>
          </div>
        </div>

        <div className="mt-4 grid gap-3 lg:grid-cols-2">
          {ops.licenses.map((lic) => (
            <LicenseCard
              key={lic.runner_id}
              lic={lic}
              readOnly={readOnly}
              busy={busy}
              copiedKey={copiedKey}
              onCopy={copyCmd}
              onVerify={() =>
                void runAction(`verify-${lic.runner_id}`, async () => {
                  const res = await api.verifyHarnessLicense(lic.runner_id);
                  return `${res.display_name}: ${res.probe.status} — ${res.probe.status_detail}`;
                })
              }
              onUpdate={(patch, msg) =>
                void runAction(`upd-${lic.runner_id}`, async () => {
                  await api.updateHarnessLicense(lic.runner_id, patch);
                  return msg;
                })
              }
            />
          ))}
        </div>
      </section>

      {/* Integrations & Alert Channels */}
      <section className="grid gap-4 lg:grid-cols-2">
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex items-center justify-between gap-2">
            <div>
              <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
                <Plug className="h-3.5 w-3.5" />
                Connected Platform Integrations
              </div>
              <h2 className="mt-1 text-sm font-semibold text-[#111110]">GitHub, Tailscale, Isolation & VCS</h2>
            </div>
            {!readOnly && (
              <button
                type="button"
                disabled={busy === 'gh-sync'}
                onClick={() =>
                  void runAction('gh-sync', async () => {
                    const res = await api.syncAllGitHub();
                    return `Synced ${res.total_synced} open GitHub issues across ${res.results.length} repo(s).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#efede7]"
              >
                <RefreshCw className={`h-3 w-3 ${busy === 'gh-sync' ? 'animate-spin' : ''}`} />
                Sync All GitHub
              </button>
            )}
          </div>

          <div className="mt-4 divide-y divide-[#efede7]">
            {ops.integrations.map((ig) => (
              <div key={ig.id} className="py-3 first:pt-0 last:pb-0">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span
                      className={`h-2 w-2 rounded-full ${
                        ig.connected ? 'bg-[#10b981]' : ig.installed ? 'bg-[#f59e0b]' : 'bg-[#d4d1c7]'
                      }`}
                    />
                    <span className="text-xs font-semibold text-[#111110]">{ig.name}</span>
                    {ig.identity && (
                      <span className="font-mono-code rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                        {ig.identity}
                      </span>
                    )}
                  </div>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                      ig.connected
                        ? 'bg-[#ecfdf5] text-[#0e6b44]'
                        : ig.installed
                          ? 'bg-[#fffbeb] text-[#9a4d09]'
                          : 'bg-[#f4f3ee] text-[#8a877f]'
                    }`}
                  >
                    {ig.connected ? 'Connected' : ig.installed ? 'Setup Needed' : 'Not Installed'}
                  </span>
                </div>
                <p className="mt-1 text-xs text-[#57554e]">{ig.status_detail}</p>
                {ig.setup_command && !ig.connected && (
                  <button
                    type="button"
                    onClick={() => void copyCmd(`ig-${ig.id}`, ig.setup_command!)}
                    className="font-mono-code mt-2 inline-flex max-w-full items-center gap-1.5 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-1 text-[11px] text-[#111110] hover:border-[#111110]"
                  >
                    <Terminal className="h-3 w-3 shrink-0 text-[#8a877f]" />
                    <span className="truncate">{ig.setup_command}</span>
                    {copiedKey === `ig-${ig.id}` ? (
                      <Check className="h-3 w-3 text-[#0e6b44]" />
                    ) : (
                      <Copy className="h-3 w-3 text-[#8a877f]" />
                    )}
                  </button>
                )}
              </div>
            ))}
          </div>
        </div>

        {/* Phone & Desktop Alert Channels */}
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-5">
          <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
            <Bell className="h-3.5 w-3.5 text-[#d9481e]" />
            Remote & Phone Monitoring Alerts
          </div>
          <h2 className="mt-1 text-sm font-semibold text-[#111110]">Redacted Alert Channels</h2>
          <p className="mt-0.5 text-xs text-[#57554e]">
            Alerts never leak code diffs, file paths, or secrets — only sanitized status + Tailscale deep-link for stalls, low battery, failovers, and Tier 2 gates.
          </p>

          <form
            className="mt-4 space-y-3"
            onSubmit={(e) => {
              e.preventDefault();
              void runAction('save-alerts', async () => {
                await api.updateOpsConfig({
                  ntfy_topic: ntfyTopic,
                  slack_webhook_url: slackWebhook,
                  macos_notify_enabled: macosNotify,
                });
                return 'Alert channels saved.';
              });
            }}
          >
            <div>
              <label htmlFor="ntfy-topic" className="block text-[11px] font-semibold text-[#111110]">
                ntfy.sh Topic (instant iOS / Android push — zero server setup)
              </label>
              <input
                id="ntfy-topic"
                type="text"
                disabled={readOnly}
                value={ntfyTopic}
                onChange={(e) => setNtfyTopic(e.target.value)}
                placeholder="e.g. exotherm-darkfactory-private-9f2a"
                className="font-mono-code mt-1 w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-1.5 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
              />
            </div>

            <div>
              <label htmlFor="slack-webhook" className="block text-[11px] font-semibold text-[#111110]">
                Slack / Discord Incoming Webhook URL (optional)
              </label>
              <input
                id="slack-webhook"
                type="url"
                disabled={readOnly}
                value={slackWebhook}
                onChange={(e) => setSlackWebhook(e.target.value)}
                placeholder="https://hooks.slack.com/services/..."
                className="font-mono-code mt-1 w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-1.5 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
              />
            </div>

            <label className="flex items-center gap-2 text-xs text-[#111110]">
              <input
                type="checkbox"
                disabled={readOnly}
                checked={macosNotify}
                onChange={(e) => setMacosNotify(e.target.checked)}
                className="h-3.5 w-3.5 rounded border-[#d4d1c7]"
              />
              Native macOS Notification Center banners (Glass chime on stalls & approvals)
            </label>

            {!readOnly && (
              <div className="flex flex-wrap items-center gap-2 pt-1">
                <button
                  type="submit"
                  disabled={busy === 'save-alerts'}
                  className="rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28]"
                >
                  Save Alert Channels
                </button>
                <button
                  type="button"
                  disabled={busy === 'alert'}
                  onClick={() =>
                    void runAction('alert', async () => {
                      const res = await api.sendTestAlert();
                      const summary = Object.entries(res.channels)
                        .map(([k, v]) => `${k}: ${v}`)
                        .join(' · ');
                      return `Test alert sent (${summary})`;
                    })
                  }
                  className="rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#faf9f6]"
                >
                  Test Now
                </button>
              </div>
            )}
          </form>
        </div>
      </section>

      {/* Live Watchdog & Operational Telemetry Timeline */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-[#8a877f]">
              <Activity className="h-3.5 w-3.5" />
              Watchdog Telemetry Feed
            </div>
            <h2 className="mt-1 text-sm font-semibold text-[#111110]">Recent Keep-Awake, Stall & License Events</h2>
          </div>
          {ops.watchdog && (
            <span className="font-mono-code text-[11px] text-[#8a877f]">
              Last tick: {new Date(ops.watchdog.tick_at).toLocaleTimeString()} · {ops.watchdog.heartbeats_sent} heartbeat(s)
            </span>
          )}
        </div>

        {ops.events.length === 0 ? (
          <p className="mt-3 text-xs text-[#8a877f]">
            No watchdog events logged yet. Click &ldquo;Run Watchdog Now&rdquo; or toggle Keep-Awake to test live recording.
          </p>
        ) : (
          <div className="mt-3 max-h-72 divide-y divide-[#efede7] overflow-y-auto">
            {ops.events.map((ev) => (
              <div key={ev.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className={`font-mono-code rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase ${
                      ev.severity === 'critical'
                        ? 'bg-[#fef2f2] text-[#b91c1c]'
                        : ev.severity === 'warn'
                          ? 'bg-[#fffbeb] text-[#9a4d09]'
                          : 'bg-[#f4f3ee] text-[#57554e]'
                    }`}
                  >
                    {ev.kind}
                  </span>
                  <span className="truncate text-[#111110]">{ev.summary}</span>
                </div>
                <span className="font-mono-code shrink-0 text-[10px] text-[#8a877f]">
                  {new Date(ev.created_at).toLocaleTimeString()}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>
      {/* Autonomous Loop Policy, GitHub Project v2 & Mac Worker Setup */}
      {factory && (
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-sm font-semibold text-[#111110]">Autonomous GitHub Loop & Worker Setup</h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                Low-risk PRs auto-merge after cross-harness adversarial review + green CI; medium/high-risk PRs always escalate to Decisions.
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                disabled={readOnly || busy !== null}
                onClick={async () => {
                  setBusy('loop-toggle');
                  try {
                    await api.updateFactoryConfig({ enabled: !factory.config.enabled });
                    setNotice(`Continuous loop ${!factory.config.enabled ? 'ENABLED' : 'PAUSED'}.`);
                    onRefresh();
                  } finally {
                    setBusy(null);
                  }
                }}
                className={`rounded-full border px-3 py-1 text-xs font-semibold ${
                  factory.config.enabled
                    ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
                    : 'border-[#e5e3dc] bg-[#f4f3ee] text-[#57554e]'
                }`}
              >
                {factory.config.enabled ? `Loop ON (${factory.config.poll_interval_sec}s)` : 'Loop Paused'}
              </button>
              <button
                type="button"
                disabled={readOnly || busy !== null}
                onClick={async () => {
                  setBusy('am-toggle');
                  try {
                    await api.updateFactoryConfig({ auto_merge_enabled: !factory.config.auto_merge_enabled });
                    setNotice(`Low-risk auto-merge ${!factory.config.auto_merge_enabled ? 'ENABLED' : 'PAUSED (dry-run)'}.`);
                    onRefresh();
                  } finally {
                    setBusy(null);
                  }
                }}
                className={`rounded-full border px-3 py-1 text-xs font-semibold ${
                  factory.config.auto_merge_enabled
                    ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
                    : 'border-[#f4d7aa] bg-[#fef4e5] text-[#9a5504]'
                }`}
              >
                {factory.config.auto_merge_enabled
                  ? `Auto-Merge ON (cap ${factory.config.daily_auto_merge_cap}/day)`
                  : 'Auto-Merge Dry-Run'}
              </button>
            </div>
          </div>

          <div className="mt-4 grid gap-2 sm:grid-cols-2">
            {[
              { key: 'orca-install', label: 'Install Orca Desktop + Mobile Companion', cmd: 'brew install --cask stablyai/orca/orca' },
              { key: 'lan-hub', label: 'Run Hub on Local Network (Phone + LAN)', cmd: './bin/df dev --lan' },
              { key: 'worker-run', label: 'Run Autonomous Mac Worker', cmd: './bin/df worker --hub http://127.0.0.1:8443 --max-slots 2' },
              { key: 'worker-launchd', label: 'Install 24/7 Mac LaunchAgent', cmd: './bin/df worker install-launchd --hub http://127.0.0.1:8443 --max-slots 3' },
            ].map((item) => (
              <div key={item.key} className="flex items-center justify-between gap-2 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2 text-xs">
                <div className="min-w-0 flex-1">
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">{item.label}</div>
                  <code className="block truncate font-mono-code text-[11px] text-[#111110]">{item.cmd}</code>
                </div>
                <button
                  type="button"
                  onClick={() => void copyCmd(item.key, item.cmd)}
                  className="shrink-0 rounded border border-[#e5e3dc] bg-white px-2 py-1 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                >
                  {copiedKey === item.key ? 'Copied' : 'Copy'}
                </button>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

function LicenseCard({
  lic,
  readOnly,
  busy,
  copiedKey,
  onCopy,
  onVerify,
  onUpdate,
}: {
  lic: HarnessLicenseStatus;
  readOnly: boolean;
  busy: string | null;
  copiedKey: string | null;
  onCopy: (key: string, cmd: string) => void;
  onVerify: () => void;
  onUpdate: (
    patch: Partial<{
      license_mode: string;
      model_override: string;
      enabled: boolean;
      strip_api_keys: boolean;
      auto_failover_target: string;
    }>,
    msg: string,
  ) => void;
}) {
  const [modelDraft, setModelDraft] = useState(lic.model_override);

  useEffect(() => {
    setModelDraft(lic.model_override);
  }, [lic.model_override]);

  const st = lic.probe.status;
  const badge =
    st === 'ready'
      ? { label: 'Ready & Licensed', cls: 'bg-[#ecfdf5] text-[#0e6b44] ring-1 ring-[#bbf7d0]' }
      : st === 'needs_login'
        ? { label: 'Installed · Login Needed', cls: 'bg-[#fffbeb] text-[#9a4d09] ring-1 ring-[#fde68a]' }
        : st === 'cli_missing_desktop_ready'
          ? { label: 'Desktop Signed In · Install CLI', cls: 'bg-[#eff6ff] text-[#1d4ed8] ring-1 ring-[#bfdbfe]' }
          : { label: 'CLI Not Installed', cls: 'bg-[#f4f3ee] text-[#57554e] ring-1 ring-[#e5e3dc]' };

  const isSub = lic.license_mode === 'subscription_oauth';

  return (
    <div className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <HarnessBadge harness={lic.runner_id} />
            <span className="text-xs font-semibold text-[#111110]">{lic.display_name}</span>
          </div>
          <div className="text-[11px] text-[#57554e]">
            {lic.plan_label}
            {lic.probe.version ? ` · ${lic.probe.version}` : ''}
          </div>
        </div>
        <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${badge.cls}`}>{badge.label}</span>
      </div>

      <p className="mt-2.5 text-xs leading-relaxed text-[#57554e]">{lic.probe.status_detail}</p>

      {lic.probe.binary_path && (
        <div className="font-mono-code mt-2 truncate text-[10px] text-[#8a877f]">
          Binary: {lic.probe.binary_path}
        </div>
      )}

      {lic.probe.conflicting_api_key_envs.length > 0 && (
        <div className="mt-2 inline-flex items-center gap-1.5 rounded-md border border-[#fde68a] bg-[#fffbeb] px-2 py-1 text-[10px] text-[#9a4d09]">
          <ShieldAlert className="h-3 w-3 shrink-0" />
          Host env has {lic.probe.conflicting_api_key_envs.join(', ')} —{' '}
          {lic.strip_api_keys ? 'scrubbed automatically for subscription billing.' : 'API key passthrough active!'}
        </div>
      )}

      {/* License Controls */}
      <div className="mt-3 grid gap-2 sm:grid-cols-2">
        <div>
          <span className="block text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
            Billing / License Mode
          </span>
          <div className="mt-1 flex gap-1">
            <button
              type="button"
              disabled={readOnly || busy === `upd-${lic.runner_id}`}
              onClick={() =>
                onUpdate(
                  { license_mode: 'subscription_oauth', strip_api_keys: true },
                  `${lic.display_name} locked to Subscription OAuth (API keys scrubbed).`,
                )
              }
              className={`flex-1 rounded-md border px-2 py-1 text-[11px] font-medium ${
                isSub
                  ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                  : 'border-[#d4d1c7] bg-white text-[#57554e]'
              }`}
            >
              Subscription
            </button>
            <button
              type="button"
              disabled={readOnly || busy === `upd-${lic.runner_id}`}
              onClick={() =>
                onUpdate(
                  { license_mode: 'api_key', strip_api_keys: false },
                  `${lic.display_name} switched to API Key mode.`,
                )
              }
              className={`flex-1 rounded-md border px-2 py-1 text-[11px] font-medium ${
                !isSub
                  ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                  : 'border-[#d4d1c7] bg-white text-[#57554e]'
              }`}
            >
              API Key
            </button>
          </div>
        </div>

        <div>
          <label
            htmlFor={`failover-${lic.runner_id}`}
            className="block text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]"
          >
            Auto-Failover Target
          </label>
          <select
            id={`failover-${lic.runner_id}`}
            disabled={readOnly}
            value={lic.auto_failover_target}
            onChange={(e) =>
              onUpdate(
                { auto_failover_target: e.target.value },
                `${lic.display_name} failover target set to ${e.target.value || 'none'}.`,
              )
            }
            className="mt-1 w-full rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[11px] text-[#111110]"
          >
            <option value="">None</option>
            {ALL_HARNESS_OPTIONS.filter((o) => o.id !== lic.runner_id).map((o) => (
              <option key={o.id} value={o.id}>
                {o.short}
              </option>
            ))}
          </select>
        </div>
      </div>

      {/* Model Alias + Protection Indicator */}
      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5">
          <input
            type="text"
            aria-label={`Model alias for ${lic.display_name}`}
            disabled={readOnly}
            value={modelDraft}
            onChange={(e) => setModelDraft(e.target.value)}
            onBlur={() => {
              if (modelDraft !== lic.model_override) {
                onUpdate({ model_override: modelDraft }, `${lic.display_name} model alias set to "${modelDraft || 'default'}".`);
              }
            }}
            placeholder="default model alias"
            className="font-mono-code w-36 rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[11px] text-[#111110]"
          />
          {lic.strip_api_keys && (
            <span className="inline-flex items-center gap-1 rounded-md border border-[#bbf7d0] bg-[#ecfdf5] px-2 py-0.5 text-[10px] font-medium text-[#0e6b44]">
              <Shield className="h-3 w-3" />
              API keys stripped
            </span>
          )}
        </div>

        <button
          type="button"
          disabled={busy === `verify-${lic.runner_id}`}
          onClick={onVerify}
          className="inline-flex items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:bg-[#f4f3ee]"
        >
          <Sparkles className="h-3 w-3 text-[#d9481e]" />
          Re-Verify Auth
        </button>
      </div>

      {/* Actionable Install / Login Command Pill when needed */}
      {(st === 'needs_login' || st === 'not_installed' || st === 'cli_missing_desktop_ready') && (
        <div className="mt-3 flex flex-wrap gap-1.5 border-t border-[#efede7] pt-2.5">
          {(st === 'not_installed' || st === 'cli_missing_desktop_ready') && lic.probe.install_command && (
            <button
              type="button"
              onClick={() => onCopy(`inst-${lic.runner_id}`, lic.probe.install_command!)}
              className="font-mono-code inline-flex max-w-full items-center gap-1.5 rounded-md border border-[#111110] bg-white px-2 py-1 text-[10px] text-[#111110]"
            >
              <Terminal className="h-3 w-3 shrink-0" />
              <span className="truncate">{lic.probe.install_command}</span>
              {copiedKey === `inst-${lic.runner_id}` ? (
                <Check className="h-3 w-3 text-[#0e6b44]" />
              ) : (
                <Copy className="h-3 w-3 text-[#8a877f]" />
              )}
            </button>
          )}
          {lic.probe.login_command && (
            <button
              type="button"
              onClick={() => onCopy(`login-${lic.runner_id}`, lic.probe.login_command!)}
              className="font-mono-code inline-flex items-center gap-1.5 rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[10px] text-[#111110] hover:border-[#111110]"
            >
              <ShieldCheck className="h-3 w-3 shrink-0 text-[#0e6b44]" />
              <span>{lic.probe.login_command}</span>
              {copiedKey === `login-${lic.runner_id}` ? (
                <Check className="h-3 w-3 text-[#0e6b44]" />
              ) : (
                <Copy className="h-3 w-3 text-[#8a877f]" />
              )}
            </button>
          )}
          {lic.probe.headless_login_command && (
            <button
              type="button"
              onClick={() => onCopy(`hlogin-${lic.runner_id}`, lic.probe.headless_login_command!)}
              className="font-mono-code inline-flex items-center gap-1.5 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-1 text-[10px] text-[#57554e] hover:border-[#111110]"
              title="Headless / Remote SSH subscription token setup"
            >
              <span>SSH: {lic.probe.headless_login_command}</span>
              {copiedKey === `hlogin-${lic.runner_id}` ? (
                <Check className="h-3 w-3 text-[#0e6b44]" />
              ) : (
                <Copy className="h-3 w-3 text-[#8a877f]" />
              )}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
