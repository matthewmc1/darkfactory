package broker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/harness/antigravity"
	"github.com/matthewmc1/darkfactory/internal/harness/claude"
	"github.com/matthewmc1/darkfactory/internal/harness/failover"
	"github.com/matthewmc1/darkfactory/internal/harness/generic"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
)

// LocalBroker executes agent lifecycle operations strictly under the owning engineer's UID.
type LocalBroker struct {
	OwnerUID               int
	OwnerLogin             string
	OwnerUsername          string
	BaseWorkdir            string
	DFBinary               string
	BrokerSocket           string
	PublicBaseURL          string
	Store                  *store.Store
	TaskEngine             *tasks.Engine
	Backends               map[string]mux.SessionBackend
	Adapters               map[string]harness.AgentAdapter
	Failover               *failover.Controller
	KeepAwake              *watchdog.KeepAwakeManager
	OnRedactedAlert        failover.RedactedAlertFunc
	GlobalApprovalPatterns []string
	RepoMap                map[string]string
	EnforceBwrap           bool
}

// NewLocalBroker constructs a per-engineer broker wired to herdr/tmux, Claude Max, and Gemini Ultra.
func NewLocalBroker(
	uid int,
	login, username, baseWorkdir, dfBinary, brokerSocket, publicBaseURL string,
	st *store.Store,
	taskEng *tasks.Engine,
	backends map[string]mux.SessionBackend,
	alertFn failover.RedactedAlertFunc,
	enforceBwrap bool,
) *LocalBroker {
	adapters := map[string]harness.AgentAdapter{
		harness.RunnerClaudeMax:   claude.NewAdapter(),
		harness.RunnerGeminiUltra: antigravity.NewAdapter(),
		harness.RunnerPi:          generic.NewPiAdapter(),
		harness.RunnerCodex:       generic.NewCodexAdapter(),
		harness.RunnerOpenCode:    generic.NewOpenCodeAdapter(),
	}
	fo := &failover.Controller{
		Store:           st,
		TaskEngine:      taskEng,
		Adapters:        adapters,
		MaxAutoPerHour:  2,
		DFBinary:        dfBinary,
		BrokerSocket:    brokerSocket,
		OnRedactedAlert: alertFn,
	}
	return &LocalBroker{
		OwnerUID:               uid,
		OwnerLogin:             login,
		OwnerUsername:          username,
		BaseWorkdir:            baseWorkdir,
		DFBinary:               dfBinary,
		BrokerSocket:           brokerSocket,
		PublicBaseURL:          strings.TrimRight(publicBaseURL, "/"),
		Store:                  st,
		TaskEngine:             taskEng,
		Backends:               backends,
		Adapters:               adapters,
		Failover:               fo,
		KeepAwake:              watchdog.NewKeepAwakeManager(),
		OnRedactedAlert:        alertFn,
		GlobalApprovalPatterns: append([]string{}, config.DefaultHostConfig().GlobalApprovalRegexes...),
		RepoMap:                map[string]string{},
		EnforceBwrap:           enforceBwrap,
	}
}

func (b *LocalBroker) resolveRepoPath(ctx context.Context, repo, explicit string) string {
	candidates := []string{}
	if strings.TrimSpace(explicit) != "" {
		candidates = append(candidates, explicit)
	}
	if b.Store != nil && repo != "" {
		if reg, err := b.Store.GetRepoByName(ctx, repo); err == nil && reg.LocalPath != "" {
			candidates = append(candidates, reg.LocalPath)
		}
	}
	if b.RepoMap != nil {
		if p, ok := b.RepoMap[repo]; ok && p != "" {
			candidates = append(candidates, p)
		}
	}
	if b.BaseWorkdir != "" && repo != "" {
		candidates = append(candidates,
			filepath.Join(b.BaseWorkdir, "repos", repo),
			filepath.Join(b.BaseWorkdir, "repos", filepath.Base(repo)),
		)
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, ".git")); err == nil && (st.IsDir() || st.Mode().IsRegular()) {
			return c
		}
	}
	return ""
}

func (b *LocalBroker) selectBackend(preferred string) (mux.SessionBackend, error) {
	if preferred != "" {
		if be, ok := b.Backends[preferred]; ok && be != nil {
			if err := be.Ping(context.Background()); err == nil {
				return be, nil
			}
		}
	}
	for _, name := range []string{"herdr", "tmux"} {
		if be, ok := b.Backends[name]; ok && be != nil {
			if err := be.Ping(context.Background()); err == nil {
				return be, nil
			}
		}
	}
	return nil, errors.New("no healthy session backend available (herdr-core or tmux)")
}

