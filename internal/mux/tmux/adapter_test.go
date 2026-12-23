package tmux

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/mux"
)

func TestTmuxAdapterRealSessionLifecycleAndPTY(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}

	sockDir, err := os.MkdirTemp("/tmp", "dft")
	if err != nil {
		t.Fatal(err)
	}
	ad := &Adapter{SocketPath: filepath.Join(sockDir, "tmux.sock")}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-S", ad.SocketPath, "kill-server").Run()
		_ = os.RemoveAll(sockDir)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := ad.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	h, err := ad.CreateSession(ctx, mux.CreateSessionReq{
		Name:    "test-agent",
		Workdir: t.TempDir(),
		Command: []string{"/bin/sh"},
		Cols:    100,
		Rows:    30,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	defer ad.KillSession(context.Background(), h.SessionID)

	if err := ad.SendInput(ctx, h.SessionID, "echo DARKFACTORY_TMUX_OK\n"); err != nil {
		if strings.Contains(err.Error(), "Operation not permitted") {
			t.Skipf("sandbox blocks local tmux unix socket connect: %v", err)
		}
		t.Fatalf("SendInput: %v", err)
	}

	// Poll briefly for shell output in snapshot.
	found := false
	for i := 0; i < 20; i++ {
		snap, err := ad.CaptureSnapshot(ctx, h.SessionID, 40)
		if err == nil && strings.Contains(snap, "DARKFACTORY_TMUX_OK") {
			found = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !found {
		t.Fatal("expected DARKFACTORY_TMUX_OK in tmux snapshot")
	}

	// Verify real PTY attach reads bytes cleanly.
	pt, err := ad.AttachPTY(ctx, h.SessionID, 80, 24)
	if err != nil {
		t.Fatalf("AttachPTY: %v", err)
	}
	buf := make([]byte, 512)
	n, err := pt.Read(buf)
	_ = pt.Close()
	if err != nil || n == 0 {
		t.Fatalf("expected non-empty PTY read from tmux attach, n=%d err=%v", n, err)
	}

	list, err := ad.ListSessions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 tmux session, got %+v err=%v", list, err)
	}
}
