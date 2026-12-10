package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/auth"
	"github.com/matthewmc1/darkfactory/internal/broker"
	"github.com/matthewmc1/darkfactory/internal/config"
	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/insights"
	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
	"github.com/matthewmc1/darkfactory/internal/vcs"
)

type projectDTO struct {
	repoStatusDTO
	HasArchitectureMD bool                  `json:"has_architecture_md"`
	ADRTotal          int                   `json:"adr_total"`
	ADRAccepted       int                   `json:"adr_accepted"`
	ADRProposed       int                   `json:"adr_proposed"`
	OpenIssues        int                   `json:"open_issues"`
	TasksTotal        int                   `json:"tasks_total"`
	TasksPlanned      int                   `json:"tasks_planned"`
	TasksInProgress   int                   `json:"tasks_in_progress"`
	TasksDone         int                   `json:"tasks_done"`
	ReadyWaveTaskIDs  []string              `json:"ready_wave_task_ids"`
	LatestRollout     *store.Rollout        `json:"latest_rollout,omitempty"`
	HealthyServices   int                   `json:"healthy_services"`
	TotalServices     int                   `json:"total_services"`
	OversightScore    int                   `json:"oversight_score"`
	QueuedChanges     int                   `json:"queued_changes"`
	LandedChanges     int                   `json:"landed_changes"`
	Handoff           harness.HandoffBundle `json:"handoff"`
}

func (s *Server) registerProjectRoutes(mux *http.ServeMux) {
	// Projects, Architecture Blueprints, ADRs, GitHub Key Issues, Parallel Waves.
	mux.HandleFunc("GET /api/v1/projects/blueprints", s.withAuth(s.handleListBlueprints))
	mux.HandleFunc("GET /api/v1/projects", s.withAuth(s.handleListProjects))
	mux.HandleFunc("POST /api/v1/projects", s.withWriteAuth(s.handleCreateProject))
	mux.HandleFunc("PATCH /api/v1/projects/{id}", s.withWriteAuth(s.handleUpdateProject))
	mux.HandleFunc("POST /api/v1/projects/{id}/sync-architecture", s.withWriteAuth(s.handleSyncProjectArchitecture))
	mux.HandleFunc("POST /api/v1/projects/{id}/waves/launch", s.withWriteAuth(s.handleLaunchParallelWave))

	// Architecture Decision Records (ADRs).
	mux.HandleFunc("GET /api/v1/projects/{id}/adrs", s.withAuth(s.handleListProjectADRs))
	mux.HandleFunc("POST /api/v1/projects/{id}/adrs", s.withWriteAuth(s.handleCreateProjectADR))
	mux.HandleFunc("PATCH /api/v1/adrs/{id}", s.withWriteAuth(s.handleUpdateADR))
	mux.HandleFunc("DELETE /api/v1/adrs/{id}", s.withWriteAuth(s.handleDeleteADR))

	// GitHub & Key Issues Tracking.
	mux.HandleFunc("GET /api/v1/projects/{id}/issues", s.withAuth(s.handleListProjectIssues))
	mux.HandleFunc("POST /api/v1/projects/{id}/issues", s.withWriteAuth(s.handleCreateProjectIssue))
	mux.HandleFunc("DELETE /api/v1/issues/{id}", s.withWriteAuth(s.handleDeleteProjectIssue))
	mux.HandleFunc("POST /api/v1/projects/{id}/github/sync", s.withWriteAuth(s.handleSyncGitHubIssues))
	mux.HandleFunc("POST /api/v1/issues/{id}/promote-task", s.withWriteAuth(s.handlePromoteIssueToTask))

	// Rollouts & Delivery Tracking Over Time.
	mux.HandleFunc("GET /api/v1/rollouts", s.withAuth(s.handleListRollouts))
	mux.HandleFunc("POST /api/v1/rollouts", s.withWriteAuth(s.handleCreateRollout))
	mux.HandleFunc("POST /api/v1/rollouts/{id}/advance", s.withWriteAuth(s.handleAdvanceRollout))
	mux.HandleFunc("POST /api/v1/rollouts/{id}/rollback", s.withWriteAuth(s.handleRollbackRollout))
	mux.HandleFunc("GET /api/v1/rollouts/timeline", s.withAuth(s.handleRolloutTimeline))

	// Actionable Insights Engine.
	mux.HandleFunc("GET /api/v1/insights", s.withAuth(s.handleListInsights))

	// Multi-Harness Catalog & Speculative Merge Train (Change-ID Stacks).
	s.registerChangeRoutes(mux)
}

func (s *Server) handleListBlueprints(w http.ResponseWriter, _ *http.Request, _ auth.Principal) {
	bps := []config.BlueprintSpec{
		config.BlueprintDefaults("go-react-service"),
		config.BlueprintDefaults("ts-fullstack"),
		config.BlueprintDefaults("python-ai-pipeline"),
		config.BlueprintDefaults("multi-service-monorepo"),
		config.BlueprintDefaults("custom"),
	}
	writeJSON(w, http.StatusOK, map[string]any{"blueprints": bps})
}

