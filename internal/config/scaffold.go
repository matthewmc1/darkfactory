package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ScaffoldOptions configures `df init` repository onboarding.
type ScaffoldOptions struct {
	Dir              string
	ServiceName      string
	BaseBranch       string
	DefaultRunner    string
	ComposeFile      string
	GuardrailProfile string
	Force            bool
}

// ScaffoldResult reports which files were created, updated, or skipped.
type ScaffoldResult struct {
	Created []string `json:"created"`
	Skipped []string `json:"skipped"`
}

// BlueprintSpec captures starter architecture defaults for launching a new project at scale.
type BlueprintSpec struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Summary         string   `json:"summary"`
	DesignStandards string   `json:"design_standards"`
	ADRTitle        string   `json:"adr_title"`
	ADRContext      string   `json:"adr_context"`
	ADRDecision     string   `json:"adr_decision"`
	ADRGuardrails   []string `json:"adr_guardrails"`
	ADRDesignRules  []string `json:"adr_design_rules"`
	ComposeFile     string   `json:"compose_file,omitempty"`
	StarterTasks    []StarterTaskSpec `json:"starter_tasks"`
}

// StarterTaskSpec defines a conflict-free scoped task seeded when bootstrapping a new project.
type StarterTaskSpec struct {
	Title        string   `json:"title"`
	SpecMarkdown string   `json:"spec_markdown"`
	Priority     int      `json:"priority"`
	Labels       []string `json:"labels"`
	ScopePaths   []string `json:"scope_paths"`
}

// GuardrailProfilePatterns returns approval regexes for a named guardrail profile.
func GuardrailProfilePatterns(profile string) []string {
	base := []string{
		`git\s+push.*(--force|-f)\b`,
		`rm\s+-rf\s+/`,
		`DROP\s+(DATABASE|TABLE|SCHEMA)\b`,
	}
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "strict":
		return append(base,
			`terraform\s+(apply|destroy)\b`,
			`kubectl\s+(apply|delete|rollout)\b`,
			`docker\s+compose.*(down\s+-v|push)\b`,
			`git\s+push\s+origin\s+(main|master|production)\b`,
		)
	case "exploratory":
		return base
	default: // standard
		return append(base,
			`terraform\s+destroy\b`,
			`git\s+push\s+origin\s+(main|master)\b`,
		)
	}
}

