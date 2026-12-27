package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
)

// Config configures the autonomous Mac/Linux worker daemon (`df worker`).
type Config struct {
	HubURL            string            // e.g. http://127.0.0.1:8443 or https://darkfactory.<tailnet>.ts.net
	WorkerID          string            // stable node identifier
	WorkspacesDir     string            // base dir for repo checkouts & isolated worktrees
	RepoPaths         map[string]string // optional pre-cloned owner/repo -> local path map
	MaxSlots          int               // max parallel isolated worktrees on this worker
	PollInterval      time.Duration
	HeartbeatInterval time.Duration
	MaxVerifyRetries  int
	DryRun            bool // test full lease -> worktree -> verify -> complete loop without real LLM/git push
	KeepAwakeMode     string
	HTTPClient        *http.Client
	LogWriter         io.Writer
}

// ExecResult summarizes one headless agent execution turn inside an isolated worktree.
type ExecResult struct {
	Runner  string
	Summary string
	Output  string
}

// Executor runs a coding agent inside an isolated git worktree.
type Executor interface {
	Execute(ctx context.Context, workdir string, job store.WorkerJob, runner, prompt string) (ExecResult, error)
}

// CLIExecutor invokes real subscription-authenticated `claude` / `agy` CLIs with API key scrubbing.
type CLIExecutor struct{}

func openWorkerJobLog(jobID string) *os.File {
	if strings.TrimSpace(jobID) == "" || strings.ContainsAny(jobID, "/\\") {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	logDir := filepath.Join(home, ".darkfactory", "worker-workspaces", "logs")
	if err := os.MkdirAll(logDir, 0o750); err != nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(logDir, jobID+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return nil
	}
	return f
}

func (CLIExecutor) Execute(ctx context.Context, workdir string, job store.WorkerJob, runner, prompt string) (ExecResult, error) {
	probe := harness.ProbeHarnessAuth(ctx, runner, "")
	if !probe.Installed || !probe.Authenticated || probe.BinaryPath == "" {
		return ExecResult{}, fmt.Errorf("runner %s is not installed and authenticated (%s)", runner, probe.StatusDetail)
	}
	var args []string
	switch runner {
	case harness.RunnerClaudeMax:
		args = []string{probe.BinaryPath, "-p", prompt, "--permission-mode", "acceptEdits", "--model", "opus"}
	case harness.RunnerGeminiUltra:
		args = []string{probe.BinaryPath, "--mode", "accept-edits", "-p", prompt}
	default:
		args = []string{probe.BinaryPath, "-p", prompt}
	}
	wrapped := harness.WrapSubscriptionEnv(args, true)
	cmdCtx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, wrapped[0], wrapped[1:]...)
	cmd.Dir = workdir
	cmd.Env = enrichedWorkerEnv()
	var out bytes.Buffer
	logFile := openWorkerJobLog(job.ID)
	if logFile != nil {
		defer logFile.Close()
		fmt.Fprintf(logFile, "\n=== [%s] Running %s in %s ===\n", time.Now().UTC().Format("15:04:05"), runner, workdir)
		mw := io.MultiWriter(&out, logFile)
		cmd.Stdout = mw
		cmd.Stderr = mw
	} else {
		cmd.Stdout = &out
		cmd.Stderr = &out
	}
	err := cmd.Run()
	text := strings.TrimSpace(out.String())
	if err != nil {
		return ExecResult{Runner: runner, Output: tailText(text, 2000)}, fmt.Errorf("%s failed: %w", runner, err)
	}
	return ExecResult{
		Runner:  runner,
		Summary: tailText(text, 600),
		Output:  tailText(text, 4000),
	}, nil
}

// Runner polls the darkfactory Hub for queued `ai-ready` WorkerJobs, executes them inside
// isolated git worktrees with verification retries, opens PRs, and triggers adversarial review.
type Runner struct {
	Cfg       Config
	Executor  Executor
	KeepAwake *watchdog.KeepAwakeManager

	activeSlots atomic.Int32
	runningJobs sync.Map
	wg          sync.WaitGroup
}

func NewRunner(cfg Config) *Runner {
	if cfg.HubURL == "" {
		cfg.HubURL = "http://127.0.0.1:8443"
	}
	cfg.HubURL = strings.TrimRight(cfg.HubURL, "/")
	if cfg.WorkerID == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "worker"
		}
		cfg.WorkerID = fmt.Sprintf("%s-%s", runtime.GOOS, strings.ToLower(strings.TrimSpace(host)))
	}
	if cfg.WorkspacesDir == "" {
		home, _ := os.UserHomeDir()
		cfg.WorkspacesDir = filepath.Join(home, ".darkfactory", "worker-workspaces")
	}
	if cfg.RepoPaths == nil {
		cfg.RepoPaths = map[string]string{}
	}
	if cfg.MaxSlots <= 0 {
		cfg.MaxSlots = 2
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 10 * time.Second
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 30 * time.Second
	}
	if cfg.MaxVerifyRetries <= 0 {
		cfg.MaxVerifyRetries = 2
	}
	if cfg.KeepAwakeMode == "" {
		cfg.KeepAwakeMode = "auto"
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.LogWriter == nil {
		cfg.LogWriter = os.Stdout
	}
	return &Runner{
		Cfg:       cfg,
		Executor:  CLIExecutor{},
		KeepAwake: watchdog.NewKeepAwakeManager(),
	}
}

