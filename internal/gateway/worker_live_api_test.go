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

func TestInspectLiveVerification_PriorAttemptsAndFailedCheckDetails(t *testing.T) {
	wsBase := t.TempDir()
	jobID := "job_retry_ux_01"
	verifyDir := filepath.Join(wsBase, "logs", jobID+".verify")
	if err := os.MkdirAll(verifyDir, 0o750); err != nil {
		t.Fatal(err)
	}

	failLog := strings.Join([]string{
		"=== bash scripts/tests/new-app.test.sh",
		"new-app tests: 211 passed, 21 failed",
		"FAILED: bash scripts/tests/new-app.test.sh",
		"=== pytest -q scripts/tests/test_ci_minutes.py",
		"E   AssertionError: expected terraform suite",
		"FAILED scripts/tests/test_ci_minutes.py::test_changed_runs_the_terraform_suite",
		"FAILED: uv run pytest -q scripts/tests/test_ci_minutes.py",
		"=== trailing passing test",
		"27 passed in 0.63s",
	}, "\n")
	if err := os.WriteFile(filepath.Join(verifyDir, "infra_script_tests__tf_guard__.log"), []byte(failLog), 0o640); err != nil {
		t.Fatal(err)
	}

	mainLog := `
=== [08:04:19] Running claude-max in /tmp/wt ===
initial changes

=== [08:11:00] Verifying attempt 1/3 (bash scripts/check-all.sh --changed · timeout 25m0s) ===
PASS  repository skills name only what exists  [0s]
PASS  services/game tests  [4s]
FAIL  coverage thresholds  [1s]   (log: /tmp/cov.log)
SUMMARY: 2 passed, 1 failed
  failed: coverage thresholds

=== [08:23:34] Running claude-max in /tmp/wt ===
Added 20 unit tests in services/game raising coverage to 76% without lowering the floor.

=== [08:24:27] Verifying attempt 2/3 (bash scripts/check-all.sh --changed · timeout 25m0s) ===
PASS  repository skills name only what exists  [0s]
FAIL  infra script tests (tf guard)  [12s]
`

	v := inspectLiveVerification(context.Background(), wsBase, jobID, "/tmp/wt", "verifying", mainLog, nil)
	if v == nil {
		t.Fatalf("expected non-nil verification")
	}
	if len(v.PriorAttempts) != 1 {
		t.Fatalf("expected 1 prior attempt, got %+v", v.PriorAttempts)
	}
	pa := v.PriorAttempts[0]
	if pa.Attempt != 1 || pa.PassedCount != 2 || pa.FailedCount != 1 {
		t.Fatalf("unexpected prior attempt counts: %+v", pa)
	}
	if len(pa.FailedChecks) != 1 || pa.FailedChecks[0] != "coverage thresholds" {
		t.Fatalf("expected coverage thresholds in FailedChecks, got %+v", pa.FailedChecks)
	}
	if !strings.Contains(pa.AgentFixNote, "raising coverage to 76%") {
		t.Fatalf("expected AgentFixNote captured, got %q", pa.AgentFixNote)
	}

	var failedCheck *VerifyCheckItem
	for i := range v.Checks {
		if v.Checks[i].Status == "fail" {
			failedCheck = &v.Checks[i]
			break
		}
	}
	if failedCheck == nil {
		t.Fatalf("expected failed check in Checks, got %+v", v.Checks)
	}
	if !strings.Contains(failedCheck.FailureSummary, "new-app.test.sh") || !strings.Contains(failedCheck.FailureSummary, "test_ci_minutes.py") {
		t.Fatalf("expected both sub-failures in FailureSummary, got %q", failedCheck.FailureSummary)
	}
	if !strings.Contains(failedCheck.FailureExcerpt, "AssertionError") {
		t.Fatalf("expected AssertionError in FailureExcerpt, got %q", failedCheck.FailureExcerpt)
	}
}
