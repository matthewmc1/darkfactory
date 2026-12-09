package sandbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

// DefaultExcludedSecretPaths lists host paths strictly excluded from every isolated agent workload.
var DefaultExcludedSecretPaths = []string{
	"~/.claude",
	"~/.gemini",
	"~/.ssh",
	"/etc/darkfactory",
	"/var/lib/darkfactory",
	"/var/run/docker.sock",
}

// IsolationManifest records the exact security & isolation posture applied to a workload run.
type IsolationManifest struct {
	RunID               string   `json:"run_id"`
	OwnerUID            int      `json:"owner_uid"`
	RuntimeOS           string   `json:"runtime_os"`
	SandboxEngine       string   `json:"sandbox_engine"` // "bwrap" | "scoped-workspace"
	Sandboxed           bool     `json:"sandboxed"`
	PIDIsolated         bool     `json:"pid_isolated"`
	TmpfsIsolated       bool     `json:"tmpfs_isolated"`
	NetworkMode         string   `json:"network_mode"` // "isolated" | "shared"
	WorktreePath        string   `json:"worktree_path"`
	BaseBranch          string   `json:"base_branch"`
	Branch              string   `json:"branch"`
	LinkedWorktrees     []string `json:"linked_worktrees"`
	ReadOnlyMounts      []string `json:"read_only_mounts"`
	ExcludedSecretPaths []string `json:"excluded_secret_paths"`
	PortBase            int      `json:"port_base"`
	PortEnd             int      `json:"port_end"`
	ComposeProject      string   `json:"compose_project"`
	ComposeFile         string   `json:"compose_file,omitempty"`
	RootlessDockerHost  string   `json:"rootless_docker_host,omitempty"`
	ScrubbedEnvKeys     []string `json:"scrubbed_env_keys"`
	ApprovalPatterns    []string `json:"approval_patterns"`
	GuardHookPath       string   `json:"guard_hook_path,omitempty"`
	ScopeDriftFiles     []string `json:"scope_drift_files"`
	LastDriftCheckAt    string   `json:"last_drift_check_at,omitempty"`
	CreatedAt           string   `json:"created_at"`
}

// WriteIsolationManifest persists .darkfactory/state/<run-id>/isolation.json (0600).
func WriteIsolationManifest(worktreePath, runID string, m IsolationManifest) error {
	if worktreePath == "" || runID == "" {
		return nil
	}
	dir := filepath.Join(worktreePath, ".darkfactory", "state", runID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if m.LinkedWorktrees == nil {
		m.LinkedWorktrees = []string{}
	}
	if m.ReadOnlyMounts == nil {
		m.ReadOnlyMounts = []string{}
	}
	if m.ExcludedSecretPaths == nil {
		m.ExcludedSecretPaths = append([]string{}, DefaultExcludedSecretPaths...)
	}
	if m.ScrubbedEnvKeys == nil {
		m.ScrubbedEnvKeys = []string{}
	}
	if m.ApprovalPatterns == nil {
		m.ApprovalPatterns = []string{}
	}
	if m.ScopeDriftFiles == nil {
		m.ScopeDriftFiles = []string{}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "isolation.json"), append(raw, '\n'), 0o600)
}

// ReadIsolationManifest loads .darkfactory/state/<run-id>/isolation.json if present.
func ReadIsolationManifest(worktreePath, runID string) (*IsolationManifest, error) {
	if worktreePath == "" || runID == "" {
		return nil, os.ErrNotExist
	}
	raw, err := os.ReadFile(filepath.Join(worktreePath, ".darkfactory", "state", runID, "isolation.json"))
	if err != nil {
		return nil, err
	}
	var m IsolationManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// exactScrubKeys are host secrets and privileged agent sockets stripped from isolated workloads.
var exactScrubKeys = []string{
	"SSH_AUTH_SOCK",
	"SSH_AGENT_PID",
	"AWS_ACCESS_KEY_ID",
	"AWS_SECRET_ACCESS_KEY",
	"AWS_SESSION_TOKEN",
	"GOOGLE_APPLICATION_CREDENTIALS",
	"CLOUDSDK_AUTH_ACCESS_TOKEN",
	"GITHUB_TOKEN",
	"GH_TOKEN",
	"NPM_TOKEN",
	"ANTHROPIC_API_KEY",
	"GEMINI_API_KEY",
	"OPENAI_API_KEY",
	"DARKFACTORY_GITHUB_PRIVATE_KEY",
}

// ScrubEnv strips sensitive host credentials, SSH agent sockets, and privileged host docker.sock
// references from baseEnv before launching an isolated agent workload, returning the clean env map
// and the sorted list of stripped variable names (never values).
func ScrubEnv(baseEnv []string, inject map[string]string) (map[string]string, []string) {
	clean := make(map[string]string)
	scrubbedSet := make(map[string]struct{})

	for _, kv := range baseEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		k := kv[:idx]
		v := kv[idx+1:]
		if shouldScrubEnv(k, v) {
			scrubbedSet[k] = struct{}{}
			continue
		}
		clean[k] = v
	}

	for k, v := range inject {
		clean[k] = v
	}

	scrubbed := make([]string, 0, len(scrubbedSet))
	for k := range scrubbedSet {
		scrubbed = append(scrubbed, k)
	}
	sort.Strings(scrubbed)
	return clean, scrubbed
}