func (r *Runner) logf(format string, args ...any) {
	fmt.Fprintf(r.Cfg.LogWriter, "[df-worker %s] "+format+"\n", append([]any{time.Now().UTC().Format("15:04:05")}, args...)...)
}

// DetectCapabilities probes live installed & authenticated subscription harnesses on this worker host.
func (r *Runner) DetectCapabilities(ctx context.Context) []string {
	var caps []string
	if r.Cfg.DryRun {
		return []string{harness.RunnerClaudeMax, harness.RunnerGeminiUltra, "dry-run"}
	}
	for _, runnerID := range []string{harness.RunnerClaudeMax, harness.RunnerGeminiUltra, harness.RunnerPi, harness.RunnerCodex, harness.RunnerOpenCode} {
		p := harness.ProbeHarnessAuth(ctx, runnerID, "")
		if p.Installed && p.Authenticated {
			caps = append(caps, runnerID)
		}
	}
	if harness.ResolveBinary("tmux", "") != "" {
		caps = append(caps, "tmux")
	}
	if harness.ResolveBinary("herdr", "") != "" {
		caps = append(caps, "herdr")
	}
	return caps
}

// RegisterOrHeartbeat publishes this worker's capabilities and live slot load to the Hub.
func (r *Runner) RegisterOrHeartbeat(ctx context.Context) error {
	return r.register(ctx, false)
}

func (r *Runner) register(ctx context.Context, reclaimOrphans bool) error {
	host, _ := os.Hostname()
	caps := r.DetectCapabilities(ctx)
	activeIDs := []string{}
	r.runningJobs.Range(func(k, _ any) bool {
		if id, ok := k.(string); ok && id != "" {
			activeIDs = append(activeIDs, id)
		}
		return true
	})
	payload := struct {
		store.WorkerNode
		ReclaimOrphans bool     `json:"reclaim_orphans,omitempty"`
		ActiveJobIDs   []string `json:"active_job_ids"`
	}{
		WorkerNode: store.WorkerNode{
			ID:           r.Cfg.WorkerID,
			Hostname:     host,
			OS:           runtime.GOOS,
			Arch:         runtime.GOARCH,
			Capabilities: caps,
			MaxSlots:     r.Cfg.MaxSlots,
			ActiveSlots:  int(r.activeSlots.Load()),
			Status:       "online",
		},
		ReclaimOrphans: reclaimOrphans,
		ActiveJobIDs:   activeIDs,
	}
	return r.postJSON(ctx, "/api/v1/workers/register", payload, nil)
}

// Run starts the continuous register -> heartbeat -> lease -> execute loop until ctx is canceled.
func (r *Runner) Run(ctx context.Context) error {
	defer r.KeepAwake.Release()
	if err := os.MkdirAll(r.Cfg.WorkspacesDir, 0o750); err != nil {
		return err
	}
	// On startup, instruct Hub to immediately re-queue any orphaned leased/running jobs
	// from an earlier instance of this worker so restarts never leave tasks stuck for 45m.
	if err := r.register(ctx, true); err != nil {
		r.logf("initial hub registration failed (will retry): %v", err)
	} else {
		r.logf("connected to hub %s (id=%s, max_slots=%d, dry_run=%v)", r.Cfg.HubURL, r.Cfg.WorkerID, r.Cfg.MaxSlots, r.Cfg.DryRun)
	}

	pollTicker := time.NewTicker(r.Cfg.PollInterval)
	hbTicker := time.NewTicker(r.Cfg.HeartbeatInterval)
	defer pollTicker.Stop()
	defer hbTicker.Stop()

	// Immediate first pass so queued jobs start without waiting for poll interval.
	_, _ = r.PollOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			r.logf("shutting down worker; waiting for active slots to finish...")
			r.wg.Wait()
			return nil
		case <-hbTicker.C:
			_ = r.RegisterOrHeartbeat(ctx)
			r.KeepAwake.Sync(r.Cfg.KeepAwakeMode, int(r.activeSlots.Load()), 420)
		case <-pollTicker.C:
			_, _ = r.PollOnce(ctx)
		}
	}
}

// PollOnce attempts to lease one job if a concurrency slot is free, executing it asynchronously
// (or synchronously via ProcessJobOnce in tests/CLI --once mode).
func (r *Runner) PollOnce(ctx context.Context) (bool, error) {
	if int(r.activeSlots.Load()) >= r.Cfg.MaxSlots {
		return false, nil
	}
	job, err := r.leaseNext(ctx)
	if err != nil || job == nil {
		return false, err
	}
	if _, dup := r.runningJobs.LoadOrStore(job.ID, true); dup {
		r.logf("skipping duplicate lease for already-running job %s", job.ID)
		return false, nil
	}
	r.activeSlots.Add(1)
	r.KeepAwake.Sync(r.Cfg.KeepAwakeMode, int(r.activeSlots.Load()), 420)
	r.wg.Add(1)
	go func(j store.WorkerJob) {
		defer r.wg.Done()
		defer r.runningJobs.Delete(j.ID)
		defer func() {
			r.activeSlots.Add(-1)
			r.KeepAwake.Sync(r.Cfg.KeepAwakeMode, int(r.activeSlots.Load()), 420)
			_ = r.RegisterOrHeartbeat(context.Background())
		}()
		r.executeLeasedJob(ctx, j)
	}(*job)
	return true, nil
}