func (b *LocalBroker) SpawnRun(ctx context.Context, req SpawnRunReq) (store.Run, error) {
	if req.Title == "" {
		req.Title = "Agent run"
	}
	if req.Repo == "" {
		return store.Run{}, errors.New("repo is required")
	}

	// Resolve repository checkout and load .darkfactory/pipeline.yaml (if present).
	resolvedRepoPath := b.resolveRepoPath(ctx, req.Repo, req.RepoPath)
	pCfg := config.DefaultPipelineConfig(req.Repo)
	if resolvedRepoPath != "" {
		if loaded, err := config.LoadPipelineConfig(resolvedRepoPath, req.Repo); err == nil {
			pCfg = loaded
		}
	}

	runner := req.Runner
	if runner == "" {
		runner = pCfg.Models.Default
	}
	if runner == "" {
		runner = harness.RunnerClaudeMax
	}
	adapter, ok := b.Adapters[runner]
	if !ok {
		return store.Run{}, fmt.Errorf("unsupported runner %q", runner)
	}

	runID := store.NewID("run")
	branch := req.Branch
	if branch == "" {
		branch = fmt.Sprintf("df/%s-%s", slugify(req.Title), runID[len(runID)-6:])
	}

	// If bound to a shared task, claim it atomically BEFORE creating worktrees/sessions.
	if req.TaskID != "" && b.TaskEngine != nil {
		claimed, err := b.TaskEngine.ClaimTask(ctx, tasks.Caller{
			UID:    b.OwnerUID,
			Login:  b.OwnerLogin,
			RunID:  runID,
			Runner: runner,
		}, req.TaskID, 15*time.Minute, branch)
		if err != nil {
			return store.Run{}, err
		}
		if req.Prompt == "" {
			req.Prompt = claimed.SpecMarkdown
		}
		if req.Title == "Agent run" {
			req.Title = claimed.Title
		}
	}

	// Provision isolated primary worktree + optional linked sibling worktrees.
	worktreePath := filepath.Join(b.BaseWorkdir, "worktrees", sanitizePathSeg(req.Repo), runID)
	composeProject := fmt.Sprintf("df-%s-%s", slugify(b.OwnerUsername), runID[len(runID)-6:])

	run := &store.Run{
		ID:             runID,
		TaskID:         req.TaskID,
		OwnerUID:       b.OwnerUID,
		OwnerLogin:     b.OwnerLogin,
		Repo:           req.Repo,
		Branch:         branch,
		WorktreePath:   worktreePath,
		Title:          req.Title,
		Prompt:         req.Prompt,
		Backend:        "tmux",
		ActiveRunner:   runner,
		ActiveModel:    adapter.DefaultModel(),
		State:          "starting",
		ComposeProject: composeProject,
	}
	if b.PublicBaseURL != "" {
		run.PreviewURL = fmt.Sprintf("%s/preview/%s/", b.PublicBaseURL, runID)
	} else {
		run.PreviewURL = fmt.Sprintf("/preview/%s/", runID)
	}

	// Allocate deterministic 10-port slot + persist run before booting session.
	if err := b.Store.CreateRun(ctx, run); err != nil {
		return store.Run{}, err
	}

	baseBranch := req.BaseBranch
	if baseBranch == "" {
		baseBranch = pCfg.Worktree.DefaultBaseBranch
	}
	if baseBranch == "" {
		baseBranch = "main"
	}

	var linkedWorktrees []string
	if resolvedRepoPath != "" {
		if _, err := sandbox.ProvisionWorktree(ctx, resolvedRepoPath, baseBranch, branch, worktreePath, run.PortBase, composeProject, b.DFBinary); err != nil {
			run.State = "failed"
			_ = b.Store.UpdateRun(ctx, run, "state_changed")
			return store.Run{}, err
		}
		for _, lr := range pCfg.Worktree.LinkedRepos {
			sibRepoPath := b.resolveRepoPath(ctx, lr.Repo, "")
			if sibRepoPath == "" {
				continue
			}
			sibWT := filepath.Join(b.BaseWorkdir, "worktrees", sanitizePathSeg(req.Repo)+"-linked", sanitizePathSeg(lr.Repo), runID)
			sibBranch := fmt.Sprintf("%s-%s", branch, slugify(filepath.Base(lr.Repo)))
			if _, err := sandbox.ProvisionWorktree(ctx, sibRepoPath, "main", sibBranch, sibWT, run.PortBase, composeProject, b.DFBinary); err == nil {
				linkedWorktrees = append(linkedWorktrees, sibWT)
			}
		}
	} else {
		_ = os.MkdirAll(worktreePath, 0o750)
	}

	if len(linkedWorktrees) > 0 {
		run.LinkedWorktrees = linkedWorktrees
	}

	// Write prompt (enriched with project Direction, Design Standards, and Accepted ADRs),
	// MCP server wiring, and native PreToolUse guard hooks into isolated worktree.
	stateDir := filepath.Join(worktreePath, ".darkfactory", "state", run.ID)
	_ = os.MkdirAll(stateDir, 0o750)
	var projGuardrails []string
	preferredBackend := req.Backend
	promptText := req.Prompt
	if b.Store != nil {
		if proj, err := b.Store.GetRepoByName(ctx, req.Repo); err == nil {
			if preferredBackend == "" && proj.PreferredBackend != "" {
				preferredBackend = proj.PreferredBackend
			}
			projGuardrails = config.GuardrailProfilePatterns(proj.GuardrailProfile)
			adrs, _ := b.Store.ListADRs(ctx, req.Repo)
			var accepted []config.ArchitectureADRDoc
			for _, a := range adrs {
				if a.Status == "accepted" {
					accepted = append(accepted, config.ArchitectureADRDoc{
						Number:           a.Number,
						Title:            a.Title,
						Status:           a.Status,
						ContextMarkdown:  a.ContextMarkdown,
						DecisionMarkdown: a.DecisionMarkdown,
						Guardrails:       a.Guardrails,
						DesignRules:      a.DesignRules,
					})
				}
			}
			if proj.DirectionMarkdown != "" || proj.DesignStandards != "" || len(accepted) > 0 {
				archBrief := config.RenderArchitectureBrief(config.ArchitectureSyncSpec{
					ProjectName:       proj.DisplayName,
					GitHubRepo:        proj.GitHubRepo,
					BaseBranch:        proj.DefaultBranch,
					Blueprint:         proj.Blueprint,
					GuardrailProfile:  proj.GuardrailProfile,
					PreferredBackend:  proj.PreferredBackend,
					DirectionMarkdown: proj.DirectionMarkdown,
					DesignStandards:   proj.DesignStandards,
					AcceptedADRs:      accepted,
				})
				_ = os.MkdirAll(filepath.Join(worktreePath, ".darkfactory"), 0o750)
				_ = os.WriteFile(filepath.Join(worktreePath, ".darkfactory", "architecture.md"), []byte(archBrief), 0o644)
				promptText = archBrief + "\n---\n\n## Task Prompt\n" + req.Prompt
			}
		}
	}
	promptFile := filepath.Join(stateDir, "prompt.md")
	_ = os.WriteFile(promptFile, []byte(promptText+"\n"), 0o600)
	_ = harness.WriteWorktreeMCPConfig(worktreePath, b.DFBinary, b.BrokerSocket, run.ID)
	guardHookPath, _ := harness.WriteWorktreeGuardHooks(worktreePath, b.DFBinary, b.PublicBaseURL, run.ID)

	// Scrub sensitive host credentials, SSH agent sockets, and privileged docker.sock.
	// Inject ExtendedPATH BEFORE scrubbing so pipeline setup commands and child shells inherit Homebrew/local binaries.
	rootlessDocker := sandbox.DetectRootlessDockerHost(b.OwnerUID)
	isolatedInject := map[string]string{
		"DARKFACTORY_RUN_ID":   run.ID,
		"DARKFACTORY_RUNNER":   runner,
		"DARKFACTORY_WORKTREE": worktreePath,
		"COMPOSE_PROJECT_NAME": composeProject,
		"DF_PORT_BASE":         fmt.Sprintf("%d", run.PortBase),
	}
	for i := 0; i < 10; i++ {
		isolatedInject[fmt.Sprintf("DF_PORT_%d", i)] = fmt.Sprintf("%d", run.PortBase+i)
	}
	if rootlessDocker != "" {
		isolatedInject["DOCKER_HOST"] = rootlessDocker
	}
	if p := harness.ExtendedPATH(); p != "" {
		isolatedInject["PATH"] = p
	}
	cleanEnv, scrubbedKeys := sandbox.ScrubEnv(os.Environ(), isolatedInject)

	// Merge global + project profile + repo pipeline guardrail patterns.
	approvalPatterns := mergeUniqueStrings(b.GlobalApprovalPatterns, mergeUniqueStrings(projGuardrails, pCfg.Guardrails.RequireApprovalPatterns))

	// Load persisted license & auth mode profile for this runner (defaults to subscription_oauth + API-key stripping).
	modelToUse := adapter.DefaultModel()
	stripAPIKeys := true
	customBinary := ""
	licenseMode := "subscription_oauth"
	if b.Store != nil {
		if lic, err := b.Store.GetHarnessLicense(ctx, runner); err == nil {
			licenseMode = lic.LicenseMode
			stripAPIKeys = lic.StripAPIKeys || lic.LicenseMode == "subscription_oauth"
			if strings.TrimSpace(lic.ModelOverride) != "" {
				modelToUse = strings.TrimSpace(lic.ModelOverride)
			}
			customBinary = strings.TrimSpace(lic.CustomBinary)
		}
	}

	// Build runner launch command (fallback to interactive shell in --dev / simulate mode if binary isn't installed).
	launchCmd := adapter.BuildLaunchCmd(harness.LaunchSpec{
		WorktreePath: worktreePath,
		PromptFile:   promptFile,
		Model:        modelToUse,
		DFBinary:     b.DFBinary,
		BrokerSocket: b.BrokerSocket,
		RunID:        run.ID,
	})
	if customBinary != "" && len(launchCmd) > 0 {
		if resolved := harness.ResolveBinary(customBinary, customBinary); resolved != "" {
			launchCmd[0] = resolved
		}
	}
	if req.SimulateOnly || harness.ResolveBinary(launchCmd[0], "") == "" {
		launchCmd = []string{"/bin/sh", "-c", fmt.Sprintf("printf 'darkfactory run %%s [%%s · %%s] ready in %%s\\n' %q %q %q %q; exec /bin/sh", run.ID, runner, licenseMode, worktreePath)}
	} else {
		// Enforce subscription-first isolation inside tmux/herdr by explicitly unsetting pay-as-you-go API keys
		// and injecting ExtendedPATH (~/.local/bin, /opt/homebrew/bin, etc.).
		launchCmd = harness.WrapSubscriptionEnv(launchCmd, stripAPIKeys)
	}
	isolatedInject["DARKFACTORY_LICENSE_MODE"] = licenseMode
	if p := harness.ExtendedPATH(); p != "" {
		isolatedInject["PATH"] = p
	}
	run.ActiveModel = modelToUse

	// Wrap inside bwrap on Linux when enforced/available, mounting ONLY active + linked worktrees & UID rootless socket.
	rootlessSockPath := strings.TrimPrefix(rootlessDocker, "unix://")
	bwrapCfg := sandbox.BwrapConfig{
		WorktreePath:       worktreePath,
		LinkedWorktrees:    linkedWorktrees,
		RootlessSocketPath: rootlessSockPath,
		ShareNetwork:       !req.IsolateNetwork,
		EnforceLinux:       b.EnforceBwrap,
	}
	// Helper to cleanly fail a run and release its claimed task even if the caller's HTTP/tick ctx already expired.
	failRunAndRelease := func(reason string, cause error) (store.Run, error) {
		cleanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		run.State = "failed"
		_ = b.Store.UpdateRun(cleanCtx, run, "state_changed")
		_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
			TS:       store.NowUTC(),
			Role:     "system",
			Runner:   run.ActiveRunner,
			ToolName: "startup_error",
			Summary:  fmt.Sprintf("Run startup failed (%s): %v", reason, cause),
		})
		if req.TaskID != "" && b.TaskEngine != nil {
			_, _ = b.TaskEngine.ReleaseTask(cleanCtx, tasks.Caller{
				UID:    b.OwnerUID,
				Login:  b.OwnerLogin,
				RunID:  run.ID,
				Runner: run.ActiveRunner,
			}, req.TaskID, fmt.Sprintf("startup failed (%s): %v", reason, cause), true)
		}
		return store.Run{}, cause
	}

	bin, args, sandboxed, wrapErr := sandbox.WrapCommand(bwrapCfg, launchCmd)
	if wrapErr != nil {
		return failRunAndRelease("sandbox_wrap", wrapErr)
	}
	finalCmd := append([]string{bin}, args...)

	// Persist full per-workload isolation manifest for UI inspection & auditability.
	netMode := "shared"
	if req.IsolateNetwork {
		netMode = "isolated"
	}
	manifest := sandbox.IsolationManifest{
		RunID:               run.ID,
		OwnerUID:            b.OwnerUID,
		RuntimeOS:           runtime.GOOS,
		SandboxEngine:       sandbox.SandboxEngineName(sandboxed),
		Sandboxed:           sandboxed,
		PIDIsolated:         sandboxed,
		TmpfsIsolated:       sandboxed,
		NetworkMode:         netMode,
		WorktreePath:        worktreePath,
		BaseBranch:          baseBranch,
		Branch:              branch,
		LinkedWorktrees:     linkedWorktrees,
		ReadOnlyMounts:      []string{"/usr", "/bin", "/lib", "/etc/ssl"},
		ExcludedSecretPaths: append([]string{}, sandbox.DefaultExcludedSecretPaths...),
		PortBase:            run.PortBase,
		PortEnd:             run.PortBase + 9,
		ComposeProject:      composeProject,
		ComposeFile:         pCfg.Compose.File,
		RootlessDockerHost:  rootlessDocker,
		ScrubbedEnvKeys:     scrubbedKeys,
		ApprovalPatterns:    approvalPatterns,
		GuardHookPath:       guardHookPath,
		ScopeDriftFiles:     []string{},
		CreatedAt:           store.NowUTC(),
	}
	_ = sandbox.WriteIsolationManifest(worktreePath, run.ID, manifest)

	// Run optional pipeline setup commands inside the isolated worktree with scrubbed env.
	// Uses a detached setup context so short supervisor-tick or HTTP request deadlines never SIGKILL `npm ci` mid-flight.
	if resolvedRepoPath != "" && len(pCfg.Worktree.SetupCommands) > 0 && !req.SimulateOnly {
		b.runSetupCommands(context.WithoutCancel(ctx), run, resolvedRepoPath, bwrapCfg, cleanEnv, pCfg.Worktree.SetupCommands)
	}

	// Create session and persist `working` state using a detached 30s context so a finished setup step
	// is never stranded in `starting` if the original HTTP/tick context elapsed during setup.
	sessCtx, cancelSess := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancelSess()

	if be, err := b.selectBackend(preferredBackend); err == nil {
		handle, err := be.CreateSession(sessCtx, mux.CreateSessionReq{
			Name:    run.ID,
			Workdir: worktreePath,
			Command: finalCmd,
			Env:     isolatedInject,
			Cols:    120,
			Rows:    36,
		})
		if err != nil {
			if req.SimulateOnly || strings.Contains(err.Error(), "Operation not permitted") {
				run.Backend = "headless"
				run.BackendSessionID = run.ID
				run.State = "working"
			} else {
				return failRunAndRelease("create_session", err)
			}
		} else {
			run.Backend = handle.Backend
			run.BackendSessionID = handle.SessionID
			run.State = "working"
		}
	} else {
		// Headless tracking fallback when neither herdr-core nor tmux is reachable (e.g. unit test).
		run.Backend = "headless"
		run.BackendSessionID = run.ID
		run.State = "working"
	}

	if err := b.Store.UpdateRun(sessCtx, run, "state_changed"); err != nil {
		return failRunAndRelease("persist_working_state", err)
	}
	_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
		TS:      store.NowUTC(),
		Role:    "system",
		Runner:  run.ActiveRunner,
		Summary: fmt.Sprintf("Isolated workload started (%s · net:%s · ports %d-%d · %d scrubbed env keys)", manifest.SandboxEngine, manifest.NetworkMode, run.PortBase, run.PortBase+9, len(scrubbedKeys)),
	})
	return *run, nil
}

