package claude

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
)

// Adapter wraps Anthropic's official `claude` CLI using the engineer's own isolated Claude Pro Max OAuth session.
// Never spoofs or proxies OAuth tokens through third-party harnesses.
type Adapter struct {
	Binary string
}

// NewAdapter creates a Claude Code CLI adapter.
func NewAdapter() *Adapter {
	return &Adapter{Binary: "claude"}
}

func (a *Adapter) ID() string           { return harness.RunnerClaudeMax }
func (a *Adapter) DefaultModel() string { return "opus" }

func (a *Adapter) BuildLaunchCmd(spec harness.LaunchSpec) []string {
	bin := a.Binary
	if bin == "" {
		bin = "claude"
	}
	if resolved := harness.ResolveBinary(bin, ""); resolved != "" {
		bin = resolved
	}
	args := []string{bin}
	if spec.ResumeID != "" {
		args = append(args, "--resume", spec.ResumeID)
	}
	model := strings.TrimSpace(spec.Model)
	switch model {
	case "claude-opus":
		model = "opus"
	case "claude-sonnet":
		model = "sonnet"
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	// Run in documented non-interactive print mode (`-p --verbose`) inside darkfactory's isolated
	// worktree of an engineer-registered repository so autonomous tmux/herdr runs stream progress
	// cleanly instead of blocking indefinitely on the interactive TUI workspace-trust dialog.
	args = append(args, "-p", "--verbose", "--permission-mode", "acceptEdits")
	mcpPath := filepath.Join(spec.WorktreePath, ".darkfactory", "state", spec.RunID, "mcp.json")
	if _, err := os.Stat(mcpPath); err == nil {
		args = append(args, "--mcp-config", mcpPath)
	}
	if spec.PromptFile != "" {
		args = append(args, "--append-system-prompt-file", spec.PromptFile)
		args = append(args, "Begin executing the assigned task from your darkfactory system prompt and AGENTS.md within your declared scope_paths.")
	}
	return args
}

// ParseRecentTurns reads Claude Code's local JSONL transcript for deterministic local handoff & mobile timeline rendering.
func (a *Adapter) ParseRecentTurns(worktreePath, sessionID string, maxTurns int) ([]harness.SemanticTurn, error) {
	if maxTurns <= 0 {
		maxTurns = 12
	}
	path := filepath.Join(worktreePath, ".darkfactory", "state", sessionID, "claude-transcript.jsonl")
	return parseJSONLTranscript(path, harness.RunnerClaudeMax, maxTurns)
}

// DetectRateLimit recognizes Claude Pro Max 5-hour rolling limits and HTTP 429 throttling messages.
func (a *Adapter) DetectRateLimit(output string, exitCode int) (bool, time.Duration, string) {
	lower := strings.ToLower(output)
	signals := []string{
		"rate limit",
		"rate_limit_error",
		"usage limit reached",
		"5-hour limit",
		"quota exceeded",
		"429 too many requests",
		"overloaded_error",
	}
	for _, sig := range signals {
		if strings.Contains(lower, sig) {
			return true, 30 * time.Minute, "claude-max rate limit detected: " + sig
		}
	}
	if exitCode == 429 {
		return true, 30 * time.Minute, "claude-max exited with 429"
	}
	return false, 0, ""
}

func parseJSONLTranscript(path, runner string, maxTurns int) ([]harness.SemanticTurn, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var all []harness.SemanticTurn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 32*1024), 2*1024*1024)
	for sc.Scan() {
		var entry struct {
			TS       string `json:"ts"`
			Role     string `json:"role"`
			Summary  string `json:"summary"`
			Content  string `json:"content"`
			ToolName string `json:"tool_name"`
			ExitCode *int   `json:"exit_code"`
		}
		if err := json.Unmarshal(sc.Bytes(), &entry); err != nil {
			continue
		}
		summary := entry.Summary
		if summary == "" {
			summary = entry.Content
		}
		if len(summary) > 400 {
			summary = summary[:400] + "..."
		}
		all = append(all, harness.SemanticTurn{
			TS:       entry.TS,
			Role:     entry.Role,
			Runner:   runner,
			Summary:  summary,
			ToolName: entry.ToolName,
			ExitCode: entry.ExitCode,
		})
	}
	if len(all) > maxTurns {
		all = all[len(all)-maxTurns:]
	}
	return all, sc.Err()
}