// ProcessJobOnce synchronously leases and executes a single job (ideal for `--once` and unit tests).
func (r *Runner) ProcessJobOnce(ctx context.Context) (*store.WorkerJob, error) {
	if err := os.MkdirAll(r.Cfg.WorkspacesDir, 0o750); err != nil {
		return nil, err
	}
	job, err := r.leaseNext(ctx)
	if err != nil || job == nil {
		return nil, err
	}
	r.activeSlots.Add(1)
	defer r.activeSlots.Add(-1)
	r.executeLeasedJob(ctx, *job)
	return job, nil
}

func (r *Runner) leaseNext(ctx context.Context) (*store.WorkerJob, error) {
	caps := r.DetectCapabilities(ctx)
	var resp struct {
		OK  bool             `json:"ok"`
		Job *store.WorkerJob `json:"job"`
	}
	if err := r.postJSON(ctx, "/api/v1/workers/jobs/lease", map[string]any{
		"worker_id":    r.Cfg.WorkerID,
		"capabilities": caps,
	}, &resp); err != nil {
		return nil, err
	}
	return resp.Job, nil
}

func (r *Runner) executeLeasedJob(ctx context.Context, job store.WorkerJob) {
	r.logf("leased job %s (%s #%d: %s)", job.ID, job.RepoName, job.GitHubIssueNumber, job.Title)
	_ = r.reportJob(ctx, job.ID, "running", "", 0, "", "Preparing isolated worktree")

	chosenRunner := r.pickRunner(ctx, job.PreferredRunner)
	if chosenRunner == "" && !r.Cfg.DryRun {
		msg := "No authenticated Claude Pro Max or Antigravity (AGY) license available on this worker."
		r.logf("job %s aborted: %s", job.ID, msg)
		_ = r.reportJob(ctx, job.ID, "failed", "", 0, "", msg)
		return
	}
	if chosenRunner == "" {
		chosenRunner = harness.RunnerClaudeMax
	}

	repoPath, err := r.ensureRepoCheckout(ctx, job.RepoName)
	if err != nil {
		r.failJob(ctx, job, fmt.Sprintf("prepare repo checkout %s: %v", job.RepoName, err))
		return
	}

	slug := sanitizeSlug(job.Title)
	branch := fmt.Sprintf("agent/gh-%d-%s", job.GitHubIssueNumber, slug)
	if job.GitHubIssueNumber == 0 {
		branch = fmt.Sprintf("agent/%s-%s", strings.ToLower(job.ID), slug)
	}
	wtPath := filepath.Join(r.Cfg.WorkspacesDir, "worktrees", fmt.Sprintf("%s-%d", job.ID, time.Now().Unix()))
	baseBranch := detectBaseBranch(ctx, repoPath)

	if err := createIsolatedWorktree(ctx, repoPath, wtPath, branch, baseBranch); err != nil {
		r.failJob(ctx, job, fmt.Sprintf("create worktree %s: %v", branch, err))
		return
	}
	defer cleanupWorktree(repoPath, wtPath)

	if !r.Cfg.DryRun && job.GitHubIssueNumber > 0 {
		_ = editGHLabels(ctx, job.RepoName, job.GitHubIssueNumber, []string{"ai-in-progress"}, []string{"ai-ready"})
	}

	// Build scoped execution prompt.
	prompt := buildWorkerPrompt(job, branch)
	var lastSummary string
	var lastExecOut string
	var lastVerifyOut string

	for attempt := 0; attempt <= r.Cfg.MaxVerifyRetries; attempt++ {
		if attempt > 0 {
			r.logf("job %s verification retry %d/%d", job.ID, attempt, r.Cfg.MaxVerifyRetries)
			_ = r.reportJobRich(ctx, job.ID, "running", "", chosenRunner, branch, 0, "", fmt.Sprintf("Retry %d/%d with %s on %s", attempt, r.Cfg.MaxVerifyRetries, chosenRunner, branch), "", "")
		} else {
			_ = r.reportJobRich(ctx, job.ID, "running", "", chosenRunner, branch, 0, "", fmt.Sprintf("Running %s inside isolated worktree (%s)", chosenRunner, branch), "", "")
		}
		res, execErr := r.Executor.Execute(ctx, wtPath, job, chosenRunner, prompt)
		if execErr != nil {
			r.failJob(ctx, job, fmt.Sprintf("agent execution (%s) failed: %v", chosenRunner, execErr))
			return
		}
		lastSummary = res.Summary
		lastExecOut = res.Output

		// Run repo-specific verification checks inside the isolated worktree.
		verifySummary := fmt.Sprintf("Verifying build & tests in %s", branch)
		if attempt > 0 {
			verifySummary = fmt.Sprintf("Verifying build & tests (attempt %d/%d) in %s", attempt+1, r.Cfg.MaxVerifyRetries+1, branch)
		}
		_ = r.reportJobRich(ctx, job.ID, "running", "", chosenRunner, branch, 0, "", verifySummary, "", "")
		verifyOut, verifyErr := runRepoVerification(ctx, wtPath, job.AppName, job.ID, attempt+1, r.Cfg.MaxVerifyRetries+1)
		lastVerifyOut = verifyOut
		if verifyErr == nil {
			break
		}
		var timeoutErr *verifyTimeoutError
		if errors.As(verifyErr, &timeoutErr) {
			// Do not waste AI repair retries when the verification runner itself timed out (no test failed).
			r.failJob(ctx, job, formatVerificationFailure(verifyOut, verifyErr, attempt, true))
			return
		}
		if attempt >= r.Cfg.MaxVerifyRetries {
			r.failJob(ctx, job, formatVerificationFailure(verifyOut, verifyErr, r.Cfg.MaxVerifyRetries, false))
			return
		}
		prompt = fmt.Sprintf("Verification checks failed on attempt %d/%d (%v). Fix ONLY the failing issue inside your declared scope paths (%s) and re-verify.\n\nFailure output:\n%s",
			attempt+1, r.Cfg.MaxVerifyRetries, verifyErr, strings.Join(job.ScopePaths, ", "), summarizeVerifyOutput(verifyOut, 3000))
	}

	// Stage & commit changes inside isolated worktree.
	changed, commitErr := commitWorktreeChanges(ctx, wtPath, job, chosenRunner)
	if commitErr != nil {
		r.failJob(ctx, job, fmt.Sprintf("git commit failed: %v", commitErr))
		return
	}
	if !changed {
		r.logf("job %s completed with no file changes", job.ID)
		_ = r.reportJobRich(ctx, job.ID, "completed", "", chosenRunner, branch, 0, "", "Completed cleanly (no repository changes needed). "+lastSummary, lastExecOut, lastVerifyOut)
		return
	}

	if r.Cfg.DryRun {
		r.logf("job %s dry-run succeeded on branch %s", job.ID, branch)
		_ = r.reportJobRich(ctx, job.ID, "completed", "", chosenRunner, branch, 0, "", fmt.Sprintf("Dry-run verified & committed on %s (%s). %s", branch, chosenRunner, lastSummary), lastExecOut, lastVerifyOut)
		return
	}

	// Push branch & open real GitHub PR, then immediately invoke Hub cross-harness adversarial review!
	_ = r.reportJobRich(ctx, job.ID, "running", "", chosenRunner, branch, 0, "", fmt.Sprintf("Pushing %s and opening GitHub PR", branch), "", "")
	if err := pushBranch(ctx, wtPath, branch); err != nil {
		r.failJob(ctx, job, fmt.Sprintf("git push %s failed: %v", branch, err))
		return
	}
	prNum, prURL, err := openGitHubPR(ctx, wtPath, job, branch, baseBranch, chosenRunner, lastSummary)
	if err != nil {
		r.failJob(ctx, job, fmt.Sprintf("open PR failed: %v", err))
		return
	}
	r.logf("job %s opened PR #%d (%s) — triggering Hub adversarial review", job.ID, prNum, prURL)
	_ = r.reportJobRich(ctx, job.ID, "completed", "", chosenRunner, branch, prNum, prURL, fmt.Sprintf("Opened PR #%d via %s", prNum, chosenRunner), lastExecOut, lastVerifyOut)
	_ = r.postJSON(ctx, "/api/v1/factory/prs/review", map[string]any{
		"repo":      job.RepoName,
		"pr_number": prNum,
	}, nil)
}

