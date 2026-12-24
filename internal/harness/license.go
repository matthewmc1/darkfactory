package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// HarnessAuthProbe reports live host installation, subscription authentication, and API-key protection status.
type HarnessAuthProbe struct {
	RunnerID              string   `json:"runner_id"`
	Binary                string   `json:"binary"`
	BinaryPath            string   `json:"binary_path,omitempty"`
	Installed             bool     `json:"installed"`
	DesktopInstalled      bool     `json:"desktop_installed,omitempty"`
	Version               string   `json:"version,omitempty"`
	Authenticated         bool     `json:"authenticated"`
	AuthMethod            string   `json:"auth_method"` // subscription_oauth | keychain_desktop | api_key | none | unknown
	Status                string   `json:"status"`      // ready | needs_login | cli_missing_desktop_ready | not_installed
	StatusDetail          string   `json:"status_detail"`
	ConflictingAPIKeyEnvs []string `json:"conflicting_api_key_envs"`
	InstallCommand        string   `json:"install_command,omitempty"`
	LoginCommand          string   `json:"login_command,omitempty"`
	HeadlessLoginCommand  string   `json:"headless_login_command,omitempty"`
	CheckedAt             string   `json:"checked_at"`
}

// standardBinDirs returns user & system binary locations commonly absent from GUI/launchd PATH on macOS/Linux.
func standardBinDirs() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".gemini", "antigravity", "bin"),
			filepath.Join(home, ".antigravity", "antigravity", "bin"),
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "bin"),
		)
	}
	dirs = append(dirs,
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	)
	return dirs
}

// ExtendedPATH merges os.Getenv("PATH") with standard macOS/Linux user binary paths (deduplicated).
func ExtendedPATH() string {
	seen := make(map[string]struct{})
	var out []string
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		if _, ok := seen[dir]; ok {
			return
		}
		seen[dir] = struct{}{}
		out = append(out, dir)
	}
	for _, d := range standardBinDirs() {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			add(d)
		}
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		add(d)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

func isExecutableFile(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p) // Follows symlinks so dangling symlinks return false.
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode().Perm()&0o111 != 0
}

// ResolveBinary locates an executable across customPath, PATH, and standard macOS/Linux user bin directories.
// Returns the absolute executable path or "" if missing (or dangling symlink).
func ResolveBinary(bin, customPath string) string {
	customPath = strings.TrimSpace(customPath)
	if customPath != "" {
		if strings.HasPrefix(customPath, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				customPath = filepath.Join(home, customPath[2:])
			}
		}
		if isExecutableFile(customPath) {
			return customPath
		}
	}
	bin = strings.TrimSpace(bin)
	if bin == "" {
		return ""
	}
	if filepath.IsAbs(bin) {
		if isExecutableFile(bin) {
			return bin
		}
		return ""
	}
	if found, err := exec.LookPath(bin); err == nil && isExecutableFile(found) {
		return found
	}
	for _, dir := range standardBinDirs() {
		cand := filepath.Join(dir, bin)
		if isExecutableFile(cand) {
			return cand
		}
	}
	return ""
}

// SubscriptionScrubKeys lists pay-as-you-go API key env vars stripped when a harness runs in subscription OAuth mode.
var SubscriptionScrubKeys = []string{
	"ANTHROPIC_API_KEY",
	"CLAUDE_API_KEY",
	"GEMINI_API_KEY",
	"GOOGLE_API_KEY",
	"OPENAI_API_KEY",
}

// WrapSubscriptionEnv wraps cmd with `/usr/bin/env` to explicitly unset conflicting pay-as-you-go API keys
// (even inside an existing tmux server whose global env may carry them) and inject ExtendedPATH.
func WrapSubscriptionEnv(cmd []string, stripAPIKeys bool) []string {
	if len(cmd) == 0 || runtime.GOOS == "windows" {
		return cmd
	}
	envBin := ResolveBinary("env", "/usr/bin/env")
	if envBin == "" {
		return cmd
	}
	wrapped := []string{envBin}
	if stripAPIKeys {
		for _, k := range SubscriptionScrubKeys {
			wrapped = append(wrapped, "-u", k)
		}
	}
	if p := ExtendedPATH(); p != "" {
		wrapped = append(wrapped, "PATH="+p)
	}
	wrapped = append(wrapped, cmd...)
	return wrapped
}

func conflictingEnvVars(keys ...string) []string {
	var found []string
	for _, k := range keys {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			found = append(found, k)
		}
	}
	if found == nil {
		return []string{}
	}
	return found
}

