package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

// EngineerMapping maps a verified Tailscale login to an isolated Linux UID.
type EngineerMapping struct {
	TailscaleLogin string `yaml:"tailscale_login" json:"tailscale_login"`
	UID            int    `yaml:"uid" json:"uid"`
	Username       string `yaml:"username" json:"username"`
	Role           string `yaml:"role" json:"role"` // "engineer" | "admin"
	BrokerSocket   string `yaml:"broker_socket,omitempty" json:"broker_socket,omitempty"`
}

// EffectiveBrokerSocket returns the per-UID dfd-user Unix socket path.
func (e EngineerMapping) EffectiveBrokerSocket() string {
	if e.BrokerSocket != "" {
		return e.BrokerSocket
	}
	return fmt.Sprintf("/run/user/%d/darkfactory/broker.sock", e.UID)
}

// GitHubAppConfig holds branch-scoped GitHub App credentials (kept root/svc-dfd readable only).
type GitHubAppConfig struct {
	AppID             int64    `yaml:"app_id" json:"app_id"`
	InstallationID    int64    `yaml:"installation_id" json:"installation_id"`
	PrivateKeyPath    string   `yaml:"private_key_path" json:"private_key_path"`
	APIBaseURL        string   `yaml:"api_base_url,omitempty" json:"api_base_url,omitempty"`
	ProtectedBranches []string `yaml:"protected_branches,omitempty" json:"protected_branches,omitempty"`
	AllowedRepos      []string `yaml:"allowed_repos,omitempty" json:"allowed_repos,omitempty"`
}

// StagingServiceConfig configures a shared host staging Compose service for team visibility.
type StagingServiceConfig struct {
	ID             string `yaml:"id" json:"id"`
	Name           string `yaml:"name" json:"name"`
	ComposeProject string `yaml:"compose_project" json:"compose_project"`
	ComposeFile    string `yaml:"compose_file,omitempty" json:"compose_file,omitempty"`
	DockerHost     string `yaml:"docker_host,omitempty" json:"docker_host,omitempty"`
	HealthURL      string `yaml:"health_url,omitempty" json:"health_url,omitempty"`
	PreviewURL     string `yaml:"preview_url,omitempty" json:"preview_url,omitempty"`
}

// NotifyConfig configures redacted Web Push (VAPID) and optional Slack alerts.
type NotifyConfig struct {
	VAPIDKeysPath   string `yaml:"vapid_keys_path" json:"vapid_keys_path"`
	VAPIDSubject    string `yaml:"vapid_subject" json:"vapid_subject"`
	SlackWebhookURL string `yaml:"slack_webhook_url,omitempty" json:"slack_webhook_url,omitempty"`
	PublicBaseURL   string `yaml:"public_base_url" json:"public_base_url"`
}

// LimitsConfig enforces host hygiene & concurrency caps (preventing disk/memory exhaustion).
type LimitsConfig struct {
	MaxParallelPerUser     int `yaml:"max_parallel_per_user" json:"max_parallel_per_user"`
	MaxParallelHost        int `yaml:"max_parallel_host" json:"max_parallel_host"`
	DiskWarnGB             int `yaml:"disk_warn_gb" json:"disk_warn_gb"`
	MaxAutoFailoversPerHr  int `yaml:"max_auto_failovers_per_hour" json:"max_auto_failovers_per_hour"`
	DefaultTaskLeaseMin    int `yaml:"default_task_lease_minutes" json:"default_task_lease_minutes"`
	DefaultShareExpiryHour int `yaml:"default_share_expiry_hours" json:"default_share_expiry_hours"`
}

// HostConfig represents /etc/darkfactory/config.yaml.
type HostConfig struct {
	ListenAddr            string                 `yaml:"listen_addr" json:"listen_addr"`
	ListenUnixSocket      string                 `yaml:"listen_unix_socket,omitempty" json:"listen_unix_socket,omitempty"`
	TailscaleSocket       string                 `yaml:"tailscale_socket" json:"tailscale_socket"`
	TrustTailscaleHeaders bool                   `yaml:"trust_tailscale_headers" json:"trust_tailscale_headers"`
	StateDBPath           string                 `yaml:"state_db_path" json:"state_db_path"`
	AuditLogPath          string                 `yaml:"audit_log_path" json:"audit_log_path"`
	BaseWorkdir           string                 `yaml:"base_workdir" json:"base_workdir"`
	Engineers             []EngineerMapping      `yaml:"engineers" json:"engineers"`
	GitHubApp             GitHubAppConfig        `yaml:"github_app" json:"github_app"`
	StagingServices       []StagingServiceConfig `yaml:"staging_services,omitempty" json:"staging_services,omitempty"`
	Notify                NotifyConfig           `yaml:"notify" json:"notify"`
	Limits                LimitsConfig           `yaml:"limits" json:"limits"`
	GlobalApprovalRegexes []string               `yaml:"global_approval_patterns,omitempty" json:"global_approval_patterns,omitempty"`
}

