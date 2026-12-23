package watchdog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
)

// HostTelemetry summarizes live host power, disk, worktree, and OS health.
type HostTelemetry struct {
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	PowerSource     string `json:"power_source"` // ac | battery | unknown
	OnBattery       bool   `json:"on_battery"`
	BatteryPercent  int    `json:"battery_percent"` // -1 when unknown/desktop
	BatteryCharging bool   `json:"battery_charging"`
	DiskFreeGB      int    `json:"disk_free_gb"`
	DiskWarnGB      int    `json:"disk_warn_gb"`
	DiskLow         bool   `json:"disk_low"`
	WorktreeCount   int    `json:"worktree_count"`
	CapturedAt      string `json:"captured_at"`
}

// IntegrationStatus describes a live connected tool or infrastructure bridge.
type IntegrationStatus struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"` // vcs | remote_access | isolation | notifications
	Installed    bool   `json:"installed"`
	Connected    bool   `json:"connected"`
	BinaryPath   string `json:"binary_path,omitempty"`
	Identity     string `json:"identity,omitempty"`
	Endpoint     string `json:"endpoint,omitempty"`
	StatusDetail string `json:"status_detail"`
	SetupCommand string `json:"setup_command,omitempty"`
}

var pctRe = regexp.MustCompile(`(\d{1,3})%`)

// ProbeHostTelemetry inspects host power/battery, free disk space, and worktree count cleanly.
func ProbeHostTelemetry(ctx context.Context, baseWorkdir string, diskWarnGB int) HostTelemetry {
	host, _ := os.Hostname()
	if diskWarnGB <= 0 {
		diskWarnGB = 15
	}
	freeGB, _ := sandbox.DiskFreeGB(baseWorkdir)
	wtCount := countWorktreeDirs(filepath.Join(baseWorkdir, "worktrees"))

	powerSrc, onBatt, pct, charging := probeBattery(ctx)
	return HostTelemetry{
		Hostname:        host,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		PowerSource:     powerSrc,
		OnBattery:       onBatt,
		BatteryPercent:  pct,
		BatteryCharging: charging,
		DiskFreeGB:      int(freeGB),
		DiskWarnGB:      diskWarnGB,
		DiskLow:         int(freeGB) > 0 && int(freeGB) <= diskWarnGB,
		WorktreeCount:   wtCount,
		CapturedAt:      time.Now().UTC().Format(time.RFC3339),
	}
}

func probeBattery(ctx context.Context) (source string, onBattery bool, pct int, charging bool) {
	source = "unknown"
	pct = -1
	switch runtime.GOOS {
	case "darwin":
		tCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(tCtx, "pmset", "-g", "batt")
		cmd.WaitDelay = 500 * time.Millisecond
		out, err := cmd.Output()
		if err != nil {
			return source, false, -1, false
		}
		text := string(out)
		if strings.Contains(text, "AC Power") {
			source = "ac"
			onBattery = false
		} else if strings.Contains(text, "Battery Power") {
			source = "battery"
			onBattery = true
		}
		if m := pctRe.FindStringSubmatch(text); len(m) == 2 {
			if v, err := strconv.Atoi(m[1]); err == nil {
				pct = v
			}
		}
		low := strings.ToLower(text)
		charging = strings.Contains(low, "charging") && !strings.Contains(low, "discharging")
		return source, onBattery, pct, charging
	case "linux":
		matches, _ := filepath.Glob("/sys/class/power_supply/BAT*")
		if len(matches) == 0 {
			return "ac", false, -1, false
		}
		capRaw, _ := os.ReadFile(filepath.Join(matches[0], "capacity"))
		statRaw, _ := os.ReadFile(filepath.Join(matches[0], "status"))
		if v, err := strconv.Atoi(strings.TrimSpace(string(capRaw))); err == nil {
			pct = v
		}
		st := strings.ToLower(strings.TrimSpace(string(statRaw)))
		if st == "discharging" {
			return "battery", true, pct, false
		}
		return "ac", false, pct, st == "charging"
	default:
		return source, false, -1, false
	}
}

func countWorktreeDirs(root string) int {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, repoDir := range entries {
		if !repoDir.IsDir() {
			continue
		}
		sub, err := os.ReadDir(filepath.Join(root, repoDir.Name()))
		if err != nil {
			continue
		}
		for _, runDir := range sub {
			if runDir.IsDir() {
				count++
			}
		}
	}
	return count
}