func (b *LocalBroker) runSetupCommands(ctx context.Context, run *store.Run, baseRepoPath string, bwrapCfg sandbox.BwrapConfig, cleanEnv map[string]string, cmds []string) {
	envSlice := make([]string, 0, len(cleanEnv))
	for k, v := range cleanEnv {
		envSlice = append(envSlice, k+"="+v)
	}
	for _, rawCmd := range cmds {
		rawCmd = strings.TrimSpace(rawCmd)
		if rawCmd == "" {
			continue
		}
		// Fast-path: for `npm ci` / `npm --prefix <dir> ci`, copy-on-write clone `node_modules` from the base checkout
		// when package-lock.json hashes match identically (~150ms vs 30-90s network/disk install per worktree).
		if clonedMsg, cloned := tryFastCloneNodeModules(ctx, baseRepoPath, run.WorktreePath, rawCmd); cloned {
			exitCode := 0
			_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
				TS:       store.NowUTC(),
				Role:     "tool",
				Runner:   run.ActiveRunner,
				ToolName: "pipeline_setup",
				Summary:  fmt.Sprintf("setup ok (%s): %s", clonedMsg, rawCmd),
				ExitCode: &exitCode,
			})
			continue
		}

		sCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		bin, args, _, err := sandbox.WrapCommand(bwrapCfg, []string{"/bin/sh", "-c", rawCmd})
		if err != nil {
			cancel()
			continue
		}
		c := exec.CommandContext(sCtx, bin, args...)
		c.Dir = run.WorktreePath
		c.Env = envSlice
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Cancel = func() error {
			if c.Process != nil {
				_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		c.WaitDelay = 2 * time.Second
		out, runErr := c.CombinedOutput()
		cancel()
		exitCode := 0
		summary := fmt.Sprintf("setup ok: %s", rawCmd)
		if runErr != nil {
			exitCode = 1
			detail := strings.TrimSpace(string(out))
			if len(detail) > 600 {
				detail = detail[len(detail)-600:]
			}
			summary = fmt.Sprintf("setup warning (%v): %s — %s", runErr, rawCmd, detail)
		}
		_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
			TS:       store.NowUTC(),
			Role:     "tool",
			Runner:   run.ActiveRunner,
			ToolName: "pipeline_setup",
			Summary:  summary,
			ExitCode: &exitCode,
		})
	}
}