func (s *Server) buildProjectDTO(ctx context.Context, r store.RegisteredRepo, runs []store.Run, allTasks []tasks.Task, allADRs []store.ProjectADR, allIssues []store.ProjectIssue, allRollouts []store.Rollout, allServices []services.ServiceStatus, allChanges []store.ChangeUnit) projectDTO {
	base := s.enrichRepo(r, runs)
	if r.VCSMode == "" || r.VCSMode == vcs.VCSGitWorktree {
		base.VCSMode = vcs.DetectRepoVCSMode(r.LocalPath)
	}
	dto := projectDTO{
		repoStatusDTO:    base,
		ReadyWaveTaskIDs: []string{},
		Handoff: harness.BuildHandoffBundle(harness.HandoffTarget{
			Repo:        r.Name,
			ClientName:  r.ClientName,
			Workdir:     r.LocalPath,
			Branch:      r.DefaultBranch,
			Backend:     r.PreferredBackend,
			Title:       r.DisplayName,
			PromptBrief: fmt.Sprintf("Project %s (%s): %s Follow AGENTS.md and accepted ADRs.", r.DisplayName, r.ClientName, r.DirectionMarkdown),
		}),
	}
	if r.LocalPath != "" {
		if _, err := os.Stat(filepath.Join(r.LocalPath, ".darkfactory", "architecture.md")); err == nil {
			dto.HasArchitectureMD = true
		}
	}
	for _, a := range allADRs {
		if a.RepoName != r.Name {
			continue
		}
		dto.ADRTotal++
		switch a.Status {
		case "accepted":
			dto.ADRAccepted++
		case "proposed":
			dto.ADRProposed++
		}
	}
	for _, iss := range allIssues {
		if iss.RepoName == r.Name && iss.State == "open" {
			dto.OpenIssues++
		}
	}
	for _, tk := range allTasks {
		if tk.Repo != r.Name {
			continue
		}
		dto.TasksTotal++
		switch tk.Status {
		case tasks.StatusPlanned:
			dto.TasksPlanned++
		case tasks.StatusPickedUp, tasks.StatusInProgress, tasks.StatusInReview:
			dto.TasksInProgress++
		case tasks.StatusDone:
			dto.TasksDone++
		}
	}
	if s.Tasks != nil {
		if wave, err := s.Tasks.ComputeParallelWave(ctx, r.Name, r.MaxParallelRuns); err == nil {
			for _, wt := range wave {
				dto.ReadyWaveTaskIDs = append(dto.ReadyWaveTaskIDs, wt.ID)
			}
		}
	}
	for i := range allRollouts {
		if allRollouts[i].RepoName == r.Name {
			cp := allRollouts[i]
			dto.LatestRollout = &cp
			break
		}
	}
	for _, svc := range allServices {
		if svc.Repo == r.Name || (svc.Repo == "" && strings.Contains(strings.ToLower(svc.Name), strings.ToLower(filepath.Base(r.Name)))) {
			dto.TotalServices++
			if svc.Status == "healthy" {
				dto.HealthyServices++
			}
		}
	}
	for _, ch := range allChanges {
		if ch.RepoName != r.Name {
			continue
		}
		switch ch.TrainState {
		case vcs.TrainQueued, vcs.TrainVerifying, vcs.TrainNeedsArchitect:
			dto.QueuedChanges++
		case vcs.TrainLanded:
			dto.LandedChanges++
		}
	}

	// Deterministic 0-100 Architectural Oversight Score for client governance visibility.
	score := 25
	if dto.ADRAccepted > 0 {
		score += 25
	}
	if dto.HasPipeline || dto.GuardrailCount > 0 {
		score += 15
	}
	if dto.HasArchitectureMD || strings.TrimSpace(r.DesignStandards) != "" {
		score += 15
	}
	if strings.TrimSpace(r.DirectionMarkdown) != "" {
		score += 10
	}
	if dto.LatestRollout != nil && dto.LatestRollout.Status != "degraded" && dto.LatestRollout.Status != "rolled_back" {
		score += 10
	}
	if score > 100 {
		score = 100
	}
	dto.OversightScore = score
	return dto
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	ctx := r.Context()
	repos, err := s.Store.ListRepos(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	runs, _ := s.Store.ListAllActiveRuns(ctx)
	allTasks, _ := s.Tasks.ListTasks(ctx, "", "", "")
	allADRs, _ := s.Store.ListADRs(ctx, "")
	allIssues, _ := s.Store.ListProjectIssues(ctx, "")
	allRollouts, _ := s.Store.ListRollouts(ctx, "")
	allChanges, _ := s.Store.ListChangeUnits(ctx, "", "")
	var allServices []services.ServiceStatus
	if s.Services != nil {
		allServices, _ = s.Services.ListServices(ctx, p.UID, p.Role == "admin", false)
	}

	out := make([]projectDTO, 0, len(repos))
	for _, repo := range repos {
		out = append(out, s.buildProjectDTO(ctx, repo, runs, allTasks, allADRs, allIssues, allRollouts, allServices, allChanges))
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		CreateNew         bool     `json:"create_new"`
		Name              string   `json:"name"`
		DisplayName       string   `json:"display_name"`
		ClientName        string   `json:"client_name"`
		OversightTier     string   `json:"oversight_tier"`
		VCSMode           string   `json:"vcs_mode"`
		GitHubRepo        string   `json:"github_repo"`
		LocalPath         string   `json:"local_path"`
		DefaultBranch     string   `json:"default_branch"`
		DefaultRunner     string   `json:"default_runner"`
		Blueprint         string   `json:"blueprint"`
		DirectionMarkdown string   `json:"direction_markdown"`
		DesignStandards   string   `json:"design_standards"`
		GuardrailProfile  string   `json:"guardrail_profile"`
		PreferredBackend  string   `json:"preferred_backend"`
		MaxParallelRuns   int      `json:"max_parallel_runs"`
		RolloutStages     []string `json:"rollout_stages"`
		ComposeFile       string   `json:"compose_file"`
		InitialADRTitle   string   `json:"initial_adr_title"`
		InitialADRContext string   `json:"initial_adr_context"`
		InitialADRDec     string   `json:"initial_adr_decision"`
		SeedStarterTasks  bool     `json:"seed_starter_tasks"`
		CreateInitRollout bool     `json:"create_initial_rollout"`
		HealthURL         string   `json:"health_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}

	name := strings.TrimSpace(body.Name)
	ghRepo := strings.TrimSpace(body.GitHubRepo)
	if name == "" && ghRepo != "" {
		name = ghRepo
	}
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "project name or github_repo is required"})
		return
	}
	if ghRepo == "" && strings.Contains(name, "/") {
		ghRepo = name
	}

	bp := config.BlueprintDefaults(body.Blueprint)
	displayName := strings.TrimSpace(body.DisplayName)
	if displayName == "" {
		displayName = filepath.Base(name)
	}
	branch := strings.TrimSpace(body.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	runner := strings.TrimSpace(body.DefaultRunner)
	switch runner {
	case harness.RunnerGeminiUltra, harness.RunnerPi, harness.RunnerCodex, harness.RunnerOpenCode, harness.RunnerClaudeMax:
	default:
		runner = harness.RunnerClaudeMax
	}
	profile := strings.TrimSpace(body.GuardrailProfile)
	if profile == "" {
		profile = "standard"
	}
	backend := strings.TrimSpace(body.PreferredBackend)
	if backend != "tmux" {
		backend = "herdr"
	}
	maxParallel := body.MaxParallelRuns
	if maxParallel <= 0 {
		maxParallel = 4
	}
	designStd := strings.TrimSpace(body.DesignStandards)
	if designStd == "" {
		designStd = bp.DesignStandards
	}
	direction := strings.TrimSpace(body.DirectionMarkdown)
	if direction == "" {
		direction = bp.Summary
	}
	stages := body.RolloutStages
	if len(stages) == 0 {
		stages = []string{"preview", "staging", "production"}
	}

	// Resolve or allocate project directory.
	localPath := strings.TrimSpace(body.LocalPath)
	if localPath == "" {
		if !body.CreateNew {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "local_path is required when importing an existing repository"})
			return
		}
		base := s.Config.BaseWorkdir
		if base == "" {
			base = ".darkfactory-dev"
		}
		slug := strings.NewReplacer("/", "-", " ", "-", "_", "-").Replace(strings.ToLower(name))
		localPath = filepath.Join(base, "projects", slug)
	}
	absPath, err := filepath.Abs(localPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	adrTitle := strings.TrimSpace(body.InitialADRTitle)
	if adrTitle == "" {
		adrTitle = bp.ADRTitle
	}
	adrCtx := strings.TrimSpace(body.InitialADRContext)
	if adrCtx == "" {
		adrCtx = bp.ADRContext
	}
	adrDec := strings.TrimSpace(body.InitialADRDec)
	if adrDec == "" {
		adrDec = bp.ADRDecision
	}

	archSpec := config.ArchitectureSyncSpec{
		ProjectName:       displayName,
		GitHubRepo:        ghRepo,
		BaseBranch:        branch,
		Blueprint:         bp.ID,
		GuardrailProfile:  profile,
		PreferredBackend:  backend,
		DirectionMarkdown: direction,
		DesignStandards:   designStd,
		AcceptedADRs: []config.ArchitectureADRDoc{
			{
				Number:           1,
				Title:            adrTitle,
				Status:           "accepted",
				ContextMarkdown:  adrCtx,
				DecisionMarkdown: adrDec,
				Guardrails:       bp.ADRGuardrails,
				DesignRules:      bp.ADRDesignRules,
			},
		},
	}

	var scaffoldRes config.ScaffoldResult
	if body.CreateNew {
		composeFile := strings.TrimSpace(body.ComposeFile)
		if composeFile == "" {
			composeFile = bp.ComposeFile
		}
		scaffoldRes, err = config.BootstrapProject(r.Context(), config.BootstrapProjectOptions{
			Dir:              absPath,
			Name:             name,
			GitHubRepo:       ghRepo,
			BaseBranch:       branch,
			DefaultRunner:    runner,
			ComposeFile:      composeFile,
			GuardrailProfile: profile,
			ArchSpec:         archSpec,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	} else {
		if _, err := os.Stat(filepath.Join(absPath, ".git")); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("path %q is not a Git repository (.git not found)", absPath)})
			return
		}
		scaffoldRes, _ = config.ScaffoldRepo(config.ScaffoldOptions{
			Dir:              absPath,
			ServiceName:      filepath.Base(name),
			BaseBranch:       branch,
			DefaultRunner:    runner,
			ComposeFile:      strings.TrimSpace(body.ComposeFile),
			GuardrailProfile: profile,
		})
		_, _ = config.SyncArchitectureFiles(absPath, archSpec)
	}

	rec := &store.RegisteredRepo{
		Name:              name,
		LocalPath:         absPath,
		DefaultBranch:     branch,
		DefaultRunner:     runner,
		OwnerUID:          p.UID,
		DisplayName:       displayName,
		ClientName:        strings.TrimSpace(body.ClientName),
		OversightTier:     strings.TrimSpace(body.OversightTier),
		VCSMode:           strings.TrimSpace(body.VCSMode),
		GitHubRepo:        ghRepo,
		Blueprint:         bp.ID,
		DirectionMarkdown: direction,
		DesignStandards:   designStd,
		GuardrailProfile:  profile,
		PreferredBackend:  backend,
		MaxParallelRuns:   maxParallel,
		RolloutStages:     stages,
	}
	if err := s.Store.UpsertRepo(r.Context(), rec); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Create ADR-001 if none exists for this project yet.
	existingADRs, _ := s.Store.ListADRs(r.Context(), rec.Name)
	var firstADR *store.ProjectADR
	if len(existingADRs) == 0 && adrTitle != "" {
		a := &store.ProjectADR{
			RepoID:           rec.ID,
			RepoName:         rec.Name,
			Number:           1,
			Title:            adrTitle,
			Status:           "accepted",
			ContextMarkdown:  adrCtx,
			DecisionMarkdown: adrDec,
			Guardrails:       bp.ADRGuardrails,
			DesignRules:      bp.ADRDesignRules,
			AuthorLogin:      p.TailscaleLogin,
		}
		if err := s.Store.CreateADR(r.Context(), a); err == nil {
			firstADR = a
		}
	}

	// Optionally seed starter conflict-free scoped tasks from the chosen blueprint.
	var createdTasks []tasks.Task
	if body.SeedStarterTasks && s.Tasks != nil {
		caller := tasks.Caller{UID: p.UID, Login: p.TailscaleLogin, IsHuman: true, IsAdmin: p.Role == "admin"}
		var adrIDs []string
		if firstADR != nil {
			adrIDs = []string{firstADR.ID}
		}
		for _, stSpec := range bp.StarterTasks {
			tk, err := s.Tasks.CreateTask(r.Context(), caller, tasks.CreateTaskReq{
				Repo:         rec.Name,
				Title:        stSpec.Title,
				SpecMarkdown: stSpec.SpecMarkdown,
				Priority:     stSpec.Priority,
				Labels:       stSpec.Labels,
				ScopePaths:   stSpec.ScopePaths,
				ADRIDs:       adrIDs,
			})
			if err == nil {
				createdTasks = append(createdTasks, tk)
			}
		}
	}

	// Optionally register an initial service health probe.
	if strings.TrimSpace(body.HealthURL) != "" {
		_ = s.Store.CreateServiceProbe(r.Context(), &store.ServiceProbeConfig{
			Name:      displayName + " (preview)",
			Kind:      "preview",
			HealthURL: strings.TrimSpace(body.HealthURL),
			Repo:      rec.Name,
			OwnerUID:  p.UID,
		})
	}

	// Optionally seed initial v0.1.0 preview rollout.
	var initRollout *store.Rollout
	if body.CreateInitRollout {
		rel := &store.Rollout{
			RepoName:       rec.Name,
			Version:        "v0.1.0",
			Stage:          stages[0],
			Status:         "planned",
			Summary:        fmt.Sprintf("Initial %s architecture baseline & guardrail rollout", bp.Label),
			CreatedByLogin: p.TailscaleLogin,
		}
		for _, tk := range createdTasks {
			rel.LinkedTaskIDs = append(rel.LinkedTaskIDs, tk.ID)
		}
		if err := s.Store.CreateRollout(r.Context(), rel, p.TailscaleLogin, "Initialized project rollout track"); err == nil {
			initRollout = rel
		}
	}

	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "project.created",
		TargetID: rec.ID,
		Metadata: map[string]any{
			"name":        rec.Name,
			"create_new":  body.CreateNew,
			"blueprint":   bp.ID,
			"github_repo": ghRepo,
		},
	})

	runs, _ := s.Store.ListAllActiveRuns(r.Context())
	allTasks, _ := s.Tasks.ListTasks(r.Context(), "", "", "")
	allADRs, _ := s.Store.ListADRs(r.Context(), "")
	allIssues, _ := s.Store.ListProjectIssues(r.Context(), "")
	allRollouts, _ := s.Store.ListRollouts(r.Context(), "")
	allChanges, _ := s.Store.ListChangeUnits(r.Context(), "", "")
	var allServices []services.ServiceStatus
	if s.Services != nil {
		allServices, _ = s.Services.ListServices(r.Context(), p.UID, p.Role == "admin", false)
	}
	dto := s.buildProjectDTO(r.Context(), *rec, runs, allTasks, allADRs, allIssues, allRollouts, allServices, allChanges)
	writeJSON(w, http.StatusCreated, map[string]any{
		"project":       dto,
		"scaffold":      scaffoldRes,
		"created_tasks": createdTasks,
		"rollout":       initRollout,
	})
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
		return
	}
	var body struct {
		DisplayName       *string  `json:"display_name"`
		ClientName        *string  `json:"client_name"`
		OversightTier     *string  `json:"oversight_tier"`
		VCSMode           *string  `json:"vcs_mode"`
		GitHubRepo        *string  `json:"github_repo"`
		Blueprint         *string  `json:"blueprint"`
		DefaultBranch     *string  `json:"default_branch"`
		DefaultRunner     *string  `json:"default_runner"`
		DirectionMarkdown *string  `json:"direction_markdown"`
		DesignStandards   *string  `json:"design_standards"`
		GuardrailProfile  *string  `json:"guardrail_profile"`
		PreferredBackend  *string  `json:"preferred_backend"`
		MaxParallelRuns   *int     `json:"max_parallel_runs"`
		RolloutStages     []string `json:"rollout_stages"`
		SyncFiles         bool     `json:"sync_files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if body.DisplayName != nil {
		rec.DisplayName = strings.TrimSpace(*body.DisplayName)
	}
	if body.ClientName != nil && strings.TrimSpace(*body.ClientName) != "" {
		rec.ClientName = strings.TrimSpace(*body.ClientName)
	}
	if body.OversightTier != nil && strings.TrimSpace(*body.OversightTier) != "" {
		rec.OversightTier = strings.TrimSpace(*body.OversightTier)
	}
	if body.VCSMode != nil && strings.TrimSpace(*body.VCSMode) != "" {
		rec.VCSMode = strings.TrimSpace(*body.VCSMode)
	}
	if body.GitHubRepo != nil {
		rec.GitHubRepo = strings.TrimSpace(*body.GitHubRepo)
	}
	if body.Blueprint != nil {
		rec.Blueprint = strings.TrimSpace(*body.Blueprint)
	}
	if body.DefaultBranch != nil && strings.TrimSpace(*body.DefaultBranch) != "" {
		rec.DefaultBranch = strings.TrimSpace(*body.DefaultBranch)
	}
	if body.DefaultRunner != nil && strings.TrimSpace(*body.DefaultRunner) != "" {
		rec.DefaultRunner = strings.TrimSpace(*body.DefaultRunner)
	}
	if body.DirectionMarkdown != nil {
		rec.DirectionMarkdown = *body.DirectionMarkdown
	}
	if body.DesignStandards != nil {
		rec.DesignStandards = *body.DesignStandards
	}
	if body.GuardrailProfile != nil && strings.TrimSpace(*body.GuardrailProfile) != "" {
		rec.GuardrailProfile = strings.TrimSpace(*body.GuardrailProfile)
	}
	if body.PreferredBackend != nil && strings.TrimSpace(*body.PreferredBackend) != "" {
		rec.PreferredBackend = strings.TrimSpace(*body.PreferredBackend)
	}
	if body.MaxParallelRuns != nil && *body.MaxParallelRuns > 0 {
		rec.MaxParallelRuns = *body.MaxParallelRuns
	}
	if len(body.RolloutStages) > 0 {
		rec.RolloutStages = body.RolloutStages
	}
	if err := s.Store.UpdateRepoProjectMetadata(r.Context(), &rec); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if body.SyncFiles && rec.LocalPath != "" {
		_, _ = s.syncProjectArchToDisk(r.Context(), rec)
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) syncProjectArchToDisk(ctx context.Context, rec store.RegisteredRepo) ([]string, error) {
	if rec.LocalPath == "" {
		return nil, fmt.Errorf("project has no local_path")
	}
	if _, err := os.Stat(rec.LocalPath); err != nil {
		return nil, fmt.Errorf("local checkout %q not found on host", rec.LocalPath)
	}
	_, _ = config.ScaffoldRepo(config.ScaffoldOptions{
		Dir:              rec.LocalPath,
		ServiceName:      filepath.Base(rec.Name),
		BaseBranch:       rec.DefaultBranch,
		DefaultRunner:    rec.DefaultRunner,
		GuardrailProfile: rec.GuardrailProfile,
	})
	adrs, _ := s.Store.ListADRs(ctx, rec.Name)
	var accepted []config.ArchitectureADRDoc
	for _, a := range adrs {
		if a.Status == "accepted" {
			accepted = append(accepted, config.ArchitectureADRDoc{
				Number:           a.Number,
				Title:            a.Title,
				Status:           a.Status,
				ContextMarkdown:  a.ContextMarkdown,
				DecisionMarkdown: a.DecisionMarkdown,
				Guardrails:       a.Guardrails,
				DesignRules:      a.DesignRules,
			})
		}
	}
	return config.SyncArchitectureFiles(rec.LocalPath, config.ArchitectureSyncSpec{
		ProjectName:       rec.DisplayName,
		GitHubRepo:        rec.GitHubRepo,
		BaseBranch:        rec.DefaultBranch,
		Blueprint:         rec.Blueprint,
		GuardrailProfile:  rec.GuardrailProfile,
		PreferredBackend:  rec.PreferredBackend,
		DirectionMarkdown: rec.DirectionMarkdown,
		DesignStandards:   rec.DesignStandards,
		AcceptedADRs:      accepted,
	})
}

func (s *Server) handleSyncProjectArchitecture(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
		return
	}
	updated, err := s.syncProjectArchToDisk(r.Context(), rec)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "project.architecture_synced",
		TargetID: rec.ID,
		Metadata: map[string]any{"files": updated},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"updated": updated,
		"repo":    rec.Name,
	})
}

