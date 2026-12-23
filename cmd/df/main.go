package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/broker"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/gateway"
	"github.com/matthewmc1/darkfactory/internal/gitauth"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/mux/herdr"
	"github.com/matthewmc1/darkfactory/internal/mux/tmux"
	"github.com/matthewmc1/darkfactory/internal/notify"
	"github.com/matthewmc1/darkfactory/internal/orca"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
	"github.com/matthewmc1/darkfactory/internal/watchdog"
	"github.com/matthewmc1/darkfactory/internal/worker"
)

var version = "0.12.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}
	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "gateway":
		err = cmdGateway(args)
	case "broker":
		err = cmdBroker(args)
	case "dev":
		err = cmdDev(args)
	case "doctor":
		err = cmdDoctor(args)
	case "init":
		err = cmdInit(args)
	case "guard":
		err = cmdGuard(args)
	case "mcp-tasks":
		err = cmdMCPTasks(args)
	case "git-credential":
		err = cmdGitCredential(args)
	case "run":
		err = cmdRun(args)
	case "ls":
		err = cmdListRuns(args)
	case "switch":
		err = cmdSwitch(args)
	case "squash":
		err = cmdSquash(args)
	case "task":
		err = cmdTask(args)
	case "repo":
		err = cmdRepo(args)
	case "project":
		err = cmdProject(args)
	case "services":
		err = cmdServices(args)
	case "ops":
		err = cmdOps(args)
	case "factory":
		err = cmdFactory(args)
	case "worker":
		err = cmdWorker(args)
	case "sre-hub":
		err = cmdSREHub(args)
	case "version", "--version", "-v":
		fmt.Printf("darkfactory %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", sub)
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`darkfactory (df) — Zero-Trust Remote Agent Platform & AI-Native Task Engine

Daemons & Local Desktop Mode:
  df gateway --config /etc/darkfactory/config.yaml   Run Tailscale WhoIs control plane (dfd)
  df broker  --uid <uid> --socket <path>             Run per-engineer isolated broker (dfd-user)
  df dev     [--listen 127.0.0.1:8443] [--lan] [--seed]      Run local desktop/LAN hub on macOS/Linux
  df sre-hub [--listen 127.0.0.1:8444] [--lan] [--data-dir]  Run dedicated GCP SRE Observability & Incident Hub
  df worker  [--hub http://127.0.0.1:8443] [--max-slots 2] [--dry-run] [--once] | install-launchd  Run autonomous Mac/Linux execution worker

Diagnostics & Agent Bridges:
  df doctor  [--local] [--remote <url>]              Verify desktop & remote host prerequisites
  df init    [--dir .] [--service <name>] [--force]  Scaffold .darkfactory/pipeline.yaml, .mcp.json & AGENTS.md
  df guard   --run <id> [--claude-hook] -- <cmd...>  Evaluate command against workload isolation & approval guardrails
  df mcp-tasks --db <path> --run-id <id>             Run authenticated darkfactory-tasks stdio MCP server
  df git-credential                                  Git credential helper (mints 1h branch-scoped tokens)

Engineer CLI (local or --remote https://<host>.<tailnet>.ts.net):
  df run     --repo <org/repo> --title <t> [--task <id>] [--runner claude-max|gemini-ultra]
  df ls                                              List your active runs
  df switch  --run <id> [--to claude-max|gemini-ultra]
  df squash  --run <id> --message "<commit msg>"
  df task    list | ready | create | claim | done
  df repo    list | add --name <org/repo> --path <dir> | remove --id <id>
  df services                                        Show live Rootless Compose previews & staging health
  df ops     status | awake <auto|always|off> | autopilot <on|off> | tick | test-alert
  df factory status | tick | labels-init | objectives | plan | review-pr | approve-issue | sre-incidents | simulate-incident
`)
}

