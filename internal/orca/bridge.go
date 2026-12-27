package orca

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
)

// RepoInfo describes a repository registered inside the local Orca runtime.
type RepoInfo struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
}

// WorkspaceInfo describes an Orca-managed worktree/workspace.
type WorkspaceInfo struct {
	ID               string `json:"id"`
	RepoID           string `json:"repo_id"`
	Path             string `json:"path"`
	Branch           string `json:"branch,omitempty"`
	DisplayName      string `json:"display_name"`
	Comment          string `json:"comment,omitempty"`
	LinkedIssue      *int   `json:"linked_issue,omitempty"`
	LinkedPR         *int   `json:"linked_pr,omitempty"`
	ParentWorktreeID string `json:"parent_worktree_id,omitempty"`
	IsMainWorktree   bool   `json:"is_main_worktree"`
	IsArchived       bool   `json:"is_archived"`
	WorkspaceStatus  string `json:"workspace_status,omitempty"`
}

// InstalledAgent describes an agent CLI Orca can launch on this host.
type InstalledAgent struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

// RuntimeStatus summarizes live Orca Desktop + CLI + workspace readiness.
type RuntimeStatus struct {
	Installed        bool             `json:"installed"`
	BinaryPath       string           `json:"binary_path,omitempty"`
	AppRunning       bool             `json:"app_running"`
	RuntimeReady     bool             `json:"runtime_ready"`
	GraphReady       bool             `json:"graph_ready"`
	RuntimeID        string           `json:"runtime_id,omitempty"`
	Repos            []RepoInfo       `json:"repos"`
	Workspaces       []WorkspaceInfo  `json:"workspaces"`
	InstalledAgents  []InstalledAgent `json:"installed_agents"`
	Detail           string           `json:"detail,omitempty"`
	CheckedAt        string           `json:"checked_at"`
}

// HandoffRequest carries full product + ticket/PR/audit/proposal context so Orca either continues
// an existing agent thread or spins up the repo + product workspace + git worktree + chat session cleanly.
type HandoffRequest struct {
	Kind                  string   `json:"kind"` // pr | issue | app | task | audit_finding | proposal
	RepoName              string   `json:"repo_name"`
	RepoLocalPath         string   `json:"repo_local_path"`
	DefaultBranch         string   `json:"default_branch,omitempty"`
	PortfolioGoal         string   `json:"portfolio_goal,omitempty"`
	AppName               string   `json:"app_name,omitempty"`
	AppDisplayName        string   `json:"app_display_name,omitempty"`
	AppMission            string   `json:"app_mission,omitempty"`
	ProductDir            string   `json:"product_dir,omitempty"` // e.g. "apps/constellation" or "."
	ManifestPath          string   `json:"manifest_path,omitempty"`
	Title                 string   `json:"title"`
	GitHubURL             string   `json:"github_url,omitempty"`
	PRNumber              int      `json:"pr_number,omitempty"`
	IssueNumber           int      `json:"issue_number,omitempty"`
	TaskID                string   `json:"task_id,omitempty"`
	Branch                string   `json:"branch,omitempty"`
	Body                  string   `json:"body,omitempty"`
	ThreadComments        []string `json:"thread_comments,omitempty"`
	ReviewSummary         string   `json:"review_summary,omitempty"`
	ReviewFindings        []string `json:"review_findings,omitempty"`
	ObjectiveContext      string   `json:"objective_context,omitempty"`
	HealthScoreSummary    string   `json:"health_score_summary,omitempty"`
	AuditRecommendations  []string `json:"audit_recommendations,omitempty"`
	UsageEvolutionSummary string   `json:"usage_evolution_summary,omitempty"`
	UsagePatterns         []string `json:"usage_patterns,omitempty"`
	OpenProductWork       []string `json:"open_product_work,omitempty"`
	FocusPillar           string   `json:"focus_pillar,omitempty"`
	ScopePaths            []string `json:"scope_paths,omitempty"`
	PreferredRunner       string   `json:"preferred_runner,omitempty"`
}

// HandoffResult reports the exact Orca workspace and agent session activated or created.
type HandoffResult struct {
	OK               bool     `json:"ok"`
	Action           string   `json:"action"` // continued_thread | launched_agent_in_workspace | created_workspace | activated_workspace | fallback_deeplink
	WorkspaceID      string   `json:"workspace_id,omitempty"`
	WorkspaceName    string   `json:"workspace_name,omitempty"`
	WorkspacePath    string   `json:"workspace_path,omitempty"`
	AppWorkspaceID   string   `json:"app_workspace_id,omitempty"`
	AppWorkspaceName string   `json:"app_workspace_name,omitempty"`
	ProductName      string   `json:"product_name,omitempty"`
	ProductDir       string   `json:"product_dir,omitempty"`
	ContextSections  []string `json:"context_sections,omitempty"`
	RepoID           string   `json:"repo_id,omitempty"`
	SessionID        string   `json:"session_id,omitempty"`
	AgentID          string   `json:"agent_id,omitempty"`
	FallbackDeepLink string   `json:"fallback_deeplink"`
	Message          string   `json:"message"`
}

// SyncTarget represents one registered repository and its per-app workspaces to ensure inside Orca.
type SyncTarget struct {
	RepoName      string
	RepoLocalPath string
	DefaultBranch string
	Apps          []AppWorkspaceSpec
}

// AppWorkspaceSpec defines one app's dedicated Orca workspace inside a repository.
type AppWorkspaceSpec struct {
	AppName      string
	DisplayName  string
	Mission      string
	ManifestPath string
}

// SyncResult summarizes repositories and per-app workspaces synchronized into Orca.
type SyncResult struct {
	OK                 bool     `json:"ok"`
	ReposEnsured       []string `json:"repos_ensured"`
	WorkspacesEnsured  []string `json:"workspaces_ensured"`
	Errors             []string `json:"errors"`
}

// ExecFn executes `orca <args...>` and returns combined stdout bytes.
type ExecFn func(ctx context.Context, args ...string) ([]byte, error)

// Bridge drives the local Orca CLI runtime cleanly with bounded timeouts and status caching.
type Bridge struct {
	RunExec ExecFn

	statusMu     sync.Mutex
	statusCached RuntimeStatus
	statusAt     time.Time
}

const statusCacheTTL = 20 * time.Second

