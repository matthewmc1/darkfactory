package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// HarnessLicense controls how each agent CLI authenticates (subscription OAuth vs API key),
// which model alias it uses, whether conflicting API keys are scrubbed, and its failover target.
type HarnessLicense struct {
	RunnerID           string `json:"runner_id"`
	DisplayName        string `json:"display_name"`
	LicenseMode        string `json:"license_mode"` // subscription_oauth | api_key
	PlanLabel          string `json:"plan_label"`
	ModelOverride      string `json:"model_override"`
	Priority           int    `json:"priority"`
	Enabled            bool   `json:"enabled"`
	StripAPIKeys       bool   `json:"strip_api_keys"`
	AutoFailoverTarget string `json:"auto_failover_target"`
	CustomBinary       string `json:"custom_binary"`
	UpdatedAt          string `json:"updated_at"`
}

// FactoryOpsConfig stores host-wide anti-sleep, stall watchdog, autopilot, and alert channel settings.
type FactoryOpsConfig struct {
	KeepAwakeMode         string `json:"keep_awake_mode"` // auto | always | off
	KeepAwakeTTLSec       int    `json:"keep_awake_ttl_sec"`
	StallTimeoutMin       int    `json:"stall_timeout_min"`
	AutoNudgeOnStall      bool   `json:"auto_nudge_on_stall"`
	AutoFailoverOnQuota   bool   `json:"auto_failover_on_quota"`
	AutoFailoverOnStall   bool   `json:"auto_failover_on_stall"`
	BatteryWarnPct        int    `json:"battery_warn_pct"`
	AutopilotEnabled      bool   `json:"autopilot_enabled"`
	AutopilotMaxParallel  int    `json:"autopilot_max_parallel"`
	NtfyTopic             string `json:"ntfy_topic"`
	SlackWebhookURL       string `json:"slack_webhook_url"`
	MacOSNotifyEnabled    bool   `json:"macos_notify_enabled"`
	GitHubSyncIntervalMin int    `json:"github_sync_interval_min"`
	UpdatedAt             string `json:"updated_at"`
}

// WatchdogEvent records operational transitions (keep-awake, stalls, nudges, failovers, autopilot, alerts).
type WatchdogEvent struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Severity  string `json:"severity"` // info | warn | critical
	RunID     string `json:"run_id,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Summary   string `json:"summary"`
	CreatedAt string `json:"created_at"`
}

// DefaultHarnessLicenses returns the default subscription-first license profiles for all supported tools.
func DefaultHarnessLicenses() []HarnessLicense {
	now := NowUTC()
	return []HarnessLicense{
		{
			RunnerID:           "claude-max",
			DisplayName:        "Claude Code (Pro Max)",
			LicenseMode:        "subscription_oauth",
			PlanLabel:          "Claude Pro / Max Subscription",
			ModelOverride:      "opus",
			Priority:           1,
			Enabled:            true,
			StripAPIKeys:       true,
			AutoFailoverTarget: "gemini-ultra",
			UpdatedAt:          now,
		},
		{
			RunnerID:           "gemini-ultra",
			DisplayName:        "Antigravity (AGY · Google AI Ultra)",
			LicenseMode:        "subscription_oauth",
			PlanLabel:          "Google AI Ultra Subscription",
			ModelOverride:      "",
			Priority:           2,
			Enabled:            true,
			StripAPIKeys:       true,
			AutoFailoverTarget: "claude-max",
			UpdatedAt:          now,
		},
		{
			RunnerID:           "pi",
			DisplayName:        "Pi Coding Agent",
			LicenseMode:        "subscription_oauth",
			PlanLabel:          "Multi-Provider Harness",
			ModelOverride:      "",
			Priority:           3,
			Enabled:            true,
			StripAPIKeys:       false,
			AutoFailoverTarget: "claude-max",
			UpdatedAt:          now,
		},
		{
			RunnerID:           "codex",
			DisplayName:        "Codex CLI",
			LicenseMode:        "subscription_oauth",
			PlanLabel:          "ChatGPT / Codex License",
			ModelOverride:      "",
			Priority:           4,
			Enabled:            true,
			StripAPIKeys:       true,
			AutoFailoverTarget: "claude-max",
			UpdatedAt:          now,
		},
		{
			RunnerID:           "opencode",
			DisplayName:        "OpenCode",
			LicenseMode:        "subscription_oauth",
			PlanLabel:          "OpenCode Local Harness",
			ModelOverride:      "",
			Priority:           5,
			Enabled:            true,
			StripAPIKeys:       false,
			AutoFailoverTarget: "claude-max",
			UpdatedAt:          now,
		},
	}
}

// DefaultFactoryOpsConfig returns safe anti-sleep and watchdog defaults.
func DefaultFactoryOpsConfig() FactoryOpsConfig {
	return FactoryOpsConfig{
		KeepAwakeMode:         "auto",
		KeepAwakeTTLSec:       420,
		StallTimeoutMin:       15,
		AutoNudgeOnStall:      true,
		AutoFailoverOnQuota:   true,
		AutoFailoverOnStall:   true,
		BatteryWarnPct:        30,
		AutopilotEnabled:      false,
		AutopilotMaxParallel:  2,
		NtfyTopic:             "",
		SlackWebhookURL:       "",
		MacOSNotifyEnabled:    true,
		GitHubSyncIntervalMin: 5,
		UpdatedAt:             NowUTC(),
	}
}

func (s *Store) ensureDefaultLicenses(ctx context.Context) error {
	for _, def := range DefaultHarnessLicenses() {
		_, err := s.db.ExecContext(ctx, `
			INSERT OR IGNORE INTO harness_licenses(
				runner_id, display_name, license_mode, plan_label, model_override,
				priority, enabled, strip_api_keys, auto_failover_target, custom_binary, updated_at
			) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			def.RunnerID, def.DisplayName, def.LicenseMode, def.PlanLabel, def.ModelOverride,
			def.Priority, boolToInt(def.Enabled), boolToInt(def.StripAPIKeys), def.AutoFailoverTarget, def.CustomBinary, def.UpdatedAt,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// ListHarnessLicenses returns all harness license configurations ordered by failover priority.
