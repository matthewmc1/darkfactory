import {
  AlertTriangle,
  BatteryCharging,
  BatteryWarning,
  Bell,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Copy,
  HardDrive,
  KeyRound,
  Moon,
  Plug,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Sun,
  Terminal,
  Zap,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import { api } from '../api';
import { HarnessBadge } from '../components/ui';
import type { FactoryStatusResponse, HarnessLicenseStatus, OpsStatusResponse } from '../types';

interface Props {
  ops: OpsStatusResponse | null;
  factory: FactoryStatusResponse | null;
  readOnly: boolean;
  onRefresh: () => void;
}

type SettingsTab = 'loop' | 'licenses' | 'integrations' | 'host';

export function SettingsView({ ops, factory, readOnly, onRefresh }: Props) {
  const [subTab, setSubTab] = useState<SettingsTab>('loop');
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [showMoreRunners, setShowMoreRunners] = useState(false);
  const [showPassingChecks, setShowPassingChecks] = useState(false);

  const [ntfyTopic, setNtfyTopic] = useState(ops?.config.ntfy_topic ?? '');
  const [slackWebhook, setSlackWebhook] = useState(ops?.config.slack_webhook_url ?? '');
  const [macosNotify, setMacosNotify] = useState(ops?.config.macos_notify_enabled ?? true);

  useEffect(() => {
    if (!ops) return;
    setNtfyTopic(ops.config.ntfy_topic || '');
    setSlackWebhook(ops.config.slack_webhook_url || '');
    setMacosNotify(ops.config.macos_notify_enabled);
  }, [ops]);

  const copyCmd = async (key: string, cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedKey(key);
      window.setTimeout(() => setCopiedKey((c) => (c === key ? null : c)), 1800);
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
      <div className="mx-auto max-w-5xl py-10 text-xs text-[#57554e]">
        Loading fleet configuration, AI licenses, and host health…
      </div>
    );
  }

  const primaryLicenses = ops.licenses.filter(
    (l) => l.runner_id === 'claude-max' || l.runner_id === 'gemini-ultra',
  );
  const extraLicenses = ops.licenses.filter(
    (l) => l.runner_id !== 'claude-max' && l.runner_id !== 'gemini-ultra',
  );
  const failingChecks = ops.readiness_items.filter((i) => !i.ok);
  const passingChecks = ops.readiness_items.filter((i) => i.ok);

  const renderLicenseCard = (lic: HarnessLicenseStatus) => {
    const ready = lic.probe.installed && lic.probe.authenticated;
    return (
      <div key={lic.runner_id} className="rounded-2xl border border-[#e5e3dc] bg-white p-4">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <HarnessBadge harness={lic.runner_id} />
              <span className="text-sm font-semibold text-[#111110]">{lic.display_name}</span>
            </div>
            <p className="mt-1 text-xs text-[#57554e]">{lic.probe.status_detail}</p>
          </div>
          <span
            className={`shrink-0 whitespace-nowrap rounded-full px-2.5 py-0.5 text-[10px] font-semibold ${
              ready
                ? 'bg-[#e7f4ee] text-[#0e6b44]'
                : lic.probe.installed
                  ? 'bg-[#fef4e5] text-[#9a5504]'
                  : 'bg-[#f4f3ee] text-[#57554e]'
            }`}
          >
            {ready ? 'Signed In' : lic.probe.installed ? 'Sign-In Needed' : 'Not Installed'}
          </span>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-[#efede7] pt-3">
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={readOnly || busy !== null}
              onClick={() =>
                void runAction(`strip-${lic.runner_id}`, async () => {
                  await api.updateHarnessLicense(lic.runner_id, { strip_api_keys: !lic.strip_api_keys });
                  return `${lic.display_name}: subscription API-key scrubbing ${!lic.strip_api_keys ? 'enabled' : 'disabled'}.`;
                })
              }
              className={`inline-flex whitespace-nowrap items-center gap-1 rounded-lg border px-2.5 py-1 text-[11px] font-medium ${
                lic.strip_api_keys
                  ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
                  : 'border-[#f4d7aa] bg-[#fef4e5] text-[#9a5504]'
              }`}
            >
              <ShieldCheck className="h-3 w-3" />
              {lic.strip_api_keys ? 'Subscription Protected' : 'Enable Cost Guard'}
            </button>

            <button
              type="button"
              disabled={readOnly || busy !== null}
              onClick={() =>
                void runAction(`en-${lic.runner_id}`, async () => {
                  await api.updateHarnessLicense(lic.runner_id, { enabled: !lic.enabled });
                  return `${lic.display_name} ${!lic.enabled ? 'enabled' : 'paused'}.`;
                })
              }
              className="whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
            >
              {lic.enabled ? 'Enabled' : 'Disabled'}
            </button>
          </div>

          <button
            type="button"
            disabled={readOnly || busy !== null}
            onClick={() =>
              void runAction(`ver-${lic.runner_id}`, async () => {
                const r = await api.verifyHarnessLicense(lic.runner_id);
                return `${r.display_name}: ${r.probe.status_detail}`;
              })
            }
            className="inline-flex whitespace-nowrap items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
          >
            <RefreshCw className="h-3 w-3" />
            Verify
          </button>
        </div>

        {!ready && (lic.probe.login_command || lic.probe.install_command) && (
          <button
            type="button"
            onClick={() =>
              void copyCmd(`lic-${lic.runner_id}`, (lic.probe.installed ? lic.probe.login_command : lic.probe.install_command) || '')
            }
            className="font-mono-code mt-2.5 inline-flex max-w-full items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] text-[#111110] hover:border-[#111110]"
          >
            <Terminal className="h-3 w-3 shrink-0 text-[#8a877f]" />
            <span className="truncate">{lic.probe.installed ? lic.probe.login_command : lic.probe.install_command}</span>
            {copiedKey === `lic-${lic.runner_id}` ? (
              <Check className="h-3 w-3 shrink-0 text-[#0e6b44]" />
            ) : (
              <Copy className="h-3 w-3 shrink-0 text-[#8a877f]" />
            )}
          </button>
        )}
      </div>
    );
  };

  return (
    <div className="mx-auto max-w-5xl space-y-5 pb-16">
      {/* Calm Engine Room Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-4">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Engine Room · Fleet Configuration
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-[-0.02em] text-[#111110]">Settings</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Configure autonomous loop policies, subscription AI licenses, platform integrations, and host sleep protection.
          </p>
        </div>
        <span
          className={`whitespace-nowrap rounded-full border px-3 py-1 text-xs font-semibold ${
            ops.readiness_score >= 85
              ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
              : 'border-[#f4d7aa] bg-[#fef4e5] text-[#9a5504]'
          }`}
        >
          Readiness {ops.readiness_score}%
        </span>
      </div>

      {/* 4 Crisp Settings Sub-Tabs */}
      <div className="no-scrollbar flex gap-1 overflow-x-auto rounded-xl border border-[#e5e3dc] bg-[#f4f3ee] p-1">
        {(
          [
            ['loop', 'Autopilot & Loop', Sparkles],
            ['licenses', 'AI Licenses', KeyRound],
            ['integrations', 'Integrations', Plug],
            ['host', 'Host & Alerts', Sun],
          ] as const
        ).map(([key, label, Icon]) => {
          const active = subTab === key;
          return (
            <button
              key={key}
              type="button"
              onClick={() => setSubTab(key)}
              className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg px-3 py-1.5 text-xs font-medium transition ${
                active
                  ? 'bg-white text-[#111110] shadow-[0_1px_2px_rgba(17,17,16,0.06)]'
                  : 'text-[#57554e] hover:text-[#111110]'
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              {label}
            </button>
          );
        })}
      </div>

      {notice && (
        <div className="flex items-center justify-between gap-2 rounded-xl border border-[#b7e2cd] bg-[#e7f4ee] px-4 py-2.5 text-xs text-[#0e6b44]">
          <span>{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="underline">
            Dismiss
          </button>
        </div>
      )}
      {error && (
        <div className="flex items-center justify-between gap-2 rounded-xl border border-[#f6c5c2] bg-[#fdeceb] px-4 py-2.5 text-xs text-[#b42318]">
          <span>{error}</span>
          <button type="button" onClick={() => setError(null)} className="underline">
            Dismiss
          </button>
        </div>
      )}

      {/* TAB 1: AUTOPILOT & LOOP */}
      {subTab === 'loop' && (
        <div className="space-y-4">
          <div className="grid gap-4 md:grid-cols-2">
            <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <h2 className="text-sm font-semibold text-[#111110]">Factory Autopilot</h2>
                  <p className="mt-0.5 text-xs text-[#57554e]">
                    Continuously claims conflict-free ready tasks across isolated worktrees on verified licenses.
                  </p>
                </div>
                <button
                  type="button"
                  disabled={readOnly || busy !== null}
                  onClick={() =>
                    void runAction('autopilot', async () => {
                      const next = !ops.config.autopilot_enabled;
                      await api.updateOpsConfig({ autopilot_enabled: next });
                      return next ? 'Factory Autopilot enabled.' : 'Factory Autopilot paused.';
                    })
                  }
                  className={`inline-flex shrink-0 whitespace-nowrap items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-semibold ${
                    ops.config.autopilot_enabled ? 'bg-[#0e6b44] text-white' : 'bg-[#111110] text-white'
                  }`}
                >
                  <Zap className="h-3.5 w-3.5" />
                  {ops.config.autopilot_enabled ? 'Live' : 'Enable'}
                </button>
              </div>
              <div className="mt-4 flex items-center justify-between rounded-xl bg-[#faf9f6] px-3 py-2.5 text-xs">
                <span className="text-[#57554e]">Max parallel builds</span>
                <select
                  aria-label="Max parallel builds"
                  disabled={readOnly}
                  value={ops.config.autopilot_max_parallel}
                  onChange={(e) =>
                    void runAction('ap-max', async () => {
                      await api.updateOpsConfig({ autopilot_max_parallel: Number(e.target.value) });
                      return `Parallel build cap set to ${e.target.value}.`;
                    })
                  }
                  className="rounded-lg border border-[#d4d1c7] bg-white px-2 py-1 text-xs font-medium text-[#111110]"
                >
                  {[1, 2, 3, 4, 6].map((n) => (
                    <option key={n} value={n}>
                      {n} concurrent
                    </option>
                  ))}
                </select>
              </div>
            </section>

            {factory && (
              <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <h2 className="text-sm font-semibold text-[#111110]">Continuous GitHub Loop</h2>
                    <p className="mt-0.5 text-xs text-[#57554e]">
                      Auto-merges low-risk PRs with green checks &amp; adversarial approval; escalates medium/high risk to Review.
                    </p>
                  </div>
                  <button
                    type="button"
                    disabled={readOnly || busy !== null}
                    onClick={() =>
                      void runAction('loop-en', async () => {
                        await api.updateFactoryConfig({ enabled: !factory.config.enabled });
                        return `Continuous loop ${!factory.config.enabled ? 'enabled' : 'paused'}.`;
                      })
                    }
                    className={`shrink-0 whitespace-nowrap rounded-full border px-3 py-1 text-xs font-semibold ${
                      factory.config.enabled
                        ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
                        : 'border-[#e5e3dc] bg-[#f4f3ee] text-[#57554e]'
                    }`}
                  >
                    {factory.config.enabled ? 'Running' : 'Paused'}
                  </button>
                </div>
                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-xl bg-[#faf9f6] px-3 py-2.5 text-xs">
                  <span className="text-[#57554e]">Daily low-risk auto-merge cap</span>
                  <span className="font-semibold tabular-nums text-[#111110]">
                    {factory.funnel.auto_merged_today} / {factory.config.daily_auto_merge_cap} today
                  </span>
                </div>
              </section>
            )}
          </div>

          {/* Focused Setup Checklist (only surfaces copyable commands for incomplete items!) */}
          <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-[#111110]">Environment Readiness</h2>
                <p className="text-xs text-[#57554e]">
                  {passingChecks.length} of {ops.readiness_items.length} checks passing.
                </p>
              </div>
              {passingChecks.length > 0 && (
                <button
                  type="button"
                  onClick={() => setShowPassingChecks((v) => !v)}
                  className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#57554e]"
                >
                  {showPassingChecks ? 'Hide passing' : `Show ${passingChecks.length} passing`}
                  {showPassingChecks ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                </button>
              )}
            </div>

            <div className="mt-3 divide-y divide-[#efede7]">
              {failingChecks.map((item) => (
                <div key={item.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-1">
                  <div className="flex min-w-0 items-start gap-2.5">
                    <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-[#d9481e]" />
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-[#111110]">{item.label}</div>
                      <div className="text-xs text-[#57554e]">{item.detail}</div>
                    </div>
                  </div>
                  {item.command && (
                    <button
                      type="button"
                      onClick={() => void copyCmd(`rc-${item.id}`, item.command!)}
                      className="font-mono-code inline-flex max-w-full items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] text-[#111110] hover:border-[#111110]"
                    >
                      <Terminal className="h-3 w-3 shrink-0 text-[#8a877f]" />
                      <span className="truncate">{item.command}</span>
                      {copiedKey === `rc-${item.id}` ? <Check className="h-3 w-3 text-[#0e6b44]" /> : <Copy className="h-3 w-3 text-[#8a877f]" />}
                    </button>
                  )}
                </div>
              ))}

              {showPassingChecks &&
                passingChecks.map((item) => (
                  <div key={item.id} className="flex items-start gap-2.5 py-2.5">
                    <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-[#0e6b44]" />
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-[#111110]">{item.label}</div>
                      <div className="text-xs text-[#57554e]">{item.detail}</div>
                    </div>
                  </div>
                ))}
            </div>
          </section>
        </div>
      )}

      {/* TAB 2: AI LICENSES (Primary Claude + AGY first; optional runners tucked cleanly away) */}
      {subTab === 'licenses' && (
        <div className="space-y-4">
          <div className="grid gap-4 md:grid-cols-2">
            {primaryLicenses.map(renderLicenseCard)}
          </div>

          {extraLicenses.length > 0 && (
            <div className="rounded-2xl border border-[#e5e3dc] bg-[#f7f6f1] p-4">
              <button
                type="button"
                onClick={() => setShowMoreRunners((v) => !v)}
                className="flex w-full items-center justify-between text-left text-xs font-semibold text-[#111110]"
              >
                <span>Additional Optional Runners ({extraLicenses.length})</span>
                {showMoreRunners ? <ChevronUp className="h-4 w-4 text-[#8a877f]" /> : <ChevronDown className="h-4 w-4 text-[#8a877f]" />}
              </button>
              {showMoreRunners && (
                <div className="mt-3 grid gap-3 md:grid-cols-2">
                  {extraLicenses.map(renderLicenseCard)}
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* TAB 3: INTEGRATIONS */}
      {subTab === 'integrations' && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-[#111110]">Connected Platform Integrations</h2>
              <p className="text-xs text-[#57554e]">GitHub, Orca Desktop, Tailscale, session isolation, and alerts.</p>
            </div>
            {!readOnly && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction('gh-sync-all', async () => {
                    const r = await api.syncAllGitHub();
                    return `Synced ${r.total_synced} GitHub issues across ${r.results.length} repo(s).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-3 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110]"
              >
                <RefreshCw className="h-3 w-3" />
                Sync All GitHub
              </button>
            )}
          </div>
          <div className="mt-4 divide-y divide-[#efede7]">
            {ops.integrations.map((ig) => (
              <div key={ig.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-1 last:pb-0">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className={`h-2 w-2 rounded-full ${ig.connected ? 'bg-[#0e6b44]' : ig.installed ? 'bg-[#d97706]' : 'bg-[#d4d1c7]'}`} />
                    <span className="text-xs font-semibold text-[#111110]">{ig.name}</span>
                    {ig.identity && <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 font-mono-code text-[10px] text-[#57554e]">{ig.identity}</span>}
                  </div>
                  <p className="mt-0.5 text-xs text-[#57554e]">{ig.status_detail}</p>
                </div>
                <span
                  className={`shrink-0 whitespace-nowrap rounded-full px-2.5 py-0.5 text-[10px] font-semibold ${
                    ig.connected ? 'bg-[#e7f4ee] text-[#0e6b44]' : 'bg-[#f4f3ee] text-[#57554e]'
                  }`}
                >
                  {ig.connected ? 'Connected' : ig.installed ? 'Needs Setup' : 'Optional'}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* TAB 4: HOST & ALERTS (Fixed whitespace-nowrap pills + clean alert config) */}
      {subTab === 'host' && (
        <div className="grid gap-4 lg:grid-cols-2">
          <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
            <div className="flex items-start justify-between gap-3">
              <div>
                <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                  {ops.keep_awake.active ? <Sun className="h-3.5 w-3.5 text-[#0e6b44]" /> : <Moon className="h-3.5 w-3.5" />}
                  Host Anti-Sleep Shield
                </div>
                <h2 className="mt-1 text-sm font-semibold text-[#111110]">Keep Autonomous Runs Awake</h2>
                <p className="mt-0.5 text-xs text-[#57554e]">
                  Prevents macOS or Linux sleep while agents are actively building.
                </p>
              </div>
              <span
                className={`shrink-0 whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-semibold ${
                  ops.keep_awake.active
                    ? 'bg-[#e7f4ee] text-[#0e6b44]'
                    : 'bg-[#f4f3ee] text-[#57554e]'
                }`}
              >
                {ops.keep_awake.active ? 'Awake Shield On' : 'Standby'}
              </span>
            </div>

            <div className="mt-4 grid grid-cols-3 gap-2">
              {(['auto', 'always', 'off'] as const).map((mode) => (
                <button
                  key={mode}
                  type="button"
                  disabled={readOnly || busy !== null}
                  onClick={() =>
                    void runAction(`aw-${mode}`, async () => {
                      await api.updateOpsConfig({ keep_awake_mode: mode });
                      return `Sleep protection set to ${mode}.`;
                    })
                  }
                  className={`rounded-xl border px-3 py-2 text-xs font-semibold capitalize transition ${
                    ops.config.keep_awake_mode === mode
                      ? 'border-[#111110] bg-[#111110] text-white'
                      : 'border-[#e5e3dc] bg-[#faf9f6] text-[#111110] hover:border-[#111110]'
                  }`}
                >
                  {mode}
                </button>
              ))}
            </div>

            <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[#efede7] pt-3 text-xs text-[#57554e]">
              <span className="inline-flex items-center gap-1.5">
                {ops.host.on_battery ? (
                  <BatteryWarning className="h-3.5 w-3.5 text-[#d9481e]" />
                ) : (
                  <BatteryCharging className="h-3.5 w-3.5 text-[#0e6b44]" />
                )}
                {ops.host.on_battery ? 'Battery' : 'AC Power'}
                {ops.host.battery_percent >= 0 ? ` · ${ops.host.battery_percent}%` : ''}
              </span>
              <span className="inline-flex items-center gap-1.5 tabular-nums">
                <HardDrive className="h-3.5 w-3.5 text-[#8a877f]" />
                {ops.host.disk_free_gb} GB free
              </span>
            </div>
          </section>

          <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
            <div className="inline-flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
              <Bell className="h-3.5 w-3.5 text-[#d9481e]" />
              Redacted Mobile &amp; Desktop Notifications
            </div>
            <h2 className="mt-1 text-sm font-semibold text-[#111110]">Alert Channels</h2>

            <form
              className="mt-3.5 space-y-3"
              onSubmit={(e) => {
                e.preventDefault();
                void runAction('save-alerts', async () => {
                  await api.updateOpsConfig({
                    ntfy_topic: ntfyTopic,
                    slack_webhook_url: slackWebhook,
                    macos_notify_enabled: macosNotify,
                  });
                  return 'Saved notification channels.';
                });
              }}
            >
              <input
                type="text"
                disabled={readOnly}
                value={ntfyTopic}
                onChange={(e) => setNtfyTopic(e.target.value)}
                placeholder="ntfy.sh private topic (instant phone push)"
                className="w-full rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
              />
              <input
                type="url"
                disabled={readOnly}
                value={slackWebhook}
                onChange={(e) => setSlackWebhook(e.target.value)}
                placeholder="Slack / Discord webhook URL (optional)"
                className="w-full rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
              />
              <label className="flex items-center gap-2 text-xs text-[#111110]">
                <input
                  type="checkbox"
                  disabled={readOnly}
                  checked={macosNotify}
                  onChange={(e) => setMacosNotify(e.target.checked)}
                  className="h-3.5 w-3.5 rounded"
                />
                macOS Notification Center alerts
              </label>
              {!readOnly && (
                <div className="flex flex-wrap gap-2">
                  <button
                    type="submit"
                    disabled={busy !== null}
                    className="rounded-xl bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28]"
                  >
                    Save Channels
                  </button>
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      void runAction('test-alert', async () => {
                        const r = await api.sendTestAlert();
                        return `Sent test alert (${Object.entries(r.channels).map(([k, v]) => `${k}: ${v}`).join(' · ')}).`;
                      })
                    }
                    className="rounded-xl border border-[#e5e3dc] bg-white px-3 py-1.5 text-xs font-medium text-[#111110]"
                  >
                    Send Test Alert
                  </button>
                </div>
              )}
            </form>
          </section>
        </div>
      )}
    </div>
  );
}
