package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBwrapArgsSecurityInvariants(t *testing.T) {
	wt := t.TempDir()
	args, err := BuildBwrapArgs(BwrapConfig{
		WorktreePath: wt,
		ShareNetwork: false,
	}, []string{"/bin/sh", "-c", "go test ./..."})
	if err != nil {
		t.Fatalf("BuildBwrapArgs failed: %v", err)
	}
	for _, mustContain := range []string{"--unshare-pid", "--die-with-parent", "--unshare-net", "--tmpfs", "/tmp", "--bind"} {
		if !slices.Contains(args, mustContain) {
			t.Fatalf("expected bwrap args to contain %q, got %v", mustContain, args)
		}
	}
	joined := strings.Join(args, " ")
	for _, forbidden := range []string{".claude", ".gemini", "/etc/darkfactory", "docker.sock"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("bwrap args must never mount %q: %s", forbidden, joined)
		}
	}

	// Refuses explicitly trying to mount ~/.claude or /etc/darkfactory as a linked path.
	if _, err := BuildBwrapArgs(BwrapConfig{
		WorktreePath:    wt,
		LinkedWorktrees: []string{"/home/eng-one/.claude"},
	}, []string{"ls"}); err == nil {
		t.Fatal("expected error when attempting to mount ~/.claude in bwrap")
	}
}

func TestWorktreeProvisionWIPCheckpointSquashAndSafeRemove(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}

	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test Bot",
			"GIT_AUTHOR_EMAIL=bot@example.invalid",
			"GIT_COMMITTER_NAME=Test Bot",
			"GIT_COMMITTER_EMAIL=bot@example.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	run(repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", "-A")
	run(repo, "commit", "-m", "init")

	ctx := context.Background()
	wtPath := filepath.Join(root, "worktrees", "feat-1")
	info, err := ProvisionWorktree(ctx, repo, "main", "df/feat-1", wtPath, 20010, "df-eng-1", "")
	if err != nil {
		t.Fatalf("ProvisionWorktree: %v", err)
	}
	envRaw, err := os.ReadFile(info.EnvFilePath)
	if err != nil || !strings.Contains(string(envRaw), "DF_PORT_0=20010") || !strings.Contains(string(envRaw), "COMPOSE_PROJECT_NAME=df-eng-1") {
		t.Fatalf("unexpected .env.darkfactory: %q err=%v", string(envRaw), err)
	}

	// Dirty edit -> SafeRemoveWorktree must refuse, then CreateWIPCheckpoint commits it cleanly.
	t.Setenv("GIT_AUTHOR_NAME", "Test Bot")
	t.Setenv("GIT_AUTHOR_EMAIL", "bot@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test Bot")
	t.Setenv("GIT_COMMITTER_EMAIL", "bot@example.invalid")

	if err := os.WriteFile(filepath.Join(wtPath, "feature.txt"), []byte("hello darkfactory\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SafeRemoveWorktree(ctx, repo, wtPath, false); err == nil {
		t.Fatal("expected SafeRemoveWorktree to refuse dirty worktree")
	}

	files, err := ChangedFiles(ctx, wtPath, "main")
	if err != nil || !slices.Contains(files, "feature.txt") {
		t.Fatalf("expected feature.txt in ChangedFiles, got %v err=%v", files, err)
	}

	sha, created, err := CreateWIPCheckpoint(ctx, wtPath, "claude-max", "gemini-ultra")
	if err != nil || !created || sha == "" {
		t.Fatalf("CreateWIPCheckpoint failed: sha=%q created=%v err=%v", sha, created, err)
	}

	// Squash WIP commits into one clean feature commit.
	squashedSHA, err := SquashWIPCheckpoints(ctx, wtPath, "main", "feat: implement feature")
	if err != nil || squashedSHA == "" {
		t.Fatalf("SquashWIPCheckpoints failed: %v", err)
	}

	// Disk free sanity check.
	gb, err := DiskFreeGB(root)
	if err != nil || gb <= 0 {
		t.Fatalf("DiskFreeGB failed: %v gb=%f", err, gb)
	}

	// Clean worktree removes safely.
	if err := SafeRemoveWorktree(ctx, repo, wtPath, false); err != nil {
		t.Fatalf("SafeRemoveWorktree on clean worktree failed: %v", err)
	}
}