func cmdGateway(args []string) error {
	fs := flag.NewFlagSet("gateway", flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/darkfactory/config.yaml", "path to host config.yaml")
	_ = fs.Parse(args)

	cfg, err := config.LoadHostConfig(*cfgPath)
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.StateDBPath, cfg.AuditLogPath)
	if err != nil {
		return err
	}
	defer st.Close()

	taskEng := tasks.NewEngine(st, time.Duration(cfg.Limits.DefaultTaskLeaseMin)*time.Minute)
	vapid, err := notify.LoadOrCreateVAPIDKeys(cfg.Notify.VAPIDKeysPath, cfg.Notify.VAPIDSubject)
	if err != nil {
		return fmt.Errorf("init vapid keys: %w", err)
	}
	dispatcher := &notify.Dispatcher{
		Store: st,
		VAPID: vapid,
		Slack: notify.NewSlackNotifier(cfg.Notify.SlackWebhookURL, cfg.Notify.PublicBaseURL),
	}

	var minter *gitauth.TokenMinter
	if cfg.GitHubApp.PrivateKeyPath != "" {
		if m, err := gitauth.NewTokenMinter(cfg.GitHubApp, st); err == nil {
			minter = m
		}
	}

	ka := watchdog.NewKeepAwakeManager()
	defer ka.Release()
	factoryEng := factory.NewEngine(st, taskEng, dispatcher, 0)
	srv := &gateway.Server{
		Config:    cfg,
		Store:     st,
		Tasks:     taskEng,
		Auth:      auth.NewTailscaleAuth(cfg, st),
		KeepAwake: ka,
		Factory:   factoryEng,
		Orca:      orca.NewBridge(),
		ResolveBroker: func(p auth.Principal) (broker.Broker, error) {
			if p.BrokerSocket == "" {
				return nil, fmt.Errorf("no broker socket configured for uid %d", p.UID)
			}
			return broker.NewUnixClient(p.BrokerSocket), nil
		},
		Services:  services.NewCollector(st, cfg.StagingServices),
		Notify:    dispatcher,
		GitMinter: minter,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	factoryEng.StartLoop(ctx)

	// Background stale-lease sweeper (respecting approval_hold leases).
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if stale, err := taskEng.SweepStaleLeases(ctx); err == nil {
					for _, tk := range stale {
						if tk.ClaimedByUID != nil {
							_ = dispatcher.NotifyUser(ctx, *tk.ClaimedByUID,
								fmt.Sprintf("Stale lease · %s", tk.ID),
								fmt.Sprintf("Task %s lease expired; branch preserved", tk.ID),
								"stale-"+tk.ID,
								"/tasks",
							)
						}
					}
				}
			}
		}
	}()

	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	if cfg.ListenUnixSocket != "" {
		_ = os.MkdirAll(filepath.Dir(cfg.ListenUnixSocket), 0o750)
		_ = os.Remove(cfg.ListenUnixSocket)
		ln, err := net.Listen("unix", cfg.ListenUnixSocket)
		if err != nil {
			return err
		}
		_ = os.Chmod(cfg.ListenUnixSocket, 0o660)
		fmt.Printf("darkfactory gateway listening on unix://%s\n", cfg.ListenUnixSocket)
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}

	fmt.Printf("darkfactory gateway listening on http://%s (serve privately via tailscale serve)\n", cfg.ListenAddr)
	httpSrv.Addr = cfg.ListenAddr
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func cmdBroker(args []string) error {
	fs := flag.NewFlagSet("broker", flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/darkfactory/config.yaml", "path to host config.yaml")
	uid := fs.Int("uid", os.Getuid(), "engineer linux UID")
	login := fs.String("login", "", "engineer Tailscale login")
	username := fs.String("username", "", "engineer linux username")
	socketPath := fs.String("socket", "", "unix socket path (default /run/user/<uid>/darkfactory/broker.sock)")
	herdrSocket := fs.String("herdr-socket", "", "herdr-core OpenRPC socket path")
	tmuxSocket := fs.String("tmux-socket", "", "tmux socket path")
	workdir := fs.String("workdir", "", "base worktree directory")
	_ = fs.Parse(args)

	if *username == "" {
		if u, err := user.Current(); err == nil {
			*username = u.Username
		}
	}
	if *login == "" {
		*login = *username + "@local"
	}
	if *socketPath == "" {
		*socketPath = fmt.Sprintf("/run/user/%d/darkfactory/broker.sock", *uid)
	}
	if *herdrSocket == "" {
		*herdrSocket = fmt.Sprintf("/run/user/%d/darkfactory/herdr.sock", *uid)
	}
	if *tmuxSocket == "" {
		*tmuxSocket = fmt.Sprintf("/run/user/%d/darkfactory/tmux.sock", *uid)
	}

	cfg := config.DefaultHostConfig()
	if loaded, err := config.LoadHostConfig(*cfgPath); err == nil {
		cfg = loaded
	}
	if *workdir == "" {
		home, _ := os.UserHomeDir()
		*workdir = filepath.Join(home, "darkfactory")
	}

	st, err := store.Open(cfg.StateDBPath, cfg.AuditLogPath)
	if err != nil {
		return err
	}
	defer st.Close()
	taskEng := tasks.NewEngine(st, time.Duration(cfg.Limits.DefaultTaskLeaseMin)*time.Minute)

	dfBin, _ := os.Executable()
	backends := map[string]mux.SessionBackend{
		"herdr": herdr.NewClient(*herdrSocket),
		"tmux":  &tmux.Adapter{SocketPath: *tmuxSocket},
	}

	brk := broker.NewLocalBroker(
		*uid, *login, *username, *workdir, dfBin, *socketPath, cfg.Notify.PublicBaseURL,
		st, taskEng, backends, nil, runtime.GOOS == "linux",
	)
	brk.GlobalApprovalPatterns = cfg.GlobalApprovalRegexes
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	brk.StartSupervisor(ctx, 15*time.Second)

	fmt.Printf("darkfactory broker (uid=%d) listening on unix://%s\n", *uid, *socketPath)
	return brk.ServeUnix(ctx, *socketPath)
}

func cmdDev(args []string) error {
	fs := flag.NewFlagSet("dev", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8443", "listen address (defaults to 0.0.0.0:8443 when --lan is set)")
	lan := fs.Bool("lan", false, "expose on local RFC1918 LAN & Tailscale mesh (public IPs still rejected)")
	dataDir := fs.String("data-dir", ".darkfactory-dev", "local state directory")
	seed := fs.Bool("seed", false, "seed sample demo tasks, approvals & staging services on empty DB")
	_ = fs.Parse(args)

	if *lan && *listen == "127.0.0.1:8443" {
		*listen = "0.0.0.0:8443"
	}
	if !*lan && !strings.HasPrefix(*listen, "127.0.0.1:") && !strings.HasPrefix(*listen, "localhost:") && !strings.HasPrefix(*listen, "[::1]:") {
		return fmt.Errorf("refusing non-loopback address %q without --lan (use --lan for private LAN or `df gateway` + Tailscale)", *listen)
	}

	absData, err := filepath.Abs(*dataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absData, 0o750); err != nil {
		return err
	}

	st, err := store.Open(filepath.Join(absData, "state.db"), filepath.Join(absData, "audit.jsonl"))
	if err != nil {
		return err
	}
	defer st.Close()

	taskEng := tasks.NewEngine(st, 15*time.Minute)
	vapid, err := notify.LoadOrCreateVAPIDKeys(filepath.Join(absData, "vapid-keys.json"), "mailto:dev@darkfactory.invalid")
	if err != nil {
		return err
	}
	dispatcher := &notify.Dispatcher{Store: st, VAPID: vapid}

	uid := os.Getuid()
	username := "engineer"
	if u, err := user.Current(); err == nil {
		username = u.Username
	}
	login := username + "@local.dev"

	cfg := config.DefaultHostConfig()
	cfg.ListenAddr = *listen
	cfg.BaseWorkdir = absData
	cfg.Notify.PublicBaseURL = "http://" + *listen
	if *seed {
		cfg.StagingServices = []config.StagingServiceConfig{
			{
				ID:             "stg-api-gateway",
				Name:           "api-gateway (staging)",
				ComposeProject: "staging-api-gateway",
				HealthURL:      "internal://healthz",
				PreviewURL:     "http://" + *listen + "/healthz",
			},
			{
				ID:             "stg-worker-queue",
				Name:           "billing-worker (staging)",
				ComposeProject: "staging-billing-worker",
				HealthURL:      "internal://healthz",
				PreviewURL:     "http://" + *listen + "/healthz",
			},
		}
	}

	dfBin, _ := os.Executable()
	tmuxSock := filepath.Join("/tmp", fmt.Sprintf("df_dev_tmux_%d.sock", uid))
	backends := map[string]mux.SessionBackend{
		"tmux": &tmux.Adapter{SocketPath: tmuxSock},
	}
	if herdrSock := os.Getenv("HERDR_SOCKET_PATH"); herdrSock != "" {
		backends["herdr"] = herdr.NewClient(herdrSock)
	}

	localBrk := broker.NewLocalBroker(
		uid, login, username, absData, dfBin, "", cfg.Notify.PublicBaseURL,
		st, taskEng, backends,
		func(ctx context.Context, ownerUID int, runID, title, body, url string) {
			opsCfg, _ := st.GetFactoryOpsConfig(ctx)
			_ = dispatcher.NotifyChannels(ctx, ownerUID, title, body, "fo-"+runID, url, notify.ChannelOptions{
				NtfyTopic:       opsCfg.NtfyTopic,
				SlackWebhookURL: opsCfg.SlackWebhookURL,
				PublicBaseURL:   cfg.Notify.PublicBaseURL,
				MacOSNotify:     opsCfg.MacOSNotifyEnabled,
			})
		},
		false,
	)
	localBrk.GlobalApprovalPatterns = cfg.GlobalApprovalRegexes
	if cwd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(cwd, ".git")); err == nil {
			localBrk.RepoMap["matthewmc1/darkfactory"] = cwd
			localBrk.RepoMap[filepath.Base(cwd)] = cwd
			_ = st.UpsertRepo(context.Background(), &store.RegisteredRepo{
				Name:              "matthewmc1/darkfactory",
				DisplayName:       "darkfactory",
				GitHubRepo:        "matthewmc1/darkfactory",
				LocalPath:         cwd,
				DefaultBranch:     "main",
				DefaultRunner:     "claude-max",
				Blueprint:         "go-react-service",
				DirectionMarkdown: "Zero-trust software factory enabling parallel isolated agent workloads over herdr & tmux, with atomic MCP scope-locks, consistent architectural guardrails, and staged rollout telemetry.",
				DesignStandards:   "Zero-CGO static Go control plane with `-race` tests; warm-paper editorial light-mode PWA (#FAF9F6 / #FFFFFF / #111110, restrained #D9481E ember); strict secret scrubbing and native PreToolUse guard hooks.",
				GuardrailProfile:  "strict",
				PreferredBackend:  "herdr",
				MaxParallelRuns:   4,
				RolloutStages:     []string{"preview", "staging", "production"},
				OwnerUID:          uid,
			})
		}
	}

	if *seed {
		seedDevState(context.Background(), st, taskEng, uid, login, absData)
		seedProjectGovernance(context.Background(), st, taskEng, uid, login)
		seedChangeTrain(context.Background(), st)
	}

	factoryEng := factory.NewEngine(st, taskEng, dispatcher, uid)
	if host, err := os.Hostname(); err == nil {
		_, _ = st.UpsertWorkerNode(context.Background(), store.WorkerNode{
			ID:           "local-" + strings.ToLower(strings.TrimSpace(host)),
			Hostname:     host,
			OS:           runtime.GOOS,
			Arch:         runtime.GOARCH,
			Capabilities: []string{"claude-max", "gemini-ultra", "tmux"},
			MaxSlots:     3,
			Status:       "online",
		})
	}
	objs, _ := factoryEng.ScanAllObjectives(context.Background(), "")
	for _, o := range objs {
		if strings.TrimSpace(o.Observability.HealthURL) != "" {
			cfg.StagingServices = append(cfg.StagingServices, config.StagingServiceConfig{
				ID:             "app-" + o.AppName,
				Name:           o.DisplayName,
				ComposeProject: o.Observability.GCPService,
				HealthURL:      o.Observability.HealthURL,
				PreviewURL:     o.Observability.HealthURL,
			})
		}
	}

	srv := &gateway.Server{
		Config: cfg,
		Store:  st,
		Tasks:  taskEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{
				UID:            uid,
				Username:       username,
				TailscaleLogin: login,
				Role:           "admin",
			},
			Store:    st,
			AllowLAN: *lan,
		},
		ResolveBroker: func(_ auth.Principal) (broker.Broker, error) {
			return localBrk, nil
		},
		LocalBroker: localBrk,
		Factory:     factoryEng,
		Orca:        orca.NewBridge(),
		Services:    services.NewCollector(st, cfg.StagingServices),
		Notify:      dispatcher,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	localBrk.StartSupervisor(ctx, 30*time.Second)
	factoryEng.StartLoop(ctx)

	httpSrv := &http.Server{Addr: *listen, Handler: srv.Handler()}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	fmt.Printf("darkfactory desktop dev server running at http://%s\n", *listen)
	if *lan {
		for _, ip := range detectLocalLANIPs() {
			_, port, _ := net.SplitHostPort(*listen)
			if port == "" {
				port = "8443"
			}
			fmt.Printf("local network access: http://%s:%s (RFC1918 / Tailscale private peers only)\n", ip, port)
		}
	}
	fmt.Printf("state directory: %s (auth=%s for %s)\n", absData, map[bool]string{true: "private-lan", false: "loopback-only"}[*lan], login)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func seedDevState(ctx context.Context, st *store.Store, taskEng *tasks.Engine, uid int, login, baseDir string) {
	existing, _ := taskEng.ListTasks(ctx, "", "", "")
	if len(existing) > 0 {
		return
	}
	caller := tasks.Caller{UID: uid, Login: login, IsHuman: true, IsAdmin: true}
	t1, _ := taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
		ID:           "DF-101",
		Repo:         "org/billing-api",
		Title:        "Add idempotency key middleware on checkout",
		SpecMarkdown: "Enforce Idempotency-Key header on POST /v1/checkout with Postgres replay table and unit tests.",
		Priority:     1,
		Labels:       []string{"backend", "p1"},
		ScopePaths:   []string{"internal/payments/**"},
	})
	_, _ = taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
		ID:           "DF-102",
		Repo:         "org/billing-api",
		Title:        "Tune Stripe webhook retry backoff",
		SpecMarkdown: "Add jittered exponential backoff for 429 webhook replays (overlaps internal/payments/**).",
		Priority:     1,
		Labels:       []string{"backend"},
		ScopePaths:   []string{"internal/payments/stripe.go"},
	})
	_, _ = taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
		ID:           "DF-103",
		Repo:         "org/billing-api",
		Title:        "Add end-to-end checkout resilience suite",
		SpecMarkdown: "Verify duplicate checkout requests return identical receipt IDs.",
		Priority:     2,
		Labels:       []string{"qa"},
		ScopePaths:   []string{"tests/e2e/**"},
		DependsOn:    []string{t1.ID},
	})
	_, _ = taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
		ID:           "DF-104",
		Repo:         "org/web-portal",
		Title:        "Mobile-first darkfactory status header",
		SpecMarkdown: "Add compact live service status indicator and single-thumb filter bar.",
		Priority:     2,
		Labels:       []string{"frontend"},
		ScopePaths:   []string{"src/components/**"},
	})

	demoRun := &store.Run{
		ID:               "run_demo01",
		TaskID:           t1.ID,
		OwnerUID:         uid,
		OwnerLogin:       login,
		Repo:             "org/billing-api",
		Branch:           "df/idempotency-keys-demo01",
		WorktreePath:     filepath.Join(baseDir, "worktrees", "demo01"),
		Title:            t1.Title,
		Prompt:           t1.SpecMarkdown,
		Backend:          "tmux",
		BackendSessionID: "run_demo01",
		ActiveRunner:     "claude-max",
		ActiveModel:      "claude-opus",
		State:            "blocked_approval",
		ComposeProject:   "df-demo-billing",
		PreviewURL:       "/preview/run_demo01/",
	}
	_ = os.MkdirAll(filepath.Join(demoRun.WorktreePath, ".darkfactory", "state", demoRun.ID), 0o750)
	_ = os.WriteFile(
		filepath.Join(demoRun.WorktreePath, ".darkfactory", "state", demoRun.ID, "timeline.jsonl"),
		[]byte(strings.Join([]string{
			`{"ts":"2026-12-08T21:10:00Z","role":"system","runner":"claude-max","summary":"Provisioned isolated worktree and acquired scope lock org/billing-api:internal/payments/**"}`,
			`{"ts":"2026-12-08T21:12:15Z","role":"assistant","runner":"claude-max","tool_name":"edit_file","summary":"Implemented IdempotencyMiddleware and replay storage in internal/payments/idempotency.go (+84 lines)"}`,
			`{"ts":"2026-12-08T21:14:40Z","role":"tool","runner":"claude-max","tool_name":"go test","summary":"Passed 14/14 unit tests in ./internal/payments/..."}`,
			`{"ts":"2026-12-08T21:15:10Z","role":"system","runner":"claude-max","summary":"Paused in blocked_approval before applying migration 004_idempotency.sql (lease held in approval_hold)"}`,
		}, "\n")+"\n"),
		0o600,
	)
	_ = st.CreateRun(ctx, demoRun)
	_, scrubbed := sandbox.ScrubEnv(os.Environ(), nil)
	_ = sandbox.WriteIsolationManifest(demoRun.WorktreePath, demoRun.ID, sandbox.IsolationManifest{
		RunID:               demoRun.ID,
		OwnerUID:            uid,
		RuntimeOS:           runtime.GOOS,
		SandboxEngine:       sandbox.SandboxEngineName(runtime.GOOS == "linux"),
		Sandboxed:           runtime.GOOS == "linux",
		PIDIsolated:         runtime.GOOS == "linux",
		TmpfsIsolated:       runtime.GOOS == "linux",
		NetworkMode:         "shared",
		WorktreePath:        demoRun.WorktreePath,
		BaseBranch:          "main",
		Branch:              demoRun.Branch,
		LinkedWorktrees:     []string{},
		ReadOnlyMounts:      []string{"/usr", "/bin", "/lib", "/etc/ssl"},
		ExcludedSecretPaths: append([]string{}, sandbox.DefaultExcludedSecretPaths...),
		PortBase:            demoRun.PortBase,
		PortEnd:             demoRun.PortBase + 9,
		ComposeProject:      demoRun.ComposeProject,
		ComposeFile:         "docker-compose.dev.yml",
		RootlessDockerHost:  sandbox.DetectRootlessDockerHost(uid),
		ScrubbedEnvKeys:     scrubbed,
		ApprovalPatterns:    append([]string{}, config.DefaultHostConfig().GlobalApprovalRegexes...),
		ScopeDriftFiles:     []string{},
		LastDriftCheckAt:    store.NowUTC(),
		CreatedAt:           store.NowUTC(),
	})
	_, _ = taskEng.ClaimTask(ctx, tasks.Caller{UID: uid, Login: login, RunID: demoRun.ID, Runner: "claude-max"}, t1.ID, 15*time.Minute, demoRun.Branch)
	_ = taskEng.SetApprovalHold(ctx, demoRun.ID, true)
	_, _ = taskEng.AddComment(ctx, caller, t1.ID, "Ensure replay table uses a 24-hour TTL index and returns identical HTTP status codes on duplicate keys.")
	_, _ = taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
		ID:           "DF-101A",
		ParentID:     t1.ID,
		Repo:         "org/billing-api",
		Title:        "Add TTL cleanup job for expired idempotency keys",
		SpecMarkdown: "Prune rows older than 24h in batches of 500.",
		Priority:     2,
		Labels:       []string{"backend", "subtask"},
		ScopePaths:   []string{"internal/payments/cleanup.go"},
		DependsOn:    []string{t1.ID},
	})
	for _, svcID := range []string{"stg-api-gateway", "stg-worker-queue"} {
		for i, ms := range []int64{11, 14, 9, 12, 10, 15, 11, 8, 12, 10} {
			_ = st.RecordProbeSample(ctx, store.ProbeSample{
				ServiceID: svcID,
				Status:    "healthy",
				HTTPCode:  200,
				LatencyMS: ms + int64(i%3),
			})
		}
	}
	_ = st.CreateApproval(ctx, &store.Approval{
		RunID:          demoRun.ID,
		OwnerUID:       uid,
		Kind:           "destructive_cmd",
		Summary:        "Apply checkout idempotency DB migration on preview stack",
		CommandPreview: "docker compose exec -T db psql -f migrations/004_idempotency.sql",
		DiffStat:       " internal/payments/idempotency.go | 84 +++++++++++\n migrations/004_idempotency.sql   | 19 +++\n 2 files changed, 103 insertions(+)",
	})
}

