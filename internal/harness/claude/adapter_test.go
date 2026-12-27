package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matthewmc1/darkfactory/internal/harness"
)

func TestBuildLaunchCmdUsesNonInteractivePrintMode(t *testing.T) {
	wt := t.TempDir()
	stateDir := filepath.Join(wt, ".darkfactory", "state", "run_1")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mcpFile := filepath.Join(stateDir, "mcp.json")
	promptFile := filepath.Join(stateDir, "prompt.md")
	_ = os.WriteFile(mcpFile, []byte(`{}`), 0o600)
	_ = os.WriteFile(promptFile, []byte("test prompt"), 0o600)

	ad := NewAdapter()
	cmd := ad.BuildLaunchCmd(harness.LaunchSpec{
		WorktreePath: wt,
		PromptFile:   promptFile,
		Model:        "claude-opus",
		RunID:        "run_1",
	})
	joined := strings.Join(cmd, " ")
	for _, want := range []string{"-p", "--verbose", "--permission-mode acceptEdits", "--model opus", "--mcp-config " + mcpFile, "--append-system-prompt-file " + promptFile} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in launch cmd, got: %s", want, joined)
		}
	}
}