func (r *Runner) failJob(ctx context.Context, job store.WorkerJob, reason string) {
	r.logf("job %s failed: %s", job.ID, reason)
	if !r.Cfg.DryRun && job.GitHubIssueNumber > 0 {
		_ = editGHLabels(ctx, job.RepoName, job.GitHubIssueNumber, []string{"needs-human"}, []string{"ai-in-progress"})
	}
	_ = r.reportJob(ctx, job.ID, "failed", "", 0, "", reason)
}

func (r *Runner) reportJob(ctx context.Context, jobID, status, runID string, prNum int, prURL, summary string) error {
	return r.reportJobRich(ctx, jobID, status, runID, "", "", prNum, prURL, summary, "", "")
}

func (r *Runner) reportJobRich(ctx context.Context, jobID, status, runID, runner, branch string, prNum int, prURL, summary, execOut, verifyOut string) error {
	payload := map[string]any{
		"status":           status,
		"run_id":           runID,
		"runner":           runner,
		"branch":           branch,
		"pr_number":        prNum,
		"pr_url":           prURL,
		"result_summary":   summary,
		"execution_output": tailText(execOut, 2500),
		"verify_output":    tailText(verifyOut, 2500),
	}
	// Retry transient connection failures (e.g. brief Hub restart) so terminal job completions are never dropped.
	attempts := 1
	if status == "completed" || status == "failed" || status == "cancelled" {
		attempts = 4
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			delay := time.Duration(1<<uint(i-1)) * time.Second
			select {
			case <-ctx.Done():
				return lastErr
			case <-time.After(delay):
			}
		}
		if err := r.postJSON(ctx, "/api/v1/workers/jobs/"+jobID+"/complete", payload, nil); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	r.logf("reportJobRich(%s, %s) failed after %d attempt(s): %v", jobID, status, attempts, lastErr)
	return lastErr
}

