package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteWorktreeGuardHooksAndParseClaudeStdin(t *testing.T) {
	wt := t.TempDir()
	// Pre-populate an unrelated Claude setting to ensure non-destructive merge.
	claudeDir := filepath.Join(wt, ".claude")
	if err := os.MkdirAll(claudeDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.local.json"), []byte(`{"theme":"light"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	path, err := WriteWorktreeGuardHooks(wt, "/usr/local/bin/df", "http://127.0.0.1:8443", "run_hook1")
	if err != nil {
		t.Fatalf("WriteWorktreeGuardHooks: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if parsed["theme"] != "light" {
		t.Fatalf("expected existing theme setting preserved, got %+v", parsed)
	}
	if !strings.Contains(string(raw), "guard --claude-hook") || !strings.Contains(string(raw), "run_hook1") {
		t.Fatalf("expected PreToolUse guard hook wired, got %s", string(raw))
	}

	tool, cmd, ok := ParseClaudeHookStdin([]byte(`{"tool_name":"Bash","tool_input":{"command":"git push --force origin main"}}`))
	if !ok || tool != "Bash" || cmd != "git push --force origin main" {
		t.Fatalf("unexpected ParseClaudeHookStdin result: tool=%q cmd=%q ok=%v", tool, cmd, ok)
	}
}