func (s *Store) ListHarnessLicenses(ctx context.Context) ([]HarnessLicense, error) {
	if err := s.ensureDefaultLicenses(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT runner_id, display_name, license_mode, plan_label, model_override,
		       priority, enabled, strip_api_keys, auto_failover_target, custom_binary, updated_at
		FROM harness_licenses
		ORDER BY priority ASC, runner_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HarnessLicense
	for rows.Next() {
		var l HarnessLicense
		var en, strip int
		if err := rows.Scan(
			&l.RunnerID, &l.DisplayName, &l.LicenseMode, &l.PlanLabel, &l.ModelOverride,
			&l.Priority, &en, &strip, &l.AutoFailoverTarget, &l.CustomBinary, &l.UpdatedAt,
		); err != nil {
			return nil, err
		}
		l.Enabled = en != 0
		l.StripAPIKeys = strip != 0
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetHarnessLicense fetches a single harness license profile by runner ID.
func (s *Store) GetHarnessLicense(ctx context.Context, runnerID string) (HarnessLicense, error) {
	if err := s.ensureDefaultLicenses(ctx); err != nil {
		return HarnessLicense{}, err
	}
	var l HarnessLicense
	var en, strip int
	err := s.db.QueryRowContext(ctx, `
		SELECT runner_id, display_name, license_mode, plan_label, model_override,
		       priority, enabled, strip_api_keys, auto_failover_target, custom_binary, updated_at
		FROM harness_licenses WHERE runner_id = ?`, strings.TrimSpace(runnerID),
	).Scan(
		&l.RunnerID, &l.DisplayName, &l.LicenseMode, &l.PlanLabel, &l.ModelOverride,
		&l.Priority, &en, &strip, &l.AutoFailoverTarget, &l.CustomBinary, &l.UpdatedAt,
	)
	if err != nil {
		return HarnessLicense{}, err
	}
	l.Enabled = en != 0
	l.StripAPIKeys = strip != 0
	return l, nil
}

// UpsertHarnessLicense persists updated license/auth settings for a harness runner.
func (s *Store) UpsertHarnessLicense(ctx context.Context, l *HarnessLicense) error {
	if strings.TrimSpace(l.RunnerID) == "" {
		return errors.New("runner_id is required")
	}
	if l.LicenseMode != "api_key" {
		l.LicenseMode = "subscription_oauth"
	}
	if l.Priority <= 0 {
		l.Priority = 10
	}
	l.UpdatedAt = NowUTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO harness_licenses(
			runner_id, display_name, license_mode, plan_label, model_override,
			priority, enabled, strip_api_keys, auto_failover_target, custom_binary, updated_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(runner_id) DO UPDATE SET
			display_name=excluded.display_name,
			license_mode=excluded.license_mode,
			plan_label=excluded.plan_label,
			model_override=excluded.model_override,
			priority=excluded.priority,
			enabled=excluded.enabled,
			strip_api_keys=excluded.strip_api_keys,
			auto_failover_target=excluded.auto_failover_target,
			custom_binary=excluded.custom_binary,
			updated_at=excluded.updated_at`,
		l.RunnerID, l.DisplayName, l.LicenseMode, l.PlanLabel, l.ModelOverride,
		l.Priority, boolToInt(l.Enabled), boolToInt(l.StripAPIKeys), l.AutoFailoverTarget, l.CustomBinary, l.UpdatedAt,
	)
	return err
}

// GetFactoryOpsConfig returns the singleton host anti-sleep / watchdog / integrations config.
func (s *Store) GetFactoryOpsConfig(ctx context.Context) (FactoryOpsConfig, error) {
	def := DefaultFactoryOpsConfig()
	_, _ = s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO factory_ops_config(
			id, keep_awake_mode, keep_awake_ttl_sec, stall_timeout_min,
			auto_nudge_on_stall, auto_failover_on_quota, auto_failover_on_stall,
			battery_warn_pct, autopilot_enabled, autopilot_max_parallel,
			ntfy_topic, slack_webhook_url, macos_notify_enabled, github_sync_interval_min, updated_at
		) VALUES(1,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		def.KeepAwakeMode, def.KeepAwakeTTLSec, def.StallTimeoutMin,
		boolToInt(def.AutoNudgeOnStall), boolToInt(def.AutoFailoverOnQuota), boolToInt(def.AutoFailoverOnStall),
		def.BatteryWarnPct, boolToInt(def.AutopilotEnabled), def.AutopilotMaxParallel,
		def.NtfyTopic, def.SlackWebhookURL, boolToInt(def.MacOSNotifyEnabled), def.GitHubSyncIntervalMin, def.UpdatedAt,
	)
	var c FactoryOpsConfig
	var nudge, foQuota, foStall, autoP, macNotif int
	err := s.db.QueryRowContext(ctx, `
		SELECT keep_awake_mode, keep_awake_ttl_sec, stall_timeout_min,
		       auto_nudge_on_stall, auto_failover_on_quota, auto_failover_on_stall,
		       battery_warn_pct, autopilot_enabled, autopilot_max_parallel,
		       ntfy_topic, slack_webhook_url, macos_notify_enabled, github_sync_interval_min, updated_at
		FROM factory_ops_config WHERE id = 1`).Scan(
		&c.KeepAwakeMode, &c.KeepAwakeTTLSec, &c.StallTimeoutMin,
		&nudge, &foQuota, &foStall,
		&c.BatteryWarnPct, &autoP, &c.AutopilotMaxParallel,
		&c.NtfyTopic, &c.SlackWebhookURL, &macNotif, &c.GitHubSyncIntervalMin, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	c.AutoNudgeOnStall = nudge != 0
	c.AutoFailoverOnQuota = foQuota != 0
	c.AutoFailoverOnStall = foStall != 0
	c.AutopilotEnabled = autoP != 0
	c.MacOSNotifyEnabled = macNotif != 0
	return c, nil
}

// SaveFactoryOpsConfig persists host anti-sleep, watchdog, autopilot, and alert configuration.
func (s *Store) SaveFactoryOpsConfig(ctx context.Context, c *FactoryOpsConfig) error {
	switch c.KeepAwakeMode {
	case "auto", "always", "off":
	default:
		c.KeepAwakeMode = "auto"
	}
	if c.KeepAwakeTTLSec < 60 {
		c.KeepAwakeTTLSec = 420
	}
	if c.StallTimeoutMin < 1 {
		c.StallTimeoutMin = 15
	}
	if c.BatteryWarnPct < 5 || c.BatteryWarnPct > 95 {
		c.BatteryWarnPct = 30
	}
	if c.AutopilotMaxParallel < 1 {
		c.AutopilotMaxParallel = 1
	}
	if c.AutopilotMaxParallel > 8 {
		c.AutopilotMaxParallel = 8
	}
	if c.GitHubSyncIntervalMin < 1 {
		c.GitHubSyncIntervalMin = 5
	}
	c.NtfyTopic = strings.TrimSpace(c.NtfyTopic)
	c.SlackWebhookURL = strings.TrimSpace(c.SlackWebhookURL)
	c.UpdatedAt = NowUTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO factory_ops_config(
			id, keep_awake_mode, keep_awake_ttl_sec, stall_timeout_min,
			auto_nudge_on_stall, auto_failover_on_quota, auto_failover_on_stall,
			battery_warn_pct, autopilot_enabled, autopilot_max_parallel,
			ntfy_topic, slack_webhook_url, macos_notify_enabled, github_sync_interval_min, updated_at
		) VALUES(1,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			keep_awake_mode=excluded.keep_awake_mode,
			keep_awake_ttl_sec=excluded.keep_awake_ttl_sec,
			stall_timeout_min=excluded.stall_timeout_min,
			auto_nudge_on_stall=excluded.auto_nudge_on_stall,
			auto_failover_on_quota=excluded.auto_failover_on_quota,
			auto_failover_on_stall=excluded.auto_failover_on_stall,
			battery_warn_pct=excluded.battery_warn_pct,
			autopilot_enabled=excluded.autopilot_enabled,
			autopilot_max_parallel=excluded.autopilot_max_parallel,
			ntfy_topic=excluded.ntfy_topic,
			slack_webhook_url=excluded.slack_webhook_url,
			macos_notify_enabled=excluded.macos_notify_enabled,
			github_sync_interval_min=excluded.github_sync_interval_min,
			updated_at=excluded.updated_at`,
		c.KeepAwakeMode, c.KeepAwakeTTLSec, c.StallTimeoutMin,
		boolToInt(c.AutoNudgeOnStall), boolToInt(c.AutoFailoverOnQuota), boolToInt(c.AutoFailoverOnStall),
		c.BatteryWarnPct, boolToInt(c.AutopilotEnabled), c.AutopilotMaxParallel,
		c.NtfyTopic, c.SlackWebhookURL, boolToInt(c.MacOSNotifyEnabled), c.GitHubSyncIntervalMin, c.UpdatedAt,
	)
	return err
}

// RecordWatchdogEvent appends an operational event and trims older history beyond 200 entries.
func (s *Store) RecordWatchdogEvent(ctx context.Context, ev WatchdogEvent) (WatchdogEvent, error) {
	if ev.Severity == "" {
		ev.Severity = "info"
	}
	if ev.CreatedAt == "" {
		ev.CreatedAt = NowUTC()
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO watchdog_events(kind, severity, run_id, repo, summary, created_at)
		VALUES(?,?,?,?,?,?)`,
		ev.Kind, ev.Severity, ev.RunID, ev.Repo, ev.Summary, ev.CreatedAt,
	)
	if err != nil {
		return ev, err
	}
	ev.ID, _ = res.LastInsertId()
	_, _ = s.db.ExecContext(ctx, `
		DELETE FROM watchdog_events WHERE id NOT IN (SELECT id FROM watchdog_events ORDER BY id DESC LIMIT 200)`)
	return ev, nil
}

// ListWatchdogEvents returns the most recent watchdog/ops timeline events.
func (s *Store) ListWatchdogEvents(ctx context.Context, limit int) ([]WatchdogEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, kind, severity, run_id, repo, summary, created_at
		FROM watchdog_events ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WatchdogEvent
	for rows.Next() {
		var e WatchdogEvent
		if err := rows.Scan(&e.ID, &e.Kind, &e.Severity, &e.RunID, &e.Repo, &e.Summary, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
