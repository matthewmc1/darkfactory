package orca

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestBridgeHandoffCreatesNestedAppWorkspaceAndContinuesThread(t *testing.T) {
	var mu sync.Mutex
	var calls [][]string
	hasWorktree := false

	b := &Bridge{
		RunExec: func(_ context.Context, args ...string) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, append([]string(nil), args...))
			cmd := strings.Join(args[:minInt(len(args), 2)], " ")
			switch cmd {
			case "status":
				return []byte("appRunning: true\nruntimeState: ready\ngraphState: ready\nruntimeId: rt-1\n"), nil
			case "repo list":
				return []byte(`{"ok":true,"result":{"repos":[{"id":"repo-sub","path":"/repos/substrate","displayName":"substrate","kind":"git"}]}}`), nil
			case "agent installed":
				return []byte(`{"ok":true,"result":{"agents":[{"id":"claude","name":"Claude","default":false},{"id":"antigravity","name":"Antigravity","default":true}]}}`), nil
			case "worktree list":
				if !hasWorktree {
					return []byte(`{"ok":true,"result":{"worktrees":[{"id":"repo-sub::/wt/app-constellation","repoId":"repo-sub","path":"/wt/app-constellation","branch":"app-constellation","displayName":"AstraSign · apps/constellation","isMainWorktree":false,"isArchived":false}]}}`), nil
				}
				return []byte(`{"ok":true,"result":{"worktrees":[
					{"id":"repo-sub::/wt/app-constellation","repoId":"repo-sub","path":"/wt/app-constellation","branch":"app-constellation","displayName":"AstraSign · apps/constellation","isMainWorktree":false,"isArchived":false},
					{"id":"repo-sub::/wt/constellation-pr-540","repoId":"repo-sub","path":"/wt/constellation-pr-540","branch":"feat/constellation-fix","displayName":"[constellation] PR #540","linkedPR":540,"parentWorktreeId":"repo-sub::/wt/app-constellation","isMainWorktree":false,"isArchived":false}
				]}}`), nil
			case "reference find":
				if !hasWorktree {
					return []byte(`{"ok":true,"result":{"workspaces":[]}}`), nil
				}
				return []byte(`{"ok":true,"result":{"workspaces":[{"worktreeId":"repo-sub::/wt/constellation-pr-540","repoId":"repo-sub","path":"/wt/constellation-pr-540","branch":"feat/constellation-fix","displayName":"[constellation] PR #540"}]}}`), nil
			case "worktree create":
				hasWorktree = true
				return []byte(`{"ok":true,"result":{"worktree":{"id":"repo-sub::/wt/constellation-pr-540","repoId":"repo-sub","path":"/wt/constellation-pr-540","branch":"feat/constellation-fix","displayName":"[constellation] PR #540"},"sessionId":"orca_session_id:sess-42"}}`), nil
			case "agent list":
				return []byte(`{"ok":true,"result":{"agents":[{"orcaSessionId":"orca_session_id:sess-42","surface":"chat","state":"idle"}]}}`), nil
			case "agent send", "worktree activate", "worktree set", "reference add", "file open-changed":
				return []byte(`{"ok":true,"result":{}}`), nil
			default:
				return []byte(`{"ok":true,"result":{}}`), nil
			}
		},
	}

	req := HandoffRequest{
		Kind:             "pr",
		RepoName:         "org/substrate",
		RepoLocalPath:    "/repos/substrate",
		AppName:          "constellation",
		AppDisplayName:   "AstraSign",
		Title:            "Fix puzzle streak reset",
		GitHubURL:        "https://github.com/org/substrate/pull/540",
		PRNumber:         540,
		Branch:           "feat/constellation-fix",
		ReviewSummary:    "Check timezone handling on midnight rollover.",
		ReviewFindings:   []string{"[medium] apps/constellation/streak.ts: use UTC date key"},
		ThreadComments:   []string{"@eng1: verified locally on iOS Safari"},
		ScopePaths:       []string{"apps/constellation/**"},
		PreferredRunner:  "claude-max",
	}

	// 1. First handoff creates the worktree nested under the App Workspace (`app-constellation`) with full prompt + diff tabs.
	res1, err := b.Handoff(context.Background(), req)
	if err != nil {
		t.Fatalf("first Handoff failed: %v", err)
	}
	if !res1.OK || res1.Action != "created_workspace" || res1.AppWorkspaceID != "repo-sub::/wt/app-constellation" {
		t.Fatalf("unexpected first handoff result: %+v", res1)
	}
	sawParentFlag := false
	sawDiffOpen := false
	for _, c := range calls {
		joined := strings.Join(c, " ")
		if strings.Contains(joined, "worktree create") && strings.Contains(joined, "--parent-worktree id:repo-sub::/wt/app-constellation") && strings.Contains(joined, "--reference https://github.com/org/substrate/pull/540") {
			sawParentFlag = true
		}
		if strings.Contains(joined, "file open-changed --mode diff") {
			sawDiffOpen = true
		}
	}
	if !sawParentFlag || !sawDiffOpen {
		t.Fatalf("expected nested app parent & diff tab open, sawParent=%v sawDiff=%v", sawParentFlag, sawDiffOpen)
	}

	// 2. Second handoff finds the existing reference/workspace and continues the live agent chat thread via `agent send`!
	calls = nil
	res2, err := b.Handoff(context.Background(), req)
	if err != nil {
		t.Fatalf("second Handoff failed: %v", err)
	}
	if !res2.OK || res2.Action != "continued_thread" || res2.SessionID != "orca_session_id:sess-42" {
		t.Fatalf("expected continued_thread on second handoff, got %+v", res2)
	}
	sawAgentSend := false
	for _, c := range calls {
		if len(c) >= 3 && c[0] == "agent" && c[1] == "send" && c[2] == "orca_session_id:sess-42" {
			sawAgentSend = true
		}
	}
	if !sawAgentSend {
		t.Fatalf("expected `orca agent send` to continue existing thread, calls=%v", calls)
	}
}