// tryFastCloneNodeModules detects `npm ci` or `npm --prefix <dir> ci` commands and performs an APFS/reflink
// copy-on-write clone of `node_modules` from the base checkout when `package-lock.json` is byte-identical.
func tryFastCloneNodeModules(ctx context.Context, baseRepoPath, worktreePath, rawCmd string) (string, bool) {
	if baseRepoPath == "" || worktreePath == "" {
		return "", false
	}
	subDir, ok := parseNpmCISubdir(rawCmd)
	if !ok {
		return "", false
	}
	srcDir := filepath.Join(baseRepoPath, subDir)
	dstDir := filepath.Join(worktreePath, subDir)
	srcNM := filepath.Join(srcDir, "node_modules")
	dstNM := filepath.Join(dstDir, "node_modules")
	if info, err := os.Stat(srcNM); err != nil || !info.IsDir() {
		return "", false
	}
	if _, err := os.Stat(dstNM); err == nil {
		return "node_modules already present", true
	}
	if !filesSHA256Equal(filepath.Join(srcDir, "package-lock.json"), filepath.Join(dstDir, "package-lock.json")) {
		return "", false
	}
	cCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(cCtx, "/bin/cp", "-cR", srcNM, dstNM)
	} else {
		cmd = exec.CommandContext(cCtx, "cp", "-a", "--reflink=auto", srcNM, dstNM)
	}
	if err := cmd.Run(); err != nil {
		_ = os.RemoveAll(dstNM)
		return "", false
	}
	return "CoW cloned node_modules (matching package-lock.json)", true
}