func seedProjectGovernance(ctx context.Context, st *store.Store, taskEng *tasks.Engine, uid int, login string) {
	existingADRs, _ := st.ListADRs(ctx, "")
	if len(existingADRs) > 0 {
		return
	}
	caller := tasks.Caller{UID: uid, Login: login, IsHuman: true, IsAdmin: true}

	// Ensure org/billing-api project metadata exists alongside workspace repo.
	if _, err := st.GetRepoByName(ctx, "org/billing-api"); err != nil {
		_ = st.UpsertRepo(ctx, &store.RegisteredRepo{
			Name:              "org/billing-api",
			DisplayName:       "billing-api",
			ClientName:        "Client · Acme Fintech",
			OversightTier:     "architectural",
			GitHubRepo:        "exotherm/billing-api",
			LocalPath:         "",
			DefaultBranch:     "main",
			DefaultRunner:     "claude-max",
			Blueprint:         "multi-service-monorepo",
			DirectionMarkdown: "High-throughput checkout & billing settlement service with idempotent APIs, zero-downtime Postgres migrations, and staged rollout verification.",
			DesignStandards:   "Strict idempotency keys on mutating POST routes, structured JSON errors, backward-compatible SQL migrations, and staging p95 < 40ms before production promotion.",
			GuardrailProfile:  "strict",
			PreferredBackend:  "herdr",
			MaxParallelRuns:   4,
			RolloutStages:     []string{"preview", "staging", "production"},
			OwnerUID:          uid,
		})
	}

	// Seed ADRs, GitHub key issues, and conflict-free ready tasks for darkfactory workspace if registered.
	if dfRepo, err := st.GetRepoByName(ctx, "matthewmc1/darkfactory"); err == nil {
		adr1 := &store.ProjectADR{
			RepoID:           dfRepo.ID,
			RepoName:         dfRepo.Name,
			Number:           1,
			Title:            "Two-tier zero-trust broker with isolated herdr/tmux worktrees",
			Status:           "accepted",
			ContextMarkdown:  "Parallel agents must never share mutable checkouts, host SSH sockets, or privileged Docker daemons.",
			DecisionMarkdown: "Provision sibling Git worktrees with deterministic 10-port blocks, scrubbed env, native PreToolUse guard hooks, and herdr/tmux session isolation.",
			Guardrails: []string{
				"Never bypass atomic MCP scope locks before editing shared modules.",
				"Run `go test -race ./...` and `npm --prefix web run typecheck` before marking tasks in_review.",
			},
			DesignRules: []string{
				"Maintain warm-paper editorial light mode (#FAF9F6 / #FFFFFF / #111110) with restrained #D9481E accent.",
			},
			AuthorLogin: login,
		}
		_ = st.CreateADR(ctx, adr1)
		_ = st.CreateADR(ctx, &store.ProjectADR{
			RepoID:           dfRepo.ID,
			RepoName:         dfRepo.Name,
			Number:           2,
			Title:            "Auto-inject project ADRs & design standards into every worktree prompt",
			Status:           "proposed",
			ContextMarkdown:  "Running 4+ agents simultaneously across Claude Max and Gemini Ultra requires consistent design and architecture rules without manual prompt repetition.",
			DecisionMarkdown: "Sync accepted ADRs to `.darkfactory/architecture.md` and `AGENTS.md`, and prepend the brief into every spawned worktree prompt.",
			Guardrails: []string{
				"Keep architecture briefs concise so context windows remain focused on task specs.",
			},
			DesignRules: []string{
				"Expose live ADR governance directly in the Projects workbench and over MCP (`architecture_get_context`).",
			},
			AuthorLogin: login,
		})

		_ = st.UpsertProjectIssue(ctx, &store.ProjectIssue{
			RepoID:       dfRepo.ID,
			RepoName:     dfRepo.Name,
			GitHubNumber: 14,
			Title:        "Add automated herdr session health watchdog metrics",
			BodyMarkdown: "Expose reconnect latency and PTY throughput counters from herdr-core in the Sessions telemetry strip.",
			State:        "open",
			Priority:     1,
			Labels:       []string{"architecture", "herdr", "p1"},
			HTMLURL:      "https://github.com/matthewmc1/darkfactory/issues/14",
			Source:       "github",
		})
		_ = st.UpsertProjectIssue(ctx, &store.ProjectIssue{
			RepoID:       dfRepo.ID,
			RepoName:     dfRepo.Name,
			GitHubNumber: 19,
			Title:        "Document multi-engineer Tailscale ACL templates for staging rollouts",
			BodyMarkdown: "Provide ready-to-copy Tailscale ACL snippets scoping staging preview URLs by tag.",
			State:        "open",
			Priority:     2,
			Labels:       []string{"docs", "security"},
			HTMLURL:      "https://github.com/matthewmc1/darkfactory/issues/19",
			Source:       "github",
		})

		// Seed two conflict-free ready tasks on the real workspace repo so Launch Parallel Wave works immediately.
		_, _ = taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
			ID:                "DF-201",
			Repo:              dfRepo.Name,
			Title:             "Add structured latency percentiles to collector summary",
			SpecMarkdown:      "Compute p50 and p95 latency rollups across the 30-sample ring buffer in internal/services/compose.go.",
			Priority:          1,
			Labels:            []string{"backend", "observability"},
			ScopePaths:        []string{"internal/services/**"},
			GitHubIssueNumber: 14,
			GitHubIssueURL:    "https://github.com/matthewmc1/darkfactory/issues/14",
			ADRIDs:            []string{adr1.ID},
		})
		_, _ = taskEng.CreateTask(ctx, caller, tasks.CreateTaskReq{
			ID:           "DF-202",
			Repo:         dfRepo.Name,
			Title:        "Add Tailscale ACL staging tag guide & verification checks",
			SpecMarkdown: "Extend docs/SETUP.md and infra/tailscale/policy.hujson comments with multi-engineer staging preview examples.",
			Priority:     2,
			Labels:       []string{"docs", "security"},
			ScopePaths:   []string{"docs/**", "infra/tailscale/**"},
			ADRIDs:       []string{adr1.ID},
		})

		relProd := &store.Rollout{
			RepoName:       dfRepo.Name,
			Version:        "v0.4.0",
			Stage:          "production",
			Status:         "live",
			CommitSHA:      "3fe1577",
			Summary:        "Isolated Workload Runtime: SQLite repo registry, native PreToolUse guard hooks & safe teardown",
			LinkedTaskIDs:  []string{},
			PRURLs:         []string{"https://github.com/matthewmc1/darkfactory/releases/tag/v0.4.0"},
			HealthSnapshot: map[string]any{"healthy_services": 2, "degraded_services": 0, "avg_latency_ms": 11},
			CreatedByLogin: login,
			CreatedAt:      time.Now().UTC().Add(-6 * time.Hour).Format(time.RFC3339Nano),
		}
		_ = st.CreateRollout(ctx, relProd, login, "Published v0.4.0 static binaries across Linux & macOS")
		relNext := &store.Rollout{
			RepoName:       dfRepo.Name,
			Version:        "v0.5.0-rc1",
			Stage:          "staging",
			Status:         "verifying",
			CommitSHA:      "HEAD",
			Summary:        "Factory Projects launchpad, ADR governance sync, GitHub key issues & rollout tracking over time",
			LinkedTaskIDs:  []string{"DF-201", "DF-202"},
			HealthSnapshot: map[string]any{"healthy_services": 2, "degraded_services": 0, "avg_latency_ms": 10},
			CreatedByLogin: login,
			CreatedAt:      time.Now().UTC().Add(-45 * time.Minute).Format(time.RFC3339Nano),
		}
		_ = st.CreateRollout(ctx, relNext, login, "Promoted v0.5.0-rc1 to staging with green race & browser checks")
	}

	// Seed billing-api ADR, key issue & staged rollout progression over time.
	if billRepo, err := st.GetRepoByName(ctx, "org/billing-api"); err == nil {
		_ = st.CreateADR(ctx, &store.ProjectADR{
			RepoID:           billRepo.ID,
			RepoName:         billRepo.Name,
			Number:           1,
			Title:            "Enforce Idempotency-Key with 24h replay index on checkout mutations",
			Status:           "accepted",
			ContextMarkdown:  "Mobile retries and webhook replays can trigger duplicate charges without deterministic replay storage.",
			DecisionMarkdown: "Require `Idempotency-Key` header on POST /v1/checkout backed by a Postgres replay table with 24-hour TTL cleanup.",
			Guardrails: []string{
				"Require human approval before executing schema migrations against staging/production.",
			},
			DesignRules: []string{
				"Return identical HTTP status codes and receipt payloads on duplicate idempotency keys.",
			},
			AuthorLogin: login,
		})
		_ = st.UpsertProjectIssue(ctx, &store.ProjectIssue{
			RepoID:       billRepo.ID,
			RepoName:     billRepo.Name,
			GitHubNumber: 42,
			Title:        "Add dead-letter alert hook for exhausted Stripe retries",
			BodyMarkdown: "Emit redacted webhook failure metrics when backoff attempts exceed max retries.",
			State:        "open",
			Priority:     1,
			Labels:       []string{"backend", "reliability", "p1"},
			HTMLURL:      "https://github.com/exotherm/billing-api/issues/42",
			Source:       "github",
		})
		relBill := &store.Rollout{
			RepoName:       billRepo.Name,
			Version:        "v1.4.0",
			Stage:          "staging",
			Status:         "verifying",
			CommitSHA:      "a91c4e2",
			Summary:        "Checkout idempotency middleware & replay table rollout",
			LinkedTaskIDs:  []string{"DF-101", "DF-101A"},
			HealthSnapshot: map[string]any{"healthy_services": 2, "degraded_services": 0, "avg_latency_ms": 11},
			CreatedByLogin: login,
			CreatedAt:      time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339Nano),
		}
		_ = st.CreateRollout(ctx, relBill, login, "Deployed v1.4.0 to staging after passing unit suite")
	}
}

