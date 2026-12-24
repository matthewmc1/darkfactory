package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/matthewmc1/darkfactory/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeExecutor struct {
	mu       sync.Mutex
	attempts int
	prompts  []string
}

func (f *fakeExecutor) Execute(_ context.Context, workdir string, _ store.WorkerJob, runner, prompt string) (ExecResult, error) {
	f.mu.Lock()
	f.attempts++
	attempt := f.attempts
	f.prompts = append(f.prompts, prompt)
	f.mu.Unlock()

	// Attempt 1 writes a failing Go test so we prove automatic self-healing verification retries!
	content := "package demo\n\nfunc Hello() string { return \"wrong\" }\n"
	if attempt >= 2 {
		content = "package demo\n\nfunc Hello() string { return \"ok\" }\n"
	}
	if err := os.WriteFile(filepath.Join(workdir, "demo.go"), []byte(content), 0o644); err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Runner: runner, Summary: "updated demo.go"}, nil
}

func TestWorkerRunnerLeaseSelfHealingRetryCommitAndCleanup(t *testing.T) {
	// 1. Create a real temporary Go git repository with a unit test.
	repoDir := t.TempDir()
	runCmd := func(dir string, name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v failed: %v\n%s", name, args, err, string(out))
		}
	}
	runCmd(repoDir, "git", "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "go.mod"), []byte("module example.com/demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "demo.go"), []byte("package demo\n\nfunc Hello() string { return \"init\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "demo_test.go"), []byte("package demo\n\nimport \"testing\"\n\nfunc TestHello(t *testing.T) {\n\tif Hello() != \"ok\" { t.Fatalf(\"want ok, got %q\", Hello()) }\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCmd(repoDir, "git", "add", "-A")
	runCmd(repoDir, "git", "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-m", "initial")

	// 2. Spin up a real in-memory darkfactory Hub HTTP endpoint backed by SQLite store.
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	job, err := st.EnqueueWorkerJob(ctx, store.WorkerJob{
		RepoName:          "acme/demo",
		GitHubIssueNumber: 77,
		AppName:           "demo",
		Workstream:        "product",
		Title:             "Fix Hello return value",
		Prompt:            "Return ok from Hello().",
		ScopePaths:        []string{"acme/demo:demo.go"},
	})
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/workers/register", func(w http.ResponseWriter, r *http.Request) {
		var node store.WorkerNode
		_ = json.NewDecoder(r.Body).Decode(&node)
		saved, _ := st.UpsertWorkerNode(r.Context(), node)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "worker": saved})
	})
	mux.HandleFunc("POST /api/v1/workers/jobs/lease", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			WorkerID     string   `json:"worker_id"`
			Capabilities []string `json:"capabilities"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		leased, _ := st.LeaseNextWorkerJob(r.Context(), body.WorkerID, body.Capabilities)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "job": leased})
	})
	mux.HandleFunc("POST /api/v1/workers/jobs/{id}/complete", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var body struct {
			Status        string `json:"status"`
			RunID         string `json:"run_id"`
			PRNumber      int    `json:"pr_number"`
			PRURL         string `json:"pr_url"`
			ResultSummary string `json:"result_summary"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		updated, _ := st.CompleteWorkerJob(r.Context(), id, body.Status, body.RunID, body.PRNumber, body.PRURL, body.ResultSummary)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "job": updated})
	})
	hubClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)
			return rr.Result(), nil
		}),
	}

	// 3. Run Worker synchronously against Hub in DryRun mode with self-healing fake executor.
	var logBuf bytes.Buffer
	execMock := &fakeExecutor{}
	runner := NewRunner(Config{
		HubURL:           "http://hub.local",
		WorkerID:         "mac-worker-test",
		WorkspacesDir:    t.TempDir(),
		RepoPaths:        map[string]string{"acme/demo": repoDir},
		MaxSlots:         2,
		MaxVerifyRetries: 2,
		DryRun:           true,
		KeepAwakeMode:    "off",
		HTTPClient:       hubClient,
		LogWriter:        &logBuf,
	})
	runner.Executor = execMock

	if err := runner.RegisterOrHeartbeat(ctx); err != nil {
		t.Fatalf("RegisterOrHeartbeat: %v", err)
	}
	processed, err := runner.ProcessJobOnce(ctx)
	if err != nil || processed == nil || processed.ID != job.ID {
		t.Fatalf("ProcessJobOnce: processed=%+v err=%v", processed, err)
	}
	if execMock.attempts != 2 {
		t.Fatalf("expected 2 attempts (1 failed test + 1 self-healed pass), got %d (logs: %s)", execMock.attempts, logBuf.String())
	}
	if !strings.Contains(execMock.prompts[1], "want ok") {
		t.Fatalf("expected failing test output fed back into retry prompt, got: %s", execMock.prompts[1])
	}

	// Verify Hub job status transitioned to completed!
	jobs, err := st.ListWorkerJobs(ctx, "completed", 10)
	if err != nil || len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("expected job completed in Hub store, got %+v (logs: %s)", jobs, logBuf.String())
	}

	// Verify macOS LaunchAgent plist renders cleanly.
	plist := RenderLaunchdPlist("/usr/local/bin/df", "https://darkfactory.tail.ts.net", "mac-mini-01", 3, "/tmp/logs")
	if !strings.Contains(plist, "com.exothermlabs.darkfactory-worker") || !strings.Contains(plist, "https://darkfactory.tail.ts.net") {
		t.Fatalf("unexpected plist output: %s", plist)
	}
}

func TestVerificationTimeoutAndFailureDiagnostics(t *testing.T) {
	if got := resolveVerifyTimeout(true); got != 25*time.Minute {
		t.Fatalf("expected 25m full-suite timeout, got %s", got)
	}
	if got := resolveVerifyTimeout(false); got != 12*time.Minute {
		t.Fatalf("expected 12m scoped timeout, got %s", got)
	}
	t.Setenv("DF_VERIFY_TIMEOUT_MIN", "30")
	if got := resolveVerifyTimeout(true); got != 30*time.Minute {
		t.Fatalf("expected DF_VERIFY_TIMEOUT_MIN override to 30m, got %s", got)
	}

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "cost_labels.log"), []byte("ok\n"), 0o644)
	time.Sleep(15 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(dir, "infra_script_tests__tf_guard__.log"), []byte("== stack shared-services: terraform test\nrun \"workloads\"... pass\n"), 0o644)
	name, tail := inspectLatestActiveVerifyLog(dir)
	if !strings.Contains(name, "infra script tests") || !strings.Contains(tail, "shared-services") {
		t.Fatalf("unexpected active log inspection: name=%q tail=%q", name, tail)
	}

	te := &verifyTimeoutError{
		Timeout:     25 * time.Minute,
		Command:     "bash scripts/check-all.sh --changed",
		ActiveCheck: name,
		ActiveTail:  tail,
	}
	msg := formatVerificationFailure("PASS cost labels [13s]\n", te, 0, true)
	if !strings.Contains(msg, "timed out after 25m0s") || !strings.Contains(msg, "infra script tests") || !strings.Contains(msg, "shared-services") {
		t.Fatalf("expected rich timeout diagnostics, got:\n%s", msg)
	}

	failOut := "FAIL  infra script tests [4s]\n" + strings.Repeat("PASS  some later check [1s]\n", 80) + "SUMMARY: 80 passed, 1 failed\n"
	summary := summarizeVerifyOutput(failOut, 600)
	if !strings.Contains(summary, "FAIL  infra script tests") {
		t.Fatalf("expected early FAIL line preserved even with 80 trailing PASS lines, got:\n%s", summary)
	}
}