func parseNpmCISubdir(rawCmd string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(rawCmd))
	if len(fields) == 2 && fields[0] == "npm" && fields[1] == "ci" {
		return "", true
	}
	if len(fields) == 4 && fields[0] == "npm" && fields[1] == "--prefix" && fields[3] == "ci" {
		dir := filepath.Clean(fields[2])
		if dir == "." || strings.HasPrefix(dir, "..") || filepath.IsAbs(dir) {
			return "", false
		}
		return dir, true
	}
	return "", false
}

func filesSHA256Equal(a, b string) bool {
	ha, okA := fileSHA256(a)
	hb, okB := fileSHA256(b)
	return okA && okB && bytes.Equal(ha, hb)
}

func fileSHA256(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, false
	}
	return h.Sum(nil), true
}

func (b *LocalBroker) SendInput(ctx context.Context, runID, text string) error {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.OwnerUID != b.OwnerUID {
		return errors.New("forbidden: run belongs to another engineer")
	}
	// Evaluate command/steering input against guardrail approval patterns & secret-path exclusions.
	if check, err := b.EvaluateCommand(ctx, runID, text, true); err == nil && check.Decision.RequiresApproval {
		return fmt.Errorf("approval_required: %s", check.Decision.Reason)
	}
	if be, ok := b.Backends[run.Backend]; ok && be != nil {
		_ = be.SendInput(ctx, run.BackendSessionID, text)
	}
	turn := harness.SemanticTurn{
		TS:      store.NowUTC(),
		Role:    "user",
		Runner:  run.ActiveRunner,
		Summary: strings.TrimSpace(text),
	}
	_ = appendTimelineTurn(run.WorktreePath, run.ID, turn)
	_, _ = b.Store.AppendEvent(ctx, run.OwnerUID, run.ID, "turn_appended", turn)
	return nil
}

// EvaluateCommand checks a candidate command against global + repo guardrails and secret-path exclusions.
// When enforceGate is true and approval is required, it pauses the run in `blocked_approval`,
// puts any bound task lease into `approval_hold`, and emits a redacted alert.
func (b *LocalBroker) EvaluateCommand(ctx context.Context, runID, command string, enforceGate bool) (PolicyCheckResp, error) {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return PolicyCheckResp{}, err
	}
	if run.OwnerUID != b.OwnerUID {
		return PolicyCheckResp{}, errors.New("forbidden")
	}
	patterns := b.GlobalApprovalPatterns
	if m, err := sandbox.ReadIsolationManifest(run.WorktreePath, run.ID); err == nil && len(m.ApprovalPatterns) > 0 {
		patterns = mergeUniqueStrings(patterns, m.ApprovalPatterns)
	}
	eval, err := sandbox.NewPolicyEvaluator(patterns)
	if err != nil {
		return PolicyCheckResp{}, err
	}
	decision := eval.CheckCommand(command)
	resp := PolicyCheckResp{Decision: decision}

	if decision.RequiresApproval && enforceGate {
		ap := &store.Approval{
			ID:             store.NewID("ap"),
			RunID:          run.ID,
			OwnerUID:       run.OwnerUID,
			Kind:           "command_gate",
			Summary:        fmt.Sprintf("Approval gate triggered: %s", decision.Reason),
			CommandPreview: strings.TrimSpace(command),
			Status:         "pending",
		}
		if err := b.Store.CreateApproval(ctx, ap); err == nil {
			resp.Approval = ap
		}
		run.State = "blocked_approval"
		_ = b.Store.UpdateRun(ctx, &run, "state_changed")
		if b.TaskEngine != nil {
			_ = b.TaskEngine.SetApprovalHold(ctx, run.ID, true)
		}
		_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
			TS:       store.NowUTC(),
			Role:     "system",
			Runner:   run.ActiveRunner,
			ToolName: "policy_gate",
			Summary:  fmt.Sprintf("Paused for human approval (%s): %s", decision.Reason, strings.TrimSpace(command)),
		})
		if b.OnRedactedAlert != nil {
			b.OnRedactedAlert(ctx, run.OwnerUID, run.ID,
				fmt.Sprintf("Approval needed · %s", run.Repo),
				fmt.Sprintf("Run %s paused at command approval gate.", run.ID),
				"/runs/"+run.ID,
			)
		}
	}
	return resp, nil
}