func seedChangeTrain(ctx context.Context, st *store.Store) {
	// Ensure client portfolio differentiation exists on upgraded dev DBs.
	if bill, err := st.GetRepoByName(ctx, "org/billing-api"); err == nil && (bill.ClientName == "" || bill.ClientName == "Exotherm Platform") {
		bill.ClientName = "Client · Acme Fintech"
		bill.OversightTier = "architectural"
		_ = st.UpdateRepoProjectMetadata(ctx, &bill)
	}
	existing, _ := st.ListChangeUnits(ctx, "", "")
	if len(existing) > 0 {
		return
	}

	_ = st.CreateChangeUnit(ctx, &store.ChangeUnit{
		ChangeID:        "kxyr4m8n",
		StackID:         "stk_obs1",
		RepoName:        "matthewmc1/darkfactory",
		TaskID:          "DF-202",
		Title:           "Document multi-engineer Tailscale ACL staging tags",
		IntentSummary:   "Pure documentation & ACL policy example update with zero runtime API surface; eligible for Tier-0 Autonomous Fast-Track.",
		AuthorHarness:   "pi",
		ReviewerHarness: "claude-max",
		ScopePaths:      []string{"matthewmc1/darkfactory:docs/**", "matthewmc1/darkfactory:infra/tailscale/**"},
		VCSMode:         "jj-colocated",
		RiskTier:        "tier0_auto",
		RiskReasons:     []string{"Scoped exclusively to docs/tests/leaf paths with zero runtime API or schema surface"},
		ConflictState:   "clean",
		TrainState:      "queued",
		Verification: map[string]any{
			"unit_tests":          "passed",
			"guardrails":          "verified",
			"adversarial_verdict": "auto_exempt_leaf",
		},
	})

	_ = st.CreateChangeUnit(ctx, &store.ChangeUnit{
		ChangeID:        "mnqp7z2v",
		StackID:         "stk_obs1",
		ParentChangeID:  "kxyr4m8n",
		RepoName:        "matthewmc1/darkfactory",
		TaskID:          "DF-201",
		Title:           "Add p50/p95 latency percentile rollups to service collector",
		IntentSummary:   "Computes deterministic latency percentiles over the 30-sample ring buffer; adversarially verified by Gemini Ultra against Claude Max implementation.",
		AuthorHarness:   "claude-max",
		ReviewerHarness: "gemini-ultra",
		ScopePaths:      []string{"matthewmc1/darkfactory:internal/services/**"},
		VCSMode:         "jj-colocated",
		RiskTier:        "tier1_adversarial",
		RiskReasons:     []string{"Modifies service/application code within locked module boundaries; eligible for cross-model adversarial review"},
		ConflictState:   "clean",
		TrainState:      "queued",
		Verification: map[string]any{
			"unit_tests":           "passed",
			"race_tests":           "passed",
			"guardrails":           "verified",
			"adversarial_verdict":  "passed",
			"adversarial_reviewer": "gemini-ultra",
			"adversarial_note":     "Verified O(n log n) rollup bounds and zero lock contention.",
		},
	})

	_ = st.CreateChangeUnit(ctx, &store.ChangeUnit{
		ChangeID:        "vwxy6p1k",
		StackID:         "stk_obs1",
		RepoName:        "matthewmc1/darkfactory",
		Title:           "Refactor worktree env sanitizer edge case (first-class conflict)",
		IntentSummary:   "Demonstrates Jujutsu-style non-blocking first-class conflict stored in change revision — binary bisect isolates only this change while clean peers land.",
		AuthorHarness:   "gemini-ultra",
		ReviewerHarness: "claude-max",
		ScopePaths:      []string{"matthewmc1/darkfactory:internal/sandbox/policy.go"},
		VCSMode:         "jj-colocated",
		RiskTier:        "tier1_adversarial",
		RiskReasons:     []string{"Modifies sandbox policy helper within locked module boundaries"},
		ConflictState:   "first_class_conflict",
		TrainState:      "queued",
		Verification: map[string]any{
			"unit_tests":          "conflict_marker",
			"guardrails":          "verified",
			"adversarial_verdict": "passed",
		},
	})

	_ = st.CreateChangeUnit(ctx, &store.ChangeUnit{
		ChangeID:        "rstu3w9x",
		StackID:         "stk_pay4",
		RepoName:        "org/billing-api",
		TaskID:          "DF-101",
		RunID:           "run_demo01",
		Title:           "Add checkout idempotency middleware & Postgres replay table",
		IntentSummary:   "Introduces Idempotency-Key enforcement on POST /v1/checkout and migration 004_idempotency.sql — routed to Tier-2 Architectural Oversight.",
		AuthorHarness:   "claude-max",
		ReviewerHarness: "gemini-ultra",
		ScopePaths:      []string{"org/billing-api:internal/payments/**", "org/billing-api:migrations/004_idempotency.sql"},
		VCSMode:         "git-worktree",
		RiskTier:        "tier2_architect",
		RiskReasons:     []string{"Touches financial checkout/payments critical path", "Modifies SQL migration files"},
		ConflictState:   "clean",
		TrainState:      "needs_architect",
		Verification: map[string]any{
			"unit_tests":        "passed",
			"race_tests":        "passed",
			"guardrails":        "verified",
			"architect_signoff": "pending",
		},
	})

	_ = st.CreateMergeBatch(ctx, &store.MergeBatch{
		RepoName:            "matthewmc1/darkfactory",
		ChangeIDs:           []string{"klmn2a1b", "pqrs3c4d", "tuvw5e6f", "wxyz7g8h", "mnop9j0k", "qrst1l2m"},
		Status:              "landed",
		BisectSteps:         0,
		ThroughputPerDayEst: 7200,
		Note:                "Speculative batch of 6 disjoint changes passed race & guardrail verification and landed atomically (7,200 merges/day pace across 5 partitions).",
		CreatedAt:           time.Now().UTC().Add(-25 * time.Minute).Format(time.RFC3339Nano),
		CompletedAt:         time.Now().UTC().Add(-24 * time.Minute).Format(time.RFC3339Nano),
	})
}

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	localOnly := fs.Bool("local", false, "check local desktop workstation prerequisites")
	remoteURL := fs.String("remote", os.Getenv("DARKFACTORY_URL"), "optional remote darkfactory gateway URL")
	_ = fs.Parse(args)

	ctx := context.Background()
	fmt.Printf("darkfactory doctor v%s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
	fmt.Println("----------------------------------------")
	checkBin := func(name, note string, required bool) {
		if p := harness.ResolveBinary(name, ""); p != "" {
			fmt.Printf("[OK]   %-12s %s (%s)\n", name, p, note)
		} else if required {
			fmt.Printf("[MISS] %-12s required: %s\n", name, note)
		} else {
			fmt.Printf("[INFO] %-12s optional: %s\n", name, note)
		}
	}

	checkBin("git", "worktrees & WIP checkpoints", true)
	checkBin("tmux", "secondary multiplexer & desktop dev backend", true)
	checkBin("herdr", "primary AI agent multiplexer (herdr.dev)", false)
	checkBin("gh", "GitHub CLI issue & PR sync", false)
	checkBin("tailscale", "zero-trust WireGuard mesh & phone access", !*localOnly)
	checkBin("jj", "Jujutsu Change-ID stacks", false)
	if runtime.GOOS == "darwin" {
		checkBin("caffeinate", "macOS anti-sleep shield for unattended agents", true)
	} else if runtime.GOOS == "linux" {
		checkBin("bwrap", "Bubblewrap command filesystem sandbox", true)
		checkBin("systemd-inhibit", "Linux anti-sleep shield", false)
	}

	fmt.Println("\nLicensed Agent Harnesses (Subscription-First):")
	for _, r := range []string{harness.RunnerClaudeMax, harness.RunnerGeminiUltra, harness.RunnerPi, harness.RunnerOpenCode} {
		p := harness.ProbeHarnessAuth(ctx, r, "")
		tag := "INFO"
		switch p.Status {
		case "ready":
			tag = "OK"
		case "needs_login", "cli_missing_desktop_ready":
			tag = "WARN"
		}
		fmt.Printf("[%s] %-12s %s\n", tag, r, p.StatusDetail)
		if p.Status == "needs_login" && p.LoginCommand != "" {
			fmt.Printf("       -> login: %s\n", p.LoginCommand)
		} else if (p.Status == "not_installed" || p.Status == "cli_missing_desktop_ready") && p.InstallCommand != "" {
			fmt.Printf("       -> install: %s\n", p.InstallCommand)
		}
	}

	hostTel := watchdog.ProbeHostTelemetry(ctx, ".", 15)
	fmt.Printf("\nHost Telemetry: power=%s (battery=%d%%) · disk=%d GB free (warn <= %d GB)\n",
		hostTel.PowerSource, hostTel.BatteryPercent, hostTel.DiskFreeGB, hostTel.DiskWarnGB)

	if *remoteURL != "" && !*localOnly {
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Get(strings.TrimRight(*remoteURL, "/") + "/healthz")
		if err != nil {
			fmt.Printf("[WARN] remote       cannot reach %s: %v\n", *remoteURL, err)
		} else {
			_ = resp.Body.Close()
			fmt.Printf("[OK]   remote       %s healthy (HTTP %d)\n", *remoteURL, resp.StatusCode)
		}
	}
	return nil
}

