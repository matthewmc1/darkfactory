package broker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/harness/antigravity"
	"github.com/matthewmc1/darkfactory/internal/harness/claude"
	"github.com/matthewmc1/darkfactory/internal/harness/failover"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

// LocalBroker executes agent lifecycle operations strictly under the owning engineer's UID.
type LocalBroker struct {
	OwnerUID      int
	OwnerLogin    string
	OwnerUsername string
	BaseWorkdir   string
	DFBinary      string
	BrokerSocket  string
	PublicBaseURL string
	Store         *store.Store
	TaskEngine    *tasks.Engine
	Backends      map[string]mux.SessionBackend
	Adapters      map[string]harness.AgentAdapter
	Failover      *failover.Controller
	EnforceBwrap  bool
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
		OwnerUID:      uid,
		OwnerLogin:    login,
		OwnerUsername: username,
		BaseWorkdir:   baseWorkdir,
		DFBinary:      dfBinary,
		BrokerSocket:  brokerSocket,
		PublicBaseURL: strings.TrimRight(publicBaseURL, "/"),
		Store:         st,
		TaskEngine:    taskEng,
		Backends:      backends,
		Adapters:      adapters,
		Failover:      fo,
		EnforceBwrap:  enforceBwrap,
	}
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
	runner := req.Runner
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

	// Provision worktree if RepoPath is a real git repo; otherwise create a scoped workspace dir.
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

	// Allocate deterministic port slot + persist run before booting session.
	if err := b.Store.CreateRun(ctx, run); err != nil {
		return store.Run{}, err
	}

	baseBranch := req.BaseBranch
	if baseBranch == "" {
		baseBranch = "main"
	}
	if req.RepoPath != "" {
		if _, err := os.Stat(filepath.Join(req.RepoPath, ".git")); err == nil {
			if pCfg, err := config.LoadPipelineConfig(req.RepoPath, req.Repo); err == nil {
				if req.BaseBranch == "" && pCfg.Worktree.DefaultBaseBranch != "" {
					baseBranch = pCfg.Worktree.DefaultBaseBranch
				}
			}
			if _, err := sandbox.ProvisionWorktree(ctx, req.RepoPath, baseBranch, branch, worktreePath, run.PortBase, composeProject, b.DFBinary); err != nil {
				run.State = "failed"
				_ = b.Store.UpdateRun(ctx, run, "state_changed")
				return store.Run{}, err
			}
		} else {
			_ = os.MkdirAll(worktreePath, 0o750)
		}
	} else {
		_ = os.MkdirAll(worktreePath, 0o750)
	}

	// Write prompt + MCP server wiring into worktree state dir.
	stateDir := filepath.Join(worktreePath, ".darkfactory", "state", run.ID)
	_ = os.MkdirAll(stateDir, 0o750)
	promptFile := filepath.Join(stateDir, "prompt.md")
	_ = os.WriteFile(promptFile, []byte(req.Prompt+"\n"), 0o600)
	_ = harness.WriteWorktreeMCPConfig(worktreePath, b.DFBinary, b.BrokerSocket, run.ID)

	// Build runner launch command (fallback to interactive shell in --dev / simulate mode if claude/agy isn't installed locally).
	launchCmd := adapter.BuildLaunchCmd(harness.LaunchSpec{
		WorktreePath: worktreePath,
		PromptFile:   promptFile,
		Model:        adapter.DefaultModel(),
		DFBinary:     b.DFBinary,
		BrokerSocket: b.BrokerSocket,
		RunID:        run.ID,
	})
	if req.SimulateOnly || !binaryAvailable(launchCmd[0]) {
		launchCmd = []string{"/bin/sh", "-c", fmt.Sprintf("printf 'darkfactory run %%s [%%s] ready in %%s\\n' %q %q %q; exec /bin/sh", run.ID, runner, worktreePath)}
	}

	// Wrap inside bwrap on Linux when enforced/available.
	bin, args, _, wrapErr := sandbox.WrapCommand(sandbox.BwrapConfig{
		WorktreePath: worktreePath,
		ShareNetwork: true,
		EnforceLinux: b.EnforceBwrap,
	}, launchCmd)
	if wrapErr != nil {
		run.State = "failed"
		_ = b.Store.UpdateRun(ctx, run, "state_changed")
		return store.Run{}, wrapErr
	}
	finalCmd := append([]string{bin}, args...)

	if be, err := b.selectBackend(req.Backend); err == nil {
		handle, err := be.CreateSession(ctx, mux.CreateSessionReq{
			Name:    run.ID,
			Workdir: worktreePath,
			Command: finalCmd,
			Env: map[string]string{
				"DARKFACTORY_RUN_ID": run.ID,
				"DARKFACTORY_RUNNER": runner,
				"DF_PORT_BASE":       fmt.Sprintf("%d", run.PortBase),
			},
			Cols: 120,
			Rows: 36,
		})
		if err != nil {
			run.State = "failed"
			_ = b.Store.UpdateRun(ctx, run, "state_changed")
			return store.Run{}, err
		}
		run.Backend = handle.Backend
		run.BackendSessionID = handle.SessionID
		run.State = "working"
	} else {
		// Headless tracking fallback when neither herdr-core nor tmux is reachable (e.g. unit test).
		run.Backend = "headless"
		run.BackendSessionID = run.ID
		run.State = "working"
	}

	if err := b.Store.UpdateRun(ctx, run, "state_changed"); err != nil {
		return store.Run{}, err
	}
	_ = appendTimelineTurn(run.WorktreePath, run.ID, harness.SemanticTurn{
		TS:      store.NowUTC(),
		Role:    "system",
		Runner:  run.ActiveRunner,
		Summary: fmt.Sprintf("Session started on branch %s (%s · port %d)", run.Branch, run.Backend, run.PortBase),
	})
	return *run, nil
}

func (b *LocalBroker) SendInput(ctx context.Context, runID, text string) error {
	run, err := b.Store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.OwnerUID != b.OwnerUID {
		return errors.New("forbidden: run belongs to another engineer")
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
	if b.TaskEngine != nil && len(changed) > 0 {
		_, _ = b.TaskEngine.CheckScopeDrift(ctx, run.ID, run.Repo, changed)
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
	_, err := exec.LookPath(bin)
	return err == nil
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