// DefaultHostConfig returns safe production defaults.
func DefaultHostConfig() HostConfig {
	return HostConfig{
		ListenAddr:            "127.0.0.1:8443",
		TailscaleSocket:       "/var/run/tailscale/tailscaled.sock",
		TrustTailscaleHeaders: true,
		StateDBPath:           "/var/lib/darkfactory/state.db",
		AuditLogPath:          "/var/lib/darkfactory/audit.jsonl",
		BaseWorkdir:           "/srv/darkfactory",
		GitHubApp: GitHubAppConfig{
			APIBaseURL:        "https://api.github.com",
			ProtectedBranches: []string{"main", "master", "integration/*"},
		},
		Notify: NotifyConfig{
			VAPIDKeysPath: "/etc/darkfactory/vapid-keys.json",
			VAPIDSubject:  "mailto:ops@darkfactory.invalid",
			PublicBaseURL: "https://darkfactory.tailnet.ts.net",
		},
		Limits: LimitsConfig{
			MaxParallelPerUser:     4,
			MaxParallelHost:        12,
			DiskWarnGB:             15,
			MaxAutoFailoversPerHr:  2,
			DefaultTaskLeaseMin:    15,
			DefaultShareExpiryHour: 24,
		},
		GlobalApprovalRegexes: []string{
			`rm\s+-rf\s+/`,
			`git\s+push.*(--force|-f)\b`,
			`git\s+push.*\b(main|master)\b`,
			`docker\s+compose\s+.*down\s+-v`,
			`DROP\s+(DATABASE|TABLE|SCHEMA)\b`,
			`terraform\s+(apply|destroy)\b`,
		},
	}
}

// LoadHostConfig parses and validates a host YAML configuration file.
func LoadHostConfig(path string) (HostConfig, error) {
	cfg := DefaultHostConfig()
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("read host config %s: %w", path, err)
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse host config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate checks invariants on HostConfig.
func (c *HostConfig) Validate() error {
	if c.StateDBPath == "" {
		return errors.New("state_db_path is required")
	}
	if c.Limits.MaxParallelPerUser <= 0 {
		c.Limits.MaxParallelPerUser = 4
	}
	if c.Limits.MaxParallelHost <= 0 {
		c.Limits.MaxParallelHost = 12
	}
	if c.Limits.MaxAutoFailoversPerHr <= 0 {
		c.Limits.MaxAutoFailoversPerHr = 2
	}
	if c.Limits.DefaultTaskLeaseMin <= 0 {
		c.Limits.DefaultTaskLeaseMin = 15
	}
	if c.Limits.DefaultShareExpiryHour <= 0 {
		c.Limits.DefaultShareExpiryHour = 24
	}
	if c.Limits.DiskWarnGB <= 0 {
		c.Limits.DiskWarnGB = 15
	}
	for _, pattern := range c.GlobalApprovalRegexes {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("invalid global_approval_patterns regex %q: %w", pattern, err)
		}
	}
	seenLogin := make(map[string]struct{}, len(c.Engineers))
	seenUID := make(map[int]struct{}, len(c.Engineers))
	for _, eng := range c.Engineers {
		if eng.TailscaleLogin == "" || eng.Username == "" || eng.UID < 0 {
			return fmt.Errorf("invalid engineer mapping: %+v", eng)
		}
		if _, dup := seenLogin[eng.TailscaleLogin]; dup {
			return fmt.Errorf("duplicate tailscale_login: %s", eng.TailscaleLogin)
		}
		if _, dup := seenUID[eng.UID]; dup {
			return fmt.Errorf("duplicate engineer uid: %d", eng.UID)
		}
		seenLogin[eng.TailscaleLogin] = struct{}{}
		seenUID[eng.UID] = struct{}{}
	}
	return nil
}

// LinkedRepoConfig declares an optional sibling repository checked out alongside the primary worktree.
type LinkedRepoConfig struct {
	Repo           string `yaml:"repo" json:"repo"`
	BranchStrategy string `yaml:"branch_strategy,omitempty" json:"branch_strategy,omitempty"` // match_or_default | default
}

// PipelineWorktreeConfig defines worktree provisioning defaults.
type PipelineWorktreeConfig struct {
	DefaultBaseBranch string             `yaml:"default_base_branch,omitempty" json:"default_base_branch,omitempty"`
	SetupCommands     []string           `yaml:"setup_commands,omitempty" json:"setup_commands,omitempty"`
	LinkedRepos       []LinkedRepoConfig `yaml:"linked_repos,omitempty" json:"linked_repos,omitempty"`
}

