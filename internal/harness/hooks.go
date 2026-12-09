package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WriteWorktreeGuardHooks installs native PreToolUse hook wiring inside an isolated worktree
// so compliant first-party harnesses (Claude Code via .claude/settings.local.json and Antigravity
// via .darkfactory/state/<run-id>/guard-hook.json) automatically enforce darkfactory approval gates
// before executing shell commands.
func WriteWorktreeGuardHooks(worktreePath, dfBinary, gatewayURL, runID string) (string, error) {
	if strings.TrimSpace(worktreePath) == "" || strings.TrimSpace(runID) == "" {
		return "", nil
	}
	if strings.TrimSpace(dfBinary) == "" {
		dfBinary = "df"
	}

	hookCmd := fmt.Sprintf("%q guard --claude-hook --run %q", dfBinary, runID)
	if strings.TrimSpace(gatewayURL) != "" {
		hookCmd = fmt.Sprintf("%q guard --claude-hook --run %q --remote %q", dfBinary, runID, gatewayURL)
	}

	// 1. Worktree-local .claude/settings.local.json (merged without clobbering existing settings).
	claudeDir := filepath.Join(worktreePath, ".claude")
	if err := os.MkdirAll(claudeDir, 0o750); err != nil {
		return "", fmt.Errorf("mkdir .claude: %w", err)
	}
	settingsPath := filepath.Join(claudeDir, "settings.local.json")
	doc := map[string]any{}
	if raw, err := os.ReadFile(settingsPath); err == nil {
		_ = json.Unmarshal(raw, &doc)
	}
	hooksMap, ok := doc["hooks"].(map[string]any)
	if !ok || hooksMap == nil {
		hooksMap = map[string]any{}
	}
	hooksMap["PreToolUse"] = []any{
		map[string]any{
			"matcher": "Bash",
			"hooks": []any{
				map[string]any{
					"type":    "command",
					"command": hookCmd,
				},
			},
		},
	}
	doc["hooks"] = hooksMap

	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(settingsPath, append(encoded, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("write claude PreToolUse hook: %w", err)
	}

	// 2. Portable hook manifest in .darkfactory/state/<run-id>/guard-hook.json.
	stateDir := filepath.Join(worktreePath, ".darkfactory", "state", runID)
	_ = os.MkdirAll(stateDir, 0o750)
	manifestRaw, _ := json.MarshalIndent(map[string]any{
		"run_id":        runID,
		"claude_hook":   settingsPath,
		"guard_command": hookCmd,
		"matchers":      []string{"Bash"},
	}, "", "  ")
	_ = os.WriteFile(filepath.Join(stateDir, "guard-hook.json"), append(manifestRaw, '\n'), 0o600)

	return settingsPath, nil
}

// ParseClaudeHookStdin parses Claude Code's PreToolUse hook JSON payload from stdin
// and extracts the tool name and shell command (if Bash / shell tool).
func ParseClaudeHookStdin(raw []byte) (toolName, command string, ok bool) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "", "", false
	}
	var payload struct {
		ToolName  string         `json:"tool_name"`
		ToolInput map[string]any `json:"tool_input"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", "", false
	}
	if payload.ToolInput != nil {
		if cmd, ok := payload.ToolInput["command"].(string); ok && strings.TrimSpace(cmd) != "" {
			return payload.ToolName, strings.TrimSpace(cmd), true
		}
		if cmd, ok := payload.ToolInput["cmd"].(string); ok && strings.TrimSpace(cmd) != "" {
			return payload.ToolName, strings.TrimSpace(cmd), true
		}
	}
	return payload.ToolName, "", false
}