func cmdOps(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: df ops status | awake <auto|always|off> | autopilot <on|off> | tick | test-alert")
	}
	sub := args[0]
	fs := flag.NewFlagSet("ops "+sub, flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	_ = fs.Parse(args[1:])
	rest := fs.Args()

	base := apiBaseURL(*remote)
	var out []byte
	var code int
	var err error
	switch sub {
	case "status":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/ops/status", nil)
	case "awake":
		if len(rest) == 0 {
			return fmt.Errorf("usage: df ops awake <auto|always|off>")
		}
		out, code, err = apiCall(http.MethodPatch, base+"/api/v1/ops/config", map[string]any{"keep_awake_mode": rest[0]})
	case "autopilot":
		if len(rest) == 0 {
			return fmt.Errorf("usage: df ops autopilot <on|off>")
		}
		enabled := rest[0] == "on" || rest[0] == "true" || rest[0] == "1"
		out, code, err = apiCall(http.MethodPatch, base+"/api/v1/ops/config", map[string]any{"autopilot_enabled": enabled})
	case "tick":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/ops/watchdog/tick", map[string]any{})
	case "test-alert":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/ops/alerts/test", map[string]any{})
	default:
		return fmt.Errorf("unknown ops subcommand %q (expected status|awake|autopilot|tick|test-alert)", sub)
	}
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdMCPTasks(args []string) error {
	fs := flag.NewFlagSet("mcp-tasks", flag.ExitOnError)
	dbPath := fs.String("db", ".darkfactory-dev/state.db", "path to SQLite state.db")
	runID := fs.String("run-id", os.Getenv("DARKFACTORY_RUN_ID"), "authenticated run ID")
	runner := fs.String("runner", os.Getenv("DARKFACTORY_RUNNER"), "active runner ID")
	_ = fs.String("broker-socket", "", "optional dfd-user broker socket path")
	_ = fs.Parse(args)

	if *runID == "" {
		*runID = "run_mcp_local"
	}
	st, err := store.Open(*dbPath, "")
	if err != nil {
		return err
	}
	defer st.Close()

	username := "engineer"
	if u, err := user.Current(); err == nil {
		username = u.Username
	}
	eng := tasks.NewEngine(st, 15*time.Minute)
	srv := tasks.NewMCPServer(&tasks.LocalMCPBackend{
		Engine: eng,
		Caller: tasks.Caller{
			UID:    os.Getuid(),
			Login:  username + "@host",
			RunID:  *runID,
			Runner: *runner,
		},
	})
	return srv.Serve(context.Background(), os.Stdin, os.Stdout)
}

func cmdGitCredential(args []string) error {
	if len(args) > 0 && args[0] != "get" {
		return nil
	}
	in := map[string]string{}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			in[k] = v
		}
	}
	if in["host"] != "github.com" {
		return nil
	}
	repo := strings.TrimSuffix(strings.TrimPrefix(in["path"], "/"), ".git")
	branch := os.Getenv("DARKFACTORY_BRANCH")
	if branch == "" {
		if out, err := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
			branch = strings.TrimSpace(string(out))
		}
	}
	baseURL := apiBaseURL("")
	raw, _ := json.Marshal(map[string]string{"repo": repo, "branch": branch})
	resp, err := http.Post(baseURL+"/api/v1/git/mint-token", "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("mint-token refused (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var tok gitauth.MintedToken
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return err
	}
	fmt.Printf("protocol=https\nhost=github.com\nusername=x-access-token\npassword=%s\n\n", tok.Token)
	return nil
}