// CheckRunDrift inspects git diff in the isolated worktree against active peer scope locks.
func (b *LocalBroker) CheckRunDrift(ctx context.Context, runID string) (DriftCheckResp, error) {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return DriftCheckResp{}, err
	}
	baseBranch := "main"
	manifest, mErr := sandbox.ReadIsolationManifest(run.WorktreePath, run.ID)
	if mErr == nil && manifest.BaseBranch != "" {
		baseBranch = manifest.BaseBranch
	}
	changed, _ := sandbox.ChangedFiles(ctx, run.WorktreePath, baseBranch)
	if changed == nil {
		changed = []string{}
	}
	var drift []string
	if b.TaskEngine != nil && len(changed) > 0 {
		if conflicts, err := b.TaskEngine.CheckScopeDrift(ctx, run.ID, run.Repo, changed); err == nil {
			drift = formatDriftConflicts(conflicts)
		}
	}
	if drift == nil {
		drift = []string{}
	}
	now := store.NowUTC()
	if mErr == nil {
		manifest.ScopeDriftFiles = drift
		manifest.LastDriftCheckAt = now
		_ = sandbox.WriteIsolationManifest(run.WorktreePath, run.ID, *manifest)
	}
	return DriftCheckResp{
		ChangedFiles:    changed,
		ScopeDriftFiles: drift,
		CheckedAt:       now,
	}, nil
}

func (b *LocalBroker) InterruptRun(ctx context.Context, runID string) error {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.OwnerUID != b.OwnerUID {
		return errors.New("forbidden")
	}
	if be, ok := b.Backends[run.Backend]; ok && be != nil {
		_ = be.Interrupt(ctx, run.BackendSessionID)
	}
	run.State = "paused"
	_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
		TS:      store.NowUTC(),
		Role:    "system",
		Runner:  run.ActiveRunner,
		Summary: "Session interrupted / paused by engineer",
	})
	return b.Store.UpdateRun(ctx, &run, "state_changed")
}

func (b *LocalBroker) ResumeRun(ctx context.Context, runID string) error {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.OwnerUID != b.OwnerUID {
		return errors.New("forbidden")
	}
	run.State = "working"
	if b.TaskEngine != nil {
		_ = b.TaskEngine.SetApprovalHold(ctx, run.ID, false)
	}
	_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
		TS:      store.NowUTC(),
		Role:    "system",
		Runner:  run.ActiveRunner,
		Summary: "Session resumed by engineer",
	})
	return b.Store.UpdateRun(ctx, &run, "state_changed")
}

func (b *LocalBroker) StopRun(ctx context.Context, runID string) error {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.OwnerUID != b.OwnerUID {
		return errors.New("forbidden")
	}
	if be, ok := b.Backends[run.Backend]; ok && be != nil {
		_ = be.KillSession(ctx, run.BackendSessionID)
	}
	run.State = "completed"
	_ = b.Store.ReleasePortSlot(ctx, run.ID)
	return b.Store.UpdateRun(ctx, &run, "state_changed")
}

func (b *LocalBroker) SwitchModel(ctx context.Context, req SwitchModelReq) (failover.SwitchResult, error) {
	run, err := b.Store.GetRun(ctx, req.RunID)
	if err != nil {
		return failover.SwitchResult{}, err
	}
	if run.OwnerUID != b.OwnerUID {
		return failover.SwitchResult{}, errors.New("forbidden")
	}
	be := b.Backends[run.Backend]
	reason := req.Reason
	if reason == "" {
		reason = "manual model switch"
	}
	return b.Failover.SwitchModel(ctx, be, req.RunID, req.TargetRunner, "main", reason, req.Automatic)
}

func (b *LocalBroker) SquashWIP(ctx context.Context, req SquashReq) (string, error) {
	run, err := b.Store.GetRun(ctx, req.RunID)
	if err != nil {
		return "", err
	}
	if run.OwnerUID != b.OwnerUID {
		return "", errors.New("forbidden")
	}
	return sandbox.SquashWIPCheckpoints(ctx, run.WorktreePath, req.BaseBranch, req.FinalMessage)
}

// CreateCheckpoint creates an on-demand reversible wip(df) checkpoint commit inside the isolated worktree.
func (b *LocalBroker) CreateCheckpoint(ctx context.Context, runID, note string) (CheckpointResp, error) {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return CheckpointResp{}, err
	}
	if run.OwnerUID != b.OwnerUID {
		return CheckpointResp{}, errors.New("forbidden")
	}
	label := strings.TrimSpace(note)
	if label == "" {
		label = "manual"
	}
	sha, created, err := sandbox.CreateWIPCheckpoint(ctx, run.WorktreePath, run.ActiveRunner, label)
	if err != nil {
		return CheckpointResp{}, err
	}
	if created {
		_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
			TS:       store.NowUTC(),
			Role:     "system",
			Runner:   run.ActiveRunner,
			ToolName: "git_checkpoint",
			Summary:  fmt.Sprintf("Created reversible WIP checkpoint %s (%s)", sha, label),
		})
		_, _ = b.Store.AppendEvent(ctx, run.OwnerUID, run.ID, "checkpoint_created", map[string]any{
			"sha":  sha,
			"note": label,
		})
	}
	return CheckpointResp{SHA: sha, Created: created}, nil
}

