package sandbox

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// BwrapConfig configures the Bubblewrap command sandbox isolating agent tool commands on Linux.
type BwrapConfig struct {
	WorktreePath       string
	LinkedWorktrees    []string
	ExtraReadOnly      []string
	RootlessSocketPath string // optional UID-scoped rootless Podman/Docker socket (/run/user/<uid>/...)
	ShareNetwork       bool
	EnforceLinux       bool // if true, returns error when bwrap is missing on Linux
}

// BuildBwrapArgs produces strict Bubblewrap arguments:
// - mounts system toolchains read-only
// - mounts ONLY the active worktree (and explicitly declared linked sibling worktrees) read-write
// - mounts an ephemeral --tmpfs /tmp
// - isolates PID namespace and reaps all child processes on parent exit (--unshare-pid --die-with-parent)
// - explicitly EXCLUDES ~/.claude, ~/.gemini, /etc/darkfactory, /var/lib/darkfactory, and other engineers' /home/*
func BuildBwrapArgs(cfg BwrapConfig, command []string) ([]string, error) {
	if cfg.WorktreePath == "" {
		return nil, fmt.Errorf("worktree_path is required for bwrap sandbox")
	}
	if len(command) == 0 {
		return nil, fmt.Errorf("command is required")
	}
	absWT, err := filepath.Abs(cfg.WorktreePath)
	if err != nil {
		return nil, err
	}
	if isForbiddenSecretPath(absWT) {
		return nil, fmt.Errorf("refused to use sensitive path %q as worktree", absWT)
	}

	args := []string{
		"--unshare-pid",
		"--die-with-parent",
		"--new-session",
		"--proc", "/proc",
		"--dev", "/dev",
		"--tmpfs", "/tmp",
		"--ro-bind", "/usr", "/usr",
		"--ro-bind-try", "/bin", "/bin",
		"--ro-bind-try", "/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/etc/resolv.conf", "/etc/resolv.conf",
		"--ro-bind-try", "/etc/ssl", "/etc/ssl",
		"--ro-bind-try", "/etc/ca-certificates", "/etc/ca-certificates",
		"--bind", absWT, absWT,
		"--chdir", absWT,
	}

	if !cfg.ShareNetwork {
		args = append(args, "--unshare-net")
	}

	for _, linked := range cfg.LinkedWorktrees {
		if strings.TrimSpace(linked) == "" {
			continue
		}
		absLinked, err := filepath.Abs(linked)
		if err != nil {
			continue
		}
		if isForbiddenSecretPath(absLinked) {
			return nil, fmt.Errorf("refused to mount sensitive path %q inside sandbox", absLinked)
		}
		args = append(args, "--bind", absLinked, absLinked)
	}

	for _, ro := range cfg.ExtraReadOnly {
		if strings.TrimSpace(ro) == "" {
			continue
		}
		if isForbiddenSecretPath(ro) {
			return nil, fmt.Errorf("refused to mount sensitive path %q inside sandbox", ro)
		}
		args = append(args, "--ro-bind-try", ro, ro)
	}

	if sock := strings.TrimSpace(cfg.RootlessSocketPath); sock != "" {
		cleanSock := filepath.ToSlash(filepath.Clean(sock))
		if isForbiddenSecretPath(cleanSock) || !strings.HasPrefix(cleanSock, "/run/user/") {
			return nil, fmt.Errorf("refused to bind non-rootless container socket %q inside sandbox", sock)
		}
		args = append(args, "--bind-try", cleanSock, cleanSock)
	}

	args = append(args, "--")
	args = append(args, command...)
	return args, nil
}

// WrapCommand wraps a shell command inside `bwrap` on Linux (or returns the direct command in macOS desktop dev mode).
func WrapCommand(cfg BwrapConfig, command []string) (bin string, args []string, sandboxed bool, err error) {
	bwrapArgs, err := BuildBwrapArgs(cfg, command)
	if err != nil {
		return "", nil, false, err
	}
	if runtime.GOOS == "linux" {
		if bwrapBin, lookErr := exec.LookPath("bwrap"); lookErr == nil {
			return bwrapBin, bwrapArgs, true, nil
		}
		if cfg.EnforceLinux {
			return "", nil, false, fmt.Errorf("bwrap binary not found on Linux host (required when EnforceLinux=true)")
		}
	}
	return command[0], command[1:], false, nil
}

func isForbiddenSecretPath(p string) bool {
	norm := filepath.ToSlash(filepath.Clean(p))
	forbidden := []string{
		"/.claude",
		"/.gemini",
		"/.ssh",
		"/etc/darkfactory",
		"/var/lib/darkfactory",
		"/var/run/docker.sock",
	}
	for _, bad := range forbidden {
		if norm == bad || strings.HasSuffix(norm, bad) || strings.Contains(norm, bad+"/") {
			return true
		}
	}
	return false
}