func TestScrubEnvPolicyGateAndIsolationManifest(t *testing.T) {
	baseEnv := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/eng-one",
		"SSH_AUTH_SOCK=/tmp/ssh-agent.sock",
		"DOCKER_HOST=unix:///var/run/docker.sock",
		"ANTHROPIC_API_KEY=sk-ant-secret",
		"AWS_SECRET_ACCESS_KEY=aws-secret",
		"CUSTOM_PRIVATE_KEY=priv-secret",
		"DARKFACTORY_RUN_ID=run_123",
	}
	clean, scrubbed := ScrubEnv(baseEnv, map[string]string{
		"DF_PORT_0":            "20010",
		"COMPOSE_PROJECT_NAME": "df-eng-1",
	})
	for _, mustStrip := range []string{"SSH_AUTH_SOCK", "DOCKER_HOST", "ANTHROPIC_API_KEY", "AWS_SECRET_ACCESS_KEY", "CUSTOM_PRIVATE_KEY"} {
		if _, exists := clean[mustStrip]; exists {
			t.Fatalf("expected %s to be scrubbed from isolated workload env", mustStrip)
		}
		if !slices.Contains(scrubbed, mustStrip) {
			t.Fatalf("expected %s in scrubbed key audit list, got %v", mustStrip, scrubbed)
		}
	}
	if clean["PATH"] != "/usr/bin:/bin" || clean["DF_PORT_0"] != "20010" || clean["DARKFACTORY_RUN_ID"] != "run_123" {
		t.Fatalf("expected safe runtime and DF_* env vars preserved, got %+v", clean)
	}

	eval, err := NewPolicyEvaluator([]string{
		`git\s+push.*(--force|-f)\b`,
		`DROP\s+(DATABASE|TABLE)\b`,
		`prisma\s+migrate\s+deploy`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d := eval.CheckCommand("go test -race ./..."); !d.Allowed || d.RequiresApproval {
		t.Fatalf("expected safe test command allowed, got %+v", d)
	}
	if d := eval.CheckCommand("git push --force origin feat/x"); d.Allowed || !d.RequiresApproval {
		t.Fatalf("expected force push blocked for approval, got %+v", d)
	}
	if d := eval.CheckCommand("cat ~/.claude/credentials.json"); d.Allowed || !d.RequiresApproval {
		t.Fatalf("expected ~/.claude read blocked by secret path guard, got %+v", d)
	}
	if d := eval.CheckCommand("curl --unix-socket /var/run/docker.sock http://localhost/containers/json"); d.Allowed || !d.RequiresApproval {
		t.Fatalf("expected host docker.sock blocked, got %+v", d)
	}

	wt := t.TempDir()
	want := IsolationManifest{
		RunID:           "run_iso1",
		OwnerUID:        2001,
		RuntimeOS:       "linux",
		SandboxEngine:   "bwrap",
		Sandboxed:       true,
		PIDIsolated:     true,
		TmpfsIsolated:   true,
		NetworkMode:     "isolated",
		WorktreePath:    wt,
		BaseBranch:      "main",
		Branch:          "df/iso-test",
		LinkedWorktrees: []string{"/srv/darkfactory/worktrees/shared-protos/run_iso1"},
		PortBase:        20010,
		PortEnd:         20019,
		ComposeProject:  "df-eng-iso1",
		ScrubbedEnvKeys: scrubbed,
		ApprovalPatterns: []string{
			`git\s+push.*(--force|-f)\b`,
		},
		CreatedAt: "2026-12-08T22:40:00Z",
	}
	if err := WriteIsolationManifest(wt, "run_iso1", want); err != nil {
		t.Fatalf("WriteIsolationManifest: %v", err)
	}
	got, err := ReadIsolationManifest(wt, "run_iso1")
	if err != nil {
		t.Fatalf("ReadIsolationManifest: %v", err)
	}
	if got.RunID != want.RunID || got.PortEnd != 20019 || len(got.LinkedWorktrees) != 1 || len(got.ExcludedSecretPaths) == 0 {
		t.Fatalf("manifest round-trip mismatch: %+v", got)
	}
}
