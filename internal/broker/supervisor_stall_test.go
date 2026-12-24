package broker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestSupervisorDetectsStalledAgentSendsWakeNudgeThenFailsOver(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	mockMux := newMockMuxBackend()
	repoDir := t.TempDir()
	initTempGitRepo(t, repoDir, map[string]string{"README.md": "# test\n"})

	brk := NewLocalBroker(
		1001, "eng1@example.invalid", "eng1", t.TempDir(), "/bin/echo", "", "http://127.0.0.1:8443",
		st, eng, map[string]mux.SessionBackend{"herdr": mockMux}, nil, false,
	)
	brk.RepoMap["org/demo"] = repoDir
	defer brk.KeepAwake.Release()

	ctx := context.Background()
	opsCfg, _ := st.GetFactoryOpsConfig(ctx)
	opsCfg.KeepAwakeMode = "off" // keep unit test fast without real caffeinate child
	opsCfg.StallTimeoutMin = 5
	opsCfg.AutoNudgeOnStall = true
	opsCfg.AutoFailoverOnStall = true
	if err := st.SaveFactoryOpsConfig(ctx, &opsCfg); err != nil {
		t.Fatal(err)
	}

	run, err := brk.SpawnRun(ctx, SpawnRunReq{
		OwnerUID:     1001,
		OwnerLogin:   "eng1@example.invalid",
		Repo:         "org/demo",
		Title:        "Stall test run",
		Prompt:       "Do work",
		Runner:       "claude-max",
		Backend:      "herdr",
		SimulateOnly: true,
	})
	if err != nil {
		t.Fatalf("SpawnRun: %v", err)
	}

	mockMux.mu.Lock()
	mockMux.snapshot[run.BackendSessionID] = "waiting for input...\n$"
	mockMux.mu.Unlock()

	now := time.Now().UTC()
	brk.supState().nowFn = func() time.Time { return now }

	// Tick 1: records initial snapshot hash (not stalled yet).
	rep1 := brk.SupervisorTick(ctx)
	if len(rep1.StallsNudged) != 0 || len(rep1.AutoFailovers) != 0 {
		t.Fatalf("expected no stall on initial tick, got %+v", rep1)
	}

	// Advance clock past 5m stall threshold -> Strike 1 sends wake nudge via SendInput.
	now = now.Add(6 * time.Minute)
	rep2 := brk.SupervisorTick(ctx)
	if len(rep2.StallsNudged) != 1 || rep2.StallsNudged[0] != run.ID {
		t.Fatalf("expected wake nudge on strike 1, got %+v", rep2)
	}
	mockMux.mu.Lock()
	inputsCount := len(mockMux.inputs)
	mockMux.mu.Unlock()
	if inputsCount == 0 {
		t.Fatalf("expected SendInput wake nudge delivered to backend")
	}

	// Advance clock another 6m with output still frozen -> Strike 2 triggers automatic failover to gemini-ultra.
	now = now.Add(6 * time.Minute)
	rep3 := brk.SupervisorTick(ctx)
	if len(rep3.AutoFailovers) != 1 || rep3.AutoFailovers[0] != run.ID {
		t.Fatalf("expected auto-failover on strike 2, got %+v", rep3)
	}
	updated, err := st.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ActiveRunner != "gemini-ultra" {
		t.Fatalf("expected runner failed over to gemini-ultra, got %q", updated.ActiveRunner)
	}
}