func (r *Runner) pickRunner(ctx context.Context, preferred string) string {
	caps := r.DetectCapabilities(ctx)
	capSet := map[string]bool{}
	for _, c := range caps {
		capSet[c] = true
	}
	if preferred != "" && capSet[preferred] {
		return preferred
	}
	for _, order := range []string{harness.RunnerClaudeMax, harness.RunnerGeminiUltra, harness.RunnerPi, harness.RunnerCodex, harness.RunnerOpenCode} {
		if capSet[order] {
			return order
		}
	}
	return ""
}

func (r *Runner) ensureRepoCheckout(ctx context.Context, repoName string) (string, error) {
	if p, ok := r.Cfg.RepoPaths[repoName]; ok && p != "" {
		if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
			return p, nil
		}
	}
	// Ask Hub if a local checkout path is registered for this repo (Stage 1 local convenience).
	var reposResp struct {
		Repos []store.RegisteredRepo `json:"repos"`
	}
	if err := r.getJSON(ctx, "/api/v1/repos", &reposResp); err == nil {
		for _, reg := range reposResp.Repos {
			if reg.Name == repoName && reg.LocalPath != "" {
				if _, err := os.Stat(filepath.Join(reg.LocalPath, ".git")); err == nil {
					return reg.LocalPath, nil
				}
			}
		}
	}
	// Stage 2 dedicated worker: clone into WorkspacesDir/repos/<owner>__<repo>.
	safeName := strings.ReplaceAll(repoName, "/", "__")
	target := filepath.Join(r.Cfg.WorkspacesDir, "repos", safeName)
	if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
		_ = exec.CommandContext(ctx, "git", "-C", target, "fetch", "origin", "--prune").Run()
		return target, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", err
	}
	ghBin := harness.ResolveBinary("gh", "")
	if ghBin == "" {
		return "", fmt.Errorf("gh CLI required to clone %s", repoName)
	}
	out, err := exec.CommandContext(ctx, ghBin, "repo", "clone", repoName, target).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gh repo clone %s: %w: %s", repoName, err, strings.TrimSpace(string(out)))
	}
	return target, nil
}

func detectBaseBranch(ctx context.Context, repoPath string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", repoPath, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output()
	if err == nil {
		b := strings.TrimPrefix(strings.TrimSpace(string(out)), "origin/")
		if b != "" {
			return b
		}
	}
	if err := exec.CommandContext(ctx, "git", "-C", repoPath, "rev-parse", "--verify", "main").Run(); err == nil {
		return "main"
	}
	return "HEAD"
}

func createIsolatedWorktree(ctx context.Context, repoPath, wtPath, branch, baseBranch string) error {
	if err := os.MkdirAll(filepath.Dir(wtPath), 0o750); err != nil {
		return err
	}
	// Prune dead worktree admin records and release any stale worker worktree still holding `branch`
	// (e.g. after an earlier worker restart or crash) so retries never fail with "already used by worktree".
	_ = exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "prune").Run()
	if listOut, err := exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "list", "--porcelain").Output(); err == nil {
		var curPath string
		targetRef := "refs/heads/" + branch
		for _, line := range strings.Split(string(listOut), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "worktree ") {
				curPath = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
			} else if strings.HasPrefix(line, "branch ") && strings.TrimSpace(strings.TrimPrefix(line, "branch ")) == targetRef {
				if curPath != "" && curPath != repoPath && strings.Contains(curPath, "worker-workspaces") {
					_ = exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "remove", "--force", curPath).Run()
					_ = os.RemoveAll(curPath)
				}
			}
		}
	}

	startPoint := baseBranch
	if err := exec.CommandContext(ctx, "git", "-C", repoPath, "rev-parse", "--verify", "origin/"+baseBranch).Run(); err == nil {
		startPoint = "origin/" + baseBranch
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "add", "-B", branch, wtPath, startPoint)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func cleanupWorktree(repoPath, wtPath string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "git", "-C", repoPath, "worktree", "remove", "--force", wtPath).Run()
	_ = os.RemoveAll(wtPath)
}

func enrichedWorkerEnv() []string {
	home, _ := os.UserHomeDir()
	extra := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/sbin", "/sbin"}
	if home != "" {
		extra = append(extra,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "go", "bin"),
		)
	}
	curPath := os.Getenv("PATH")
	seen := map[string]bool{}
	var parts []string
	for _, p := range append(extra, strings.Split(curPath, string(os.PathListSeparator))...) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		parts = append(parts, p)
	}
	newPath := strings.Join(parts, string(os.PathListSeparator))
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, "PATH="+newPath)
			replaced = true
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, "PATH="+newPath)
	}
	// On Homebrew macOS, `uv run --python 3.12` defaults to /opt/homebrew/bin/python3.12 and prepends
	// /opt/homebrew/bin ahead of test-stub PATH entries (shadowing fake `gh` stubs in offline tests).
	// Preferring uv-managed Python keeps /opt/homebrew/bin behind test-injected PATH prefixes.
	if strings.TrimSpace(os.Getenv("UV_PYTHON_PREFERENCE")) == "" {
		out = append(out, "UV_PYTHON_PREFERENCE=only-managed")
	}
	// On macOS, /usr/bin/python3 is an xcrun shim that can fail when Xcode.app is mid-update or mismatched
	// while CommandLineTools is intact; automatically point DEVELOPER_DIR at CommandLineTools in that case.
	if strings.TrimSpace(os.Getenv("DEVELOPER_DIR")) == "" {
		if clt := resolveDarwinDeveloperDirFallback(); clt != "" {
			out = append(out, "DEVELOPER_DIR="+clt)
		}
	}
	return out
}