// NewBridge creates a Bridge backed by the local `orca` CLI binary.
func NewBridge() *Bridge {
	return &Bridge{}
}

func (b *Bridge) bin() string {
	return harness.ResolveBinary("orca", "")
}

// IsInstalled reports whether `/Applications/Orca.app` or the `orca` CLI exists on this host.
func (b *Bridge) IsInstalled() (bool, string) {
	if bin := b.bin(); bin != "" {
		return true, bin
	}
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/Applications/Orca.app"); err == nil {
			return true, "/Applications/Orca.app"
		}
	}
	return false, ""
}

func (b *Bridge) run(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	if b.RunExec != nil {
		return b.RunExec(ctx, args...)
	}
	bin := b.bin()
	if bin == "" {
		return nil, fmt.Errorf("orca CLI not found (install via `brew install --cask stablyai/orca/orca`)")
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	tCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(tCtx, bin, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		return stdout.Bytes(), fmt.Errorf("orca %s: %w (%s)", strings.Join(args[:minInt(len(args), 2)], " "), err, errMsg)
	}
	return stdout.Bytes(), nil
}

// InvalidateCache clears the cached RuntimeStatus snapshot.
func (b *Bridge) InvalidateCache() {
	b.statusMu.Lock()
	b.statusAt = time.Time{}
	b.statusMu.Unlock()
}

// Status returns cached (20s TTL) Orca runtime, registered repos, workspaces, and installed agents.
func (b *Bridge) Status(ctx context.Context, forceFresh bool) RuntimeStatus {
	b.statusMu.Lock()
	if !forceFresh && !b.statusAt.IsZero() && time.Since(b.statusAt) < statusCacheTTL {
		cp := b.statusCached
		b.statusMu.Unlock()
		return cp
	}
	b.statusMu.Unlock()

	now := time.Now().UTC().Format(time.RFC3339)
	installed, binPath := b.IsInstalled()
	st := RuntimeStatus{
		Installed:       installed || b.RunExec != nil,
		BinaryPath:      binPath,
		Repos:           []RepoInfo{},
		Workspaces:      []WorkspaceInfo{},
		InstalledAgents: []InstalledAgent{},
		CheckedAt:       now,
	}
	if !st.Installed {
		st.Detail = "Orca not installed (`brew install --cask stablyai/orca/orca`)"
		return st
	}

	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()

	raw, err := b.run(probeCtx, 4*time.Second, "status")
	if err == nil {
		parseStatusText(string(raw), &st)
	} else {
		st.Detail = err.Error()
	}

	if st.RuntimeReady || b.RunExec != nil {
		var wg sync.WaitGroup
		var repos []RepoInfo
		var workspaces []WorkspaceInfo
		var agents []InstalledAgent
		wg.Add(3)
		go func() {
			defer wg.Done()
			repos, _ = b.ListRepos(probeCtx)
		}()
		go func() {
			defer wg.Done()
			workspaces, _ = b.ListWorkspaces(probeCtx, "")
		}()
		go func() {
			defer wg.Done()
			agents, _ = b.ListInstalledAgents(probeCtx)
		}()
		wg.Wait()
		if repos != nil {
			st.Repos = repos
		}
		if workspaces != nil {
			st.Workspaces = workspaces
		}
		if agents != nil {
			st.InstalledAgents = agents
		}
	}

	if probeCtx.Err() == nil {
		b.statusMu.Lock()
		b.statusCached = st
		b.statusAt = time.Now()
		b.statusMu.Unlock()
	}
	return st
}

func parseStatusText(text string, st *RuntimeStatus) {
	for _, line := range strings.Split(text, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.TrimSpace(parts[1])
		switch k {
		case "appRunning":
			st.AppRunning = v == "true"
		case "runtimeState":
			st.RuntimeReady = v == "ready"
		case "runtimeReachable":
			if v == "true" && !st.RuntimeReady {
				st.RuntimeReady = true
			}
		case "graphState":
			st.GraphReady = v == "ready"
		case "runtimeId":
			if v != "none" {
				st.RuntimeID = v
			}
		}
	}
}

// EnsureRunning launches Orca Desktop if installed and not yet reachable.
func (b *Bridge) EnsureRunning(ctx context.Context) error {
	st := b.Status(ctx, true)
	if st.RuntimeReady && st.GraphReady {
		return nil
	}
	if _, err := b.run(ctx, 20*time.Second, "open"); err != nil {
		return err
	}
	b.InvalidateCache()
	return nil
}

// ListRepos returns all repositories registered in Orca.
func (b *Bridge) ListRepos(ctx context.Context) ([]RepoInfo, error) {
	raw, err := b.run(ctx, 8*time.Second, "repo", "list", "--json")
	if err != nil {
		return nil, err
	}
	var env struct {
		OK     bool `json:"ok"`
		Result struct {
			Repos []struct {
				ID          string `json:"id"`
				Path        string `json:"path"`
				DisplayName string `json:"displayName"`
				Kind        string `json:"kind"`
			} `json:"repos"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	out := make([]RepoInfo, 0, len(env.Result.Repos))
	for _, r := range env.Result.Repos {
		out = append(out, RepoInfo{
			ID:          r.ID,
			Path:        r.Path,
			DisplayName: r.DisplayName,
			Kind:        r.Kind,
		})
	}
	return out, nil
}

// ListWorkspaces returns non-archived Orca worktrees (optionally filtered by repo local path).
func (b *Bridge) ListWorkspaces(ctx context.Context, repoSelector string) ([]WorkspaceInfo, error) {
	args := []string{"worktree", "list", "--limit", "100", "--json"}
	if strings.TrimSpace(repoSelector) != "" {
		args = []string{"worktree", "list", "--repo", repoSelector, "--limit", "100", "--json"}
	}
	raw, err := b.run(ctx, 8*time.Second, args...)
	if err != nil {
		return nil, err
	}
	var env struct {
		OK     bool `json:"ok"`
		Result struct {
			Worktrees []struct {
				ID               string `json:"id"`
				RepoID           string `json:"repoId"`
				Path             string `json:"path"`
				Branch           string `json:"branch"`
				DisplayName      string `json:"displayName"`
				Comment          string `json:"comment"`
				LinkedIssue      *int   `json:"linkedIssue"`
				LinkedPR         *int   `json:"linkedPR"`
				ParentWorktreeID string `json:"parentWorktreeId"`
				IsMainWorktree   bool   `json:"isMainWorktree"`
				IsArchived       bool   `json:"isArchived"`
				WorkspaceStatus  string `json:"workspaceStatus"`
			} `json:"worktrees"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	out := make([]WorkspaceInfo, 0, len(env.Result.Worktrees))
	for _, w := range env.Result.Worktrees {
		if w.IsArchived {
			continue
		}
		out = append(out, WorkspaceInfo{
			ID:               w.ID,
			RepoID:           w.RepoID,
			Path:             w.Path,
			Branch:           w.Branch,
			DisplayName:      w.DisplayName,
			Comment:          w.Comment,
			LinkedIssue:      w.LinkedIssue,
			LinkedPR:         w.LinkedPR,
			ParentWorktreeID: w.ParentWorktreeID,
			IsMainWorktree:   w.IsMainWorktree,
			IsArchived:       w.IsArchived,
			WorkspaceStatus:  w.WorkspaceStatus,
		})
	}
	return out, nil
}

// ListInstalledAgents returns the agent IDs Orca can launch (`claude`, `antigravity`, `opencode`, etc.).
func (b *Bridge) ListInstalledAgents(ctx context.Context) ([]InstalledAgent, error) {
	raw, err := b.run(ctx, 6*time.Second, "agent", "installed", "--json")
	if err != nil {
		return nil, err
	}
	var env struct {
		OK     bool `json:"ok"`
		Result struct {
			Agents []InstalledAgent `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	return env.Result.Agents, nil
}

// EnsureRepo registers a local Git repository in Orca if not already registered and returns its Orca repo ID.
func (b *Bridge) EnsureRepo(ctx context.Context, localPath, defaultBranch string) (string, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(localPath))
	if cleanPath == "" || cleanPath == "." {
		return "", fmt.Errorf("repo local path is empty")
	}
	baseRef := strings.TrimSpace(defaultBranch)
	if baseRef == "" {
		baseRef = "main"
	}
	repos, err := b.ListRepos(ctx)
	if err == nil {
		for _, r := range repos {
			if filepath.Clean(r.Path) == cleanPath {
				return r.ID, nil
			}
		}
	}
	raw, err := b.run(ctx, 12*time.Second, "repo", "add", "--path", cleanPath, "--kind", "git", "--json")
	if err != nil {
		// Re-check list in case of concurrent registration.
		if repos2, lErr := b.ListRepos(ctx); lErr == nil {
			for _, r := range repos2 {
				if filepath.Clean(r.Path) == cleanPath {
					return r.ID, nil
				}
			}
		}
		return "", err
	}
	b.InvalidateCache()
	var repoID string
	var env struct {
		Result struct {
			Repo struct {
				ID string `json:"id"`
			} `json:"repo"`
			ID string `json:"id"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &env) == nil {
		if env.Result.Repo.ID != "" {
			repoID = env.Result.Repo.ID
		} else if env.Result.ID != "" {
			repoID = env.Result.ID
		}
	}
	if repoID == "" {
		if repos2, lErr := b.ListRepos(ctx); lErr == nil {
			for _, r := range repos2 {
				if filepath.Clean(r.Path) == cleanPath {
					repoID = r.ID
					break
				}
			}
		}
	}
	if repoID == "" {
		return "", fmt.Errorf("registered repo %s in Orca but could not resolve repo ID", cleanPath)
	}
	_, _ = b.run(ctx, 8*time.Second, "repo", "set-base-ref", "--repo", "id:"+repoID, "--base-ref", baseRef, "--json")
	return repoID, nil
}

// EnsureAppWorkspace ensures a dedicated durable Orca workspace exists for an app (`apps/<app>` or root product).
func (b *Bridge) EnsureAppWorkspace(ctx context.Context, repoID, repoLocalPath, defaultBranch string, app AppWorkspaceSpec) (WorkspaceInfo, bool, error) {
	appSlug := SanitizeSlug("app-" + app.AppName)
	displayLabel := strings.TrimSpace(app.DisplayName)
	if displayLabel == "" {
		displayLabel = app.AppName
	}
	isMonorepoApp := strings.HasPrefix(strings.TrimSpace(app.ManifestPath), "apps/")
	fullDisplay := displayLabel
	if isMonorepoApp {
		fullDisplay = fmt.Sprintf("%s · apps/%s", displayLabel, app.AppName)
	}

	workspaces, err := b.ListWorkspaces(ctx, "id:"+repoID)
	if err == nil {
		for _, ws := range workspaces {
			if matchesAppWorkspace(ws, appSlug, app.AppName, fullDisplay) {
				return ws, false, nil
			}
		}
	}

	baseBranch := strings.TrimSpace(defaultBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	dirLabel := "apps/" + app.AppName
	if !isMonorepoApp {
		dirLabel = app.AppName
	}
	comment := fmt.Sprintf("Product workspace for %s (%s)", dirLabel, strings.TrimSpace(app.Mission))
	if len(comment) > 280 {
		comment = comment[:280] + "..."
	}
	args := []string{
		"worktree", "create",
		"--repo", "id:" + repoID,
		"--name", appSlug,
		"--base-branch", baseBranch,
		"--no-parent",
		"--setup", "run",
		"--comment", comment,
		"--json",
	}
	raw, err := b.run(ctx, 30*time.Second, args...)
	if err != nil {
		return WorkspaceInfo{}, false, err
	}
	b.InvalidateCache()
	created := parseCreatedWorktree(raw, repoID, fullDisplay)
	if created.ID != "" {
		_, _ = b.run(ctx, 8*time.Second, "worktree", "set", "--worktree", "id:"+created.ID, "--display-name", fullDisplay, "--comment", comment, "--json")
		created.DisplayName = fullDisplay
	}
	return created, true, nil
}

// SyncAll registers every real repository and ensures every discovered app has its own Orca workspace.
func (b *Bridge) SyncAll(ctx context.Context, targets []SyncTarget) SyncResult {
	res := SyncResult{
		OK:                true,
		ReposEnsured:      []string{},
		WorkspacesEnsured: []string{},
		Errors:            []string{},
	}
	if err := b.EnsureRunning(ctx); err != nil {
		res.OK = false
		res.Errors = append(res.Errors, "orca runtime unavailable: "+err.Error())
		return res
	}
	for _, tgt := range targets {
		if strings.TrimSpace(tgt.RepoLocalPath) == "" {
			continue
		}
		if _, err := os.Stat(tgt.RepoLocalPath); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: local path missing (%s)", tgt.RepoName, tgt.RepoLocalPath))
			continue
		}
		repoID, err := b.EnsureRepo(ctx, tgt.RepoLocalPath, tgt.DefaultBranch)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", tgt.RepoName, err))
			continue
		}
		res.ReposEnsured = append(res.ReposEnsured, tgt.RepoName)
		for _, app := range tgt.Apps {
			ws, _, err := b.EnsureAppWorkspace(ctx, repoID, tgt.RepoLocalPath, tgt.DefaultBranch, app)
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s/apps/%s: %v", tgt.RepoName, app.AppName, err))
				continue
			}
			label := ws.DisplayName
			if label == "" {
				label = app.AppName
			}
			res.WorkspacesEnsured = append(res.WorkspacesEnsured, fmt.Sprintf("%s · %s", tgt.RepoName, label))
		}
	}
	b.InvalidateCache()
	return res
}

// Handoff opens or continues a product/ticket/PR/audit thread inside Orca with full product context,
// per-app workspace lineage, GitHub references, editor tabs, and agent chat context.
func (b *Bridge) Handoff(ctx context.Context, req HandoffRequest) (HandoffResult, error) {
	fallback := BuildFallbackDeepLink(req)
	res := HandoffResult{
		FallbackDeepLink: fallback,
		ProductName:      nonEmptyStr(req.AppDisplayName, req.AppName),
		ProductDir:       req.ProductDir,
		ContextSections:  collectContextSections(req),
	}

	if err := b.EnsureRunning(ctx); err != nil {
		res.Action = "fallback_deeplink"
		res.Message = "Orca runtime unavailable locally; use deep link fallback: " + err.Error()
		return res, err
	}
	if strings.TrimSpace(req.RepoLocalPath) == "" {
		res.Action = "fallback_deeplink"
		res.Message = fmt.Sprintf("Repo %s has no local checkout path configured yet.", req.RepoName)
		return res, fmt.Errorf("%s", res.Message)
	}

	repoID, err := b.EnsureRepo(ctx, req.RepoLocalPath, req.DefaultBranch)
	if err != nil {
		res.Action = "fallback_deeplink"
		res.Message = "Failed to register repo in Orca: " + err.Error()
		return res, err
	}
	res.RepoID = repoID

	agentID := b.resolveAgentID(ctx, req.PreferredRunner)
	res.AgentID = agentID

	// 1. Ensure the App's own dedicated workspace exists when this work belongs to an app (`apps/<app>`).
	var appWorkspace *WorkspaceInfo
	if strings.TrimSpace(req.AppName) != "" {
		ws, _, appErr := b.EnsureAppWorkspace(ctx, repoID, req.RepoLocalPath, req.DefaultBranch, AppWorkspaceSpec{
			AppName:      req.AppName,
			DisplayName:  req.AppDisplayName,
			Mission:      req.AppMission,
			ManifestPath: req.ManifestPath,
		})
		if appErr == nil && ws.ID != "" {
			appWorkspace = &ws
			res.AppWorkspaceID = ws.ID
			res.AppWorkspaceName = ws.DisplayName
		}
	}

	// 2. Build full structured thread brief (objective + ticket/PR thread + GitHub comments + adversarial findings).
	fullPrompt := BuildContextPrompt(req, false)
	continuationPrompt := BuildContextPrompt(req, true)

	// 3. Look for an existing workspace to continue the thread instead of duplicating worktrees.
	existing := b.findExistingWorkspace(ctx, repoID, req, appWorkspace)

	if existing != nil && existing.ID != "" {
		sel := "id:" + existing.ID
		res.WorkspaceID = existing.ID
		res.WorkspaceName = existing.DisplayName
		res.WorkspacePath = existing.Path

		// Ensure GitHub reference & metadata are linked onto the workspace.
		if req.GitHubURL != "" {
			_, _ = b.run(ctx, 8*time.Second, "reference", "add", req.GitHubURL, "--worktree", sel, "--json")
		}
		setArgs := []string{"worktree", "set", "--worktree", sel}
		if req.PRNumber > 0 {
			setArgs = append(setArgs, "--pr", strconv.Itoa(req.PRNumber))
		}
		if req.IssueNumber > 0 {
			setArgs = append(setArgs, "--issue", strconv.Itoa(req.IssueNumber))
		}
		if len(setArgs) > 4 {
			setArgs = append(setArgs, "--json")
			_, _ = b.run(ctx, 8*time.Second, setArgs...)
		}

		// Bring Orca Desktop & Mobile directly to this workspace.
		_, _ = b.run(ctx, 8*time.Second, "worktree", "activate", "--worktree", sel, "--json")

		// Check for an existing agent thread in this workspace to continue it!
		if sessID := b.findExistingChatSession(ctx, sel); sessID != "" {
			res.SessionID = sessID
			if _, sendErr := b.run(ctx, 15*time.Second, "agent", "send", sessID, continuationPrompt, "--json"); sendErr == nil {
				res.OK = true
				res.Action = "continued_thread"
				res.Message = fmt.Sprintf("Continued existing Orca thread in workspace %q (%s).", nonEmptyStr(existing.DisplayName, existing.Branch, existing.ID), agentID)
			} else {
				res.OK = true
				res.Action = "activated_workspace"
				res.Message = fmt.Sprintf("Activated Orca workspace %q (could not append to session %s: %v).", nonEmptyStr(existing.DisplayName, existing.ID), sessID, sendErr)
			}
		} else {
			// Workspace exists (e.g., freshly synced App Workspace), launch a chat agent seeded with full context!
			launchArgs := []string{
				"agent", "launch",
				"--agent", agentID,
				"--worktree", sel,
				"--surface", "chat",
				"--prompt", fullPrompt,
				"--focus",
				"--json",
			}
			if out, lErr := b.run(ctx, 20*time.Second, launchArgs...); lErr == nil {
				res.SessionID = parseSessionID(out)
				res.OK = true
				res.Action = "launched_agent_in_workspace"
				res.Message = fmt.Sprintf("Opened Orca workspace %q and started %s thread with full context.", nonEmptyStr(existing.DisplayName, existing.ID), agentID)
			} else {
				res.OK = true
				res.Action = "activated_workspace"
				res.Message = fmt.Sprintf("Activated Orca workspace %q (%v).", nonEmptyStr(existing.DisplayName, existing.ID), lErr)
			}
		}

		if req.Kind == "pr" {
			_, _ = b.run(ctx, 8*time.Second, "file", "open-changed", "--mode", "diff", "--worktree", sel, "--json")
		} else {
			b.openProductFiles(ctx, sel, req)
		}
		if res.ProductName != "" {
			res.Message = fmt.Sprintf("%s [Product context: %s%s]", strings.TrimSuffix(res.Message, "."), res.ProductName, formatDirTag(res.ProductDir))
		}
		b.InvalidateCache()
		return res, nil
	}

	// 4. No existing workspace found -> spin up a new Orca worktree nested under the App Workspace (if any)
	// with setup hooks, GitHub reference, and an active chat agent pre-seeded with the full product + ticket/PR thread!
	wsSlug := workspaceSlugForRequest(req)
	displayTitle := workspaceDisplayForRequest(req)

	baseBranch := strings.TrimSpace(req.DefaultBranch)
	if baseBranch == "" {
		baseBranch = "main"
	}
	createArgs := []string{
		"worktree", "create",
		"--repo", "id:" + repoID,
		"--name", wsSlug,
		"--base-branch", baseBranch,
		"--agent", agentID,
		"--surface", "chat",
		"--prompt", fullPrompt,
		"--setup", "run",
		"--activate",
		"--json",
	}
	if appWorkspace != nil && appWorkspace.ID != "" && req.Kind != "app" {
		createArgs = append(createArgs, "--parent-worktree", "id:"+appWorkspace.ID)
	} else {
		createArgs = append(createArgs, "--no-parent")
	}
	if strings.TrimSpace(req.Branch) != "" {
		createArgs = append(createArgs, "--branch", strings.TrimSpace(req.Branch))
	}
	// Orca forbids combining `--reference` with legacy `--pr`/`--issue` link flags on `worktree create`.
	if strings.TrimSpace(req.GitHubURL) != "" {
		createArgs = append(createArgs, "--reference", strings.TrimSpace(req.GitHubURL))
	} else {
		if req.PRNumber > 0 {
			createArgs = append(createArgs, "--pr", strconv.Itoa(req.PRNumber))
		}
		if req.IssueNumber > 0 {
			createArgs = append(createArgs, "--issue", strconv.Itoa(req.IssueNumber))
		}
	}
	if comment := buildWorkspaceComment(req); comment != "" {
		createArgs = append(createArgs, "--comment", comment)
	}

	raw, err := b.run(ctx, 40*time.Second, createArgs...)
	if err != nil {
		res.Action = "fallback_deeplink"
		res.Message = "Orca worktree creation failed: " + err.Error()
		return res, err
	}
	b.InvalidateCache()

	created := parseCreatedWorktree(raw, repoID, displayTitle)
	res.OK = true
	res.Action = "created_workspace"
	res.WorkspaceID = created.ID
	res.WorkspaceName = displayTitle
	res.WorkspacePath = created.Path
	res.SessionID = parseSessionID(raw)

	if created.ID != "" {
		sel := "id:" + created.ID
		_, _ = b.run(ctx, 8*time.Second, "worktree", "set", "--worktree", sel, "--display-name", displayTitle, "--json")
		if req.Kind == "pr" {
			_, _ = b.run(ctx, 8*time.Second, "file", "open-changed", "--mode", "diff", "--worktree", sel, "--json")
		} else {
			b.openProductFiles(ctx, sel, req)
		}
	}

	parentNote := ""
	if appWorkspace != nil && appWorkspace.DisplayName != "" && req.Kind != "app" {
		parentNote = fmt.Sprintf(" under %s", appWorkspace.DisplayName)
	}
	productSuffix := ""
	if res.ProductName != "" {
		productSuffix = fmt.Sprintf(" [Product context: %s%s]", res.ProductName, formatDirTag(res.ProductDir))
	}
	res.Message = fmt.Sprintf("Created Orca workspace %q%s with %s thread.%s", displayTitle, parentNote, agentID, productSuffix)
	return res, nil
}

func (b *Bridge) openProductFiles(ctx context.Context, worktreeSel string, req HandoffRequest) {
	if strings.TrimSpace(req.ManifestPath) != "" {
		_, _ = b.run(ctx, 6*time.Second, "file", "open", req.ManifestPath, "--worktree", worktreeSel, "--json")
	}
}

func formatDirTag(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == "." {
		return ""
	}
	return " · " + dir
}

func collectContextSections(req HandoffRequest) []string {
	var out []string
	if strings.TrimSpace(req.ObjectiveContext) != "" {
		out = append(out, "objective")
	}
	if strings.TrimSpace(req.UsageEvolutionSummary) != "" || len(req.UsagePatterns) > 0 {
		out = append(out, "usage_evolution")
	}
	if strings.TrimSpace(req.HealthScoreSummary) != "" || len(req.AuditRecommendations) > 0 {
		out = append(out, "health_audit")
	}
	if len(req.OpenProductWork) > 0 {
		out = append(out, "open_work")
	}
	if strings.TrimSpace(req.ReviewSummary) != "" || len(req.ReviewFindings) > 0 {
		out = append(out, "pr_review")
	}
	return out
}

func (b *Bridge) findExistingWorkspace(ctx context.Context, repoID string, req HandoffRequest, appWorkspace *WorkspaceInfo) *WorkspaceInfo {
	// If handing off an App Workspace, Audit Finding, or Proposal scoped to a product (without its own branch/PR/issue),
	// reuse the product's dedicated durable App Workspace directly so work stays consolidated in product context!
	if (req.Kind == "app" || req.Kind == "audit_finding" || req.Kind == "proposal") &&
		req.PRNumber == 0 && req.IssueNumber == 0 && appWorkspace != nil && appWorkspace.ID != "" {
		return appWorkspace
	}

	// 1. Exact GitHub reference lookup in Orca (`orca reference find <url> --json`).
	if strings.TrimSpace(req.GitHubURL) != "" {
		if raw, err := b.run(ctx, 6*time.Second, "reference", "find", strings.TrimSpace(req.GitHubURL), "--repo", "id:"+repoID, "--json"); err == nil {
			if ws := parseReferenceMatch(raw); ws != nil && ws.ID != "" && !ws.IsArchived {
				return ws
			}
		}
	}

	// 2. Match by linked PR/Issue number, branch, or canonical slug across repo workspaces.
	workspaces, err := b.ListWorkspaces(ctx, "id:"+repoID)
	if err != nil {
		return nil
	}
	slug := strings.ToLower(workspaceSlugForRequest(req))
	for i := range workspaces {
		ws := workspaces[i]
		if ws.IsMainWorktree {
			continue
		}
		if req.PRNumber > 0 && ws.LinkedPR != nil && *ws.LinkedPR == req.PRNumber {
			return &ws
		}
		if req.IssueNumber > 0 && ws.LinkedIssue != nil && *ws.LinkedIssue == req.IssueNumber {
			return &ws
		}
		if req.Branch != "" && strings.EqualFold(ws.Branch, req.Branch) {
			return &ws
		}
		if strings.EqualFold(filepath.Base(ws.Path), slug) || strings.Contains(strings.ToLower(ws.DisplayName), slug) {
			return &ws
		}
	}
	return nil
}

func (b *Bridge) findExistingChatSession(ctx context.Context, worktreeSelector string) string {
	raw, err := b.run(ctx, 6*time.Second, "agent", "list", "--worktree", worktreeSelector, "--json")
	if err != nil {
		return ""
	}
	var env struct {
		Result struct {
			Agents []struct {
				ID            string `json:"id"`
				SessionID     string `json:"sessionId"`
				OrcaSessionID string `json:"orcaSessionId"`
				Surface       string `json:"surface"`
				State         string `json:"state"`
			} `json:"agents"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return ""
	}
	for _, a := range env.Result.Agents {
		sid := nonEmptyStr(a.OrcaSessionID, a.SessionID, a.ID)
		if sid == "" {
			continue
		}
		if strings.EqualFold(a.Surface, "chat") || strings.HasPrefix(sid, "orca_session_id:") {
			return sid
		}
	}
	return ""
}

func (b *Bridge) resolveAgentID(ctx context.Context, preferredRunner string) string {
	installed, _ := b.ListInstalledAgents(ctx)
	has := func(id string) bool {
		for _, a := range installed {
			if a.ID == id {
				return true
			}
		}
		return false
	}

	want := ""
	switch strings.ToLower(strings.TrimSpace(preferredRunner)) {
	case "claude", "claude-max":
		want = "claude"
	case "antigravity", "agy", "gemini-ultra":
		want = "antigravity"
	case "opencode":
		want = "opencode"
	case "codex":
		want = "codex"
	}
	if want != "" && (len(installed) == 0 || has(want)) {
		return want
	}
	for _, cand := range []string{"claude", "antigravity", "opencode", "codex"} {
		if has(cand) {
			return cand
		}
	}
	for _, a := range installed {
		if a.Default && a.ID != "" {
			return a.ID
		}
	}
	if len(installed) > 0 && installed[0].ID != "" {
		return installed[0].ID
	}
	return "claude"
}

// BuildContextPrompt constructs a crisp, high-signal product-grounded continuation or initial prompt for Orca chat agents.
func BuildContextPrompt(req HandoffRequest, isContinuation bool) string {
	var b strings.Builder
	productLabel := nonEmptyStr(req.AppDisplayName, req.AppName)
	if isContinuation {
		if productLabel != "" {
			fmt.Fprintf(&b, "## darkfactory Product Context Continuation — %s\n", productLabel)
		} else {
			b.WriteString("## darkfactory Thread Continuation\n")
		}
	} else {
		if productLabel != "" {
			fmt.Fprintf(&b, "## darkfactory Product Workspace Handoff — %s\n", productLabel)
		} else {
			b.WriteString("## darkfactory Workspace Handoff\n")
		}
	}
	fmt.Fprintf(&b, "- **Repository:** `%s`\n", req.RepoName)
	if productLabel != "" {
		dirHint := nonEmptyStr(req.ProductDir, "apps/"+req.AppName)
		if req.ManifestPath != "" && !strings.HasPrefix(req.ManifestPath, "apps/") && req.ProductDir == "." {
			dirHint = "."
		}
		fmt.Fprintf(&b, "- **Product:** **%s** (`%s` · manifest: `%s`)\n", productLabel, dirHint, nonEmptyStr(req.ManifestPath, "objective.yaml"))
	}
	if strings.TrimSpace(req.PortfolioGoal) != "" {
		fmt.Fprintf(&b, "- **Studio Portfolio Goal:** %s\n", strings.TrimSpace(req.PortfolioGoal))
	}
	switch req.Kind {
	case "pr":
		fmt.Fprintf(&b, "- **Pull Request:** #%d — %s\n", req.PRNumber, req.Title)
		if req.Branch != "" {
			fmt.Fprintf(&b, "- **Branch:** `%s`\n", req.Branch)
		}
	case "issue":
		fmt.Fprintf(&b, "- **GitHub Ticket:** #%d — %s\n", req.IssueNumber, req.Title)
	case "audit_finding":
		fmt.Fprintf(&b, "- **Audit Recommendation Focus:** %s\n", req.Title)
	case "proposal":
		fmt.Fprintf(&b, "- **Objective Task Breakdown Focus:** %s\n", req.Title)
	case "app":
		fmt.Fprintf(&b, "- **Product Studio Focus:** %s\n", nonEmptyStr(productLabel, req.Title))
	default:
		fmt.Fprintf(&b, "- **Task:** %s\n", req.Title)
	}
	if strings.TrimSpace(req.FocusPillar) != "" {
		fmt.Fprintf(&b, "- **Active Focus Pillar:** `%s`\n", strings.TrimSpace(req.FocusPillar))
	}
	if req.GitHubURL != "" {
		fmt.Fprintf(&b, "- **GitHub Link:** %s\n", req.GitHubURL)
	}
	if len(req.ScopePaths) > 0 {
		fmt.Fprintf(&b, "- **Scope Paths (stay strictly inside):** `%s`\n", strings.Join(req.ScopePaths, "`, `"))
	}

	if strings.TrimSpace(req.ObjectiveContext) != "" {
		b.WriteString("\n### Product Objective, North Star & SLO Guardrails\n")
		b.WriteString(strings.TrimSpace(req.ObjectiveContext))
		b.WriteString("\n")
	}
	if strings.TrimSpace(req.UsageEvolutionSummary) != "" || len(req.UsagePatterns) > 0 {
		b.WriteString("\n### Evolving Usage Patterns & Funnel Signals\n")
		if strings.TrimSpace(req.UsageEvolutionSummary) != "" {
			b.WriteString(strings.TrimSpace(req.UsageEvolutionSummary) + "\n")
		}
		for _, p := range req.UsagePatterns {
			b.WriteString("- " + strings.TrimSpace(p) + "\n")
		}
	}
	if strings.TrimSpace(req.HealthScoreSummary) != "" || len(req.AuditRecommendations) > 0 {
		b.WriteString("\n### 4-Pillar Product Health & Open Recommendations\n")
		if strings.TrimSpace(req.HealthScoreSummary) != "" {
			b.WriteString(strings.TrimSpace(req.HealthScoreSummary) + "\n")
		}
		for _, rec := range req.AuditRecommendations {
			b.WriteString("- " + strings.TrimSpace(rec) + "\n")
		}
	}
	if len(req.OpenProductWork) > 0 {
		b.WriteString("\n### Active Product PRs, Backlog & Builds\n")
		for _, w := range req.OpenProductWork {
			b.WriteString("- " + strings.TrimSpace(w) + "\n")
		}
	}
	if strings.TrimSpace(req.Body) != "" {
		body := strings.TrimSpace(req.Body)
		if len(body) > 1800 {
			body = body[:1800] + "\n...[truncated]"
		}
		b.WriteString("\n### Specific Focus / Specification\n")
		b.WriteString(body)
		b.WriteString("\n")
	}
	if strings.TrimSpace(req.ReviewSummary) != "" || len(req.ReviewFindings) > 0 {
		b.WriteString("\n### Cross-Harness Adversarial Review Findings\n")
		if strings.TrimSpace(req.ReviewSummary) != "" {
			b.WriteString(strings.TrimSpace(req.ReviewSummary) + "\n")
		}
		for _, f := range req.ReviewFindings {
			b.WriteString("- " + strings.TrimSpace(f) + "\n")
		}
	}
	if len(req.ThreadComments) > 0 {
		b.WriteString("\n### Latest GitHub Thread Comments\n")
		for _, c := range req.ThreadComments {
			b.WriteString("- " + strings.TrimSpace(c) + "\n")
		}
	}

	b.WriteString("\n### Working Directory & Next Action\n")
	if req.ProductDir != "" && req.ProductDir != "." {
		fmt.Fprintf(&b, "Operate primarily inside `%s` (respecting `AGENTS.md`, `CLAUDE.md`, and `%s`).\n", req.ProductDir, nonEmptyStr(req.ManifestPath, "objective.yaml"))
	}
	switch req.Kind {
	case "pr":
		b.WriteString("Review the diff and adversarial findings above in the context of this product's objective & SLO guardrails, fix any valid issues inside the declared scope paths, run local build/tests, and push clean updates to the PR branch.\n")
	case "issue":
		b.WriteString("Continue work on this ticket inside the product workspace, align implementation to the product's North Star KPIs and usage funnel events, run tests, and prepare a clean PR.\n")
	case "audit_finding":
		b.WriteString("Implement the recommended product audit fix above inside the declared scope paths, verify local tests/checks pass cleanly, and prepare a reviewable PR.\n")
	case "proposal":
		b.WriteString("Execute this phased objective breakdown task inside the product workspace, instrument or verify the linked usage funnel events, run tests, and prepare a clean PR.\n")
	case "app":
		if strings.TrimSpace(req.FocusPillar) != "" {
			fmt.Fprintf(&b, "Focus on the `%s` pillar for %s: inspect the open recommendations and usage patterns above, confirm the highest-impact change inside scope, and propose or begin implementing the fix.\n", req.FocusPillar, nonEmptyStr(productLabel, "this product"))
		} else {
			fmt.Fprintf(&b, "You are operating inside %s's dedicated product workspace. Review the evolving usage patterns, KPI gaps, and open health recommendations above, then propose or begin the highest-leverage next change.\n", nonEmptyStr(productLabel, "this product"))
		}
	default:
		b.WriteString("Continue executing this task cleanly inside the product workspace and verify tests.\n")
	}
	return b.String()
}

// BuildFallbackDeepLink builds a safe `orca://` URI when Orca CLI runtime isn't reachable on the gateway host.
func BuildFallbackDeepLink(req HandoffRequest) string {
	repoRef := nonEmptyStr(req.RepoLocalPath, req.RepoName)
	q := url.Values{}
	if req.Kind == "pr" {
		q.Set("repo", repoRef)
		q.Set("name", workspaceSlugForRequest(req))
		if req.Branch != "" {
			q.Set("branch", req.Branch)
		}
		return "orca://worktree/create?" + q.Encode()
	}
	q.Set("title", workspaceDisplayForRequest(req))
	q.Set("repo", repoRef)
	prompt := BuildContextPrompt(req, false)
	if len(prompt) > 1200 {
		prompt = prompt[:1200]
	}
	q.Set("prompt", prompt)
	if req.AppMission != "" {
		q.Set("objective", req.AppMission)
	}
	return "orca://orchestration/new?" + q.Encode()
}

var nonSlugRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// SanitizeSlug produces a clean lowercase Orca workspace slug.
func SanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-_")
	}
	if s == "" {
		return "workspace"
	}
	return s
}

func workspaceSlugForRequest(req HandoffRequest) string {
	prefix := ""
	if req.AppName != "" {
		prefix = req.AppName + "-"
	}
	switch req.Kind {
	case "pr":
		return SanitizeSlug(fmt.Sprintf("%spr-%d", prefix, req.PRNumber))
	case "issue":
		return SanitizeSlug(fmt.Sprintf("%sissue-%d", prefix, req.IssueNumber))
	case "app":
		return SanitizeSlug("app-" + nonEmptyStr(req.AppName, req.Title))
	default:
		return SanitizeSlug(prefix + nonEmptyStr(req.TaskID, req.Title))
	}
}

func workspaceDisplayForRequest(req HandoffRequest) string {
	appTag := ""
	if req.AppName != "" {
		appTag = "[" + nonEmptyStr(req.AppDisplayName, req.AppName) + "] "
	}
	switch req.Kind {
	case "pr":
		return fmt.Sprintf("%sPR #%d · %s", appTag, req.PRNumber, truncateStr(req.Title, 52))
	case "issue":
		return fmt.Sprintf("%s#%d · %s", appTag, req.IssueNumber, truncateStr(req.Title, 52))
	case "app":
		if strings.HasPrefix(req.ManifestPath, "apps/") {
			return fmt.Sprintf("%s · apps/%s", nonEmptyStr(req.AppDisplayName, req.AppName), req.AppName)
		}
		return nonEmptyStr(req.AppDisplayName, req.AppName)
	default:
		return appTag + truncateStr(req.Title, 56)
	}
}

func buildWorkspaceComment(req HandoffRequest) string {
	parts := []string{}
	if req.AppName != "" {
		parts = append(parts, "apps/"+req.AppName)
	}
	if req.GitHubURL != "" {
		parts = append(parts, req.GitHubURL)
	}
	if req.Title != "" {
		parts = append(parts, req.Title)
	}
	return truncateStr(strings.Join(parts, " · "), 240)
}

func matchesAppWorkspace(ws WorkspaceInfo, appSlug, appName, fullDisplay string) bool {
	if ws.IsMainWorktree || ws.IsArchived {
		return false
	}
	lowName := strings.ToLower(ws.DisplayName)
	lowBase := strings.ToLower(filepath.Base(ws.Path))
	lowBranch := strings.ToLower(ws.Branch)
	return lowBase == appSlug ||
		lowBranch == appSlug ||
		strings.HasSuffix(lowBranch, "/"+appSlug) ||
		strings.EqualFold(ws.DisplayName, fullDisplay) ||
		strings.Contains(lowName, "apps/"+strings.ToLower(appName))
}

func parseCreatedWorktree(raw []byte, repoID, fallbackName string) WorkspaceInfo {
	var env struct {
		Result struct {
			Worktree *struct {
				ID          string `json:"id"`
				RepoID      string `json:"repoId"`
				Path        string `json:"path"`
				Branch      string `json:"branch"`
				DisplayName string `json:"displayName"`
			} `json:"worktree"`
			ID          string `json:"id"`
			Path        string `json:"path"`
			Branch      string `json:"branch"`
			DisplayName string `json:"displayName"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &env) == nil {
		if env.Result.Worktree != nil {
			return WorkspaceInfo{
				ID:          env.Result.Worktree.ID,
				RepoID:      nonEmptyStr(env.Result.Worktree.RepoID, repoID),
				Path:        env.Result.Worktree.Path,
				Branch:      env.Result.Worktree.Branch,
				DisplayName: nonEmptyStr(env.Result.Worktree.DisplayName, fallbackName),
			}
		}
		if env.Result.ID != "" {
			return WorkspaceInfo{
				ID:          env.Result.ID,
				RepoID:      repoID,
				Path:        env.Result.Path,
				Branch:      env.Result.Branch,
				DisplayName: nonEmptyStr(env.Result.DisplayName, fallbackName),
			}
		}
	}
	return WorkspaceInfo{RepoID: repoID, DisplayName: fallbackName}
}

func parseReferenceMatch(raw []byte) *WorkspaceInfo {
	var env struct {
		Result struct {
			Workspaces []struct {
				ID          string `json:"id"`
				WorktreeID  string `json:"worktreeId"`
				RepoID      string `json:"repoId"`
				Path        string `json:"path"`
				Branch      string `json:"branch"`
				DisplayName string `json:"displayName"`
				IsArchived  bool   `json:"isArchived"`
				Worktree    *struct {
					ID          string `json:"id"`
					RepoID      string `json:"repoId"`
					Path        string `json:"path"`
					Branch      string `json:"branch"`
					DisplayName string `json:"displayName"`
					IsArchived  bool   `json:"isArchived"`
				} `json:"worktree"`
			} `json:"workspaces"`
			Matches []struct {
				ID          string `json:"id"`
				WorktreeID  string `json:"worktreeId"`
				RepoID      string `json:"repoId"`
				Path        string `json:"path"`
				Branch      string `json:"branch"`
				DisplayName string `json:"displayName"`
				IsArchived  bool   `json:"isArchived"`
			} `json:"matches"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil
	}
	for _, w := range env.Result.Workspaces {
		if w.Worktree != nil && w.Worktree.ID != "" && !w.Worktree.IsArchived {
			return &WorkspaceInfo{
				ID:          w.Worktree.ID,
				RepoID:      w.Worktree.RepoID,
				Path:        w.Worktree.Path,
				Branch:      w.Worktree.Branch,
				DisplayName: w.Worktree.DisplayName,
			}
		}
		id := nonEmptyStr(w.WorktreeID, w.ID)
		if id != "" && !w.IsArchived {
			return &WorkspaceInfo{
				ID:          id,
				RepoID:      w.RepoID,
				Path:        w.Path,
				Branch:      w.Branch,
				DisplayName: w.DisplayName,
			}
		}
	}
	for _, m := range env.Result.Matches {
		id := nonEmptyStr(m.WorktreeID, m.ID)
		if id != "" && !m.IsArchived {
			return &WorkspaceInfo{
				ID:          id,
				RepoID:      m.RepoID,
				Path:        m.Path,
				Branch:      m.Branch,
				DisplayName: m.DisplayName,
			}
		}
	}
	return nil
}

func parseSessionID(raw []byte) string {
	var env struct {
		Result struct {
			SessionID     string `json:"sessionId"`
			OrcaSessionID string `json:"orcaSessionId"`
			Agent         *struct {
				SessionID     string `json:"sessionId"`
				OrcaSessionID string `json:"orcaSessionId"`
				ID            string `json:"id"`
			} `json:"agent"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil {
		return ""
	}
	if env.Result.Agent != nil {
		if s := nonEmptyStr(env.Result.Agent.OrcaSessionID, env.Result.Agent.SessionID, env.Result.Agent.ID); s != "" {
			return s
		}
	}
	return nonEmptyStr(env.Result.OrcaSessionID, env.Result.SessionID)
}

func nonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncateStr(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max || max <= 3 {
		return s
	}
	return s[:max-1] + "…"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