func (s *Server) handleListProjectADRs(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	repoName := ""
	if id != "all" {
		if rec, err := s.Store.GetRepoByID(r.Context(), id); err == nil {
			repoName = rec.Name
		} else {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
			return
		}
	}
	adrs, err := s.Store.ListADRs(r.Context(), repoName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if adrs == nil {
		adrs = []store.ProjectADR{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"adrs": adrs})
}

func (s *Server) handleCreateProjectADR(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
		return
	}
	var body struct {
		Title            string   `json:"title"`
		Status           string   `json:"status"`
		ContextMarkdown  string   `json:"context_markdown"`
		DecisionMarkdown string   `json:"decision_markdown"`
		Guardrails       []string `json:"guardrails"`
		DesignRules      []string `json:"design_rules"`
		SyncFiles        bool     `json:"sync_files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title is required"})
		return
	}
	status := strings.TrimSpace(body.Status)
	if status == "" {
		status = "proposed"
	}
	adr := &store.ProjectADR{
		RepoID:           rec.ID,
		RepoName:         rec.Name,
		Title:            strings.TrimSpace(body.Title),
		Status:           status,
		ContextMarkdown:  body.ContextMarkdown,
		DecisionMarkdown: body.DecisionMarkdown,
		Guardrails:       body.Guardrails,
		DesignRules:      body.DesignRules,
		AuthorLogin:      p.TailscaleLogin,
	}
	if err := s.Store.CreateADR(r.Context(), adr); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if body.SyncFiles && adr.Status == "accepted" {
		_, _ = s.syncProjectArchToDisk(r.Context(), rec)
	}
	writeJSON(w, http.StatusCreated, adr)
}

func (s *Server) handleUpdateADR(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	adr, err := s.Store.GetADR(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "adr not found"})
		return
	}
	var body struct {
		Title            *string  `json:"title"`
		Status           *string  `json:"status"`
		ContextMarkdown  *string  `json:"context_markdown"`
		DecisionMarkdown *string  `json:"decision_markdown"`
		Guardrails       []string `json:"guardrails"`
		DesignRules      []string `json:"design_rules"`
		SyncFiles        bool     `json:"sync_files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if body.Title != nil && strings.TrimSpace(*body.Title) != "" {
		adr.Title = strings.TrimSpace(*body.Title)
	}
	if body.Status != nil && strings.TrimSpace(*body.Status) != "" {
		adr.Status = strings.TrimSpace(*body.Status)
	}
	if body.ContextMarkdown != nil {
		adr.ContextMarkdown = *body.ContextMarkdown
	}
	if body.DecisionMarkdown != nil {
		adr.DecisionMarkdown = *body.DecisionMarkdown
	}
	if body.Guardrails != nil {
		adr.Guardrails = body.Guardrails
	}
	if body.DesignRules != nil {
		adr.DesignRules = body.DesignRules
	}
	if err := s.Store.UpdateADR(r.Context(), &adr); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var synced []string
	if body.SyncFiles {
		if rec, err := s.Store.GetRepoByName(r.Context(), adr.RepoName); err == nil {
			synced, _ = s.syncProjectArchToDisk(r.Context(), rec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"adr": adr, "synced_files": synced})
}

func (s *Server) handleDeleteADR(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	if err := s.Store.DeleteADR(r.Context(), id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListProjectIssues(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	repoName := ""
	if id != "all" {
		if rec, err := s.Store.GetRepoByID(r.Context(), id); err == nil {
			repoName = rec.Name
		} else {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
			return
		}
	}
	issues, err := s.Store.ListProjectIssues(r.Context(), repoName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if issues == nil {
		issues = []store.ProjectIssue{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"issues": issues})
}

func (s *Server) handleCreateProjectIssue(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
		return
	}
	var body struct {
		GitHubNumber int      `json:"github_number"`
		Title        string   `json:"title"`
		BodyMarkdown string   `json:"body_markdown"`
		Priority     int      `json:"priority"`
		Labels       []string `json:"labels"`
		HTMLURL      string   `json:"html_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title is required"})
		return
	}
	htmlURL := strings.TrimSpace(body.HTMLURL)
	if htmlURL == "" && body.GitHubNumber > 0 && rec.GitHubRepo != "" {
		htmlURL = fmt.Sprintf("https://github.com/%s/issues/%d", rec.GitHubRepo, body.GitHubNumber)
	}
	iss := &store.ProjectIssue{
		RepoID:       rec.ID,
		RepoName:     rec.Name,
		GitHubNumber: body.GitHubNumber,
		Title:        strings.TrimSpace(body.Title),
		BodyMarkdown: body.BodyMarkdown,
		State:        "open",
		Priority:     body.Priority,
		Labels:       body.Labels,
		HTMLURL:      htmlURL,
		Source:       "manual",
	}
	if err := s.Store.UpsertProjectIssue(r.Context(), iss); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, iss)
}

func (s *Server) handleDeleteProjectIssue(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	if err := s.Store.DeleteProjectIssue(r.Context(), id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSyncGitHubIssues(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
		return
	}
	ghRepo := strings.TrimSpace(rec.GitHubRepo)
	if ghRepo == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "project has no github_repo configured"})
		return
	}
	ghBin, err := exec.LookPath("gh")
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "GitHub CLI (gh) not found on host; add key issues manually or install gh"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ghBin, "issue", "list", "--repo", ghRepo, "--state", "open", "--limit", "25", "--json", "number,title,body,state,labels,url")
	out, err := cmd.CombinedOutput()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{
			"error": fmt.Sprintf("gh issue sync failed for %s: %s", ghRepo, strings.TrimSpace(string(out))),
		})
		return
	}
	var ghIssues []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		State  string `json:"state"`
		URL    string `json:"url"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &ghIssues); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to parse gh JSON output"})
		return
	}
	synced := 0
	for _, gi := range ghIssues {
		labels := make([]string, 0, len(gi.Labels))
		prio := 2
		for _, l := range gi.Labels {
			labels = append(labels, l.Name)
			low := strings.ToLower(l.Name)
			if strings.Contains(low, "p0") || strings.Contains(low, "critical") || strings.Contains(low, "security") {
				prio = 0
			} else if strings.Contains(low, "p1") || strings.Contains(low, "bug") || strings.Contains(low, "high") {
				if prio > 1 {
					prio = 1
				}
			}
		}
		iss := &store.ProjectIssue{
			RepoID:       rec.ID,
			RepoName:     rec.Name,
			GitHubNumber: gi.Number,
			Title:        gi.Title,
			BodyMarkdown: gi.Body,
			State:        strings.ToLower(gi.State),
			Priority:     prio,
			Labels:       labels,
			HTMLURL:      gi.URL,
			Source:       "github",
		}
		if err := s.Store.UpsertProjectIssue(r.Context(), iss); err == nil {
			synced++
		}
	}
	issues, _ := s.Store.ListProjectIssues(r.Context(), rec.Name)
	writeJSON(w, http.StatusOK, map[string]any{
		"synced": synced,
		"repo":   ghRepo,
		"issues": issues,
	})
}

func (s *Server) handlePromoteIssueToTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	iss, err := s.Store.GetProjectIssue(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "issue not found"})
		return
	}
	var body struct {
		ScopePaths []string `json:"scope_paths"`
		Labels     []string `json:"labels"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	scopes := body.ScopePaths
	if len(scopes) == 0 {
		// Suggest a sensible isolated scope slug so the promoted task won't collide with other modules.
		slug := strings.ToLower(strings.TrimSpace(iss.Title))
		slug = strings.NewReplacer(" ", "-", "/", "-", ":", "").Replace(slug)
		if len(slug) > 24 {
			slug = slug[:24]
		}
		scopes = []string{fmt.Sprintf("internal/%s/**", strings.Trim(slug, "-"))}
	}
	labels := append([]string{"github"}, iss.Labels...)
	labels = append(labels, body.Labels...)

	spec := strings.TrimSpace(iss.BodyMarkdown)
	if spec == "" {
		spec = fmt.Sprintf("Implement resolution for GitHub issue #%d: %s", iss.GitHubNumber, iss.Title)
	}
	caller := tasks.Caller{UID: p.UID, Login: p.TailscaleLogin, IsHuman: true, IsAdmin: p.Role == "admin"}
	tk, err := s.Tasks.CreateTask(r.Context(), caller, tasks.CreateTaskReq{
		Repo:              iss.RepoName,
		Title:             iss.Title,
		SpecMarkdown:      spec,
		Priority:          iss.Priority,
		Labels:            labels,
		ScopePaths:        scopes,
		GitHubIssueNumber: iss.GitHubNumber,
		GitHubIssueURL:    iss.HTMLURL,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_ = s.Store.LinkIssueToTask(r.Context(), iss.ID, tk.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"task": tk, "issue_id": iss.ID})
}

func (s *Server) handleLaunchParallelWave(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRepoByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "project not found"})
		return
	}
	var body struct {
		TaskIDs        []string `json:"task_ids"`
		MaxTasks       int      `json:"max_tasks"`
		Backend        string   `json:"backend"`         // herdr | tmux
		RunnerStrategy string   `json:"runner_strategy"` // claude-max | gemini-ultra | balanced
		IsolateNetwork bool     `json:"isolate_network"`
		SimulateOnly   bool     `json:"simulate_only"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	maxTasks := body.MaxTasks
	if maxTasks <= 0 {
		maxTasks = rec.MaxParallelRuns
	}
	if maxTasks <= 0 {
		maxTasks = 4
	}
	backend := strings.TrimSpace(body.Backend)
	if backend == "" {
		backend = rec.PreferredBackend
	}
	strategy := strings.TrimSpace(body.RunnerStrategy)
	if strategy == "" {
		strategy = "balanced"
	}

	var wave []tasks.Task
	if len(body.TaskIDs) > 0 {
		for _, tid := range body.TaskIDs {
			tk, err := s.Tasks.GetTask(r.Context(), tid)
			if err != nil {
				continue
			}
			wave = append(wave, tk)
		}
	} else {
		wave, err = s.Tasks.ComputeParallelWave(r.Context(), rec.Name, maxTasks)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	if len(wave) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no conflict-free ready tasks available for parallel wave"})
		return
	}

	brk, err := s.ResolveBroker(p)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}

	launched := make([]store.Run, 0, len(wave))
	type skippedItem struct {
		TaskID string `json:"task_id"`
		Reason string `json:"reason"`
	}
	skipped := []skippedItem{}

	for idx, tk := range wave {
		runner := rec.DefaultRunner
		if tk.PreferredHarness != "" && strategy == "balanced" {
			runner = tk.PreferredHarness
		}
		switch strategy {
		case harness.RunnerClaudeMax, harness.RunnerGeminiUltra, harness.RunnerPi, harness.RunnerCodex, harness.RunnerOpenCode:
			runner = strategy
		case "multi-harness":
			cycle := []string{harness.RunnerClaudeMax, harness.RunnerGeminiUltra, harness.RunnerPi}
			runner = cycle[idx%len(cycle)]
		case "balanced":
			if tk.PreferredHarness == "" {
				if idx%2 == 0 {
					runner = harness.RunnerClaudeMax
				} else {
					runner = harness.RunnerGeminiUltra
				}
			}
		}
		run, err := brk.SpawnRun(r.Context(), broker.SpawnRunReq{
			OwnerUID:       p.UID,
			OwnerLogin:     p.TailscaleLogin,
			TaskID:         tk.ID,
			Repo:           rec.Name,
			RepoPath:       rec.LocalPath,
			BaseBranch:     rec.DefaultBranch,
			Title:          tk.Title,
			Prompt:         tk.SpecMarkdown,
			Runner:         runner,
			Backend:        backend,
			IsolateNetwork: body.IsolateNetwork,
			SimulateOnly:   body.SimulateOnly,
		})
		if err != nil {
			skipped = append(skipped, skippedItem{TaskID: tk.ID, Reason: err.Error()})
			continue
		}
		launched = append(launched, run)
	}

	_ = s.Store.WriteAudit(store.AuditEntry{
		ActorUID: p.UID,
		Actor:    p.TailscaleLogin,
		Action:   "project.wave_launched",
		TargetID: rec.ID,
		Metadata: map[string]any{"repo": rec.Name, "launched": len(launched), "skipped": len(skipped), "backend": backend, "strategy": strategy},
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"launched": launched,
		"skipped":  skipped,
		"backend":  backend,
		"strategy": strategy,
	})
}

