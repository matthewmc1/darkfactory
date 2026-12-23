package gateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInspectLiveVerification_CheckAllWithActiveSubLog(t *testing.T) {
	wsBase := t.TempDir()
	jobID := "job_verify_live_01"
	verifyDir := filepath.Join(wsBase, "logs", jobID+".verify")
	if err := os.MkdirAll(verifyDir, 0o750); err != nil {
		t.Fatal(err)
	}

	// Write meta.json with current test PID (guaranteed alive so active check is detected as running).
	meta, _ := json.Marshal(verifyMetaFile{
		Command:     "bash scripts/check-all.sh --changed",
		Worktree:    "/tmp/wt",
		PID:         os.Getpid(),
		Attempt:     2,
		MaxAttempts: 3,
		StartedAt:   time.Now().UTC().Add(-95 * time.Second).Format(time.RFC3339Nano),
	})
	if err := os.WriteFile(filepath.Join(verifyDir, "meta.json"), meta, 0o640); err != nil {
		t.Fatal(err)
	}

	// Earlier completed check log.
	earlierPath := filepath.Join(verifyDir, "cost_labels__app__env__component_on_every_resource__.log")
	if err := os.WriteFile(earlierPath, []byte("ok 142 resources\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	older := time.Now().Add(-30 * time.Second)
	_ = os.Chtimes(earlierPath, older, older)

	// Currently executing check log (newest mtime, not yet in stdout PASS/FAIL).
	activePath := filepath.Join(verifyDir, "infra_script_tests__tf_guard__credential__CI_policy__.log")
	activeLog := "=== uv run --python 3.12 --with pytest --with pyyaml pytest -q services/hello services/prefect\n" +
		"........................................................................ [ 42%]\n" +
		"......................\n"
	if err := os.WriteFile(activePath, []byte(activeLog), 0o640); err != nil {
		t.Fatal(err)
	}

	mainLog := `
=== [22:41:00] Running claude-max in /tmp/wt ===
edited 3 files

=== [22:42:00] Verifying attempt 2/3 (bash scripts/check-all.sh --changed) ===
PASS cost labels (app, env, component on every resource) [4s]
FAIL YAML parses (.github, cloudbuild) [1s] (log: /tmp/x.log)
`

	v := inspectLiveVerification(context.Background(), wsBase, jobID, "/tmp/wt", "verifying", mainLog, nil)
	if v == nil {
		t.Fatalf("expected non-nil verification state")
	}
	if v.Attempt != 2 || v.MaxAttempts != 3 {
		t.Fatalf("expected attempt 2/3, got %d/%d", v.Attempt, v.MaxAttempts)
	}
	if v.PassedCount != 1 || v.FailedCount != 1 || v.RunningCount != 1 {
		t.Fatalf("unexpected counts pass=%d fail=%d running=%d checks=%+v", v.PassedCount, v.FailedCount, v.RunningCount, v.Checks)
	}
	if !strings.Contains(v.ActiveCheck, "infra script tests") {
		t.Fatalf("expected active check to be infra script tests, got %q", v.ActiveCheck)
	}
	if v.ActiveProgress != "42%" {
		t.Fatalf("expected ActiveProgress 42%%, got %q", v.ActiveProgress)
	}
	if !strings.Contains(v.ActiveLogTail, "[ 42%]") {
		t.Fatalf("expected ActiveLogTail to contain pytest progress, got %q", v.ActiveLogTail)
	}
	if len(v.Checks) != 3 || v.Checks[0].Status != "running" || v.Checks[1].Status != "fail" || v.Checks[2].Status != "pass" {
		t.Fatalf("expected checks sorted running -> fail -> pass, got %+v", v.Checks)
	}
}

func TestInspectLiveVerification_GoTestStreaming(t *testing.T) {
	wsBase := t.TempDir()
	mainLog := `
=== [22:45:00] Verifying attempt 1/3 (go test -v ./...) ===
=== RUN   TestStoreClaim
--- PASS: TestStoreClaim (0.04s)
=== RUN   TestFactoryLoop
--- FAIL: TestFactoryLoop (1.20s)
ok  	github.com/matthewmc1/darkfactory/internal/store	0.42s
`
	v := inspectLiveVerification(context.Background(), wsBase, "job_go_test", "", "verifying", mainLog, nil)
	if v == nil {
		t.Fatalf("expected non-nil verification state")
	}
	if v.Command != "go test -v ./..." {
		t.Fatalf("unexpected command: %q", v.Command)
	}
	if v.PassedCount != 2 || v.FailedCount != 1 {
		t.Fatalf("expected 2 passed and 1 failed, got pass=%d fail=%d checks=%+v", v.PassedCount, v.FailedCount, v.Checks)
	}
	if !strings.Contains(v.ActiveLogTail, "TestFactoryLoop") {
		t.Fatalf("expected ActiveLogTail to include go test output, got %q", v.ActiveLogTail)
	}
}

func TestCompactCommandLineAndPsElapsed(t *testing.T) {
	if got := compactCommandLine("uv run --python 3.12 --with pytest --with pyyaml pytest -q services/hello services/prefect"); got != "pytest -q services/hello services/prefect" {
		t.Fatalf("unexpected compact command: %q", got)
	}
	if got := parsePsElapsed("06:52"); got != 412 {
		t.Fatalf("expected 412s for 06:52, got %d", got)
	}
	if got := parsePsElapsed("1:02:03"); got != 3723 {
		t.Fatalf("expected 3723s for 1:02:03, got %d", got)
	}
}