var (
	macosCLTFallbackOnce sync.Once
	macosCLTFallbackDir  string
)

func resolveDarwinDeveloperDirFallback() string {
	macosCLTFallbackOnce.Do(func() {
		if runtime.GOOS != "darwin" {
			return
		}
		const cltDir = "/Library/Developer/CommandLineTools"
		if _, err := os.Stat(filepath.Join(cltDir, "usr", "bin", "python3")); err != nil {
			return
		}
		probe := func(extraEnv []string) bool {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/usr/bin/python3", "--version")
			if len(extraEnv) > 0 {
				cmd.Env = append(os.Environ(), extraEnv...)
			}
			return cmd.Run() == nil
		}
		if !probe(nil) && probe([]string{"DEVELOPER_DIR=" + cltDir}) {
			macosCLTFallbackDir = cltDir
		}
	})
	return macosCLTFallbackDir
}

func prepareWorkerVerifyDir(jobID string) string {
	if strings.TrimSpace(jobID) == "" || strings.ContainsAny(jobID, "/\\") {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	dir := filepath.Join(home, ".darkfactory", "worker-workspaces", "logs", jobID+".verify")
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return ""
	}
	return dir
}

func writeVerifyMeta(verifyDir, cmdLine, wtPath string, pid, attempt, maxAttempts int) {
	if verifyDir == "" {
		return
	}
	meta := map[string]any{
		"command":      cmdLine,
		"worktree":     wtPath,
		"pid":          pid,
		"attempt":      attempt,
		"max_attempts": maxAttempts,
		"started_at":   time.Now().UTC().Format(time.RFC3339Nano),
	}
	if raw, err := json.Marshal(meta); err == nil {
		_ = os.WriteFile(filepath.Join(verifyDir, "meta.json"), raw, 0o640)
	}
}

type verifyTimeoutError struct {
	Timeout     time.Duration
	Command     string
	ActiveCheck string
	ActiveTail  string
}

func (e *verifyTimeoutError) Error() string {
	if e.ActiveCheck != "" {
		return fmt.Sprintf("verification timed out after %s while running %q (%s)", e.Timeout.Round(time.Second), e.ActiveCheck, e.Command)
	}
	return fmt.Sprintf("verification timed out after %s (%s)", e.Timeout.Round(time.Second), e.Command)
}

func resolveVerifyTimeout(isFullCheckAll bool) time.Duration {
	if raw := strings.TrimSpace(os.Getenv("DF_VERIFY_TIMEOUT_MIN")); raw != "" {
		if mins, err := strconv.Atoi(raw); err == nil && mins >= 1 && mins <= 120 {
			return time.Duration(mins) * time.Minute
		}
	}
	if isFullCheckAll {
		return 35 * time.Minute
	}
	return 12 * time.Minute
}

func inspectLatestActiveVerifyLog(verifyDir string) (checkName, tail string) {
	if verifyDir == "" {
		return "", ""
	}
	entries, err := os.ReadDir(verifyDir)
	if err != nil {
		return "", ""
	}
	var newestName string
	var newestMod time.Time
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".log") {
			continue
		}
		if info, iErr := ent.Info(); iErr == nil && info.ModTime().After(newestMod) {
			newestMod = info.ModTime()
			newestName = ent.Name()
		}
	}
	if newestName == "" {
		return "", ""
	}
	checkName = strings.TrimSpace(strings.ReplaceAll(strings.TrimSuffix(newestName, ".log"), "_", " "))
	if raw, rErr := os.ReadFile(filepath.Join(verifyDir, newestName)); rErr == nil {
		tail = tailText(strings.TrimSpace(string(raw)), 700)
	}
	return checkName, tail
}

func summarizeVerifyOutput(verifyOut string, maxChars int) string {
	var failLines []string
	for _, line := range strings.Split(verifyOut, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "FAIL ") || strings.HasPrefix(trim, "--- FAIL:") ||
			strings.HasPrefix(trim, "SUMMARY:") || strings.HasPrefix(trim, "failed:") {
			failLines = append(failLines, trim)
		}
	}
	tail := tailText(verifyOut, maxChars)
	if len(failLines) == 0 {
		return tail
	}
	header := "Failed checks:\n" + strings.Join(failLines, "\n")
	if len(header) >= maxChars {
		return tailText(header, maxChars)
	}
	return header + "\n\nRecent output:\n" + tailText(verifyOut, maxChars-len(header)-20)
}

func formatVerificationFailure(verifyOut string, verifyErr error, retries int, timedOut bool) string {
	if timedOut {
		var te *verifyTimeoutError
		if errors.As(verifyErr, &te) {
			var b strings.Builder
			b.WriteString(te.Error())
			if te.ActiveTail != "" {
				b.WriteString("\n\nActive check log tail:\n")
				b.WriteString(te.ActiveTail)
			}
			if last := tailText(verifyOut, 500); last != "" {
				b.WriteString("\n\nLast completed checks:\n")
				b.WriteString(last)
			}
			return b.String()
		}
	}
	return fmt.Sprintf("verification failed after %d retries (%v):\n%s", retries, verifyErr, summarizeVerifyOutput(verifyOut, 1200))
}