// BlueprintDefaults returns a consistent starter architecture blueprint for new factory projects.
func BlueprintDefaults(id string) BlueprintSpec {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "go-react-service":
		return BlueprintSpec{
			ID:      "go-react-service",
			Label:   "Go Control Plane + React Web App",
			Summary: "Zero-CGO Go HTTP API & worker with a clean warm-paper React/TypeScript frontend.",
			DesignStandards: "Keep Go packages small with explicit interfaces and `-race` tests. UI follows light-mode editorial surfaces (#FAF9F6 / #FFFFFF / #111110) with restrained accents, semantic typography, and accessible touch targets.",
			ADRTitle:        "Single static binary with strict API boundary & editorial UI tokens",
			ADRContext:      "Multiple parallel agents will modify backend handlers and frontend views concurrently; drift happens quickly without explicit module and UI contracts.",
			ADRDecision:     "Expose versioned JSON APIs under `/api/v1/*`, keep business logic decoupled from HTTP transport, and embed the TypeScript SPA as static assets.",
			ADRGuardrails: []string{
				"Every handler change requires unit or integration tests under `go test -race`.",
				"Never commit credentials, `.env` files, or internal hostnames.",
				"Stay strictly within declared `scope_paths` to avoid parallel worktree collisions.",
			},
			ADRDesignRules: []string{
				"Use warm paper canvas (#FAF9F6), crisp hairline borders (#E5E3DC), and monospace metrics (`tabular-nums`).",
				"Expose structured JSON errors `{error: string}` and never swallow HTTP failures silently.",
			},
			ComposeFile: "docker-compose.dev.yml",
			StarterTasks: []StarterTaskSpec{
				{
					Title:        "Scaffold core HTTP API health & version contract",
					SpecMarkdown: "Implement `/healthz` and `/api/v1/status` with structured JSON output and unit tests.",
					Priority:     1,
					Labels:       []string{"backend", "architecture"},
					ScopePaths:   []string{"internal/api/**"},
				},
				{
					Title:        "Build responsive light-mode UI shell & navigation",
					SpecMarkdown: "Create editorial light-mode layout shell, keyboard navigation, and API status banner.",
					Priority:     1,
					Labels:       []string{"frontend", "design"},
					ScopePaths:   []string{"web/src/**"},
				},
				{
					Title:        "Configure CI verification & rollout smoke probe",
					SpecMarkdown: "Add automated test workflow and repeatable service health verification script.",
					Priority:     2,
					Labels:       []string{"infra", "rollout"},
					ScopePaths:   []string{".github/**", "scripts/**"},
				},
			},
		}
	case "ts-fullstack":
		return BlueprintSpec{
			ID:      "ts-fullstack",
			Label:   "TypeScript Full-Stack Service",
			Summary: "Typed API + React UI monorepo with shared schema validation and preview deployments.",
			DesignStandards: "Strict TypeScript (`noImplicitAny`, `strictNullChecks`), shared Zod/OpenAPI contracts in `packages/contracts`, accessible component primitives, and zero unverified `any` casts.",
			ADRTitle:        "Shared typed contracts & modular package boundaries",
			ADRContext:      "Parallel feature branches frequently break client/server payloads when types are duplicated.",
			ADRDecision:     "Centralize API request/response schemas in `packages/contracts` and enforce typecheck + Vitest in every worktree before transition to `in_review`.",
			ADRGuardrails: []string{
				"Run `npm run typecheck && npm test` before marking tasks `in_review`.",
				"Never bypass auth middleware or commit API keys.",
			},
			ADRDesignRules: []string{
				"Consistent spacing scale, responsive mobile-first layouts, and explicit loading/error states.",
				"Keep landing/initial JS bundles lean with route-level code splitting.",
			},
			ComposeFile: "docker-compose.dev.yml",
			StarterTasks: []StarterTaskSpec{
				{
					Title:        "Define shared API contracts & validation schemas",
					SpecMarkdown: "Author core domain schemas and exported TypeScript interfaces.",
					Priority:     1,
					Labels:       []string{"contracts", "architecture"},
					ScopePaths:   []string{"packages/contracts/**"},
				},
				{
					Title:        "Implement frontend workspace views & design tokens",
					SpecMarkdown: "Set up design tokens, shell layout, and initial feature screens.",
					Priority:     1,
					Labels:       []string{"frontend", "design"},
					ScopePaths:   []string{"apps/web/**"},
				},
			},
		}
	case "python-ai-pipeline":
		return BlueprintSpec{
			ID:      "python-ai-pipeline",
			Label:   "Python AI & Data Pipeline",
			Summary: "Deterministic async workers, typed Pydantic schemas, eval harnesses, and reproducible runs.",
			DesignStandards: "Strict type annotations, Pydantic v2 models, idempotent pipeline stages, structured JSON logs, and offline deterministic fixtures for all unit tests.",
			ADRTitle:        "Idempotent pipeline stages with deterministic evaluation harness",
			ADRContext:      "AI and data workflows degrade silently unless inputs, prompts, and model outputs are versioned and evaluated automatically.",
			ADRDecision:     "Isolate ingestion, transformation, and evaluation into separate packages with versioned prompt templates and pytest regression fixtures.",
			ADRGuardrails: []string{
				"Pin model/prompt versions explicitly; never hardcode API keys in source or tests.",
				"All pipeline writes must be idempotent and safe to retry.",
			},
			ADRDesignRules: []string{
				"Emit structured latency, token, and error telemetry per stage.",
				"Keep offline mock tests fast and network-independent.",
			},
			StarterTasks: []StarterTaskSpec{
				{
					Title:        "Implement typed ingestion contracts & schema validation",
					SpecMarkdown: "Define Pydantic input/output models and deterministic validation tests.",
					Priority:     1,
					Labels:       []string{"pipeline", "architecture"},
					ScopePaths:   []string{"src/schemas/**"},
				},
				{
					Title:        "Add offline evaluation harness & regression fixtures",
					SpecMarkdown: "Create repeatable pytest evaluation suite validating accuracy and latency budgets.",
					Priority:     1,
					Labels:       []string{"evals", "qa"},
					ScopePaths:   []string{"tests/evals/**"},
				},
			},
		}
	case "multi-service-monorepo":
		return BlueprintSpec{
			ID:      "multi-service-monorepo",
			Label:   "Multi-Service Platform Monorepo",
			Summary: "Multiple independently deployable services orchestrated with linked worktrees & rollout stages.",
			DesignStandards: "Clear service ownership under `services/<name>/`, versioned shared libraries under `libs/`, backward-compatible migrations, and staged rollouts (`preview` -> `staging` -> `production`).",
			ADRTitle:        "Service isolation boundaries & backward-compatible rollout contract",
			ADRContext:      "Running 4+ agents in parallel across a multi-service platform requires strict module boundaries and zero-downtime migration rules.",
			ADRDecision:     "Isolate each service behind its own `scope_paths` root and require staging probe health verification before production rollout promotion.",
			ADRGuardrails: []string{
				"Database migrations must be expand-and-contract (backward compatible with running N-1 replicas).",
				"Cross-service changes must split cleanly into scoped subtasks with explicit `depends_on` edges.",
			},
			ADRDesignRules: []string{
				"Every service exposes `/healthz` and structured readiness metrics.",
				"Share design system primitives rather than duplicating UI components across apps.",
			},
			ComposeFile: "docker-compose.dev.yml",
			StarterTasks: []StarterTaskSpec{
				{
					Title:        "Establish gateway API & service discovery contract",
					SpecMarkdown: "Implement core routing, request tracing headers, and health aggregation.",
					Priority:     1,
					Labels:       []string{"platform", "architecture"},
					ScopePaths:   []string{"services/gateway/**"},
				},
				{
					Title:        "Configure worker queue & retry policy module",
					SpecMarkdown: "Build idempotent worker runner with dead-letter visibility and unit tests.",
					Priority:     1,
					Labels:       []string{"worker", "backend"},
					ScopePaths:   []string{"services/worker/**"},
				},
				{
					Title:        "Create shared observability & rollout verification scripts",
					SpecMarkdown: "Add staged health-gate scripts for preview, staging, and production rollouts.",
					Priority:     2,
					Labels:       []string{"rollout", "observability"},
					ScopePaths:   []string{"infra/**"},
				},
			},
		}
	default:
		return BlueprintSpec{
			ID:      "custom",
			Label:   "Custom Architecture",
			Summary: "Tailored repository setup with darkfactory guardrails, scope locks, and MCP tasks.",
			DesignStandards: "Prefer small cohesive modules, automated verification tests, clear error handling, and consistent naming across worktrees.",
			ADRTitle:        "Establish darkfactory parallel worktree & guardrail conventions",
			ADRContext:      "Multiple isolated sessions will collaborate on this repository via herdr/tmux worktrees.",
			ADRDecision:     "Use `darkfactory-tasks` MCP scope locks, native `PreToolUse` guard hooks, and staged rollout verification.",
			ADRGuardrails: []string{
				"Claim tasks atomically before editing files and stay inside `scope_paths`.",
				"Run test suite prior to transitioning tasks to `in_review`.",
			},
			ADRDesignRules: []string{
				"Document significant architectural choices as ADRs synced to `AGENTS.md`.",
			},
		}
	}
}

