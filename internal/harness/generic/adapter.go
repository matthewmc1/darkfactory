package generic

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
)

// Adapter implements harness.AgentAdapter for extensible terminal coding harnesses
// such as Pi (`pi`), Codex CLI (`codex`), and OpenCode (`opencode`).
type Adapter struct {
	RunnerID string
	Binary   string
	Model    string
}

// NewPiAdapter builds an adapter for the Pi coding agent harness (`pi`).
func NewPiAdapter() *Adapter {
	return &Adapter{
		RunnerID: harness.RunnerPi,
		Binary:   "pi",
		Model:    "multi-provider",
	}
}

// NewCodexAdapter builds an adapter for OpenAI Codex CLI (`codex`).
func NewCodexAdapter() *Adapter {
	return &Adapter{
		RunnerID: harness.RunnerCodex,
		Binary:   "codex",
		Model:    "gpt-5-codex",
	}
}

// NewOpenCodeAdapter builds an adapter for OpenCode (`opencode`).
func NewOpenCodeAdapter() *Adapter {
	return &Adapter{
		RunnerID: harness.RunnerOpenCode,
		Binary:   "opencode",
		Model:    "multi-provider",
	}
}

func (a *Adapter) ID() string           { return a.RunnerID }
func (a *Adapter) DefaultModel() string { return a.Model }

func (a *Adapter) BuildLaunchCmd(spec harness.LaunchSpec) []string {
	bin := a.Binary
	if bin == "" {
		bin = a.RunnerID
	}
	if resolved := harness.ResolveBinary(bin, ""); resolved != "" {
		bin = resolved
	}
	switch a.RunnerID {
	case harness.RunnerPi:
		args := []string{bin}
		if spec.WorktreePath != "" && spec.RunID != "" {
			sessionFile := filepath.Join(spec.WorktreePath, ".darkfactory", "state", spec.RunID, "pi-session.jsonl")
			args = append(args, "--session", sessionFile)
		}
		if spec.Model != "" && spec.Model != "multi-provider" {
			args = append(args, "--model", spec.Model)
		}
		if spec.PromptFile != "" {
			args = append(args, "@"+spec.PromptFile)
		}
		return args
	case harness.RunnerCodex:
		args := []string{bin}
		if spec.Model != "" {
			args = append(args, "--model", spec.Model)
		}
		if spec.PromptFile != "" {
			args = append(args, "--file", spec.PromptFile)
		}
		return args
	case harness.RunnerOpenCode:
		args := []string{bin}
		if spec.PromptFile != "" {
			args = append(args, "run", "--file", spec.PromptFile)
		}
		return args
	default:
		return []string{bin}
	}
}

func (a *Adapter) ParseRecentTurns(worktreePath, sessionID string, maxTurns int) ([]harness.SemanticTurn, error) {
	if maxTurns <= 0 {
		maxTurns = 12
	}
	path := filepath.Join(worktreePath, ".darkfactory", "state", sessionID, a.RunnerID+"-transcript.jsonl")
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
			Runner:   a.RunnerID,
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

func (a *Adapter) DetectRateLimit(output string, exitCode int) (bool, time.Duration, string) {
	lower := strings.ToLower(output)
	for _, sig := range []string{"rate limit", "429 too many requests", "quota exceeded", "overloaded"} {
		if strings.Contains(lower, sig) {
			return true, 20 * time.Minute, a.RunnerID + " rate limit detected: " + sig
		}
	}
	if exitCode == 429 {
		return true, 20 * time.Minute, a.RunnerID + " exited with 429"
	}
	return false, 0, ""
}