// ProbeIntegrations checks live GitHub CLI, Tailscale remote access, tmux/herdr isolation, and jj availability.
func ProbeIntegrations(ctx context.Context, listenAddr string, ntfyTopic, slackWebhook string, macosNotify bool) []IntegrationStatus {
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8443"
	}
	out := make([]IntegrationStatus, 0, 6)

	// 1. GitHub CLI (`gh`)
	ghBin := harness.ResolveBinary("gh", "")
	ghStatus := IntegrationStatus{
		ID:           "github",
		Name:         "GitHub (gh CLI)",
		Category:     "vcs",
		Installed:    ghBin != "",
		BinaryPath:   ghBin,
		SetupCommand: "gh auth login",
		StatusDetail: "Install gh (`brew install gh`) and sign in to sync issues, PRs, and CI status.",
	}
	// Probe gh CLI & Tailscale concurrently so slow/offline daemons never stack timeouts.
	var wg sync.WaitGroup
	if ghBin != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			defer cancel()
			cmd := exec.CommandContext(tCtx, ghBin, "auth", "status")
			cmd.WaitDelay = 500 * time.Millisecond
			raw, err := cmd.CombinedOutput()
			text := string(raw)
			if err == nil && strings.Contains(text, "Logged in to") {
				ghStatus.Connected = true
				ghStatus.Identity = parseGHAccount(text)
				ghStatus.StatusDetail = fmt.Sprintf("Authenticated as %s — live issue sync and PR creation active.", ghStatus.Identity)
			} else {
				ghStatus.StatusDetail = "gh CLI installed but not authenticated. Run `gh auth login`."
			}
		}()
	}

	// 2. Tailscale Remote & Phone Access
	tsBin := harness.ResolveBinary("tailscale", "")
	serveCmd := fmt.Sprintf("tailscale serve --bg http://%s", listenAddr)
	tsStatus := IntegrationStatus{
		ID:           "tailscale",
		Name:         "Tailscale Zero-Trust Remote",
		Category:     "remote_access",
		Installed:    tsBin != "",
		BinaryPath:   tsBin,
		SetupCommand: serveCmd,
		StatusDetail: "Install Tailscale to monitor and approve agent runs privately from your phone.",
	}
	if tsBin != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			defer cancel()
			cmd := exec.CommandContext(tCtx, tsBin, "status", "--json")
			cmd.WaitDelay = 500 * time.Millisecond
			raw, err := cmd.Output()
			if err == nil {
				var parsed struct {
					BackendState string `json:"BackendState"`
					Self         struct {
						DNSName      string   `json:"DNSName"`
						TailscaleIPs []string `json:"TailscaleIPs"`
					} `json:"Self"`
				}
				if json.Unmarshal(raw, &parsed) == nil && parsed.BackendState == "Running" {
					tsStatus.Connected = true
					dns := strings.TrimSuffix(parsed.Self.DNSName, ".")
					tsStatus.Identity = dns
					if dns != "" {
						tsStatus.Endpoint = "https://" + dns
					} else if len(parsed.Self.TailscaleIPs) > 0 {
						tsStatus.Endpoint = "http://" + parsed.Self.TailscaleIPs[0]
					}
					tsStatus.StatusDetail = fmt.Sprintf("Connected to tailnet (%s). Run `%s` to expose darkfactory to your phone.", dns, serveCmd)
				} else {
					tsStatus.StatusDetail = "Tailscale CLI installed, daemon stopped or signed out. Start Tailscale app or run `tailscale up`."
					tsStatus.SetupCommand = "tailscale up && " + serveCmd
				}
			} else {
				tsStatus.StatusDetail = "Tailscale CLI installed, local service not running. Open the Tailscale macOS app to connect."
				tsStatus.SetupCommand = "open -a Tailscale && " + serveCmd
			}
		}()
	}
	wg.Wait()
	out = append(out, ghStatus, tsStatus)

	// 3. Session Isolation (`tmux` & `herdr`)
	tmuxBin := harness.ResolveBinary("tmux", "")
	herdrBin := harness.ResolveBinary("herdr", "")
	isoDetail := "Install tmux (`brew install tmux`) or herdr for persistent isolated agent terminals."
	if herdrBin != "" && tmuxBin != "" {
		isoDetail = fmt.Sprintf("Both herdr (%s) and tmux (%s) ready for isolated agent sessions.", herdrBin, tmuxBin)
	} else if tmuxBin != "" {
		isoDetail = fmt.Sprintf("tmux ready at %s — isolated per-worktree PTY sessions active (herdr optional).", tmuxBin)
	} else if herdrBin != "" {
		isoDetail = fmt.Sprintf("herdr-core ready at %s — OpenRPC isolated agent sessions active.", herdrBin)
	}
	out = append(out, IntegrationStatus{
		ID:           "session_mux",
		Name:         "Session Isolation (tmux / herdr)",
		Category:     "isolation",
		Installed:    tmuxBin != "" || herdrBin != "",
		Connected:    tmuxBin != "" || herdrBin != "",
		BinaryPath:   firstNonEmpty(herdrBin, tmuxBin),
		StatusDetail: isoDetail,
		SetupCommand: "brew install tmux",
	})

	// 4. Jujutsu (`jj`) Change-ID Stacks
	jjBin := harness.ResolveBinary("jj", "")
	jjDetail := "Optional: install Jujutsu (`brew install jj`) for colocated Change-ID stacks and first-class conflict resolution."
	if jjBin != "" {
		jjDetail = fmt.Sprintf("Jujutsu installed at %s — colocated Change-ID stacks ready.", jjBin)
	}
	out = append(out, IntegrationStatus{
		ID:           "jj",
		Name:         "Jujutsu (jj) Change-ID VCS",
		Category:     "vcs",
		Installed:    jjBin != "",
		Connected:    jjBin != "",
		BinaryPath:   jjBin,
		StatusDetail: jjDetail,
		SetupCommand: "brew install jj",
	})

	// 5. Orca ADE & Native Mobile Companion (orca.dev)
	orcaBin := harness.ResolveBinary("orca", "")
	orcaAppInstalled := false
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/Applications/Orca.app"); err == nil {
			orcaAppInstalled = true
		}
	}
	orcaInstalled := orcaAppInstalled || orcaBin != ""
	orcaDetail := "Install Orca Desktop + iOS/Android companion (`brew install --cask stablyai/orca/orca`) for interactive diff editing, Monaco editor & mobile terminals paired with darkfactory."
	if orcaInstalled {
		orcaDetail = "Orca ADE detected — 1-click Open-in-Orca deep links (`orca://`) active for PRs, issues, and app objectives."
	}
	out = append(out, IntegrationStatus{
		ID:           "orca",
		Name:         "Orca ADE & Mobile Companion",
		Category:     "ide",
		Installed:    orcaInstalled,
		Connected:    orcaInstalled,
		BinaryPath:   firstNonEmpty(orcaBin, map[bool]string{true: "/Applications/Orca.app", false: ""}[orcaAppInstalled]),
		StatusDetail: orcaDetail,
		SetupCommand: "brew install --cask stablyai/orca/orca",
	})

	// 6. Phone & Desktop Alerts (ntfy.sh / Slack / macOS)
	var activeCh []string
	if strings.TrimSpace(ntfyTopic) != "" {
		activeCh = append(activeCh, "ntfy.sh")
	}
	if strings.TrimSpace(slackWebhook) != "" {
		activeCh = append(activeCh, "Slack")
	}
	if macosNotify && runtime.GOOS == "darwin" {
		activeCh = append(activeCh, "macOS")
	}
	alertConnected := len(activeCh) > 0
	alertDetail := "Configure an ntfy.sh topic or Slack webhook below for instant phone alerts on stalls and Tier 2 gates."
	if alertConnected {
		alertDetail = fmt.Sprintf("Active redacted alert channels: %s (+ PWA Web Push).", strings.Join(activeCh, ", "))
	}
	out = append(out, IntegrationStatus{
		ID:           "alerts",
		Name:         "Redacted Alerts (Phone / Slack / macOS)",
		Category:     "notifications",
		Installed:    true,
		Connected:    alertConnected,
		Identity:     strings.Join(activeCh, " · "),
		StatusDetail: alertDetail,
	})

	return out
}

func parseGHAccount(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if idx := strings.Index(line, "account "); idx >= 0 {
			rest := strings.TrimSpace(line[idx+len("account "):])
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return fields[0]
			}
		}
	}
	return "authenticated"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
