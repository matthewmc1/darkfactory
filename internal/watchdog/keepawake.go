package watchdog

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// KeepAwakeStatus describes the live host sleep-prevention assertion.
type KeepAwakeStatus struct {
	Supported     bool   `json:"supported"`
	Tool          string `json:"tool"` // caffeinate | systemd-inhibit | none
	Active        bool   `json:"active"`
	Mode          string `json:"mode"` // auto | always | off
	PID           int    `json:"pid,omitempty"`
	Reason        string `json:"reason"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	LastChangedAt string `json:"last_changed_at,omitempty"`
}

// KeepAwakeManager holds a bounded, self-expiring OS sleep-prevention assertion while agents work
// (or continuously in `always` mode), releasing cleanly when idle or on daemon shutdown.
type KeepAwakeManager struct {
	mu            sync.Mutex
	cmd           *exec.Cmd
	pid           int
	active        bool
	mode          string
	reason        string
	expiresAt     time.Time
	lastChangedAt time.Time
	tool          string
	toolPath      string
	dryRun        bool // for deterministic unit tests without spawning real OS sleep assertions
}

// NewKeepAwakeManager detects the platform keep-awake binary (`caffeinate` on macOS, `systemd-inhibit` on Linux).
func NewKeepAwakeManager() *KeepAwakeManager {
	m := &KeepAwakeManager{
		mode:   "auto",
		reason: "standby (no active agents)",
		tool:   "none",
	}
	switch runtime.GOOS {
	case "darwin":
		if p, err := exec.LookPath("caffeinate"); err == nil {
			m.tool = "caffeinate"
			m.toolPath = p
		}
	case "linux":
		if p, err := exec.LookPath("systemd-inhibit"); err == nil {
			m.tool = "systemd-inhibit"
			m.toolPath = p
		}
	}
	return m
}

// Sync enforces the desired keep-awake mode (`auto` | `always` | `off`) given the current count of active agents.
// Returns (changed bool, status KeepAwakeStatus).
func (m *KeepAwakeManager) Sync(mode string, activeRuns int, ttlSec int) (bool, KeepAwakeStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if mode != "auto" && mode != "always" && mode != "off" {
		mode = "auto"
	}
	if ttlSec < 60 {
		ttlSec = 420
	}
	m.mode = mode

	needed := false
	reason := "disabled by user (mode=off)"
	switch mode {
	case "always":
		needed = true
		reason = "always awake enabled (agents never sleep between waves)"
	case "auto":
		if activeRuns > 0 {
			needed = true
			reason = fmt.Sprintf("protecting %d active agent workload(s) from host sleep", activeRuns)
		} else {
			reason = "standby (auto-engages when an agent starts)"
		}
	case "off":
		needed = false
	}

	prevActive := m.active
	if !needed {
		m.releaseLocked(reason)
		return prevActive != m.active, m.snapshotLocked()
	}

	if m.tool == "none" && !m.dryRun {
		m.active = false
		m.reason = "unsupported host (no caffeinate or systemd-inhibit found)"
		return prevActive != m.active, m.snapshotLocked()
	}

	// Refresh assertion if inactive, dead, or expiring within 90 seconds.
	if m.active && m.processAliveLocked() && time.Until(m.expiresAt) > 90*time.Second {
		m.reason = reason
		return false, m.snapshotLocked()
	}

	m.releaseLocked(reason)
	if err := m.acquireLocked(ttlSec, reason); err != nil {
		m.active = false
		m.reason = fmt.Sprintf("failed to acquire %s: %v", m.tool, err)
	}
	return prevActive != m.active, m.snapshotLocked()
}

// Release immediately terminates any held sleep assertion (called on graceful daemon shutdown).
func (m *KeepAwakeManager) Release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.releaseLocked("released on shutdown")
}

// Snapshot returns the current thread-safe keep-awake status.
func (m *KeepAwakeManager) Snapshot() KeepAwakeStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active && !m.processAliveLocked() {
		m.active = false
		m.pid = 0
		m.cmd = nil
	}
	return m.snapshotLocked()
}

func (m *KeepAwakeManager) acquireLocked(ttlSec int, reason string) error {
	now := time.Now().UTC()
	if m.dryRun {
		m.active = true
		m.pid = 99999
		m.reason = reason
		m.expiresAt = now.Add(time.Duration(ttlSec) * time.Second)
		m.lastChangedAt = now
		return nil
	}
	var cmd *exec.Cmd
	switch m.tool {
	case "caffeinate":
		// -i prevents idle sleep, -s prevents system sleep on AC power, -t self-expires safely if daemon crashes.
		cmd = exec.Command(m.toolPath, "-i", "-s", "-t", strconv.Itoa(ttlSec))
	case "systemd-inhibit":
		cmd = exec.Command(m.toolPath, "--what=idle:sleep", "--who=darkfactory", "--why=Active agent workloads", "sleep", strconv.Itoa(ttlSec))
	default:
		return fmt.Errorf("no keep-awake binary available")
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	m.cmd = cmd
	m.pid = cmd.Process.Pid
	m.active = true
	m.reason = reason
	m.expiresAt = now.Add(time.Duration(ttlSec) * time.Second)
	m.lastChangedAt = now
	// Reap child asynchronously so it never becomes a zombie if it self-expires.
	go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
	return nil
}

func (m *KeepAwakeManager) releaseLocked(reason string) {
	wasActive := m.active
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Signal(syscall.SIGTERM)
	}
	m.cmd = nil
	m.pid = 0
	m.active = false
	m.reason = reason
	m.expiresAt = time.Time{}
	if wasActive {
		m.lastChangedAt = time.Now().UTC()
	}
}

func (m *KeepAwakeManager) processAliveLocked() bool {
	if m.dryRun {
		return m.active && time.Now().UTC().Before(m.expiresAt)
	}
	if m.cmd == nil || m.cmd.Process == nil {
		return false
	}
	if m.cmd.ProcessState != nil && m.cmd.ProcessState.Exited() {
		return false
	}
	return m.cmd.Process.Signal(syscall.Signal(0)) == nil
}

func (m *KeepAwakeManager) snapshotLocked() KeepAwakeStatus {
	st := KeepAwakeStatus{
		Supported: m.tool != "none" || m.dryRun,
		Tool:      m.tool,
		Active:    m.active,
		Mode:      m.mode,
		PID:       m.pid,
		Reason:    m.reason,
	}
	if !m.expiresAt.IsZero() && m.active {
		st.ExpiresAt = m.expiresAt.UTC().Format(time.RFC3339)
	}
	if !m.lastChangedAt.IsZero() {
		st.LastChangedAt = m.lastChangedAt.UTC().Format(time.RFC3339)
	}
	return st
}