func shouldScrubEnv(key, val string) bool {
	upper := strings.ToUpper(key)
	// Always allow darkfactory-controlled isolated worktree variables.
	if strings.HasPrefix(upper, "DARKFACTORY_") || strings.HasPrefix(upper, "DF_PORT_") || upper == "COMPOSE_PROJECT_NAME" {
		return upper == "DARKFACTORY_GITHUB_PRIVATE_KEY"
	}
	if slices.Contains(exactScrubKeys, upper) {
		return true
	}
	if upper == "DOCKER_HOST" {
		lowerVal := strings.ToLower(val)
		if strings.Contains(lowerVal, "/var/run/docker.sock") || strings.Contains(lowerVal, "/run/docker.sock") {
			return true
		}
	}
	for _, suffix := range []string{"_SECRET_KEY", "_PRIVATE_KEY", "_API_KEY", "_ACCESS_TOKEN", "_AUTH_TOKEN"} {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

// DetectRootlessDockerHost discovers an engineer's UID-scoped rootless Podman/Docker socket
// (never falling back to privileged /var/run/docker.sock).
func DetectRootlessDockerHost(uid int) string {
	candidates := []string{
		fmt.Sprintf("/run/user/%d/podman/podman.sock", uid),
		fmt.Sprintf("/run/user/%d/docker.sock", uid),
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && (st.Mode()&os.ModeSocket != 0 || !st.IsDir()) {
			return "unix://" + p
		}
	}
	return ""
}

// PolicyDecision describes whether a command is permitted directly or must pause for approval.
type PolicyDecision struct {
	Allowed          bool   `json:"allowed"`
	RequiresApproval bool   `json:"requires_approval"`
	MatchedPattern   string `json:"matched_pattern,omitempty"`
	Reason           string `json:"reason,omitempty"`
	CheckedAt        string `json:"checked_at"`
}

// PolicyEvaluator enforces global + per-repo guardrail patterns and host secret-path exclusions.
type PolicyEvaluator struct {
	patterns []compiledPattern
}

type compiledPattern struct {
	raw string
	re  *regexp.Regexp
}

// NewPolicyEvaluator compiles combined global and repository guardrail regexes.
func NewPolicyEvaluator(patterns []string) (*PolicyEvaluator, error) {
	seen := make(map[string]struct{}, len(patterns))
	out := make([]compiledPattern, 0, len(patterns))
	for _, raw := range patterns {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		re, err := regexp.Compile(raw)
		if err != nil {
			return nil, fmt.Errorf("compile policy pattern %q: %w", raw, err)
		}
		out = append(out, compiledPattern{raw: raw, re: re})
	}
	return &PolicyEvaluator{patterns: out}, nil
}

// CheckCommand evaluates a shell command string against secret-path exclusions and guardrail regexes.
func (e *PolicyEvaluator) CheckCommand(cmdLine string) PolicyDecision {
	now := time.Now().UTC().Format(time.RFC3339)
	trimmed := strings.TrimSpace(cmdLine)
	if trimmed == "" {
		return PolicyDecision{Allowed: true, CheckedAt: now}
	}

	// Hard deny/approval gate on explicit host secret paths.
	sensitiveFragments := []string{
		"/.claude",
		"~/.claude",
		"/.gemini",
		"~/.gemini",
		"/.ssh",
		"~/.ssh",
		"/etc/darkfactory",
		"/var/lib/darkfactory",
		"/var/run/docker.sock",
	}
	for _, frag := range sensitiveFragments {
		if strings.Contains(trimmed, frag) {
			return PolicyDecision{
				Allowed:          false,
				RequiresApproval: true,
				MatchedPattern:   frag,
				Reason:           fmt.Sprintf("command references protected host credential/control path %q", frag),
				CheckedAt:        now,
			}
		}
	}

	if e != nil {
		for _, p := range e.patterns {
			if p.re.MatchString(trimmed) {
				return PolicyDecision{
					Allowed:          false,
					RequiresApproval: true,
					MatchedPattern:   p.raw,
					Reason:           fmt.Sprintf("matched approval guardrail %q", p.raw),
					CheckedAt:        now,
				}
			}
		}
	}

	return PolicyDecision{Allowed: true, CheckedAt: now}
}

// SandboxEngineName reports the active isolation runtime for manifest telemetry.
func SandboxEngineName(sandboxed bool) string {
	if sandboxed && runtime.GOOS == "linux" {
		return "bwrap"
	}
	return "scoped-workspace"
}
