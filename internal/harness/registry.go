package harness

import (
	"fmt"
	"path/filepath"
	"strings"
)

// HarnessDescriptor describes an available AI coding harness or external IDE/CLI tool.
type HarnessDescriptor struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ShortLabel      string `json:"short_label"`
	Binary          string `json:"binary"`
	BinaryPath      string `json:"binary_path,omitempty"`
	Installed       bool   `json:"installed"`
	DefaultModel    string `json:"default_model"`
	Category        string `json:"category"` // ide_agent | cli_harness | terminal_harness
	Description     string `json:"description"`
	SupportsMCP     bool   `json:"supports_mcp"`
	SupportsAgents  bool   `json:"supports_agents_md"`
	DeepLinkScheme  string `json:"deep_link_scheme,omitempty"`
	ManagedRunnable bool   `json:"managed_runnable"`
}

// MultiplexerDescriptor reports host availability of herdr-core and tmux session backends.
type MultiplexerDescriptor struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Binary     string `json:"binary"`
	BinaryPath string `json:"binary_path,omitempty"`
	Installed  bool   `json:"installed"`
}

// Catalog summarizes installed agent harnesses, VCS engines, and session multiplexers on the host.
type Catalog struct {
	Harnesses    []HarnessDescriptor     `json:"harnesses"`
	Multiplexers []MultiplexerDescriptor `json:"multiplexers"`
	GitHubCLI    bool                    `json:"github_cli_installed"`
	JJInstalled  bool                    `json:"jj_installed"`
}

func binInstalled(bin string) bool {
	return ResolveBinary(bin, "") != ""
}

// DiscoverCatalog inspects PATH and standard macOS/Linux user bin dirs to report available agent harnesses and multiplexers.
func DiscoverCatalog() Catalog {
	agyPath := ResolveBinary("agy", "")
	claudePath := ResolveBinary("claude", "")
	piPath := ResolveBinary("pi", "")
	codexPath := ResolveBinary("codex", "")
	opencodePath := ResolveBinary("opencode", "")
	herdrPath := ResolveBinary("herdr", "")
	tmuxPath := ResolveBinary("tmux", "")

	harnesses := []HarnessDescriptor{
		{
			ID:              RunnerGeminiUltra,
			Name:            "Antigravity (AGY · Gemini Ultra)",
			ShortLabel:      "AGY",
			Binary:          "agy",
			BinaryPath:      agyPath,
			Installed:       agyPath != "",
			DefaultModel:    "gemini-ultra",
			Category:        "ide_agent",
			Description:     "Google Antigravity agentic IDE & CLI with full architectural planning, MCP tools, and multi-agent workflows.",
			SupportsMCP:     true,
			SupportsAgents:  true,
			DeepLinkScheme:  "antigravity",
			ManagedRunnable: true,
		},
		{
			ID:              RunnerClaudeMax,
			Name:            "Claude Code (Pro Max)",
			ShortLabel:      "Claude",
			Binary:          "claude",
			BinaryPath:      claudePath,
			Installed:       claudePath != "",
			DefaultModel:    "opus",
			Category:        "cli_harness",
			Description:     "Anthropic Claude Code CLI with native PreToolUse guard hooks, subscription OAuth, and MCP scope-lock awareness.",
			SupportsMCP:     true,
			SupportsAgents:  true,
			ManagedRunnable: true,
		},
		{
			ID:              RunnerPi,
			Name:            "Pi Coding Agent",
			ShortLabel:      "Pi",
			Binary:          "pi",
			BinaryPath:      piPath,
			Installed:       piPath != "",
			DefaultModel:    "multi-provider",
			Category:        "terminal_harness",
			Description:     "Minimalist, extensible terminal coding harness supporting multi-provider models and AGENTS.md natively.",
			SupportsMCP:     true,
			SupportsAgents:  true,
			ManagedRunnable: true,
		},
		{
			ID:              RunnerCodex,
			Name:            "Codex CLI",
			ShortLabel:      "Codex",
			Binary:          "codex",
			BinaryPath:      codexPath,
			Installed:       codexPath != "",
			DefaultModel:    "gpt-5-codex",
			Category:        "cli_harness",
			Description:     "Autonomous terminal coding agent with sandboxed execution and AGENTS.md instructions.",
			SupportsMCP:     true,
			SupportsAgents:  true,
			ManagedRunnable: true,
		},
		{
			ID:              RunnerOpenCode,
			Name:            "OpenCode",
			ShortLabel:      "OpenCode",
			Binary:          "opencode",
			BinaryPath:      opencodePath,
			Installed:       opencodePath != "",
			DefaultModel:    "multi-provider",
			Category:        "terminal_harness",
			Description:     "Open-source terminal coding agent with multi-model routing and MCP integration.",
			SupportsMCP:     true,
			SupportsAgents:  true,
			ManagedRunnable: true,
		},
	}

	muxes := []MultiplexerDescriptor{
		{ID: "herdr", Name: "herdr-core (OpenRPC)", Binary: "herdr", BinaryPath: herdrPath, Installed: herdrPath != ""},
		{ID: "tmux", Name: "tmux isolated socket", Binary: "tmux", BinaryPath: tmuxPath, Installed: tmuxPath != ""},
	}

	return Catalog{
		Harnesses:    harnesses,
		Multiplexers: muxes,
		GitHubCLI:    binInstalled("gh"),
		JJInstalled:  binInstalled("jj"),
	}
}

