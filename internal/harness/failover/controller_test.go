package failover

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/harness/antigravity"
	"github.com/matthewmc1/darkfactory/internal/harness/claude"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

type fakeBackend struct {
	created []mux.CreateSessionReq
	killed  []string
	nextSeq int
}

func (f *fakeBackend) Name() string               { return "herdr" }
func (f *fakeBackend) Ping(context.Context) error { return nil }
func (f *fakeBackend) CreateSession(_ context.Context, req mux.CreateSessionReq) (mux.SessionHandle, error) {
	f.nextSeq++
	f.created = append(f.created, req)
	return mux.SessionHandle{Backend: "herdr", SessionID: "t_next", State: "working"}, nil
}
func (f *fakeBackend) ListSessions(context.Context) ([]mux.SessionHandle, error)             { return nil, nil }
func (f *fakeBackend) SendInput(context.Context, string, string) error                       { return nil }
func (f *fakeBackend) Interrupt(context.Context, string) error                               { return nil }
func (f *fakeBackend) CaptureSnapshot(context.Context, string, int) (string, error)          { return "", nil }
func (f *fakeBackend) AttachPTY(context.Context, string, int, int) (io.ReadWriteCloser, error) { return nil, nil }
func (f *fakeBackend) SubscribeEvents(context.Context) (<-chan mux.BackendEvent, error)      { return nil, nil }
func (f *fakeBackend) KillSession(_ context.Context, id string) error {
	f.killed = append(f.killed, id)
	return nil
}