// ArchitectureADRDoc is a portable view of an accepted ADR for file/prompt rendering.
type ArchitectureADRDoc struct {
	Number           int
	Title            string
	Status           string
	ContextMarkdown  string
	DecisionMarkdown string
	Guardrails       []string
	DesignRules      []string
}

// ArchitectureSyncSpec carries a project's direction, design standards, guardrails, and ADRs.
type ArchitectureSyncSpec struct {
	ProjectName       string
	GitHubRepo        string
	BaseBranch        string
	Blueprint         string
	GuardrailProfile  string
	PreferredBackend  string
	DirectionMarkdown string
	DesignStandards   string
	AcceptedADRs      []ArchitectureADRDoc
}

// RenderArchitectureBrief produces concise markdown suitable for `.darkfactory/architecture.md`
// and automatic injection into every spawned worktree's `prompt.md`.
func RenderArchitectureBrief(spec ArchitectureSyncSpec) string {
	var b strings.Builder
	name := strings.TrimSpace(spec.ProjectName)
	if name == "" {
		name = "darkfactory-project"
	}
	fmt.Fprintf(&b, "# %s — Architecture, Direction & Guardrails\n\n", name)
	if spec.GitHubRepo != "" {
		fmt.Fprintf(&b, "- **GitHub Repository:** `%s`\n", spec.GitHubRepo)
	}
	if spec.Blueprint != "" {
		fmt.Fprintf(&b, "- **Architecture Blueprint:** `%s`\n", spec.Blueprint)
	}
	profile := spec.GuardrailProfile
	if profile == "" {
		profile = "standard"
	}
	backend := spec.PreferredBackend
	if backend == "" {
		backend = "herdr"
	}
	fmt.Fprintf(&b, "- **Guardrail Profile:** `%s` | **Session Isolation:** `%s` (with `tmux` fallback)\n\n", profile, backend)

	if strings.TrimSpace(spec.DirectionMarkdown) != "" {
		b.WriteString("## Overall Direction\n")
		b.WriteString(strings.TrimSpace(spec.DirectionMarkdown) + "\n\n")
	}

	if strings.TrimSpace(spec.DesignStandards) != "" {
		b.WriteString("## Consistent Design & Engineering Standards\n")
		b.WriteString(strings.TrimSpace(spec.DesignStandards) + "\n\n")
	}

	if len(spec.AcceptedADRs) > 0 {
		b.WriteString("## Accepted Architecture Decisions (ADRs)\n")
		for _, a := range spec.AcceptedADRs {
			fmt.Fprintf(&b, "### ADR-%03d: %s\n", a.Number, a.Title)
			if strings.TrimSpace(a.DecisionMarkdown) != "" {
				fmt.Fprintf(&b, "- **Decision:** %s\n", strings.TrimSpace(a.DecisionMarkdown))
			}
			for _, g := range a.Guardrails {
				if strings.TrimSpace(g) != "" {
					fmt.Fprintf(&b, "- **Guardrail:** %s\n", strings.TrimSpace(g))
				}
			}
			for _, d := range a.DesignRules {
				if strings.TrimSpace(d) != "" {
					fmt.Fprintf(&b, "- **Design Rule:** %s\n", strings.TrimSpace(d))
				}
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// SyncArchitectureFiles writes `.darkfactory/architecture.md` and updates the managed
// architecture section inside `AGENTS.md` so all Claude & Antigravity harnesses stay aligned.
func SyncArchitectureFiles(dir string, spec ArchitectureSyncSpec) ([]string, error) {
	absDir, err := filepath.Abs(strings.TrimSpace(dir))
	if err != nil {
		return nil, err
	}
	var updated []string

	archPath := filepath.Join(absDir, ".darkfactory", "architecture.md")
	if err := os.MkdirAll(filepath.Dir(archPath), 0o755); err != nil {
		return nil, err
	}
	brief := RenderArchitectureBrief(spec)
	if err := os.WriteFile(archPath, []byte(brief), 0o644); err != nil {
		return nil, err
	}
	updated = append(updated, ".darkfactory/architecture.md")

	// Update or create AGENTS.md with a clearly delimited managed governance block.
	const startMarker = "<!-- darkfactory:architecture:start -->"
	const endMarker = "<!-- darkfactory:architecture:end -->"
	managedBlock := startMarker + "\n" + brief + endMarker + "\n"

	agentsPath := filepath.Join(absDir, "AGENTS.md")
	baseBranch := spec.BaseBranch
	if baseBranch == "" {
		baseBranch = "main"
	}
	existingRaw, err := os.ReadFile(agentsPath)
	var nextAgents string
	if err != nil {
		nextAgents = fmt.Sprintf(`# %s — Agent Operating Guidelines (darkfactory)

This repository is orchestrated by **darkfactory**. Both Claude Code (`+"`claude`"+`) and Antigravity (`+"`agy`"+`) harnesses read these rules.

## Task & Scope-Lock Discipline
1. Query `+"`darkfactory-tasks`"+` MCP (`+"`tasks_list_ready`"+` & `+"`architecture_get_context`"+`) before starting autonomous work.
2. Claim a task atomically (`+"`tasks_claim`"+`) so file/module scope locks protect peer sessions from merge collisions.
3. Stay strictly inside your task's declared `+"`scope_paths`"+`. If you discover work outside scope, file a follow-up with `+"`tasks_create_subtask`"+` instead of editing locked peer files.
4. Keep commits clean on your isolated worktree branch; never force-push or push directly to `+"`%s`"+`.
5. Run local build & test checks before calling `+"`tasks_transition`"+` to `+"`in_review`"+`.

%s`, spec.ProjectName, baseBranch, managedBlock)
	} else {
		cur := string(existingRaw)
		sIdx := strings.Index(cur, startMarker)
		eIdx := strings.Index(cur, endMarker)
		if sIdx >= 0 && eIdx > sIdx {
			after := cur[eIdx+len(endMarker):]
			after = strings.TrimLeft(after, "\r\n")
			nextAgents = cur[:sIdx] + managedBlock + after
		} else {
			if !strings.HasSuffix(cur, "\n") {
				cur += "\n"
			}
			nextAgents = cur + "\n" + managedBlock
		}
	}
	if err := os.WriteFile(agentsPath, []byte(nextAgents), 0o644); err != nil {
		return nil, err
	}
	updated = append(updated, "AGENTS.md")
	return updated, nil
}

// BootstrapProjectOptions defines inputs for creating a brand-new Git-backed darkfactory project.
type BootstrapProjectOptions struct {
	Dir              string
	Name             string
	GitHubRepo       string
	BaseBranch       string
	DefaultRunner    string
	ComposeFile      string
	GuardrailProfile string
	ArchSpec         ArchitectureSyncSpec
}

// BootstrapProject initializes a brand-new local Git repository with factory scaffolding
// and an initial commit so isolated parallel worktrees can be spawned immediately.
func BootstrapProject(ctx context.Context, opts BootstrapProjectOptions) (ScaffoldResult, error) {
	absDir, err := filepath.Abs(strings.TrimSpace(opts.Dir))
	if err != nil {
		return ScaffoldResult{}, err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return ScaffoldResult{}, fmt.Errorf("create project dir: %w", err)
	}
	baseBranch := strings.TrimSpace(opts.BaseBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}

	// Initialize git repository if not already initialized.
	if _, err := os.Stat(filepath.Join(absDir, ".git")); err != nil {
		cmd := exec.CommandContext(ctx, "git", "init", "-b", baseBranch)
		cmd.Dir = absDir
		if out, err := cmd.CombinedOutput(); err != nil {
			return ScaffoldResult{}, fmt.Errorf("git init: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		if gh := strings.TrimSpace(opts.GitHubRepo); gh != "" {
			remoteURL := fmt.Sprintf("https://github.com/%s.git", strings.TrimPrefix(gh, "https://github.com/"))
			rcmd := exec.CommandContext(ctx, "git", "remote", "add", "origin", remoteURL)
			rcmd.Dir = absDir
			_ = rcmd.Run()
		}
	}

	// Ensure README.md and .gitignore exist before initial commit.
	readmePath := filepath.Join(absDir, "README.md")
	if _, err := os.Stat(readmePath); err != nil {
		readme := fmt.Sprintf("# %s\n\n%s\n\nManaged with **darkfactory** (`herdr` / `tmux` isolated parallel worktrees).\n",
			opts.Name, strings.TrimSpace(opts.ArchSpec.DirectionMarkdown))
		_ = os.WriteFile(readmePath, []byte(readme), 0o644)
	}
	gitignorePath := filepath.Join(absDir, ".gitignore")
	if _, err := os.Stat(gitignorePath); err != nil {
		_ = os.WriteFile(gitignorePath, []byte(".env\n.env.darkfactory\n.darkfactory/state/\n.claude/settings.local.json\nnode_modules/\ndist/\n"), 0o644)
	}

	res, err := ScaffoldRepo(ScaffoldOptions{
		Dir:              absDir,
		ServiceName:      opts.Name,
		BaseBranch:       baseBranch,
		DefaultRunner:    opts.DefaultRunner,
		ComposeFile:      opts.ComposeFile,
		GuardrailProfile: opts.GuardrailProfile,
		Force:            false,
	})
	if err != nil {
		return res, err
	}
	if _, err := SyncArchitectureFiles(absDir, opts.ArchSpec); err != nil {
		return res, err
	}
	res.Created = append(res.Created, ".darkfactory/architecture.md")

	// Create initial commit if repository has no HEAD yet so `git worktree add` succeeds immediately.
	headCheck := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "HEAD")
	headCheck.Dir = absDir
	if headCheck.Run() != nil {
		add := exec.CommandContext(ctx, "git", "add", "-A")
		add.Dir = absDir
		_ = add.Run()
		commit := exec.CommandContext(ctx, "git",
			"-c", "user.name=darkfactory",
			"-c", "user.email=factory@exothermlabs.invalid",
			"commit", "-m", "chore(init): bootstrap darkfactory architecture, pipeline & guardrails",
		)
		commit.Dir = absDir
		if out, err := commit.CombinedOutput(); err != nil {
			return res, fmt.Errorf("initial git commit: %s (%w)", strings.TrimSpace(string(out)), err)
		}
	}
	return res, nil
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
		cfg.Guardrails.RequireApprovalPatterns = GuardrailProfilePatterns(opts.GuardrailProfile)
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
1. Query `+"`darkfactory-tasks`"+` MCP (`+"`tasks_list_ready`"+` & `+"`architecture_get_context`"+`) before starting autonomous work.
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
