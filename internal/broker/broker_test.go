package broker

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

type mockMuxBackend struct {
	mu       sync.Mutex
	sessions map[string]mux.SessionHandle
	snapshot map[string]string
	inputs   []string
	nextID   int
}

func newMockMuxBackend() *mockMuxBackend {
	return &mockMuxBackend{
		sessions: map[string]mux.SessionHandle{},
		snapshot: map[string]string{},
	}
}

func (m *mockMuxBackend) Name() string               { return "herdr" }
func (m *mockMuxBackend) Ping(context.Context) error { return nil }
func (m *mockMuxBackend) CreateSession(_ context.Context, req mux.CreateSessionReq) (mux.SessionHandle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	id := req.Name
	if id == "" {
		id = "sess"
	}
	h := mux.SessionHandle{Backend: "herdr", SessionID: id, State: "working"}
	m.sessions[id] = h
	return h, nil
}
func (m *mockMuxBackend) ListSessions(context.Context) ([]mux.SessionHandle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]mux.SessionHandle, 0, len(m.sessions))
	for _, h := range m.sessions {
		out = append(out, h)
	}
	return out, nil
}
func (m *mockMuxBackend) SendInput(_ context.Context, _ string, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inputs = append(m.inputs, text)
	return nil
}
func (m *mockMuxBackend) Interrupt(context.Context, string) error { return nil }
func (m *mockMuxBackend) CaptureSnapshot(_ context.Context, id string, _ int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot[id], nil
}
func (m *mockMuxBackend) AttachPTY(context.Context, string, int, int) (io.ReadWriteCloser, error) {
	return nil, nil
}
func (m *mockMuxBackend) SubscribeEvents(context.Context) (<-chan mux.BackendEvent, error) {
	return nil, nil
}
func (m *mockMuxBackend) KillSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
	return nil
}

func initTempGitRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test Bot",
			"GIT_AUTHOR_EMAIL=bot@example.invalid",
			"GIT_COMMITTER_NAME=Test Bot",
			"GIT_COMMITTER_EMAIL=bot@example.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s: %v (%s)", args, dir, err, string(out))
		}
	}
	git("init", "-b", "main")
	for rel, body := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("commit", "-m", "initial")
}

