package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	RunnerClaudeMax   = "claude-max"
	RunnerGeminiUltra = "gemini-ultra"
	RunnerPi          = "pi"
	RunnerCodex       = "codex"
	RunnerOpenCode    = "opencode"
)

// AlternateRunner returns the failover / cross-model partner for a given runner ID.
func AlternateRunner(runner string) string {
	switch runner {
	case RunnerClaudeMax:
		return RunnerGeminiUltra
	case RunnerGeminiUltra:
		return RunnerClaudeMax
	case RunnerPi:
		return RunnerClaudeMax
	case RunnerCodex:
		return RunnerGeminiUltra
	case RunnerOpenCode:
		return RunnerClaudeMax
	default:
		return RunnerGeminiUltra
	}
}

// SemanticTurn represents a structured agent timeline turn parsed from local transcripts for mobile UI & handoffs.
type SemanticTurn struct {
	TS       string `json:"ts"`
	Role     string `json:"role"` // user | assistant | tool | system
	Runner   string `json:"runner"`
	Summary  string `json:"summary"`
	ToolName string `json:"tool_name,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
}

// LaunchSpec specifies how to boot a compliant first-party agent CLI inside a worktree.
type LaunchSpec struct {
	WorktreePath string
	PromptFile   string
	ResumeID     string
	Model        string
	DFBinary     string
	BrokerSocket string
	RunID        string
}

// AgentAdapter abstracts compliant first-party runners (claude CLI for Claude Pro Max, agy CLI for Google AI Ultra).
type AgentAdapter interface {
	ID() string
	DefaultModel() string
	BuildLaunchCmd(spec LaunchSpec) []string
	ParseRecentTurns(worktreePath, sessionID string, maxTurns int) ([]SemanticTurn, error)
	DetectRateLimit(output string, exitCode int) (limited bool, retryAfter time.Duration, reason string)
}

// GuardrailMatcher evaluates shell commands against host-global + repo pipeline.yaml approval regexes.
type GuardrailMatcher struct {
	patterns []*regexp.Regexp
}

// NewGuardrailMatcher compiles host and repo destructive-command patterns.
func NewGuardrailMatcher(globalPatterns, repoPatterns []string) (*GuardrailMatcher, error) {
	all := append(append([]string(nil), globalPatterns...), repoPatterns...)
	compiled := make([]*regexp.Regexp, 0, len(all))
	for _, p := range all {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("compile guardrail regex %q: %w", p, err)
		}
		compiled = append(compiled, re)
	}
	return &GuardrailMatcher{patterns: compiled}, nil
}

// RequiresApproval checks whether a proposed shell command must pause in blocked_approval.
func (g *GuardrailMatcher) RequiresApproval(command string) (bool, string) {
	for _, re := range g.patterns {
		if re.MatchString(command) {
			return true, re.String()
		}
	}
	return false, ""
}

// WriteWorktreeMCPConfig writes a portable worktree-local MCP configuration wiring `df mcp-tasks`
// so both Claude Code (.mcp.json) and Antigravity (.darkfactory/mcp.json) discover the shared task server.
func WriteWorktreeMCPConfig(worktreePath, dfBinary, brokerSocket, runID string) error {
	if dfBinary == "" {
		dfBinary = "df"
	}
	mcpCfg := map[string]any{
		"mcpServers": map[string]any{
			"darkfactory-tasks": map[string]any{
				"command": dfBinary,
				"args":    []string{"mcp-tasks", "--broker-socket", brokerSocket, "--run-id", runID},
			},
		},
	}
	raw, err := json.MarshalIndent(mcpCfg, "", "  ")
	if err != nil {
		return err
	}
	stateDir := filepath.Join(worktreePath, ".darkfactory", "state", runID)
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stateDir, "mcp.json"), raw, 0o600); err != nil {
		return err
	}
	return nil
}
