package insights

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/matthewmc1/darkfactory/internal/services"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

// ActionableInsight is a prioritized, concrete recommendation computed from live factory state.
type ActionableInsight struct {
	ID            string         `json:"id"`
	Severity      string         `json:"severity"` // critical | warning | opportunity | info
	Category      string         `json:"category"` // approval | service_health | parallelism | rollout | scope_contention | github | architecture
	Repo          string         `json:"repo,omitempty"`
	Title         string         `json:"title"`
	Detail        string         `json:"detail"`
	ActionKind    string         `json:"action_kind"` // open_inbox | launch_wave | promote_rollout | promote_issue | accept_adr | sync_architecture | open_services | open_task
	ActionLabel   string         `json:"action_label"`
	ActionPayload map[string]any `json:"action_payload,omitempty"`
}

// Snapshot holds the live factory state fed into Compute.
type Snapshot struct {
	Repos     []store.RegisteredRepo
	Tasks     []tasks.Task
	Locks     []tasks.ScopeLock
	Runs      []store.Run
	Approvals []store.Approval
	ADRs      []store.ProjectADR
	Issues    []store.ProjectIssue
	Rollouts  []store.Rollout
	Services  []services.ServiceStatus
}

// Compute derives deterministic, actionable insights ordered by urgency and impact.
func Compute(snap Snapshot) []ActionableInsight {
	var out []ActionableInsight

	// 1. Pending human approvals blocking active sessions.
	for _, a := range snap.Approvals {
		if a.Status != "pending" {
			continue
		}
		repo := ""
		for _, r := range snap.Runs {
			if r.ID == a.RunID {
				repo = r.Repo
				break
			}
		}
		out = append(out, ActionableInsight{
			ID:          "ins_apr_" + a.ID,
			Severity:    "critical",
			Category:    "approval",
			Repo:        repo,
			Title:       fmt.Sprintf("Approval gate pausing session %s", a.RunID),
			Detail:      fmt.Sprintf("%s — lease is held safely in approval_hold until you approve or steer.", a.Summary),
			ActionKind:  "open_inbox",
			ActionLabel: "Review in Inbox",
			ActionPayload: map[string]any{
				"approval_id": a.ID,
				"run_id":      a.RunID,
			},
		})
	}

	// 2. Degraded services that need attention or rollback.
	for _, svc := range snap.Services {
		if svc.Status != "degraded" {
			continue
		}
		out = append(out, ActionableInsight{
			ID:          "ins_svc_" + svc.ID,
			Severity:    "critical",
			Category:    "service_health",
			Repo:        svc.Repo,
			Title:       fmt.Sprintf("Service %s is degraded", svc.Name),
			Detail:      fmt.Sprintf("Latest probe returned HTTP %d (%dms). Inspect logs or roll back the active release.", svc.HTTPCode, svc.LatencyMS),
			ActionKind:  "open_services",
			ActionLabel: "Inspect Service",
			ActionPayload: map[string]any{
				"service_id": svc.ID,
				"repo":       svc.Repo,
			},
		})
	}

	// Build task lookup & active lock maps for parallelism & contention analysis.
	taskStatus := make(map[string]string, len(snap.Tasks))
	for _, t := range snap.Tasks {
		taskStatus[t.ID] = t.Status
	}
	repoMeta := make(map[string]store.RegisteredRepo, len(snap.Repos))
	for _, r := range snap.Repos {
		repoMeta[r.Name] = r
	}

	readyByRepo := map[string][]tasks.Task{}
	for _, t := range snap.Tasks {
		if t.Status != tasks.StatusPlanned || t.ClaimedByRunID != "" {
			continue
		}
		depsDone := true
		for _, depID := range t.DependsOn {
			if taskStatus[depID] != tasks.StatusDone {
				depsDone = false
				break
			}
		}
		if !depsDone {
			continue
		}
		// Check overlap against currently active scope locks.
		var conflictingLock *tasks.ScopeLock
		for _, raw := range t.ScopePaths {
			sp := tasks.ParseScopeSpec(raw, t.Repo)
			for i := range snap.Locks {
				if snap.Locks[i].Repo == sp.Repo && tasks.GlobsOverlap(sp.PathGlob, snap.Locks[i].PathGlob) {
					conflictingLock = &snap.Locks[i]
					break
				}
			}
			if conflictingLock != nil {
				break
			}
		}
		if conflictingLock != nil {
			out = append(out, ActionableInsight{
				ID:          "ins_lock_" + t.ID,
				Severity:    "warning",
				Category:    "scope_contention",
				Repo:        t.Repo,
				Title:       fmt.Sprintf("%s queued behind scope lock on %s", t.ID, conflictingLock.PathGlob),
				Detail:      fmt.Sprintf("%q overlaps active task %s (%s). Split scope_paths or wait for the active worktree to finish.", t.Title, conflictingLock.TaskID, conflictingLock.RunID),
				ActionKind:  "open_task",
				ActionLabel: "Inspect Task",
				ActionPayload: map[string]any{
					"task_id":            t.ID,
					"blocking_task_id":   conflictingLock.TaskID,
					"blocking_run_id":    conflictingLock.RunID,
					"overlapping_glob":   conflictingLock.PathGlob,
				},
			})
			continue
		}
		readyByRepo[t.Repo] = append(readyByRepo[t.Repo], t)
	}

	// 3. Parallel wave opportunities per repo (pairwise conflict-free ready tasks).
	for repoName, cands := range readyByRepo {
		maxWave := 4
		backend := "herdr"
		repoID := ""
		if rm, ok := repoMeta[repoName]; ok {
			repoID = rm.ID
			if rm.MaxParallelRuns > 0 {
				maxWave = rm.MaxParallelRuns
			}
			if rm.PreferredBackend != "" {
				backend = rm.PreferredBackend
			}
		}
		var wave []tasks.Task
		for _, c := range cands {
			if len(wave) >= maxWave {
				break
			}
			overlap := false
			for _, chosen := range wave {
				if tasks.TasksScopeOverlap(c, chosen) {
					overlap = true
					break
				}
			}
			if !overlap {
				wave = append(wave, c)
			}
		}
		if len(wave) >= 2 {
			ids := make([]string, 0, len(wave))
			for _, w := range wave {
				ids = append(ids, w.ID)
			}
			out = append(out, ActionableInsight{
				ID:          "ins_wave_" + repoName,
				Severity:    "opportunity",
				Category:    "parallelism",
				Repo:        repoName,
				Title:       fmt.Sprintf("%d conflict-free tasks ready for parallel %s wave", len(wave), backend),
				Detail:      fmt.Sprintf("Tasks %v in %s declare disjoint scope_paths and can run simultaneously on isolated worktrees with zero merge contention.", ids, repoName),
				ActionKind:  "launch_wave",
				ActionLabel: fmt.Sprintf("Launch %d in Parallel", len(wave)),
				ActionPayload: map[string]any{
					"repo_id":  repoID,
					"repo":     repoName,
					"task_ids": ids,
					"backend":  backend,
				},
			})
		}
	}

	// 4. Rollout promotion readiness (verifying/rolling_out rollout with healthy probes).
	degradedRepos := map[string]bool{}
	healthyServicesCount := 0
	for _, svc := range snap.Services {
		if svc.Status == "degraded" {
			degradedRepos[svc.Repo] = true
		} else if svc.Status == "healthy" {
			healthyServicesCount++
		}
	}
	for _, rel := range snap.Rollouts {
		if rel.Status != "verifying" && rel.Status != "planned" {
			continue
		}
		if degradedRepos[rel.RepoName] {
			continue
		}
		nextStage := nextRolloutStage(rel.Stage)
		if nextStage == "" {
			continue
		}
		out = append(out, ActionableInsight{
			ID:          "ins_rel_" + rel.ID,
			Severity:    "opportunity",
			Category:    "rollout",
			Repo:        rel.RepoName,
			Title:       fmt.Sprintf("Rollout %s (%s) ready to promote to %s", rel.Version, rel.RepoName, nextStage),
			Detail:      fmt.Sprintf("Current %s stage has zero degraded probes (%d healthy services monitored). Promote when verification looks clean.", rel.Stage, healthyServicesCount),
			ActionKind:  "promote_rollout",
			ActionLabel: fmt.Sprintf("Promote to %s", nextStage),
			ActionPayload: map[string]any{
				"rollout_id": rel.ID,
				"next_stage": nextStage,
				"repo":       rel.RepoName,
			},
		})
	}

	// 5. Key P0/P1 GitHub issues without a linked scoped task.
	for _, iss := range snap.Issues {
		if iss.State != "open" || iss.LinkedTaskID != "" || iss.Priority > 1 {
			continue
		}
		ref := iss.Title
		if iss.GitHubNumber > 0 {
			ref = fmt.Sprintf("#%d %s", iss.GitHubNumber, iss.Title)
		}
		out = append(out, ActionableInsight{
			ID:          "ins_iss_" + iss.ID,
			Severity:    "opportunity",
			Category:    "github",
			Repo:        iss.RepoName,
			Title:       fmt.Sprintf("Key GitHub issue untracked: %s", ref),
			Detail:      fmt.Sprintf("P%d issue in %s is open with no scoped darkfactory task yet. Promote it to a scoped task to dispatch an isolated agent.", iss.Priority, iss.RepoName),
			ActionKind:  "promote_issue",
			ActionLabel: "Create Scoped Task",
			ActionPayload: map[string]any{
				"issue_id": iss.ID,
				"repo":     iss.RepoName,
			},
		})
	}

	// 6. Proposed ADRs awaiting ratification so parallel agents inherit consistent guardrails.
	for _, adr := range snap.ADRs {
		if adr.Status != "proposed" {
			continue
		}
		out = append(out, ActionableInsight{
			ID:          "ins_adr_" + adr.ID,
			Severity:    "info",
			Category:    "architecture",
			Repo:        adr.RepoName,
			Title:       fmt.Sprintf("ADR-%03d awaiting acceptance in %s", adr.Number, adr.RepoName),
			Detail:      fmt.Sprintf("%q is still proposed. Accepting and syncing it updates AGENTS.md and automatically injects its guardrails into future worktrees.", adr.Title),
			ActionKind:  "accept_adr",
			ActionLabel: "Accept & Sync ADR",
			ActionPayload: map[string]any{
				"adr_id": adr.ID,
				"repo":   adr.RepoName,
			},
		})
	}

	// 7. Registered repositories missing factory architecture/pipeline scaffolding on disk.
	for _, r := range snap.Repos {
		if r.LocalPath == "" {
			continue
		}
		if _, err := os.Stat(r.LocalPath); err != nil {
			continue
		}
		_, pipeErr := os.Stat(filepath.Join(r.LocalPath, ".darkfactory", "pipeline.yaml"))
		_, archErr := os.Stat(filepath.Join(r.LocalPath, ".darkfactory", "architecture.md"))
		if pipeErr != nil || archErr != nil {
			out = append(out, ActionableInsight{
				ID:          "ins_archsync_" + r.ID,
				Severity:    "warning",
				Category:    "architecture",
				Repo:        r.Name,
				Title:       fmt.Sprintf("Sync factory architecture & guardrails to %s", r.Name),
				Detail:      "Repository is missing `.darkfactory/architecture.md` or `.darkfactory/pipeline.yaml`. Syncing ensures Claude and Antigravity sessions follow identical standards.",
				ActionKind:  "sync_architecture",
				ActionLabel: "Sync Architecture",
				ActionPayload: map[string]any{
					"repo_id": r.ID,
					"repo":    r.Name,
				},
			})
		}
	}

	severityRank := map[string]int{
		"critical":    0,
		"opportunity": 1,
		"warning":     2,
		"info":        3,
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := severityRank[out[i].Severity], severityRank[out[j].Severity]
		if ri != rj {
			return ri < rj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func nextRolloutStage(stage string) string {
	switch stage {
	case "preview":
		return "staging"
	case "staging":
		return "production"
	default:
		return ""
	}
}