// TeardownRun stops the active multiplexer session and isolated Compose stack, safely removes the Git worktree
// (refusing removal on dirty/uncommitted changes unless force=true), releases port slots, and releases any active task lease.
func (b *LocalBroker) TeardownRun(ctx context.Context, runID string, force bool) (TeardownResp, error) {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return TeardownResp{}, err
	}
	if run.OwnerUID != b.OwnerUID {
		return TeardownResp{}, errors.New("forbidden")
	}

	// Verify worktree cleanliness before tearing down when backed by a real Git repository.
	repoPath := b.resolveRepoPath(ctx, run.Repo, "")
	wtRemoved := false
	if run.WorktreePath != "" {
		if _, err := os.Stat(run.WorktreePath); err == nil {
			if repoPath != "" {
				if err := sandbox.SafeRemoveWorktree(ctx, repoPath, run.WorktreePath, force); err != nil {
					return TeardownResp{}, fmt.Errorf("worktree_dirty: %w", err)
				}
				wtRemoved = true
			} else if strings.HasPrefix(filepath.Clean(run.WorktreePath), filepath.Clean(b.BaseWorkdir)) {
				if err := os.RemoveAll(run.WorktreePath); err == nil {
					wtRemoved = true
				}
			}
		}
	}

	// Best-effort cleanup of linked sibling worktrees.
	for _, lw := range run.LinkedWorktrees {
		if strings.HasPrefix(filepath.Clean(lw), filepath.Clean(b.BaseWorkdir)) {
			_ = os.RemoveAll(lw)
		}
	}

	if be, ok := b.Backends[run.Backend]; ok && be != nil {
		_ = be.KillSession(ctx, run.BackendSessionID)
	}

	composeStopped := false
	if run.ComposeProject != "" {
		if err := services.DownComposeProject(ctx, run.ComposeProject, ""); err == nil {
			composeStopped = true
		}
	}

	_ = b.Store.ReleasePortSlot(ctx, run.ID)
	if b.TaskEngine != nil && run.TaskID != "" {
		_, _ = b.TaskEngine.ReleaseTask(ctx, tasks.Caller{
			UID:     b.OwnerUID,
			Login:   b.OwnerLogin,
			RunID:   run.ID,
			IsHuman: true,
		}, run.TaskID, "Worktree torn down cleanly", false)
	}

	run.State = "stopped"
	if err := b.Store.UpdateRun(ctx, &run, "state_changed"); err != nil {
		return TeardownResp{}, err
	}
	_ = b.Store.WriteAudit(store.AuditEntry{
		ActorUID: b.OwnerUID,
		Actor:    b.OwnerLogin,
		Action:   "run.teardown",
		TargetID: run.ID,
		Metadata: map[string]any{"force": force, "worktree_removed": wtRemoved, "compose_stopped": composeStopped},
	})
	return TeardownResp{
		RunID:           run.ID,
		WorktreeRemoved: wtRemoved,
		ComposeStopped:  composeStopped,
		State:           run.State,
	}, nil
}

func (b *LocalBroker) InspectRun(ctx context.Context, runID string) (SessionInspectResp, error) {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return SessionInspectResp{}, err
	}
	turns := readTimelineTurns(run.WorktreePath, run.ID, 40)
	if ad, ok := b.Adapters[run.ActiveRunner]; ok {
		if harnessTurns, err := ad.ParseRecentTurns(run.WorktreePath, run.ID, 30); err == nil && len(harnessTurns) > 0 {
			turns = append(turns, harnessTurns...)
		}
	}
	if turns == nil {
		turns = []harness.SemanticTurn{}
	}
	var snapshot string
	if be, ok := b.Backends[run.Backend]; ok && be != nil {
		snapshot, _ = be.CaptureSnapshot(ctx, run.BackendSessionID, 120)
	}
	changed, _ := sandbox.ChangedFiles(ctx, run.WorktreePath, "main")
	if changed == nil {
		changed = []string{}
	}
	var drift []string
	if b.TaskEngine != nil && len(changed) > 0 {
		if conflicts, err := b.TaskEngine.CheckScopeDrift(ctx, run.ID, run.Repo, changed); err == nil {
			drift = formatDriftConflicts(conflicts)
		}
	}
	if drift == nil {
		drift = []string{}
	}
	manifest, err := sandbox.ReadIsolationManifest(run.WorktreePath, run.ID)
	if err != nil {
		// Synthesize accurate runtime posture for runs created before isolation.json existed.
		_, scrubbed := sandbox.ScrubEnv(os.Environ(), nil)
		manifest = &sandbox.IsolationManifest{
			RunID:               run.ID,
			OwnerUID:            run.OwnerUID,
			RuntimeOS:           runtime.GOOS,
			SandboxEngine:       sandbox.SandboxEngineName(runtime.GOOS == "linux"),
			Sandboxed:           runtime.GOOS == "linux",
			PIDIsolated:         runtime.GOOS == "linux",
			TmpfsIsolated:       runtime.GOOS == "linux",
			NetworkMode:         "shared",
			WorktreePath:        run.WorktreePath,
			BaseBranch:          "main",
			Branch:              run.Branch,
			LinkedWorktrees:     []string{},
			ReadOnlyMounts:      []string{"/usr", "/bin", "/lib", "/etc/ssl"},
			ExcludedSecretPaths: append([]string{}, sandbox.DefaultExcludedSecretPaths...),
			PortBase:            run.PortBase,
			PortEnd:             run.PortBase + 9,
			ComposeProject:      run.ComposeProject,
			RootlessDockerHost:  sandbox.DetectRootlessDockerHost(run.OwnerUID),
			ScrubbedEnvKeys:     scrubbed,
			ApprovalPatterns:    append([]string{}, b.GlobalApprovalPatterns...),
			ScopeDriftFiles:     drift,
			LastDriftCheckAt:    store.NowUTC(),
			CreatedAt:           run.CreatedAt,
		}
	} else if len(drift) > 0 {
		manifest.ScopeDriftFiles = drift
	}
	commits := sandbox.RecentCommits(ctx, run.WorktreePath, 10)
	if commits == nil {
		commits = []sandbox.CommitInfo{}
	}
	var handoffMD string
	if raw, err := os.ReadFile(filepath.Join(run.WorktreePath, ".darkfactory", "state", run.ID, "handoff.md")); err == nil {
		handoffMD = string(raw)
	}
	return SessionInspectResp{
		Run:             run,
		Turns:           turns,
		DiffStat:        sandbox.DiffStat(ctx, run.WorktreePath, "main"),
		UnifiedDiff:     sandbox.UnifiedDiff(ctx, run.WorktreePath, "main", 24000),
		Commits:         commits,
		HandoffMarkdown: handoffMD,
		ChangedFiles:    changed,
		ScopeDriftFiles: drift,
		Isolation:       manifest,
		Snapshot:        snapshot,
	}, nil
}