func (s *Server) computeHealthSnapshot(ctx context.Context, p auth.Principal, repoName string) map[string]any {
	healthy := 0
	degraded := 0
	var totalLatency int64
	latencySamples := 0
	if s.Services != nil {
		svcs, _ := s.Services.ListServices(ctx, p.UID, p.Role == "admin", false)
		for _, svc := range svcs {
			if repoName != "" && svc.Repo != "" && svc.Repo != repoName {
				continue
			}
			if svc.Status == "healthy" {
				healthy++
			} else if svc.Status == "degraded" {
				degraded++
			}
			if svc.LatencyMS > 0 {
				totalLatency += svc.LatencyMS
				latencySamples++
			}
		}
	}
	avgLatency := int64(0)
	if latencySamples > 0 {
		avgLatency = totalLatency / int64(latencySamples)
	}
	return map[string]any{
		"healthy_services":  healthy,
		"degraded_services": degraded,
		"avg_latency_ms":    avgLatency,
		"captured_at":       store.NowUTC(),
	}
}

func (s *Server) handleListRollouts(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	repoName := r.URL.Query().Get("repo")
	rollouts, err := s.Store.ListRollouts(r.Context(), repoName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if rollouts == nil {
		rollouts = []store.Rollout{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rollouts": rollouts})
}

func (s *Server) handleCreateRollout(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var body struct {
		RepoName      string   `json:"repo_name"`
		Version       string   `json:"version"`
		Stage         string   `json:"stage"`
		CommitSHA     string   `json:"commit_sha"`
		Summary       string   `json:"summary"`
		LinkedTaskIDs []string `json:"linked_task_ids"`
		PRURLs        []string `json:"pr_urls"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json body"})
		return
	}
	if strings.TrimSpace(body.RepoName) == "" || strings.TrimSpace(body.Version) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "repo_name and version are required"})
		return
	}
	stage := strings.TrimSpace(body.Stage)
	if stage == "" {
		stage = "preview"
	}
	rel := &store.Rollout{
		RepoName:       strings.TrimSpace(body.RepoName),
		Version:        strings.TrimSpace(body.Version),
		Stage:          stage,
		Status:         "verifying",
		CommitSHA:      strings.TrimSpace(body.CommitSHA),
		Summary:        strings.TrimSpace(body.Summary),
		LinkedTaskIDs:  body.LinkedTaskIDs,
		PRURLs:         body.PRURLs,
		HealthSnapshot: s.computeHealthSnapshot(r.Context(), p, strings.TrimSpace(body.RepoName)),
		CreatedByLogin: p.TailscaleLogin,
	}
	if err := s.Store.CreateRollout(r.Context(), rel, p.TailscaleLogin, fmt.Sprintf("Started %s rollout in %s", rel.Version, rel.Stage)); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, rel)
}

func (s *Server) handleAdvanceRollout(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	cur, err := s.Store.GetRollout(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "rollout not found"})
		return
	}
	var body struct {
		TargetStage string `json:"target_stage"`
		Note        string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	nextStage := strings.TrimSpace(body.TargetStage)
	nextStatus := "verifying"
	eventType := "promoted"
	if nextStage == "" {
		switch cur.Stage {
		case "preview":
			nextStage = "staging"
		case "staging":
			nextStage = "production"
			nextStatus = "live"
			eventType = "live"
		case "production":
			nextStage = "production"
			nextStatus = "live"
			eventType = "live"
		default:
			nextStage = "staging"
		}
	} else if nextStage == "production" {
		nextStatus = "live"
		eventType = "live"
	}
	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = fmt.Sprintf("Promoted %s to %s (%s)", cur.Version, nextStage, nextStatus)
	}
	updated, err := s.Store.UpdateRolloutStage(
		r.Context(), cur.ID, nextStage, nextStatus, p.TailscaleLogin, note, eventType,
		s.computeHealthSnapshot(r.Context(), p, cur.RepoName),
	)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleRollbackRollout(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	id := r.PathValue("id")
	cur, err := s.Store.GetRollout(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "rollout not found"})
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = fmt.Sprintf("Rolled back %s from %s", cur.Version, cur.Stage)
	}
	updated, err := s.Store.UpdateRolloutStage(
		r.Context(), cur.ID, cur.Stage, "rolled_back", p.TailscaleLogin, note, "rolled_back",
		s.computeHealthSnapshot(r.Context(), p, cur.RepoName),
	)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleRolloutTimeline(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	repoName := r.URL.Query().Get("repo")
	events, err := s.Store.ListRolloutEvents(r.Context(), repoName, 60)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if events == nil {
		events = []store.RolloutEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleListInsights(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	ctx := r.Context()
	repoFilter := strings.TrimSpace(r.URL.Query().Get("repo"))

	repos, _ := s.Store.ListRepos(ctx)
	allTasks, _ := s.Tasks.ListTasks(ctx, "", "", "")
	locks, _ := s.Tasks.ListActiveScopeLocks(ctx, "")
	runs, _ := s.Store.ListAllActiveRuns(ctx)
	approvals, _ := s.Store.ListApprovalsByOwner(ctx, p.UID, true)
	adrs, _ := s.Store.ListADRs(ctx, "")
	issues, _ := s.Store.ListProjectIssues(ctx, "")
	rollouts, _ := s.Store.ListRollouts(ctx, "")
	changes, _ := s.Store.ListChangeUnits(ctx, "", "")
	var svcs []services.ServiceStatus
	if s.Services != nil {
		svcs, _ = s.Services.ListServices(ctx, p.UID, p.Role == "admin", false)
	}

	all := insights.Compute(insights.Snapshot{
		Repos:     repos,
		Tasks:     allTasks,
		Locks:     locks,
		Runs:      runs,
		Approvals: approvals,
		ADRs:      adrs,
		Issues:    issues,
		Rollouts:  rollouts,
		Services:  svcs,
		Changes:   changes,
	})
	if repoFilter != "" {
		filtered := make([]insights.ActionableInsight, 0, len(all))
		for _, item := range all {
			if item.Repo == "" || item.Repo == repoFilter {
				filtered = append(filtered, item)
			}
		}
		all = filtered
	}
	if all == nil {
		all = []insights.ActionableInsight{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"insights": all})
}