func TestAutomaticFailoverWIPCheckpointHandoffLeasePreservationAndCircuitBreaker(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_AUTHOR_NAME", "Test Bot")
	t.Setenv("GIT_AUTHOR_EMAIL", "bot@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test Bot")
	t.Setenv("GIT_COMMITTER_EMAIL", "bot@example.invalid")

	gitRun := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
	gitRun(repo, "init", "-b", "main")
	_ = os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644)
	gitRun(repo, "add", "-A")
	gitRun(repo, "commit", "-m", "initial")

	wt := filepath.Join(root, "wt1")
	if _, err := sandbox.ProvisionWorktree(context.Background(), repo, "main", "df/feat-failover", wt, 20000, "df-1", ""); err != nil {
		t.Fatalf("ProvisionWorktree: %v", err)
	}
	// Simulate partial dirty edit + local Claude transcript before rate limit hits.
	_ = os.WriteFile(filepath.Join(wt, "payments.go"), []byte("package main\n// partial edit\n"), 0o644)

	st, err := store.Open(filepath.Join(root, "state.db"), filepath.Join(root, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	taskEng := tasks.NewEngine(st, 15*time.Minute)
	ctx := context.Background()

	tk, err := taskEng.CreateTask(ctx, tasks.Caller{UID: 1001, Login: "eng1@example.invalid", IsHuman: true}, tasks.CreateTaskReq{
		ID:           "DF-99",
		Repo:         "org/billing-api",
		Title:        "Add payments handler",
		SpecMarkdown: "Implement payment handler with idempotency",
		ScopePaths:   []string{"payments.go"},
	})
	if err != nil {
		t.Fatal(err)
	}

	run := &store.Run{
		ID:               "run_failover_1",
		TaskID:           tk.ID,
		OwnerUID:         1001,
		OwnerLogin:       "eng1@example.invalid",
		Repo:             "org/billing-api",
		Branch:           "df/feat-failover",
		WorktreePath:     wt,
		Title:            tk.Title,
		Prompt:           tk.SpecMarkdown,
		Backend:          "herdr",
		BackendSessionID: "t_claude_1",
		ActiveRunner:     harness.RunnerClaudeMax,
		ActiveModel:      "claude-opus",
		State:            "working",
		ComposeProject:   "df-1",
	}
	if err := st.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if _, err := taskEng.ClaimTask(ctx, tasks.Caller{UID: 1001, Login: "eng1@example.invalid", RunID: run.ID, Runner: harness.RunnerClaudeMax}, tk.ID, 15*time.Minute, run.Branch); err != nil {
		t.Fatal(err)
	}

	stateDir := filepath.Join(wt, ".darkfactory", "state", run.ID)
	_ = os.MkdirAll(stateDir, 0o750)
	_ = os.WriteFile(filepath.Join(stateDir, "claude-transcript.jsonl"),
		[]byte(`{"ts":"2026-12-08T21:00:00Z","role":"assistant","summary":"Created payments.go scaffold"}`+"\n"), 0o600)

	now := time.Date(2026, 12, 8, 21, 10, 0, 0, time.UTC)
	var alertTitles []string
	ctrl := &Controller{
		Store:          st,
		TaskEngine:     taskEng,
		MaxAutoPerHour: 2,
		Adapters: map[string]harness.AgentAdapter{
			harness.RunnerClaudeMax:   claude.NewAdapter(),
			harness.RunnerGeminiUltra: antigravity.NewAdapter(),
		},
		NowFn: func() time.Time { return now },
		OnRedactedAlert: func(_ context.Context, _ int, _, title, body, _ string) {
			// Verify redacted alert never leaks file names or code.
			if strings.Contains(body, "payments.go") || strings.Contains(body, "partial edit") {
				t.Errorf("redacted alert leaked code context: %s", body)
			}
			alertTitles = append(alertTitles, title)
		},
	}

	fb := &fakeBackend{}

	// Failover #1: claude-max -> gemini-ultra (with dirty edit -> WIP checkpoint + deterministic handoff).
	res1, err := ctrl.SwitchModel(ctx, fb, run.ID, "", "main", "claude-max 5-hour quota reached", true)
	if err != nil {
		t.Fatalf("failover #1 failed: %v", err)
	}
	if res1.ToRunner != harness.RunnerGeminiUltra || !res1.WIPCreated || res1.CheckpointSHA == "" {
		t.Fatalf("unexpected failover #1 result: %+v", res1)
	}
	handoffRaw, err := os.ReadFile(res1.HandoffPath)
	if err != nil || !strings.Contains(string(handoffRaw), "Created payments.go scaffold") || !strings.Contains(string(handoffRaw), "payments.go") {
		t.Fatalf("expected deterministic handoff content, got %q err=%v", string(handoffRaw), err)
	}

	// Verify shared task lease & scope lock remained intact and label flipped to runner:gemini-ultra.
	tkAfter, _ := taskEng.GetTask(ctx, tk.ID)
	if tkAfter.ClaimedByRunID != run.ID || len(tkAfter.ActiveLocks) != 1 || !slices.Contains(tkAfter.Labels, "runner:gemini-ultra") {
		t.Fatalf("expected uninterrupted lease & runner:gemini-ultra label, got %+v", tkAfter)
	}

	// Failover #2 (within same hour): gemini-ultra -> claude-max succeeds.
	now = now.Add(5 * time.Minute)
	if _, err := ctrl.SwitchModel(ctx, fb, run.ID, "", "main", "gemini-ultra quota reached", true); err != nil {
		t.Fatalf("failover #2 failed: %v", err)
	}

	// Failover #3 (within same hour): circuit breaker MUST open -> rate_limited_all + approval_hold on task.
	now = now.Add(5 * time.Minute)
	_, err = ctrl.SwitchModel(ctx, fb, run.ID, "", "main", "claude-max quota still exhausted", true)
	if !errors.Is(err, ErrCircuitBreakerOpen) {
		t.Fatalf("expected ErrCircuitBreakerOpen on 3rd failover within 1h, got %v", err)
	}
	finalRun, _ := st.GetRun(ctx, run.ID)
	if finalRun.State != "rate_limited_all" {
		t.Fatalf("expected run state rate_limited_all, got %s", finalRun.State)
	}
	finalTask, _ := taskEng.GetTask(ctx, tk.ID)
	if finalTask.LeaseMode != tasks.LeaseApprovalHold {
		t.Fatalf("expected task to enter approval_hold on dual exhaustion, got %s", finalTask.LeaseMode)
	}
	if len(alertTitles) < 3 {
		t.Fatalf("expected redacted alerts for failovers + breaker trip, got %v", alertTitles)
	}
}