func TestSupervisorReconcilesOrphanedStartingRunAndReleasesTask(t *testing.T) {
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eng := tasks.NewEngine(st, 0)
	mockMux := newMockMuxBackend()
	brk := NewLocalBroker(
		1001, "eng1@example.invalid", "eng1", t.TempDir(), "/bin/echo", "", "http://127.0.0.1:8443",
		st, eng, map[string]mux.SessionBackend{"tmux": mockMux}, nil, false,
	)
	defer brk.KeepAwake.Release()

	ctx := context.Background()
	opsCfg, _ := st.GetFactoryOpsConfig(ctx)
	opsCfg.KeepAwakeMode = "off"
	if err := st.SaveFactoryOpsConfig(ctx, &opsCfg); err != nil {
		t.Fatal(err)
	}

	caller := tasks.Caller{UID: 1001, Login: "eng1@example.invalid", RunID: "run_stuck_start", Runner: "claude-max"}
	if _, err := eng.CreateTask(ctx, caller, tasks.CreateTaskReq{
		ID:         "DF-201",
		Repo:       "matthewmc1/darkfactory",
		Title:      "Add structured latency percentiles",
		ScopePaths: []string{"internal/services/**"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.ClaimTask(ctx, caller, "DF-201", 15*time.Minute, "df/add-structured-latency-p"); err != nil {
		t.Fatal(err)
	}

	stuckRun := &store.Run{
		ID:           "run_stuck_start",
		TaskID:       "DF-201",
		OwnerUID:     1001,
		OwnerLogin:   "eng1@example.invalid",
		Repo:         "matthewmc1/darkfactory",
		Branch:       "df/add-structured-latency-p",
		WorktreePath: t.TempDir(),
		Title:        "Add structured latency percentiles",
		Backend:      "tmux",
		ActiveRunner: "claude-max",
		State:        "starting",
	}
	if err := st.CreateRun(ctx, stuckRun); err != nil {
		t.Fatal(err)
	}

	// Simulate 5 minutes elapsed while still stuck in `starting` with no tmux session.
	brk.supState().nowFn = func() time.Time { return time.Now().UTC().Add(5 * time.Minute) }
	rep := brk.SupervisorTick(ctx)
	if len(rep.ReconciledRuns) != 1 || rep.ReconciledRuns[0] != "run_stuck_start" {
		t.Fatalf("expected stuck starting run reconciled, got %+v", rep.ReconciledRuns)
	}
	updatedRun, err := st.GetRun(ctx, "run_stuck_start")
	if err != nil {
		t.Fatal(err)
	}
	if updatedRun.State != "failed" {
		t.Fatalf("expected run state failed after reconciliation, got %q", updatedRun.State)
	}
	releasedTask, err := eng.GetTask(ctx, "DF-201")
	if err != nil {
		t.Fatal(err)
	}
	if releasedTask.Status != "planned" {
		t.Fatalf("expected DF-201 released back to planned, got %q", releasedTask.Status)
	}
}

func TestFastCloneNodeModulesAndParseNpmCISubdir(t *testing.T) {
	if dir, ok := parseNpmCISubdir("npm --prefix web ci"); !ok || dir != "web" {
		t.Fatalf("expected web, got dir=%q ok=%v", dir, ok)
	}
	if dir, ok := parseNpmCISubdir("npm ci"); !ok || dir != "" {
		t.Fatalf("expected root dir, got dir=%q ok=%v", dir, ok)
	}
	if _, ok := parseNpmCISubdir("npm --prefix ../escape ci"); ok {
		t.Fatalf("expected parent traversal rejected")
	}

	base := t.TempDir()
	wt := t.TempDir()
	lockBody := []byte(`{"name":"web","lockfileVersion":3}`)
	for _, p := range []string{
		filepath.Join(base, "web", "node_modules", "pkg"),
		filepath.Join(wt, "web"),
	} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "web", "package-lock.json"), lockBody, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "web", "package-lock.json"), lockBody, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "web", "node_modules", "pkg", "index.js"), []byte("module.exports = 42;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	msg, cloned := tryFastCloneNodeModules(context.Background(), base, wt, "npm --prefix web ci")
	if !cloned || !strings.Contains(msg, "CoW cloned") {
		t.Fatalf("expected CoW clone fast-path, got cloned=%v msg=%q", cloned, msg)
	}
	if _, err := os.Stat(filepath.Join(wt, "web", "node_modules", "pkg", "index.js")); err != nil {
		t.Fatalf("expected cloned file in worktree: %v", err)
	}

	// Divergent package-lock.json must skip clone so fresh `npm ci` runs instead.
	wt2 := t.TempDir()
	_ = os.MkdirAll(filepath.Join(wt2, "web"), 0o755)
	_ = os.WriteFile(filepath.Join(wt2, "web", "package-lock.json"), []byte(`{"lockfileVersion":3,"diff":true}`), 0o644)
	if _, cloned2 := tryFastCloneNodeModules(context.Background(), base, wt2, "npm --prefix web ci"); cloned2 {
		t.Fatalf("expected mismatched lockfile to skip CoW clone")
	}
}
