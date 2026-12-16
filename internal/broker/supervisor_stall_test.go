package broker

import (
	"context"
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