// HandoffTarget describes a workspace, task, insight, or session to open in AGY, Pi, Claude, or external tools.
type HandoffTarget struct {
	Repo        string `json:"repo,omitempty"`
	ClientName  string `json:"client_name,omitempty"`
	Workdir     string `json:"workdir,omitempty"`
	Branch      string `json:"branch,omitempty"`
	TaskID      string `json:"task_id,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	Backend     string `json:"backend,omitempty"`
	Title       string `json:"title,omitempty"`
	PromptBrief string `json:"prompt_brief,omitempty"`
}

// HandoffBundle holds ready-to-launch commands and deep links for opening a context in any supported harness.
type HandoffBundle struct {
	RecommendedHarness string            `json:"recommended_harness"`
	Workdir            string            `json:"workdir,omitempty"`
	PromptBrief        string            `json:"prompt_brief"`
	Commands           map[string]string `json:"commands"`
	DeepLinks          map[string]string `json:"deep_links"`
}

// BuildHandoffBundle synthesizes exact CLI launch commands and editor deep links for AGY, Pi, Claude, Codex, OpenCode, and herdr/tmux.
func BuildHandoffBundle(t HandoffTarget) HandoffBundle {
	dir := strings.TrimSpace(t.Workdir)
	cdPrefix := ""
	if dir != "" {
		cdPrefix = fmt.Sprintf("cd %q && ", dir)
	}

	brief := strings.TrimSpace(t.PromptBrief)
	if brief == "" {
		parts := []string{}
		if t.TaskID != "" {
			parts = append(parts, fmt.Sprintf("Task %s", t.TaskID))
		}
		if t.Title != "" {
			parts = append(parts, t.Title)
		}
		if t.Repo != "" {
			parts = append(parts, fmt.Sprintf("in %s", t.Repo))
		}
		brief = strings.Join(parts, " — ")
	}
	if brief == "" {
		brief = "Review .darkfactory/architecture.md and AGENTS.md, then continue factory work within declared scope_paths."
	}

	safePrompt := strings.ReplaceAll(brief, `"`, `'`)
	if len(safePrompt) > 220 {
		safePrompt = safePrompt[:217] + "..."
	}

	cmds := map[string]string{
		"agy":      fmt.Sprintf(`%sagy --prompt %q`, cdPrefix, safePrompt),
		"pi":       fmt.Sprintf(`%spi %q`, cdPrefix, safePrompt),
		"pi_json":  fmt.Sprintf(`%spi --mode json %q`, cdPrefix, safePrompt),
		"claude":   fmt.Sprintf(`%sclaude %q`, cdPrefix, safePrompt),
		"codex":    fmt.Sprintf(`%scodex %q`, cdPrefix, safePrompt),
		"opencode": fmt.Sprintf(`%sopencode run %q`, cdPrefix, safePrompt),
		"jj_log":   fmt.Sprintf(`%sjj log -r 'ancestors(@, 5)'`, cdPrefix),
	}
	if t.RunID != "" {
		if t.Backend == "herdr" {
			cmds["attach"] = fmt.Sprintf("herdr attach %s", t.RunID)
		} else {
			cmds["attach"] = fmt.Sprintf("tmux attach -t %s", t.RunID)
		}
	} else if t.Repo != "" {
		titleArg := t.Title
		if titleArg == "" {
			titleArg = "Factory task"
		}
		if t.TaskID != "" {
			cmds["df_pi"] = fmt.Sprintf(`df run --repo %s --task %s --runner pi --title %q`, t.Repo, t.TaskID, titleArg)
		} else {
			cmds["df_pi"] = fmt.Sprintf(`df run --repo %s --runner pi --title %q`, t.Repo, titleArg)
		}
	}

	links := map[string]string{}
	if dir != "" {
		cleanDir := filepath.ToSlash(dir)
		links["agy"] = "antigravity://file" + cleanDir
		links["vscode"] = "vscode://file" + cleanDir
		links["cursor"] = "cursor://file" + cleanDir
	}

	return HandoffBundle{
		RecommendedHarness: RunnerGeminiUltra,
		Workdir:            dir,
		PromptBrief:        brief,
		Commands:           cmds,
		DeepLinks:          links,
	}
}