func runRepoVerification(ctx context.Context, wtPath, appName, jobID string, attempt, maxAttempts int) (string, error) {
	hasCheckAll := false
	if _, err := os.Stat(filepath.Join(wtPath, "scripts", "check-all.sh")); err == nil {
		hasCheckAll = true
	}
	timeout := resolveVerifyTimeout(hasCheckAll && appName == "")
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	verifyDir := prepareWorkerVerifyDir(jobID)

	runCmd := func(dir, name string, args ...string) (string, error) {
		cmd := exec.CommandContext(cmdCtx, name, args...)
		cmd.Dir = dir
		// Isolate verification in its own process group so timeouts kill all vitest/pytest descendants cleanly.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if cmd.Process != nil {
				return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		cmd.WaitDelay = 3 * time.Second
		env := enrichedWorkerEnv()
		if verifyDir != "" {
			env = append(env, "LOGDIR="+verifyDir)
		}
		// Serialize heavy full-suite `check-all.sh` runs to 1 slot on the worker host so parallel
		// terraform test suites do not thrash CPU and double runtime (scoped --app runs still run 4x parallel).
		if strings.TrimSpace(os.Getenv("CHECK_ALL_SLOTS")) == "" {
			env = append(env, "CHECK_ALL_SLOTS=1")
		}
		cmd.Env = env
		var buf bytes.Buffer
		cmdLine := strings.TrimSpace(name + " " + strings.Join(args, " "))
		logFile := openWorkerJobLog(jobID)
		if logFile != nil {
			defer logFile.Close()
			fmt.Fprintf(logFile, "\n=== [%s] Verifying attempt %d/%d (%s · timeout %s) ===\n", time.Now().UTC().Format("15:04:05"), attempt, maxAttempts, cmdLine, timeout.Round(time.Second))
			mw := io.MultiWriter(&buf, logFile)
			cmd.Stdout = mw
			cmd.Stderr = mw
		} else {
			cmd.Stdout = &buf
			cmd.Stderr = &buf
		}
		if err := cmd.Start(); err != nil {
			return buf.String(), err
		}
		pgid := cmd.Process.Pid
		writeVerifyMeta(verifyDir, cmdLine, wtPath, pgid, attempt, maxAttempts)
		err := cmd.Wait()
		// Reap any stray background workers left in this verification process group.
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		if err != nil && errors.Is(cmdCtx.Err(), context.DeadlineExceeded) {
			activeCheck, activeTail := inspectLatestActiveVerifyLog(verifyDir)
			return buf.String(), &verifyTimeoutError{
				Timeout:     timeout,
				Command:     cmdLine,
				ActiveCheck: activeCheck,
				ActiveTail:  activeTail,
			}
		}
		return buf.String(), err
	}

	// 1. Substrate / monorepo scoped check script if present.
	if hasCheckAll {
		args := []string{"scripts/check-all.sh", "--changed"}
		if appName != "" {
			args = []string{"scripts/check-all.sh", "--app", appName}
		}
		return runCmd(wtPath, "bash", args...)
	}
	// 2. Go repo verification (verbose mode streams per-test progress live).
	if _, err := os.Stat(filepath.Join(wtPath, "go.mod")); err == nil {
		return runCmd(wtPath, "go", "test", "-v", "./...")
	}
	// 3. App-scoped package.json verification.
	if appName != "" {
		appDir := filepath.Join(wtPath, "apps", appName)
		if _, err := os.Stat(filepath.Join(appDir, "package.json")); err == nil {
			return runCmd(appDir, "npm", "test")
		}
	}
	return "no repository test runner detected (clean pass)", nil
}

func commitWorktreeChanges(ctx context.Context, wtPath string, job store.WorkerJob, runner string) (bool, error) {
	statusOut, err := exec.CommandContext(ctx, "git", "-C", wtPath, "status", "--porcelain").CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("git status (%s): %w: %s", wtPath, err, strings.TrimSpace(string(statusOut)))
	}
	if strings.TrimSpace(string(statusOut)) == "" {
		return false, nil
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", wtPath, "add", "-A").CombinedOutput(); err != nil {
		return false, fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(string(out)))
	}
	scope := job.AppName
	if scope == "" {
		scope = job.Workstream
	}
	msg := fmt.Sprintf("feat(%s): %s", scope, job.Title)
	if job.GitHubIssueNumber > 0 {
		msg += fmt.Sprintf("\n\nCloses #%d\nBuilt-By: darkfactory (%s)", job.GitHubIssueNumber, runner)
	}
	if firstOut, err := exec.CommandContext(ctx, "git", "-C", wtPath, "-c", "commit.gpgsign=false", "commit", "-m", msg).CombinedOutput(); err != nil {
		out, err2 := exec.CommandContext(ctx, "git", "-C", wtPath,
			"-c", "user.name=darkfactory", "-c", "user.email=darkfactory@local.invalid",
			"-c", "commit.gpgsign=false",
			"commit", "-m", msg).CombinedOutput()
		if err2 != nil {
			detail := strings.TrimSpace(string(out))
			if detail == "" {
				detail = strings.TrimSpace(string(firstOut))
			}
			return false, fmt.Errorf("git commit: %w: %s", err2, detail)
		}
	}
	return true, nil
}