func appendTimelineTurn(worktreePath, runID string, turn harness.SemanticTurn) error {
	if worktreePath == "" || runID == "" {
		return nil
	}
	dir := filepath.Join(worktreePath, ".darkfactory", "state", runID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	raw, err := json.Marshal(turn)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "timeline.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(raw, '\n'))
	return err
}

func readTimelineTurns(worktreePath, runID string, limit int) []harness.SemanticTurn {
	if worktreePath == "" || runID == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(worktreePath, ".darkfactory", "state", runID, "timeline.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []harness.SemanticTurn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for sc.Scan() {
		var t harness.SemanticTurn
		if err := json.Unmarshal(sc.Bytes(), &t); err == nil {
			out = append(out, t)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (b *LocalBroker) AttachPTY(ctx context.Context, runID string, cols, rows int) (io.ReadWriteCloser, error) {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.OwnerUID != b.OwnerUID {
		return nil, errors.New("forbidden")
	}
	be, ok := b.Backends[run.Backend]
	if !ok || be == nil {
		return nil, fmt.Errorf("backend %q unavailable for PTY attach", run.Backend)
	}
	return be.AttachPTY(ctx, run.BackendSessionID, cols, rows)
}

// ServeUnix exposes this engineer's LocalBroker over /run/user/<uid>/darkfactory/broker.sock (mode 0660).
func (b *LocalBroker) ServeUnix(ctx context.Context, socketPath string) error {
	if err := os.MkdirAll(filepath.Dir(socketPath), 0o750); err != nil {
		return err
	}
	_ = os.Remove(socketPath)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("listen broker unix %s: %w", socketPath, err)
	}
	_ = os.Chmod(socketPath, 0o660)

	srv := &http.Server{Handler: b.HTTPHandler()}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
		_ = os.Remove(socketPath)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// HTTPHandler returns the internal HTTP/WS handler for broker RPC & kernel-stamped MCP task forwarding.
func (b *LocalBroker) HTTPHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /rpc/spawn", func(w http.ResponseWriter, r *http.Request) {
		var req SpawnRunReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		run, err := b.SpawnRun(r.Context(), req)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(run)
	})
	m.HandleFunc("POST /rpc/input", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RunID string `json:"run_id"`
			Text  string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := b.SendInput(r.Context(), req.RunID, req.Text); err != nil {
			writeBrokerError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /rpc/interrupt", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ RunID string `json:"run_id"` }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := b.InterruptRun(r.Context(), req.RunID); err != nil {
			writeBrokerError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /rpc/resume", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ RunID string `json:"run_id"` }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := b.ResumeRun(r.Context(), req.RunID); err != nil {
			writeBrokerError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /rpc/stop", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ RunID string `json:"run_id"` }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if err := b.StopRun(r.Context(), req.RunID); err != nil {
			writeBrokerError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /rpc/switch", func(w http.ResponseWriter, r *http.Request) {
		var req SwitchModelReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := b.SwitchModel(r.Context(), req)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	m.HandleFunc("POST /rpc/squash", func(w http.ResponseWriter, r *http.Request) {
		var req SquashReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		sha, err := b.SquashWIP(r.Context(), req)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"sha": sha})
	})
	m.HandleFunc("POST /rpc/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RunID string `json:"run_id"`
			Note  string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := b.CreateCheckpoint(r.Context(), req.RunID, req.Note)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	m.HandleFunc("POST /rpc/teardown", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RunID string `json:"run_id"`
			Force bool   `json:"force"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := b.TeardownRun(r.Context(), req.RunID, req.Force)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	m.HandleFunc("POST /rpc/policy-check", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RunID       string `json:"run_id"`
			Command     string `json:"command"`
			EnforceGate bool   `json:"enforce_gate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := b.EvaluateCommand(r.Context(), req.RunID, req.Command, req.EnforceGate)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	m.HandleFunc("POST /rpc/drift-check", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RunID string `json:"run_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := b.CheckRunDrift(r.Context(), req.RunID)
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	m.HandleFunc("GET /rpc/inspect", func(w http.ResponseWriter, r *http.Request) {
		res, err := b.InspectRun(r.Context(), r.URL.Query().Get("run_id"))
		if err != nil {
			writeBrokerError(w, err)
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	m.HandleFunc("GET /rpc/pty", func(w http.ResponseWriter, r *http.Request) {
		runID := r.URL.Query().Get("run_id")
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		pt, err := b.AttachPTY(r.Context(), runID, 100, 32)
		if err != nil {
			_ = conn.Write(r.Context(), websocket.MessageText, []byte("PTY attach error: "+err.Error()+"\r\n"))
			return
		}
		defer pt.Close()
		BridgePTYWebSocket(r.Context(), pt, conn)
	})
	return m
}

// BridgePTYWebSocket streams bytes bidirectionally between an io.ReadWriteCloser PTY and a WebSocket.
func BridgePTYWebSocket(ctx context.Context, pt io.ReadWriteCloser, conn *websocket.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		defer cancel()
		buf := make([]byte, 4096)
		for {
			n, err := pt.Read(buf)
			if n > 0 {
				if wErr := conn.Write(ctx, websocket.MessageBinary, buf[:n]); wErr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if len(data) > 0 {
			if _, wErr := pt.Write(data); wErr != nil {
				return
			}
		}
	}
}

func writeBrokerError(w http.ResponseWriter, err error) {
	var conflict *tasks.ClaimConflict
	if errors.As(err, &conflict) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(conflict)
		return
	}
	http.Error(w, err.Error(), http.StatusBadRequest)
}

func binaryAvailable(bin string) bool {
	return harness.ResolveBinary(bin, "") != ""
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 24 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "task"
	}
	return out
}

func sanitizePathSeg(repo string) string {
	return strings.ReplaceAll(strings.Trim(repo, "/"), "/", "_")
}

func formatDriftConflicts(conflicts []tasks.DriftConflict) []string {
	if len(conflicts) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(conflicts))
	for _, c := range conflicts {
		out = append(out, fmt.Sprintf("%s (locked by %s: %s)", c.File, c.HeldByTaskID, c.LockedGlob))
	}
	return out
}

func mergeUniqueStrings(lists ...[]string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, list := range lists {
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if _, ok := seen[item]; ok {
				continue
			}
			seen[item] = struct{}{}
			out = append(out, item)
		}
	}
	return out
}
