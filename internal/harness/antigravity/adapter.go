package antigravity

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
)

// Adapter wraps Google's official `agy` (Antigravity CLI) using the engineer's own isolated Google AI Ultra subscription.
type Adapter struct {
	Binary string
}

// NewAdapter creates an Antigravity CLI adapter for Google AI Ultra.
func NewAdapter() *Adapter {
	return &Adapter{Binary: "agy"}
}

func (a *Adapter) ID() string           { return harness.RunnerGeminiUltra }
func (a *Adapter) DefaultModel() string { return "gemini-ultra" }

func (a *Adapter) BuildLaunchCmd(spec harness.LaunchSpec) []string {
	bin := a.Binary
	if bin == "" {
		bin = "agy"
	}
	if resolved := harness.ResolveBinary(bin, ""); resolved != "" {
		bin = resolved
	}
	args := []string{bin, "--mode", "accept-edits"}
	if spec.PromptFile != "" {
		kickoff := "Read and execute the task brief at " + spec.PromptFile + " following AGENTS.md and .darkfactory/architecture.md strictly within your declared scope_paths."
		args = append(args, "-p", kickoff)
	}
	return args
}

// ParseRecentTurns reads the local Antigravity transcript JSONL for deterministic handoff & mobile timeline rendering.
func (a *Adapter) ParseRecentTurns(worktreePath, sessionID string, maxTurns int) ([]harness.SemanticTurn, error) {
	if maxTurns <= 0 {
		maxTurns = 12
	}
	path := filepath.Join(worktreePath, ".darkfactory", "state", sessionID, "agy-transcript.jsonl")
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
			Runner:   harness.RunnerGeminiUltra,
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

// DetectRateLimit recognizes Google AI Ultra quota/resource-exhausted errors.
func (a *Adapter) DetectRateLimit(output string, exitCode int) (bool, time.Duration, string) {
	lower := strings.ToLower(output)
	signals := []string{
		"resource_exhausted",
		"quota exceeded",
		"rate limit",
		"429 too many requests",
		"model capacity exhausted",
	}
	for _, sig := range signals {
		if strings.Contains(lower, sig) {
			return true, 30 * time.Minute, "gemini-ultra rate limit detected: " + sig
		}
	}
	if exitCode == 429 {
		return true, 30 * time.Minute, "gemini-ultra exited with 429"
	}
	return false, 0, ""
}