// ProbeHarnessAuth inspects real local binary availability and authentication state without reading raw secrets.
func ProbeHarnessAuth(ctx context.Context, runnerID, customBinary string) HarnessAuthProbe {
	now := time.Now().UTC().Format(time.RFC3339)
	home, _ := os.UserHomeDir()
	probe := HarnessAuthProbe{
		RunnerID:              runnerID,
		AuthMethod:            "none",
		Status:                "not_installed",
		ConflictingAPIKeyEnvs: []string{},
		CheckedAt:             now,
	}

	switch runnerID {
	case RunnerClaudeMax:
		probe.Binary = "claude"
		probe.InstallCommand = "curl -fsSL https://claude.ai/install.sh | bash"
		probe.LoginCommand = "claude auth login"
		probe.HeadlessLoginCommand = "claude setup-token"
		probe.ConflictingAPIKeyEnvs = conflictingEnvVars("ANTHROPIC_API_KEY", "CLAUDE_API_KEY")
		binPath := ResolveBinary("claude", customBinary)
		probe.BinaryPath = binPath
		probe.Installed = binPath != ""
		if !probe.Installed {
			probe.Status = "not_installed"
			probe.StatusDetail = "Claude Code CLI not found. Install via official script, then sign in with your Claude Pro/Max subscription."
			return probe
		}
		var verOut, authOut string
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			verOut = runQuickCmd(ctx, binPath, "--version")
		}()
		go func() {
			defer wg.Done()
			authOut = runQuickCmd(ctx, binPath, "auth", "status")
		}()
		wg.Wait()
		if verOut != "" {
			probe.Version = firstLine(verOut)
		}
		out := authOut
		var statusJSON struct {
			LoggedIn         bool   `json:"loggedIn"`
			AuthMethod       string `json:"authMethod"`
			APIProvider      string `json:"apiProvider"`
			SubscriptionType string `json:"subscriptionType"`
		}
		if err := json.Unmarshal([]byte(out), &statusJSON); err == nil {
			if statusJSON.LoggedIn {
				probe.Authenticated = true
				probe.Status = "ready"
				if statusJSON.AuthMethod == "api_key" {
					probe.AuthMethod = "api_key"
					probe.StatusDetail = "Signed in via API key. Run `claude auth login` to switch to your Claude Pro/Max subscription."
				} else {
					probe.AuthMethod = "subscription_oauth"
					plan := strings.TrimSpace(statusJSON.SubscriptionType)
					if plan == "" {
						plan = "Claude Pro / Max"
					}
					probe.StatusDetail = fmt.Sprintf("Authenticated (%s via %s). ANTHROPIC_API_KEY is scrubbed in subscription mode.", plan, statusJSON.AuthMethod)
				}
				return probe
			}
			probe.Status = "needs_login"
			probe.AuthMethod = "none"
			probe.StatusDetail = "Claude CLI is installed (" + probe.Version + ") but not logged in. Run `claude auth login` (or `claude setup-token` on headless hosts) to bind your Claude Pro/Max license."
			return probe
		}
		probe.Status = "needs_login"
		probe.AuthMethod = "unknown"
		probe.StatusDetail = "Claude CLI found at " + binPath + "; run `claude auth login` to verify Pro/Max OAuth login."
		return probe

	case RunnerGeminiUltra:
		probe.Binary = "agy"
		probe.InstallCommand = "curl -fsSL https://antigravity.google/cli/install.sh | bash"
		probe.LoginCommand = "agy"
		probe.HeadlessLoginCommand = "agy  # prints remote Google OAuth URL over SSH"
		probe.ConflictingAPIKeyEnvs = conflictingEnvVars("GEMINI_API_KEY", "GOOGLE_API_KEY")
		binPath := ResolveBinary("agy", customBinary)
		probe.BinaryPath = binPath
		probe.Installed = binPath != ""

		// Check whether Antigravity 2.0 Desktop / IDE is installed & signed into the unified keyring.
		desktopApp := false
		for _, appPath := range []string{"/Applications/Antigravity.app", "/Applications/Antigravity IDE.app"} {
			if _, err := os.Stat(appPath); err == nil {
				desktopApp = true
				break
			}
		}
		stateReady := false
		if home != "" {
			for _, stPath := range []string{
				filepath.Join(home, ".gemini", "antigravity", "antigravity_state.pbtxt"),
				filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"),
			} {
				if _, err := os.Stat(stPath); err == nil {
					stateReady = true
					break
				}
			}
		}
		probe.DesktopInstalled = desktopApp

		if probe.Installed {
			if v := runQuickCmd(ctx, binPath, "--version"); v != "" {
				probe.Version = firstLine(v)
			}
			if stateReady || desktopApp {
				probe.Authenticated = true
				probe.AuthMethod = "keychain_desktop"
				probe.Status = "ready"
				probe.StatusDetail = "Antigravity CLI ready with unified Google AI Ultra keyring session. GEMINI_API_KEY is scrubbed in subscription mode."
			} else {
				probe.Authenticated = false
				probe.AuthMethod = "none"
				probe.Status = "needs_login"
				probe.StatusDetail = "Antigravity CLI installed; launch `agy` once to sign into your Google AI Ultra account."
			}
			return probe
		}
		if desktopApp || stateReady {
			probe.Authenticated = stateReady
			probe.AuthMethod = "keychain_desktop"
			probe.Status = "cli_missing_desktop_ready"
			probe.StatusDetail = "Antigravity Desktop is signed in (Google AI Ultra keyring detected), but the standalone `agy` CLI is not installed yet. Install `agy` for unattended tmux/herdr runs."
			return probe
		}
		probe.Status = "not_installed"
		probe.StatusDetail = "Install Antigravity CLI (`agy`) and sign into your Google AI Ultra account."
		return probe

	case RunnerPi:
		probe.Binary = "pi"
		probe.InstallCommand = "npm install -g @mariozechner/pi-coding-agent"
		probe.LoginCommand = "pi /login"
		binPath := ResolveBinary("pi", customBinary)
		probe.BinaryPath = binPath
		probe.Installed = binPath != ""
		hasPiDir := home != "" && fileOrDirExists(filepath.Join(home, ".pi"))
		if probe.Installed {
			probe.Version = firstLine(runQuickCmd(ctx, binPath, "--version"))
			probe.Authenticated = hasPiDir
			if hasPiDir {
				probe.Status = "ready"
				probe.AuthMethod = "subscription_oauth"
				probe.StatusDetail = "Pi CLI installed with local ~/.pi profile."
			} else {
				probe.Status = "needs_login"
				probe.StatusDetail = "Pi CLI installed; run `pi` to configure provider auth."
			}
		} else {
			probe.Status = "not_installed"
			probe.StatusDetail = "Pi CLI not installed. Optional lightweight fallback harness."
		}
		return probe

	case RunnerCodex:
		probe.Binary = "codex"
		probe.InstallCommand = "npm install -g @openai/codex"
		probe.LoginCommand = "codex login"
		probe.ConflictingAPIKeyEnvs = conflictingEnvVars("OPENAI_API_KEY")
		binPath := ResolveBinary("codex", customBinary)
		probe.BinaryPath = binPath
		probe.Installed = binPath != ""
		hasCodex := home != "" && fileOrDirExists(filepath.Join(home, ".codex"))
		if probe.Installed {
			probe.Version = firstLine(runQuickCmd(ctx, binPath, "--version"))
			probe.Authenticated = hasCodex
			if hasCodex {
				probe.Status = "ready"
				probe.AuthMethod = "subscription_oauth"
				probe.StatusDetail = "Codex CLI installed with ~/.codex session."
			} else {
				probe.Status = "needs_login"
				probe.StatusDetail = "Codex CLI installed; run `codex login` to sign in."
			}
		} else {
			probe.Status = "not_installed"
			probe.StatusDetail = "Codex CLI not installed on this host."
		}
		return probe

	case RunnerOpenCode:
		probe.Binary = "opencode"
		probe.InstallCommand = "brew install anomalyco/tap/opencode"
		probe.LoginCommand = "opencode auth login"
		binPath := ResolveBinary("opencode", customBinary)
		probe.BinaryPath = binPath
		probe.Installed = binPath != ""
		if probe.Installed {
			probe.Version = firstLine(runQuickCmd(ctx, binPath, "--version"))
			probe.Authenticated = true
			probe.AuthMethod = "subscription_oauth"
			probe.Status = "ready"
			probe.StatusDetail = "OpenCode installed at " + binPath + "."
		} else {
			probe.Status = "not_installed"
			probe.StatusDetail = "OpenCode not installed on this host."
		}
		return probe
	}

	probe.StatusDetail = "Unsupported harness runner"
	return probe
}

func fileOrDirExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func runQuickCmd(parent context.Context, bin string, args ...string) string {
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 1 * time.Second
	out, _ := cmd.Output()
	trimmed := strings.TrimSpace(string(out))
	if trimmed != "" || parent.Err() != nil {
		return trimmed
	}
	// Single quick retry in case the host was under heavy test/build CPU contention.
	ctx2, cancel2 := context.WithTimeout(parent, 6*time.Second)
	defer cancel2()
	cmd2 := exec.CommandContext(ctx2, bin, args...)
	cmd2.WaitDelay = 1 * time.Second
	out2, _ := cmd2.Output()
	return strings.TrimSpace(string(out2))
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}