func pushBranch(ctx context.Context, wtPath, branch string) error {
	out, err := exec.CommandContext(ctx, "git", "-C", wtPath, "push", "-u", "origin", branch).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

var prURLNumRe = regexp.MustCompile(`/pull/(\d+)$`)

func openGitHubPR(ctx context.Context, wtPath string, job store.WorkerJob, branch, baseBranch, runner, summary string) (int, string, error) {
	ghBin := harness.ResolveBinary("gh", "")
	if ghBin == "" {
		return 0, "", fmt.Errorf("gh CLI not found")
	}
	body := fmt.Sprintf("## Autonomous Factory PR\n\n- **Worker Job:** `%s`\n- **Builder Harness:** `%s`\n- **Workstream:** `%s`\n", job.ID, runner, job.Workstream)
	if job.GitHubIssueNumber > 0 {
		body += fmt.Sprintf("- **Resolves:** Closes #%d\n", job.GitHubIssueNumber)
	}
	if summary != "" {
		body += fmt.Sprintf("\n### Implementation Notes\n%s\n", summary)
	}
	body += "\n> Submitted automatically by `df worker`. Cross-harness adversarial risk review runs next."

	// Create PR without requiring pre-existing labels so PR opening never fails on missing labels;
	// apply workflow labels best-effort right after creation.
	args := []string{"pr", "create", "--repo", job.RepoName, "--base", baseBranch, "--head", branch, "--title", job.Title, "--body", body}
	cmd := exec.CommandContext(ctx, ghBin, args...)
	cmd.Dir = wtPath
	out, err := cmd.CombinedOutput()
	if err != nil {
		return 0, "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	prURL := strings.TrimSpace(string(out))
	prNum := 0
	if m := prURLNumRe.FindStringSubmatch(prURL); len(m) == 2 {
		prNum, _ = strconv.Atoi(m[1])
	}
	if prNum > 0 {
		_ = exec.CommandContext(ctx, ghBin, "pr", "edit", strconv.Itoa(prNum), "--repo", job.RepoName, "--add-label", "ai-review").Run()
		if job.Workstream != "" {
			_ = exec.CommandContext(ctx, ghBin, "pr", "edit", strconv.Itoa(prNum), "--repo", job.RepoName, "--add-label", "workstream:"+job.Workstream).Run()
		}
	}
	return prNum, prURL, nil
}

func editGHLabels(ctx context.Context, repo string, issueNum int, add, remove []string) error {
	ghBin := harness.ResolveBinary("gh", "")
	if ghBin == "" {
		return nil
	}
	// Apply removals and additions separately so a missing label on GitHub never blocks removing `ai-ready`.
	var lastErr error
	for _, l := range remove {
		if err := exec.CommandContext(ctx, ghBin, "issue", "edit", strconv.Itoa(issueNum), "--repo", repo, "--remove-label", l).Run(); err != nil {
			lastErr = err
		}
	}
	for _, l := range add {
		if err := exec.CommandContext(ctx, ghBin, "issue", "edit", strconv.Itoa(issueNum), "--repo", repo, "--add-label", l).Run(); err != nil {
			lastErr = err
		}
	}
	return lastErr
}

func buildWorkerPrompt(job store.WorkerJob, branch string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are an autonomous darkfactory worker operating inside isolated worktree branch `%s` for repository `%s`.\n", branch, job.RepoName)
	fmt.Fprintf(&b, "Task: %s (Issue #%d · Workstream: %s)\n", job.Title, job.GitHubIssueNumber, job.Workstream)
	if len(job.ScopePaths) > 0 {
		fmt.Fprintf(&b, "Strict Scope Paths (DO NOT edit files outside these paths): %s\n", strings.Join(job.ScopePaths, ", "))
	}
	b.WriteString("\nInstructions:\n")
	b.WriteString("1. Follow AGENTS.md, CLAUDE.md, and the app's objective.yaml KPIs & SLO guardrails.\n")
	b.WriteString("2. Make clean, minimal, well-tested edits strictly inside your scope paths.\n")
	b.WriteString("3. Do NOT push or merge directly; leave your verified changes in the worktree for df worker to test, commit, and open a PR.\n\n")
	b.WriteString("Specification:\n")
	b.WriteString(job.Prompt)
	return b.String()
}

func (r *Runner) postJSON(ctx context.Context, path string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.Cfg.HubURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.Cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("POST %s => HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil && len(body) > 0 {
		return json.Unmarshal(body, out)
	}
	return nil
}

func (r *Runner) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Cfg.HubURL+path, nil)
	if err != nil {
		return err
	}
	resp, err := r.Cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("GET %s => HTTP %d", path, resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func sanitizeSlug(s string) string {
	clean := nonSlugRe.ReplaceAllString(strings.ToLower(s), "-")
	clean = strings.Trim(clean, "-")
	if len(clean) > 36 {
		clean = strings.Trim(clean[:36], "-")
	}
	if clean == "" {
		return "task"
	}
	return clean
}

func tailText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return "... " + s[len(s)-max:]
}

var _ = sandbox.CreateWIPCheckpoint
