package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/factory"
	"github.com/matthewmc1/darkfactory/internal/orca"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

func TestOrcaHandoff_CarriesFullProductContextAndAvoidsConflictingFlags(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	repoDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, "apps", "constellation"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, "analytics"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, "apps", "constellation", "objective.yaml"), []byte(`version: 1
app: constellation
display_name: AstraSign
owner: matthewmc1
mission: Deliver a 2-minute nightly constellation puzzle ritual.
north_star:
  metric: d7_retention
  target: 15.0
  current: 4.0
  unit: "%"
kpis:
  - id: activation_rate
    label: "24h Puzzle Activation"
    target: 40.0
    current: 0.0
    unit: "%"
    workstream: growth
slo_guardrails:
  p95_latency_ms: 400
  monthly_spend_cap_usd: 150
`), 0o644)
	_ = os.WriteFile(filepath.Join(repoDir, "analytics", "kpis.yaml"), []byte(`kpis:
  - id: activation_rate
    name: Activation
    apps: [constellation]
    posthog:
      kind: funnel
      series:
        constellation: [app_first_opened, daily_puzzle_solved]
`), 0o644)

	if err := st.UpsertRepo(ctx, &store.RegisteredRepo{
		Name:          "acme/substrate",
		DisplayName:   "Substrate",
		LocalPath:     repoDir,
		DefaultBranch: "main",
	}); err != nil {
		t.Fatal(err)
	}

	var capturedMu sync.Mutex
	var capturedCmds [][]string
	mockOrca := &orca.Bridge{
		RunExec: func(_ context.Context, args ...string) ([]byte, error) {
			capturedMu.Lock()
			capturedCmds = append(capturedCmds, append([]string(nil), args...))
			capturedMu.Unlock()
			cmd := strings.Join(args[:min(2, len(args))], " ")
			switch cmd {
			case "status":
				return []byte("appRunning: true\nruntimeState: ready\ngraphState: ready\n"), nil
			case "repo list":
				return json.Marshal(map[string]any{
					"ok": true,
					"result": map[string]any{
						"repos": []map[string]any{
							{"id": "repo_1", "path": repoDir, "displayName": "substrate", "kind": "git"},
						},
					},
				})
			case "worktree list":
				return json.Marshal(map[string]any{
					"ok": true,
					"result": map[string]any{
						"worktrees": []map[string]any{
							{
								"id":          "wt_constellation",
								"repoId":      "repo_1",
								"path":        filepath.Join(repoDir, ".worktrees", "app-constellation"),
								"branch":      "app-constellation",
								"displayName": "AstraSign · apps/constellation",
							},
						},
					},
				})
			case "agent installed":
				return json.Marshal(map[string]any{
					"ok": true,
					"result": map[string]any{
						"agents": []map[string]any{
							{"id": "claude", "name": "Claude", "default": true},
						},
					},
				})
			case "agent list":
				return []byte(`{"ok":true,"result":{"agents":[]}}`), nil
			case "agent launch":
				return []byte(`{"ok":true,"result":{"sessionId":"orca_session_id:123"}}`), nil
			case "worktree create":
				return []byte(`{"ok":true,"result":{"worktree":{"id":"wt_issue_99","repoId":"repo_1","path":"/tmp/wt_99","displayName":"[AstraSign] #99"}}}`), nil
			default:
				return []byte(`{"ok":true,"result":{}}`), nil
			}
		},
	}

	tEng := tasks.NewEngine(st, 0)
	fEng := factory.NewEngine(st, tEng, nil, 1001)
	fEng.GitHub = &stubAuditGH{}

	srv := &Server{
		Config:  config.DefaultHostConfig(),
		Store:   st,
		Tasks:   tEng,
		Factory: fEng,
		Auth: &auth.DevLoopbackAuth{
			Principal: auth.Principal{UID: 1001, Username: "matthew", TailscaleLogin: "matthew@local.dev", Role: "admin"},
			Store:     st,
		},
		Orca: mockOrca,
	}
	eng := srv.factoryEngine(auth.Principal{Username: "matthew"})
	if _, err := eng.ScanAllObjectives(ctx, "acme/substrate"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RunPillarAudits(ctx, "acme/substrate", false); err != nil {
		t.Fatal(err)
	}
	// Seed an issue whose title mentions "AstraSign" WITHOUT an explicit `app:constellation` label!
	if err := st.UpsertProjectIssue(ctx, &store.ProjectIssue{
		RepoName:     "acme/substrate",
		Source:       "github",
		GitHubNumber: 99,
		Title:        "AstraSign: smooth nightly puzzle transition",
		BodyMarkdown: "Polish card flip transition on mobile.",
		HTMLURL:      "https://github.com/acme/substrate/issues/99",
		State:        "open",
		Labels:       []string{"needs-human"},
	}); err != nil {
		t.Fatal(err)
	}

	h := srv.Handler()

	// 1. Issue handoff without app_name -> auto-resolves AstraSign product context, nests under wt_constellation,
	// attaches objective + usage funnel + health context, and NEVER combines `--reference` with `--issue`!
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/orca/handoff", strings.NewReader(`{"kind":"issue","repo_name":"acme/substrate","issue_number":99}`))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/orca/handoff => %d: %s", rr.Code, rr.Body.String())
	}
	var res orca.HandoffResult
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.ProductName != "AstraSign" || res.ProductDir != "apps/constellation" {
		t.Fatalf("expected AstraSign product context on handoff, got: %+v", res)
	}
	if res.AppWorkspaceID != "wt_constellation" {
		t.Fatalf("expected issue handoff nested under product workspace wt_constellation, got: %+v", res)
	}

	var createCmd []string
	var openedObjective bool
	capturedMu.Lock()
	cmdsSnapshot := append([][]string(nil), capturedCmds...)
	capturedMu.Unlock()
	for _, c := range cmdsSnapshot {
		joined := strings.Join(c, " ")
		if strings.HasPrefix(joined, "worktree create ") {
			createCmd = c
		}
		if strings.HasPrefix(joined, "file open apps/constellation/objective.yaml ") {
			openedObjective = true
		}
	}
	if len(createCmd) == 0 {
		t.Fatalf("expected `orca worktree create` to be called")
	}
	joinedCreate := strings.Join(createCmd, " ")
	if strings.Contains(joinedCreate, "--reference ") && strings.Contains(joinedCreate, " --issue ") {
		t.Fatalf("worktree create must not combine --reference with legacy --issue flag: %s", joinedCreate)
	}
	if !strings.Contains(joinedCreate, "--parent-worktree id:wt_constellation") {
		t.Fatalf("expected --parent-worktree id:wt_constellation, got: %s", joinedCreate)
	}
	if !strings.Contains(joinedCreate, "app_first_opened -> daily_puzzle_solved") {
		t.Fatalf("expected prompt to carry AstraSign funnel events from analytics/kpis.yaml, got: %s", joinedCreate)
	}
	if !strings.Contains(joinedCreate, "4-Pillar Product Health") {
		t.Fatalf("expected prompt to carry 4-pillar product health context, got: %s", joinedCreate)
	}
	if !openedObjective {
		t.Fatalf("expected `orca file open apps/constellation/objective.yaml` to open product manifest tab")
	}
}
