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
