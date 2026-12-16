package tmux

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/creack/pty"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/mux"
)

// Adapter implements mux.SessionBackend on top of tmux (isolated socket name or path when configured).
type Adapter struct {
	SocketName string // optional `-L <socket>` isolating darkfactory tmux sessions
	SocketPath string // optional `-S <path>` explicit Unix socket path (preferred over SocketName)
}

// NewAdapter constructs a tmux session backend.
func NewAdapter(socketName string) *Adapter {
	return &Adapter{SocketName: socketName}
}

func (a *Adapter) Name() string { return "tmux" }

func (a *Adapter) baseArgs(extra ...string) []string {
	var args []string
	if a.SocketPath != "" {
		args = append(args, "-S", a.SocketPath)
	} else if a.SocketName != "" {
		args = append(args, "-L", a.SocketName)
	}
	return append(args, extra...)
}

func tmuxBinary() string {
	if p := harness.ResolveBinary("tmux", ""); p != "" {
		return p
	}
	return "tmux"
}

func (a *Adapter) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, tmuxBinary(), a.baseArgs(args...)...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("tmux %v failed: %w (%s)", args, err, strings.TrimSpace(errBuf.String()))
	}
	return out.String(), nil
}

func (a *Adapter) Ping(ctx context.Context) error {
	if harness.ResolveBinary("tmux", "") == "" {
		return fmt.Errorf("tmux not found in PATH or standard directories")
	}
	return nil
}

func (a *Adapter) CreateSession(ctx context.Context, req mux.CreateSessionReq) (mux.SessionHandle, error) {
	name := sanitizeSessionName(req.Name)
	if name == "" {
		name = fmt.Sprintf("df_%d", time.Now().UnixNano())
	}
	args := []string{"new-session", "-d", "-s", name}
	if req.Workdir != "" {
		args = append(args, "-c", req.Workdir)
	}
	if req.Cols > 0 {
		args = append(args, "-x", strconv.Itoa(req.Cols))
	}
	if req.Rows > 0 {
		args = append(args, "-y", strconv.Itoa(req.Rows))
	}
	for k, v := range req.Env {
		args = append(args, "-e", fmt.Sprintf("%s=%s", k, v))
	}
	if len(req.Command) > 0 {
		args = append(args, req.Command...)
	}
	if _, err := a.run(ctx, args...); err != nil {
		return mux.SessionHandle{}, err
	}
	return mux.SessionHandle{
		Backend:   "tmux",
		SessionID: name,
		State:     "working",
	}, nil
}

func (a *Adapter) ListSessions(ctx context.Context) ([]mux.SessionHandle, error) {
	out, err := a.run(ctx, "list-sessions", "-F", "#{session_name}")
	if err != nil {
		// tmux exits non-zero when no server/sessions exist yet.
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "error connecting") {
			return nil, nil
		}
		return nil, err
	}
	var res []mux.SessionHandle
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		res = append(res, mux.SessionHandle{
			Backend:   "tmux",
			SessionID: line,
			State:     "working",
		})
	}
	return res, nil
}

func (a *Adapter) SendInput(ctx context.Context, sessionID string, text string) error {
	// Send literal text followed by Enter if newline terminated.
	hasNL := strings.HasSuffix(text, "\n")
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed != "" {
		if _, err := a.run(ctx, "send-keys", "-t", sessionID, "-l", trimmed); err != nil {
			return err
		}
	}
	if hasNL {
		if _, err := a.run(ctx, "send-keys", "-t", sessionID, "Enter"); err != nil {
			return err
		}
	}
	return nil
}

func (a *Adapter) Interrupt(ctx context.Context, sessionID string) error {
	_, err := a.run(ctx, "send-keys", "-t", sessionID, "C-c")
	return err
}

func (a *Adapter) CaptureSnapshot(ctx context.Context, sessionID string, lines int) (string, error) {
	if lines <= 0 {
		lines = 120
	}
	return a.run(ctx, "capture-pane", "-t", sessionID, "-p", "-S", fmt.Sprintf("-%d", lines))
}

func (a *Adapter) AttachPTY(ctx context.Context, sessionID string, cols, rows int) (io.ReadWriteCloser, error) {
	if cols <= 0 {
		cols = 100
	}
	if rows <= 0 {
		rows = 30
	}
	cmd := exec.CommandContext(ctx, tmuxBinary(), a.baseArgs("attach-session", "-t", sessionID)...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
	if err != nil {
		return nil, fmt.Errorf("pty attach tmux %s: %w", sessionID, err)
	}
	return &tmuxPTY{ptmx: ptmx, cmd: cmd}, nil
}

func (a *Adapter) SubscribeEvents(ctx context.Context) (<-chan mux.BackendEvent, error) {
	ch := make(chan mux.BackendEvent, 32)
	go func() {
		defer close(ch)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		known := map[string]bool{}
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				list, err := a.ListSessions(ctx)
				if err != nil {
					continue
				}
				seen := map[string]bool{}
				for _, s := range list {
					seen[s.SessionID] = true
					known[s.SessionID] = true
				}
				for id := range known {
					if !seen[id] {
						delete(known, id)
						select {
						case ch <- mux.BackendEvent{Backend: "tmux", SessionID: id, State: "exited"}:
						case <-ctx.Done():
							return
						}
					}
				}
			}
		}
	}()
	return ch, nil
}

func (a *Adapter) KillSession(ctx context.Context, sessionID string) error {
	_, err := a.run(ctx, "kill-session", "-t", sessionID)
	return err
}

type tmuxPTY struct {
	ptmx *os.File
	cmd  *exec.Cmd
}

func (p *tmuxPTY) Read(b []byte) (int, error)  { return p.ptmx.Read(b) }
func (p *tmuxPTY) Write(b []byte) (int, error) { return p.ptmx.Write(b) }
func (p *tmuxPTY) Close() error {
	err := p.ptmx.Close()
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	_ = p.cmd.Wait()
	return err
}

func sanitizeSessionName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