func apiBaseURL(flagVal string) string {
	if flagVal != "" {
		return strings.TrimRight(flagVal, "/")
	}
	if env := os.Getenv("DARKFACTORY_URL"); env != "" {
		return strings.TrimRight(env, "/")
	}
	return "http://127.0.0.1:8443"
}

func apiCall(method, url string, body any) ([]byte, int, error) {
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return out, resp.StatusCode, err
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	repo := fs.String("repo", "", "repository (org/name)")
	repoPath := fs.String("repo-path", "", "local repository checkout path")
	title := fs.String("title", "", "short run title")
	prompt := fs.String("prompt", "", "task instructions")
	taskID := fs.String("task", "", "optional shared task ID to claim")
	runner := fs.String("runner", "claude-max", "runner: claude-max | gemini-ultra")
	backend := fs.String("backend", "", "backend: herdr | tmux")
	_ = fs.Parse(args)

	out, code, err := apiCall(http.MethodPost, apiBaseURL(*remote)+"/api/v1/runs", broker.SpawnRunReq{
		TaskID:   *taskID,
		Repo:     *repo,
		RepoPath: *repoPath,
		Title:    *title,
		Prompt:   *prompt,
		Runner:   *runner,
		Backend:  *backend,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("request failed with HTTP %d", code)
	}
	return nil
}

func cmdListRuns(args []string) error {
	fs := flag.NewFlagSet("ls", flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	_ = fs.Parse(args)
	out, code, err := apiCall(http.MethodGet, apiBaseURL(*remote)+"/api/v1/runs", nil)
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdSwitch(args []string) error {
	fs := flag.NewFlagSet("switch", flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	runID := fs.String("run", "", "run ID")
	to := fs.String("to", "", "target runner (claude-max | gemini-ultra)")
	reason := fs.String("reason", "manual switch via CLI", "reason")
	_ = fs.Parse(args)
	out, code, err := apiCall(http.MethodPost, apiBaseURL(*remote)+"/api/v1/runs/"+*runID+"/switch-model", map[string]any{
		"target_runner": *to,
		"reason":        *reason,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdSquash(args []string) error {
	fs := flag.NewFlagSet("squash", flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	runID := fs.String("run", "", "run ID")
	msg := fs.String("message", "", "clean commit message")
	_ = fs.Parse(args)
	out, code, err := apiCall(http.MethodPost, apiBaseURL(*remote)+"/api/v1/runs/"+*runID+"/squash", map[string]string{
		"final_message": *msg,
	})
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdTask(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: df task list|ready|create|claim|done")
	}
	sub := args[0]
	fs := flag.NewFlagSet("task "+sub, flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	id := fs.String("id", "", "task ID")
	repo := fs.String("repo", "", "repo")
	title := fs.String("title", "", "title")
	spec := fs.String("spec", "", "spec markdown")
	scopes := fs.String("scopes", "", "comma-separated scope globs")
	deps := fs.String("depends-on", "", "comma-separated dependency task IDs")
	prio := fs.Int("priority", 2, "priority 0..4")
	_ = fs.Parse(args[1:])

	base := apiBaseURL(*remote)
	var out []byte
	var code int
	var err error

	switch sub {
	case "list":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/tasks", nil)
	case "ready":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/tasks/ready", nil)
	case "create":
		req := tasks.CreateTaskReq{
			ID:           *id,
			Repo:         *repo,
			Title:        *title,
			SpecMarkdown: *spec,
			Priority:     *prio,
		}
		if *scopes != "" {
			req.ScopePaths = strings.Split(*scopes, ",")
		}
		if *deps != "" {
			req.DependsOn = strings.Split(*deps, ",")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/tasks", req)
	case "claim":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/tasks/"+*id+"/claim", map[string]string{})
	case "done":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/tasks/"+*id+"/transition", map[string]string{
			"status":  "done",
			"summary": "Marked done via df task CLI",
		})
	default:
		return fmt.Errorf("unknown task subcommand %q (expected list|ready|create|claim|done)", sub)
	}
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdServices(args []string) error {
	fs := flag.NewFlagSet("services", flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	_ = fs.Parse(args)
	out, code, err := apiCall(http.MethodGet, apiBaseURL(*remote)+"/api/v1/services", nil)
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	dir := fs.String("dir", ".", "target repository directory")
	service := fs.String("service", "", "service name (defaults to directory basename)")
	baseBranch := fs.String("base-branch", "main", "default worktree base branch")
	runner := fs.String("runner", "claude-max", "default runner (claude-max|gemini-ultra)")
	composeFile := fs.String("compose-file", "", "optional docker-compose file for previews")
	force := fs.Bool("force", false, "overwrite existing darkfactory scaffold files")
	_ = fs.Parse(args)

	res, err := config.ScaffoldRepo(config.ScaffoldOptions{
		Dir:           *dir,
		ServiceName:   *service,
		BaseBranch:    *baseBranch,
		DefaultRunner: *runner,
		ComposeFile:   *composeFile,
		Force:         *force,
	})
	if err != nil {
		return err
	}
	for _, p := range res.Created {
		fmt.Printf("  [created] %s\n", p)
	}
	for _, p := range res.Skipped {
		fmt.Printf("  [exists]  %s (pass --force to overwrite)\n", p)
	}
	return nil
}

func cmdGuard(args []string) error {
	fs := flag.NewFlagSet("guard", flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	runID := fs.String("run", os.Getenv("DARKFACTORY_RUN_ID"), "active darkfactory run ID")
	enforce := fs.Bool("enforce", true, "pause run into blocked_approval when guardrail matches")
	claudeHook := fs.Bool("claude-hook", false, "read Claude Code PreToolUse JSON payload from stdin (exit 2 when blocked)")
	_ = fs.Parse(args)

	command := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if *claudeHook {
		rawStdin, _ := io.ReadAll(io.LimitReader(os.Stdin, 256*1024))
		_, parsedCmd, ok := harness.ParseClaudeHookStdin(rawStdin)
		if !ok {
			// Non-shell tool or empty payload -> allow cleanly.
			return nil
		}
		command = parsedCmd
	}
	if *runID == "" || command == "" {
		return fmt.Errorf("usage: df guard --run <run_id> [--claude-hook] [--enforce=true] -- <command...>")
	}
	out, code, err := apiCall(http.MethodPost, apiBaseURL(*remote)+"/api/v1/runs/"+*runID+"/policy-check", map[string]any{
		"command":      command,
		"enforce_gate": *enforce,
	})
	if err != nil {
		return err
	}
	if !*claudeHook {
		fmt.Println(string(out))
	}
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	var parsed struct {
		Decision struct {
			Allowed          bool   `json:"allowed"`
			RequiresApproval bool   `json:"requires_approval"`
			Reason           string `json:"reason"`
		} `json:"decision"`
	}
	if err := json.Unmarshal(out, &parsed); err == nil && parsed.Decision.RequiresApproval {
		if *claudeHook {
			fmt.Fprintf(os.Stderr, "darkfactory approval gate blocked command (%s) — awaiting human approval in darkfactory Inbox\n", parsed.Decision.Reason)
			os.Exit(2)
		}
		return fmt.Errorf("command blocked by darkfactory approval gate: %s", parsed.Decision.Reason)
	}
	return nil
}

func cmdRepo(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: df repo list | add --name <org/repo> --path <dir> | remove --id <id>")
	}
	sub := args[0]
	fs := flag.NewFlagSet("repo "+sub, flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	name := fs.String("name", "", "canonical repo name (org/repo)")
	localPath := fs.String("path", ".", "local git checkout path")
	branch := fs.String("branch", "", "default base branch")
	runner := fs.String("runner", "", "default model runner")
	id := fs.String("id", "", "repository ID to remove")
	_ = fs.Parse(args[1:])

	base := apiBaseURL(*remote)
	var (
		out  []byte
		code int
		err  error
	)
	switch sub {
	case "list":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/repos", nil)
	case "add":
		absPath, _ := filepath.Abs(*localPath)
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/repos", map[string]string{
			"name":           *name,
			"local_path":     absPath,
			"default_branch": *branch,
			"default_runner": *runner,
		})
	case "remove":
		if *id == "" {
			return fmt.Errorf("--id is required")
		}
		out, code, err = apiCall(http.MethodDelete, base+"/api/v1/repos/"+*id, nil)
	default:
		return fmt.Errorf("unknown repo subcommand %q (expected list|add|remove)", sub)
	}
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdProject(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: df project list | new --name <org/repo> [--blueprint go-react-service] [--create] | sync-arch --id <id> | insights")
	}
	sub := args[0]
	fs := flag.NewFlagSet("project "+sub, flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	name := fs.String("name", "", "canonical project/repo name (org/repo)")
	ghRepo := fs.String("github", "", "GitHub owner/repo")
	localPath := fs.String("path", "", "local checkout path")
	blueprint := fs.String("blueprint", "go-react-service", "architecture blueprint")
	guardrail := fs.String("guardrails", "standard", "guardrail profile (strict|standard|exploratory)")
	backend := fs.String("backend", "herdr", "preferred session backend (herdr|tmux)")
	direction := fs.String("direction", "", "overall project direction")
	createNew := fs.Bool("create", false, "create a brand-new local Git repository")
	seedTasks := fs.Bool("seed-tasks", true, "seed starter conflict-free scoped tasks from blueprint")
	id := fs.String("id", "", "project ID")
	_ = fs.Parse(args[1:])

	base := apiBaseURL(*remote)
	var (
		out  []byte
		code int
		err  error
	)
	switch sub {
	case "list":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/projects", nil)
	case "new":
		if *name == "" {
			return fmt.Errorf("--name is required")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/projects", map[string]any{
			"create_new":             *createNew,
			"name":                   *name,
			"github_repo":            *ghRepo,
			"local_path":             *localPath,
			"blueprint":              *blueprint,
			"guardrail_profile":      *guardrail,
			"preferred_backend":      *backend,
			"direction_markdown":     *direction,
			"seed_starter_tasks":     *seedTasks,
			"create_initial_rollout": true,
		})
	case "sync-arch":
		if *id == "" {
			return fmt.Errorf("--id is required")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/projects/"+*id+"/sync-architecture", map[string]any{})
	case "insights":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/insights", nil)
	default:
		return fmt.Errorf("unknown project subcommand %q (expected list|new|sync-arch|insights)", sub)
	}
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdFactory(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: df factory status | tick [--repo owner/repo] | labels-init --repo <owner/repo> | objectives | plan [--repo owner/repo] [--create] | review-pr --repo <owner/repo> --pr <num> | approve-issue --repo <owner/repo> --issue <num> | approve-pr --id <prr_id> | sre-incidents | simulate-incident --service <svc> --title <t>")
	}
	sub := args[0]
	fs := flag.NewFlagSet("factory "+sub, flag.ExitOnError)
	remote := fs.String("remote", "", "darkfactory gateway URL")
	repo := fs.String("repo", "", "GitHub owner/repo")
	prNum := fs.Int("pr", 0, "GitHub PR number")
	issueNum := fs.Int("issue", 0, "GitHub issue number")
	id := fs.String("id", "", "PR review or incident ID")
	createGH := fs.Bool("create", false, "create proposed tickets on GitHub (labeled needs-human)")
	service := fs.String("service", "exotherm-web", "GCP/OTel service name for simulated incident")
	severity := fs.String("severity", "P1", "incident severity (P0|P1|P2|P3)")
	title := fs.String("title", "Cloud Run 5xx Error Spike", "simulated incident title")
	_ = fs.Parse(args[1:])

	base := apiBaseURL(*remote)
	var (
		out  []byte
		code int
		err  error
	)
	switch sub {
	case "status":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/factory/status", nil)
	case "tick":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/tick", map[string]any{"repo": *repo})
	case "labels-init":
		if *repo == "" {
			return fmt.Errorf("--repo owner/name is required")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/labels/init", map[string]any{"repo": *repo})
	case "objectives":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/objectives/scan", map[string]any{"repo": *repo})
	case "plan":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/planner/run", map[string]any{
			"repo":          *repo,
			"create_github": *createGH,
		})
	case "review-pr":
		if *repo == "" || *prNum <= 0 {
			return fmt.Errorf("--repo and --pr are required")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/prs/review", map[string]any{
			"repo":      *repo,
			"pr_number": *prNum,
		})
	case "approve-issue":
		if *repo == "" || *issueNum <= 0 {
			return fmt.Errorf("--repo and --issue are required")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/issues/approve-ai-ready", map[string]any{
			"repo":         *repo,
			"issue_number": *issueNum,
		})
	case "approve-pr":
		if *id == "" {
			return fmt.Errorf("--id <prr_...> is required")
		}
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/factory/prs/"+*id+"/approve-merge", map[string]any{})
	case "sre-incidents":
		out, code, err = apiCall(http.MethodGet, base+"/api/v1/sre/incidents", nil)
	case "simulate-incident":
		out, code, err = apiCall(http.MethodPost, base+"/api/v1/sre/webhooks/gcp", map[string]any{
			"incident": map[string]any{
				"incident_id":    fmt.Sprintf("sim-%d", time.Now().Unix()),
				"policy_name":    *title,
				"condition_name": "Error rate exceeded SLO guardrail",
				"severity":       *severity,
				"summary":        fmt.Sprintf("Simulated GCP Cloud Monitoring alert on %s", *service),
				"state":          "open",
				"resource": map[string]any{
					"labels": map[string]any{"service_name": *service},
				},
			},
		})
	default:
		return fmt.Errorf("unknown factory subcommand %q", sub)
	}
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	if code >= 300 {
		return fmt.Errorf("HTTP %d", code)
	}
	return nil
}

func cmdWorker(args []string) error {
	if len(args) > 0 && (args[0] == "install-launchd" || args[0] == "print-launchd") {
		sub := args[0]
		fs := flag.NewFlagSet("worker "+sub, flag.ExitOnError)
		hub := fs.String("hub", "https://darkfactory.tailnet.ts.net", "central darkfactory Hub URL")
		workerID := fs.String("id", "", "stable worker node ID")
		maxSlots := fs.Int("max-slots", 3, "max concurrent isolated agent worktrees")
		_ = fs.Parse(args[1:])

		dfBin, err := os.Executable()
		if err != nil {
			dfBin = "/usr/local/bin/df"
		}
		if *workerID == "" {
			host, _ := os.Hostname()
			*workerID = fmt.Sprintf("mac-%s", strings.ToLower(strings.TrimSpace(host)))
		}
		if sub == "print-launchd" {
			fmt.Print(worker.RenderLaunchdPlist(dfBin, *hub, *workerID, *maxSlots, ""))
			return nil
		}
		plistPath, err := worker.InstallLaunchdPlist(dfBin, *hub, *workerID, *maxSlots)
		if err != nil {
			return err
		}
		fmt.Printf("Installed LaunchAgent plist at %s\nLoad now with:\n  launchctl bootstrap gui/%d %s\n", plistPath, os.Getuid(), plistPath)
		return nil
	}

	fs := flag.NewFlagSet("worker", flag.ExitOnError)
	hub := fs.String("hub", apiBaseURL(""), "darkfactory Hub URL (local or GCP Tailscale HTTPS)")
	workerID := fs.String("id", "", "worker node ID (defaults to os-hostname)")
	workspacesDir := fs.String("workspaces", "", "directory for repo checkouts and isolated worktrees")
	maxSlots := fs.Int("max-slots", 2, "maximum parallel isolated worktrees")
	pollSec := fs.Int("poll-sec", 10, "hub queue poll interval in seconds")
	maxRetries := fs.Int("max-retries", 2, "max automatic self-healing verification retries")
	dryRun := fs.Bool("dry-run", false, "run full lease -> worktree -> verify lifecycle without pushing PRs")
	once := fs.Bool("once", false, "lease and execute at most one queued job, then exit")
	keepAwake := fs.String("awake", "auto", "keep-awake mode (auto|always|off)")
	_ = fs.Parse(args)

	r := worker.NewRunner(worker.Config{
		HubURL:           *hub,
		WorkerID:         *workerID,
		WorkspacesDir:    *workspacesDir,
		MaxSlots:         *maxSlots,
		PollInterval:     time.Duration(*pollSec) * time.Second,
		MaxVerifyRetries: *maxRetries,
		DryRun:           *dryRun,
		KeepAwakeMode:    *keepAwake,
	})
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *once {
		if err := r.RegisterOrHeartbeat(ctx); err != nil {
			return err
		}
		job, err := r.ProcessJobOnce(ctx)
		if err != nil {
			return err
		}
		if job == nil {
			fmt.Println("No queued ai-ready jobs available on hub.")
			return nil
		}
		fmt.Printf("Processed worker job %s (%s #%d)\n", job.ID, job.RepoName, job.GitHubIssueNumber)
		return nil
	}
	return r.Run(ctx)
}

func detectLocalLANIPs() []string {
	var ips []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.To4() == nil {
				continue
			}
			if ip.IsPrivate() || (ip.To4()[0] == 100 && ip.To4()[1] >= 64 && ip.To4()[1] <= 127) {
				ips = append(ips, ip.String())
			}
		}
	}
	return ips
}

// cmdSREHub runs the lightweight dedicated GCP SRE Observability & Incident Hub (`darkfactory-obs.service`).
func cmdSREHub(args []string) error {
	fs := flag.NewFlagSet("sre-hub", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8444", "listen address (loopback behind Tailscale Serve or private VPC)")
	lan := fs.Bool("lan", true, "allow private VPC / Tailscale / RFC1918 peers")
	dataDir := fs.String("data-dir", "/var/lib/darkfactory-obs", "persistent SRE SQLite state directory")
	_ = fs.Parse(args)

	absData, err := filepath.Abs(*dataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absData, 0o750); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(absData, "sre-state.db"), filepath.Join(absData, "sre-audit.jsonl"))
	if err != nil {
		return err
	}
	defer st.Close()

	cfg := config.DefaultHostConfig()
	cfg.ListenAddr = *listen
	cfg.BaseWorkdir = absData
	taskEng := tasks.NewEngine(st, 15*time.Minute)
	dispatcher := &notify.Dispatcher{
		Store: st,
		Slack: notify.NewSlackNotifier(os.Getenv("DARKFACTORY_SLACK_WEBHOOK_URL"), os.Getenv("DARKFACTORY_PUBLIC_BASE_URL")),
	}
	factoryEng := factory.NewEngine(st, taskEng, dispatcher, 0)

	srv := &gateway.Server{
		Config:  cfg,
		Store:   st,
		Tasks:   taskEng,
		Factory: factoryEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{
				UID:            2000,
				Username:       "sre-hub",
				TailscaleLogin: "sre@darkfactory.obs",
				Role:           "sre",
			},
			Store:    st,
			AllowLAN: *lan,
		},
		Services: services.NewCollector(st, cfg.StagingServices),
		Notify:   dispatcher,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	httpSrv := &http.Server{Addr: *listen, Handler: srv.Handler()}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	fmt.Printf("darkfactory SRE Observability Hub running at http://%s (state=%s, role=sre)\n", *listen, absData)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

var _ = strconv.Itoa
