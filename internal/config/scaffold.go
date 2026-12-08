package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ScaffoldOptions configures `df init` repository onboarding.
type ScaffoldOptions struct {
	Dir           string
	ServiceName   string
	BaseBranch    string
	DefaultRunner string
	ComposeFile   string
	Force         bool
}

// ScaffoldResult reports which files were created, updated, or skipped.
type ScaffoldResult struct {
	Created []string `json:"created"`
	Skipped []string `json:"skipped"`
}

// ScaffoldRepo creates `.darkfactory/pipeline.yaml`, `.mcp.json` (merging darkfactory-tasks),
// and `AGENTS.md` inside a target repository so both Claude Code and Antigravity CLIs
// automatically inherit darkfactory worktree, failover, and shared MCP task conventions.
func ScaffoldRepo(opts ScaffoldOptions) (ScaffoldResult, error) {
	var res ScaffoldResult
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return res, fmt.Errorf("resolve repo dir: %w", err)
	}
	svc := strings.TrimSpace(opts.ServiceName)
	if svc == "" {
		svc = filepath.Base(absDir)
	}
	baseBranch := strings.TrimSpace(opts.BaseBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	runner := strings.TrimSpace(opts.DefaultRunner)
	if runner != "gemini-ultra" {
		runner = "claude-max"
	}

	// 1. .darkfactory/pipeline.yaml
	pipelinePath := filepath.Join(absDir, ".darkfactory", "pipeline.yaml")
	if _, err := os.Stat(pipelinePath); err == nil && !opts.Force {
		res.Skipped = append(res.Skipped, ".darkfactory/pipeline.yaml")
	} else {
		if err := os.MkdirAll(filepath.Dir(pipelinePath), 0o755); err != nil {
			return res, fmt.Errorf("mkdir .darkfactory: %w", err)
		}
		cfg := DefaultPipelineConfig(svc)
		cfg.Worktree.DefaultBaseBranch = baseBranch
		cfg.Models.Default = runner
		if strings.TrimSpace(opts.ComposeFile) != "" {
			cfg.Compose.File = strings.TrimSpace(opts.ComposeFile)
		}
		cfg.Guardrails.RequireApprovalPatterns = []string{
			`git\s+push.*(--force|-f)\b`,
			`rm\s+-rf\s+/`,
			`DROP\s+(DATABASE|TABLE|SCHEMA)\b`,
		}
		raw, err := yaml.Marshal(&cfg)
		if err != nil {
			return res, fmt.Errorf("marshal pipeline.yaml: %w", err)
		}
		header := "# darkfactory repository pipeline configuration\n# Docs: https://github.com/matthewmc1/darkfactory/blob/main/docs/SETUP.md\n"
		if err := os.WriteFile(pipelinePath, append([]byte(header), raw...), 0o644); err != nil {
			return res, fmt.Errorf("write pipeline.yaml: %w", err)
		}
		// Validate round-trip immediately.
		if _, err := LoadPipelineConfig(absDir, svc); err != nil {
			return res, fmt.Errorf("validate generated pipeline.yaml: %w", err)
		}
		res.Created = append(res.Created, ".darkfactory/pipeline.yaml")
	}

	// 2. .mcp.json (merge darkfactory-tasks entry without clobbering existing MCP servers)
	mcpPath := filepath.Join(absDir, ".mcp.json")
	mcpDoc := map[string]any{}
	if raw, err := os.ReadFile(mcpPath); err == nil {
		_ = json.Unmarshal(raw, &mcpDoc)
	}
	servers, ok := mcpDoc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	if _, exists := servers["darkfactory-tasks"]; exists && !opts.Force {
		res.Skipped = append(res.Skipped, ".mcp.json")
	} else {
		servers["darkfactory-tasks"] = map[string]any{
			"command": "df",
			"args":    []string{"mcp-tasks"},
		}
		mcpDoc["mcpServers"] = servers
		encoded, err := json.MarshalIndent(mcpDoc, "", "  ")
		if err != nil {
			return res, fmt.Errorf("marshal .mcp.json: %w", err)
		}
		if err := os.WriteFile(mcpPath, append(encoded, '\n'), 0o644); err != nil {
			return res, fmt.Errorf("write .mcp.json: %w", err)
		}
		res.Created = append(res.Created, ".mcp.json")
	}

	// 3. AGENTS.md (portable instructions shared across Claude Code & Antigravity CLIs)
	agentsPath := filepath.Join(absDir, "AGENTS.md")
	if _, err := os.Stat(agentsPath); err == nil && !opts.Force {
		res.Skipped = append(res.Skipped, "AGENTS.md")
	} else {
		agentsDoc := fmt.Sprintf(`# %s — Agent Operating Guidelines (darkfactory)

This repository is orchestrated by **darkfactory**. Both Claude Code (`+"`claude`"+`) and Antigravity (`+"`agy`"+`) harnesses read these rules.

## Task & Scope-Lock Discipline
1. Query `+"`darkfactory-tasks`"+` MCP (`+"`tasks_list_ready`"+`) before starting autonomous work.
2. Claim a task atomically (`+"`tasks_claim`"+`) so file/module scope locks protect peer sessions from merge collisions.
3. Stay strictly inside your task's declared `+"`scope_paths`"+`. If you discover work outside scope, file a follow-up with `+"`tasks_create_subtask`"+` instead of editing locked peer files.
4. Keep commits clean on your isolated worktree branch; never force-push or push directly to `+"`%s`"+`.
5. Run local build & test checks before calling `+"`tasks_transition`"+` to `+"`in_review`"+`.
`, svc, baseBranch)
		if err := os.WriteFile(agentsPath, []byte(agentsDoc), 0o644); err != nil {
			return res, fmt.Errorf("write AGENTS.md: %w", err)
		}
		res.Created = append(res.Created, "AGENTS.md")
	}

	return res, nil
}
