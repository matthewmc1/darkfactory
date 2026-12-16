package harness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWrapSubscriptionEnvUnsetsAPIKeysAndInjectsPath(t *testing.T) {
	cmd := WrapSubscriptionEnv([]string{"/usr/local/bin/claude", "--model", "opus"}, true)
	if len(cmd) < 4 {
		t.Fatalf("expected env wrapper, got %v", cmd)
	}
	joined := strings.Join(cmd, " ")
	for _, key := range []string{"-u ANTHROPIC_API_KEY", "-u GEMINI_API_KEY", "-u GOOGLE_API_KEY", "-u OPENAI_API_KEY"} {
		if !strings.Contains(joined, key) {
			t.Fatalf("expected subscription wrapper to contain %q, got %q", key, joined)
		}
	}
	if !slices.Contains(cmd, "/usr/local/bin/claude") {
		t.Fatalf("expected original binary preserved, got %v", cmd)
	}

	// API-key mode preserves keys (does not pass -u ANTHROPIC_API_KEY).
	apiCmd := WrapSubscriptionEnv([]string{"/usr/local/bin/claude"}, false)
	if strings.Contains(strings.Join(apiCmd, " "), "-u ANTHROPIC_API_KEY") {
		t.Fatalf("expected api_key mode not to unset ANTHROPIC_API_KEY, got %v", apiCmd)
	}
}

func TestResolveBinaryHandlesExecutableAndIgnoresDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "my-cli")
	if err := os.WriteFile(good, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ResolveBinary("ignored", good); got != good {
		t.Fatalf("expected %q, got %q", good, got)
	}

	dangling := filepath.Join(dir, "broken-link")
	if err := os.Symlink(filepath.Join(dir, "does-not-exist"), dangling); err != nil {
		t.Fatal(err)
	}
	if got := ResolveBinary("ignored", dangling); got != "" {
		t.Fatalf("expected empty path for dangling symlink, got %q", got)
	}
}