// PipelineComposeConfig defines per-worktree Rootless Compose preview stack wiring.
type PipelineComposeConfig struct {
	File           string `yaml:"file,omitempty" json:"file,omitempty"`
	PreviewPortEnv string `yaml:"preview_port_env,omitempty" json:"preview_port_env,omitempty"`
	HealthcheckURL string `yaml:"healthcheck_url,omitempty" json:"healthcheck_url,omitempty"`
	StartupTimeout string `yaml:"startup_timeout,omitempty" json:"startup_timeout,omitempty"`
}

// StartupDuration parses StartupTimeout with a safe 90s fallback.
func (c PipelineComposeConfig) StartupDuration() time.Duration {
	if c.StartupTimeout == "" {
		return 90 * time.Second
	}
	d, err := time.ParseDuration(c.StartupTimeout)
	if err != nil || d <= 0 {
		return 90 * time.Second
	}
	return d
}

// PipelineModelsConfig controls default runner, auto-failover, and stage presets.
type PipelineModelsConfig struct {
	Default                string            `yaml:"default,omitempty" json:"default,omitempty"` // claude-max | gemini-ultra
	AutoFailover           *bool             `yaml:"auto_failover,omitempty" json:"auto_failover,omitempty"`
	MaxAutoFailoversPerHr  int               `yaml:"max_auto_failovers_per_hour,omitempty" json:"max_auto_failovers_per_hour,omitempty"`
	CrossVendorReview      bool              `yaml:"cross_vendor_review,omitempty" json:"cross_vendor_review,omitempty"`
	StagePresets           map[string]string `yaml:"stage_presets,omitempty" json:"stage_presets,omitempty"`
}

// IsAutoFailoverEnabled returns true unless explicitly disabled in pipeline.yaml.
func (m PipelineModelsConfig) IsAutoFailoverEnabled() bool {
	if m.AutoFailover == nil {
		return true
	}
	return *m.AutoFailover
}

// PipelineGuardrailsConfig defines repo-specific approval triggers.
type PipelineGuardrailsConfig struct {
	RequireApprovalPatterns []string `yaml:"require_approval_patterns,omitempty" json:"require_approval_patterns,omitempty"`
}

// PipelineConfig represents repo-level .darkfactory/pipeline.yaml.
type PipelineConfig struct {
	Version    int                      `yaml:"version" json:"version"`
	Service    string                   `yaml:"service" json:"service"`
	Worktree   PipelineWorktreeConfig   `yaml:"worktree,omitempty" json:"worktree,omitempty"`
	Compose    PipelineComposeConfig    `yaml:"compose,omitempty" json:"compose,omitempty"`
	Models     PipelineModelsConfig     `yaml:"models,omitempty" json:"models,omitempty"`
	Guardrails PipelineGuardrailsConfig `yaml:"guardrails,omitempty" json:"guardrails,omitempty"`
}

// DefaultPipelineConfig returns sane defaults when a repository has no .darkfactory/pipeline.yaml.
func DefaultPipelineConfig(repoName string) PipelineConfig {
	auto := true
	return PipelineConfig{
		Version: 1,
		Service: filepath.Base(repoName),
		Worktree: PipelineWorktreeConfig{
			DefaultBaseBranch: "main",
		},
		Compose: PipelineComposeConfig{
			PreviewPortEnv: "DF_PORT_0",
			StartupTimeout: "90s",
		},
		Models: PipelineModelsConfig{
			Default:               "claude-max",
			AutoFailover:          &auto,
			MaxAutoFailoversPerHr: 2,
			CrossVendorReview:     true,
			StagePresets: map[string]string{
				"plan":      "gemini-ultra",
				"implement": "claude-max",
				"review":    "gemini-ultra",
			},
		},
	}
}

// LoadPipelineConfig reads <repoRoot>/.darkfactory/pipeline.yaml if present, else returns defaults.
func LoadPipelineConfig(repoRoot, repoName string) (PipelineConfig, error) {
	cfg := DefaultPipelineConfig(repoName)
	p := filepath.Join(repoRoot, ".darkfactory", "pipeline.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read pipeline config %s: %w", p, err)
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse pipeline config %s: %w", p, err)
	}
	if cfg.Worktree.DefaultBaseBranch == "" {
		cfg.Worktree.DefaultBaseBranch = "main"
	}
	if cfg.Models.Default == "" {
		cfg.Models.Default = "claude-max"
	}
	for _, pattern := range cfg.Guardrails.RequireApprovalPatterns {
		if _, err := regexp.Compile(pattern); err != nil {
			return cfg, fmt.Errorf("invalid guardrail regex %q: %w", pattern, err)
		}
	}
	return cfg, nil
}