func TestIsolatedWorkloadLinkedWorktreesPolicyGateDriftAndAutoFailover(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Test Bot")
	t.Setenv("GIT_AUTHOR_EMAIL", "bot@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test Bot")
	t.Setenv("GIT_COMMITTER_EMAIL", "bot@example.invalid")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/fake-agent.sock")
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret-should-be-scrubbed")

	root := t.TempDir()
	primaryRepo := filepath.Join(root, "repos", "billing-api")
	siblingRepo := filepath.Join(root, "repos", "shared-protos")

	initTempGitRepo(t, siblingRepo, map[string]string{
		"payments.proto": "syntax = \"proto3\";\n",
	})
	initTempGitRepo(t, primaryRepo, map[string]string{
		"README.md": "# billing-api\n",
		".darkfactory/pipeline.yaml": `version: 1
service: billing-api
worktree:
  default_base_branch: main
  linked_repos:
    - repo: org/shared-protos
      branch_strategy: match_or_default
models:
  default: claude-max
  auto_failover: true
guardrails:
  require_approval_patterns:
    - "prisma migrate deploy"
`,
	})

	st, err := store.Open(filepath.Join(root, "state.db"), filepath.Join(root, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	taskEng := tasks.NewEngine(st, 15*time.Minute)
	mockMux := newMockMuxBackend()

	var alerts []string
	var alertsMu sync.Mutex
	alertFn := func(_ context.Context, _ int, _, title, _, _ string) {
		alertsMu.Lock()
		alerts = append(alerts, title)
		alertsMu.Unlock()
	}

	b := NewLocalBroker(
		2001, "eng1@example.invalid", "eng-one",
		filepath.Join(root, "workdir"), "/usr/local/bin/df",
		filepath.Join(root, "broker.sock"), "https://df.tailnet.ts.net",
		st, taskEng, map[string]mux.SessionBackend{"herdr": mockMux}, alertFn, false,
	)
	b.RepoMap["org/billing-api"] = primaryRepo
	b.RepoMap["org/shared-protos"] = siblingRepo

	ctx := context.Background()
	// Create a peer task locking internal/auth/** to verify live runtime scope-drift detection.
	peerTask, err := taskEng.CreateTask(ctx, tasks.Caller{UID: 2002, Login: "eng2@example.invalid", IsHuman: true}, tasks.CreateTaskReq{
		ID:         "DF-PEER",
		Repo:       "org/billing-api",
		Title:      "Auth refactor",
		ScopePaths: []string{"internal/auth/**"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := taskEng.ClaimTask(ctx, tasks.Caller{UID: 2002, Login: "eng2@example.invalid", RunID: "run_peer", Runner: harness.RunnerClaudeMax}, peerTask.ID, 15*time.Minute, "df/peer"); err != nil {
		t.Fatal(err)
	}

	// Create main task for eng1.
	myTask, err := taskEng.CreateTask(ctx, tasks.Caller{UID: 2001, Login: "eng1@example.invalid", IsHuman: true}, tasks.CreateTaskReq{
		ID:           "DF-ISO1",
		Repo:         "org/billing-api",
		Title:        "Checkout idempotency",
		SpecMarkdown: "Add idempotency key store",
		ScopePaths:   []string{"internal/payments/**"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Spawn isolated workload with network isolation + linked sibling repo.
	run, err := b.SpawnRun(ctx, SpawnRunReq{
		TaskID:         myTask.ID,
		Repo:           "org/billing-api",
		Title:          "Checkout idempotency",
		IsolateNetwork: true,
		SimulateOnly:   true,
	})
	if err != nil {
		t.Fatalf("SpawnRun failed: %v", err)
	}

	// Verify primary worktree, linked sibling worktree, and isolation manifest.
	manifest, err := sandbox.ReadIsolationManifest(run.WorktreePath, run.ID)
	if err != nil {
		t.Fatalf("ReadIsolationManifest failed: %v", err)
	}
	if manifest.NetworkMode != "isolated" || len(manifest.LinkedWorktrees) != 1 {
		t.Fatalf("expected isolated network and 1 linked worktree, got %+v", manifest)
	}
	if _, err := os.Stat(filepath.Join(manifest.LinkedWorktrees[0], "payments.proto")); err != nil {
		t.Fatalf("expected linked sibling worktree checkout to exist: %v", err)
	}
	for _, key := range []string{"SSH_AUTH_SOCK", "DOCKER_HOST", "AWS_SECRET_ACCESS_KEY"} {
		if !slices.Contains(manifest.ScrubbedEnvKeys, key) {
			t.Fatalf("expected %s in scrubbed env audit list, got %v", key, manifest.ScrubbedEnvKeys)
		}
	}
	if !slices.Contains(manifest.ApprovalPatterns, "prisma migrate deploy") {
		t.Fatalf("expected repo guardrail pattern in manifest, got %v", manifest.ApprovalPatterns)
	}

	// 2. Policy gate blocks repo guardrail command via SendInput -> creates Approval + approval_hold.
	if err := b.SendInput(ctx, run.ID, "npx prisma migrate deploy"); err == nil || !strings.Contains(err.Error(), "approval_required") {
		t.Fatalf("expected SendInput to block guardrail command, got %v", err)
	}
	pausedRun, _ := st.GetRun(ctx, run.ID)
	if pausedRun.State != "blocked_approval" {
		t.Fatalf("expected run in blocked_approval, got %s", pausedRun.State)
	}
	heldTask, _ := taskEng.GetTask(ctx, myTask.ID)
	if heldTask.LeaseMode != tasks.LeaseApprovalHold {
		t.Fatalf("expected task lease in approval_hold, got %s", heldTask.LeaseMode)
	}

	// Resume run cleanly before testing autonomous supervisor.
	if err := b.ResumeRun(ctx, run.ID); err != nil {
		t.Fatalf("ResumeRun failed: %v", err)
	}

	// 3. Simulate dirty file edit colliding with peer lock + rate-limit message in multiplexer snapshot.
	driftFile := filepath.Join(run.WorktreePath, "internal", "auth", "token.go")
	_ = os.MkdirAll(filepath.Dir(driftFile), 0o755)
	_ = os.WriteFile(driftFile, []byte("package auth\n// accidental edit\n"), 0o644)

	mockMux.mu.Lock()
	mockMux.snapshot[run.BackendSessionID] = "Error: 5-hour limit reached on claude-max (429 Too Many Requests)"
	mockMux.mu.Unlock()

	rep := b.SupervisorTick(ctx)
	if rep.HeartbeatsSent != 1 {
		t.Fatalf("expected 1 heartbeat sent, got %+v", rep)
	}
	if !slices.Contains(rep.DriftDetected, run.ID) {
		t.Fatalf("expected supervisor to detect scope-drift on %s, got %+v", run.ID, rep)
	}
	if !slices.Contains(rep.AutoFailovers, run.ID) {
		t.Fatalf("expected supervisor to trigger automatic rate-limit failover on %s, got %+v", run.ID, rep)
	}

	// Verify run automatically failed over to gemini-ultra and preserved the task lease!
	afterRun, _ := st.GetRun(ctx, run.ID)
	if afterRun.ActiveRunner != harness.RunnerGeminiUltra {
		t.Fatalf("expected automatic failover to gemini-ultra, got %s", afterRun.ActiveRunner)
	}
	afterTask, _ := taskEng.GetTask(ctx, myTask.ID)
	if afterTask.ClaimedByRunID != run.ID || !slices.Contains(afterTask.Labels, "scope-drift") {
		t.Fatalf("expected preserved lease + scope-drift label, got %+v", afterTask)
	}

	// 4. Verify native PreToolUse Claude hook was installed inside the isolated worktree.
	if manifest.GuardHookPath == "" {
		t.Fatal("expected guard_hook_path recorded in isolation.json")
	}
	if hookRaw, err := os.ReadFile(manifest.GuardHookPath); err != nil || !strings.Contains(string(hookRaw), "guard --claude-hook") {
		t.Fatalf("expected valid PreToolUse hook file at %s, err=%v", manifest.GuardHookPath, err)
	}

	// 5. Dirty worktree teardown refuses unless forced; manual checkpoint + clean teardown succeeds!
	_ = os.WriteFile(filepath.Join(run.WorktreePath, "dirty.txt"), []byte("unsaved\n"), 0o644)
	if _, err := b.TeardownRun(ctx, run.ID, false); err == nil || !strings.Contains(err.Error(), "worktree_dirty") {
		t.Fatalf("expected TeardownRun(force=false) to refuse dirty worktree, got %v", err)
	}
	cp, err := b.CreateCheckpoint(ctx, run.ID, "pre-teardown")
	if err != nil || !cp.Created || cp.SHA == "" {
		t.Fatalf("CreateCheckpoint failed: %+v err=%v", cp, err)
	}
	td, err := b.TeardownRun(ctx, run.ID, false)
	if err != nil || !td.WorktreeRemoved || td.State != "stopped" {
		t.Fatalf("expected clean TeardownRun to succeed after checkpoint, got %+v err=%v", td, err)
	}
}
