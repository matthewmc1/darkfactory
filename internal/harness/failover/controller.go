package failover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/mux"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
	"github.com/matthewmc1/darkfactory/internal/tasks"
)

// ErrCircuitBreakerOpen signals that automatic failover hit the rolling hourly cap or dual exhaustion.
var ErrCircuitBreakerOpen = errors.New("failover circuit breaker open: both models rate-limited or hourly cap reached")

// SwitchResult summarizes a completed manual switch or automatic failover.
type SwitchResult struct {
	RunID         string `json:"run_id"`
	FromRunner    string `json:"from_runner"`
	ToRunner      string `json:"to_runner"`
	CheckpointSHA string `json:"checkpoint_sha,omitempty"`
	WIPCreated    bool   `json:"wip_created"`
	HandoffPath   string `json:"handoff_path"`
	NewSessionID  string `json:"new_session_id"`
	Automatic     bool   `json:"automatic"`
}

// Notifier callback invoked with strictly redacted metadata on failover / exhaustion.
type RedactedAlertFunc func(ctx context.Context, ownerUID int, runID, title, body, url string)

// Controller manages deterministic local handoffs, WIP Git checkpoints, circuit breakers, and seamless lease transfer.
type Controller struct {
	Store             *store.Store
	TaskEngine        *tasks.Engine
	Adapters          map[string]harness.AgentAdapter
	MaxAutoPerHour    int
	DFBinary          string
	BrokerSocket      string
	OnRedactedAlert   RedactedAlertFunc
	NowFn             func() time.Time
}

// SwitchModel performs either an automatic rate-limit failover or a manual engineer-triggered model switch.
func (c *Controller) SwitchModel(
	ctx context.Context,
	backend mux.SessionBackend,
	runID string,
	targetRunner string,
	baseBranch string,
	reason string,
	automatic bool,
) (SwitchResult, error) {
	nowFn := c.NowFn
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	now := nowFn()

	run, err := c.Store.GetRun(ctx, runID)
	if err != nil {
		return SwitchResult{}, fmt.Errorf("load run %s: %w", runID, err)
	}
	fromRunner := run.ActiveRunner
	if targetRunner == "" {
		targetRunner = harness.AlternateRunner(fromRunner)
	}
	targetAdapter, ok := c.Adapters[targetRunner]
	if !ok {
		return SwitchResult{}, fmt.Errorf("unknown target runner %q", targetRunner)
	}

	// Step 1: Rolling 60-minute circuit breaker for automatic failovers (prevents dual-cap ping-pong).
	maxPerHr := c.MaxAutoPerHour
	if maxPerHr <= 0 {
		maxPerHr = 2
	}
	recent := filterWithinLastHour(run.FailoverTimestamps, now)
	if automatic && len(recent) >= maxPerHr {
		run.State = "rate_limited_all"
		run.FailoverTimestamps = recent
		_ = c.Store.UpdateRun(ctx, &run, "state_changed")
		if c.TaskEngine != nil {
			_ = c.TaskEngine.SetApprovalHold(ctx, run.ID, true)
		}
		_ = c.Store.WriteAudit(store.AuditEntry{
			ActorUID: run.OwnerUID,
			Actor:    "system:failover",
			Action:   "failover.circuit_breaker_tripped",
			TargetID: run.ID,
			Metadata: map[string]any{"recent_count": len(recent), "reason": reason},
		})
		if c.OnRedactedAlert != nil {
			c.OnRedactedAlert(ctx, run.OwnerUID, run.ID,
				fmt.Sprintf("Rate limited · %s", filepath.Base(run.Repo)),
				fmt.Sprintf("Run %s paused after reaching failover cap", run.ID),
				fmt.Sprintf("/runs/%s?tab=triage", run.ID),
			)
		}
		return SwitchResult{}, ErrCircuitBreakerOpen
	}

	// Step 2: Transition to failing_over & stop outgoing session cleanly.
	run.State = "failing_over"
	_ = c.Store.UpdateRun(ctx, &run, "state_changed")

	if backend != nil && run.BackendSessionID != "" {
		_ = backend.Interrupt(ctx, run.BackendSessionID)
		_ = backend.KillSession(ctx, run.BackendSessionID)
	}

	// Preserve outgoing session resume ID so engineer can switch back later.
	if run.ResumeIDs == nil {
		run.ResumeIDs = map[string]string{}
	}
	if run.BackendSessionID != "" {
		run.ResumeIDs[fromRunner] = run.BackendSessionID
	}

	// Step 3: Reversible WIP Git checkpoint preserving dirty edits safely.
	sha, wipCreated, err := sandbox.CreateWIPCheckpoint(ctx, run.WorktreePath, fromRunner, targetRunner)
	if err != nil {
		return SwitchResult{}, fmt.Errorf("create wip checkpoint: %w", err)
	}
	if wipCreated {
		_, _ = c.Store.AppendEvent(ctx, run.OwnerUID, run.ID, "checkpoint_created", map[string]any{
			"sha":         sha,
			"from_runner": fromRunner,
			"to_runner":   targetRunner,
		})
	}

	// Step 4: Deterministic local handoff bundle (never calls the rate-limited model).
	var recentTurns []harness.SemanticTurn
	if fromAdapter, exists := c.Adapters[fromRunner]; exists {
		recentTurns, _ = fromAdapter.ParseRecentTurns(run.WorktreePath, run.ID, 12)
	}
	diffStat := sandbox.DiffStat(ctx, run.WorktreePath, baseBranch)
	handoffPath, err := writeDeterministicHandoff(run, fromRunner, targetRunner, reason, sha, diffStat, recentTurns)
	if err != nil {
		return SwitchResult{}, fmt.Errorf("write handoff bundle: %w", err)
	}

	// Step 5: Ensure MCP wiring and boot target runner inside the EXACT SAME Git worktree.
	_ = harness.WriteWorktreeMCPConfig(run.WorktreePath, c.DFBinary, c.BrokerSocket, run.ID)
	modelToUse := targetAdapter.DefaultModel()
	stripAPIKeys := true
	customBinary := ""
	if c.Store != nil {
		if lic, err := c.Store.GetHarnessLicense(ctx, targetRunner); err == nil {
			stripAPIKeys = lic.StripAPIKeys || lic.LicenseMode == "subscription_oauth"
			if strings.TrimSpace(lic.ModelOverride) != "" {
				modelToUse = strings.TrimSpace(lic.ModelOverride)
			}
			customBinary = strings.TrimSpace(lic.CustomBinary)
		}
	}
	launchCmd := targetAdapter.BuildLaunchCmd(harness.LaunchSpec{
		WorktreePath: run.WorktreePath,
		PromptFile:   handoffPath,
		ResumeID:     run.ResumeIDs[targetRunner],
		Model:        modelToUse,
		DFBinary:     c.DFBinary,
		BrokerSocket: c.BrokerSocket,
		RunID:        run.ID,
	})
	if customBinary != "" && len(launchCmd) > 0 {
		if resolved := harness.ResolveBinary(customBinary, customBinary); resolved != "" {
			launchCmd[0] = resolved
		}
	}
	if len(launchCmd) > 0 && harness.ResolveBinary(launchCmd[0], "") != "" {
		launchCmd = harness.WrapSubscriptionEnv(launchCmd, stripAPIKeys)
	}

	newSessionID := run.BackendSessionID
	if backend != nil {
		handle, err := backend.CreateSession(ctx, mux.CreateSessionReq{
			Name:    fmt.Sprintf("%s-%s", run.ID, targetRunner),
			Workdir: run.WorktreePath,
			Command: launchCmd,
			Env: map[string]string{
				"DARKFACTORY_RUN_ID": run.ID,
				"DARKFACTORY_RUNNER": targetRunner,
			},
			Cols: 120,
			Rows: 36,
		})
		if err != nil {
			return SwitchResult{}, fmt.Errorf("launch target runner %s: %w", targetRunner, err)
		}
		newSessionID = handle.SessionID
	}

	// Step 6: Update run state, record failover timestamp, preserve task lease & swap runner:* label.
	run.BackendSessionID = newSessionID
	run.ActiveRunner = targetRunner
	run.ActiveModel = modelToUse
	run.State = "working"
	if automatic {
		run.FailoverTimestamps = append(recent, now.Format(time.RFC3339Nano))
	}
	evKind := "model_switched"
	if automatic {
		evKind = "failover_triggered"
	}
	if err := c.Store.UpdateRun(ctx, &run, evKind); err != nil {
		return SwitchResult{}, err
	}

	if c.TaskEngine != nil {
		_ = c.TaskEngine.OnModelFailover(ctx, run.ID, fromRunner, targetRunner)
	}

	_ = c.Store.WriteAudit(store.AuditEntry{
		ActorUID: run.OwnerUID,
		Actor:    run.OwnerLogin,
		Action:   evKind,
		TargetID: run.ID,
		Metadata: map[string]any{
			"from_runner":    fromRunner,
			"to_runner":      targetRunner,
			"automatic":      automatic,
			"checkpoint_sha": sha,
			"reason":         reason,
		},
	})

	if automatic && c.OnRedactedAlert != nil {
		c.OnRedactedAlert(ctx, run.OwnerUID, run.ID,
			fmt.Sprintf("Auto-switched model · %s", filepath.Base(run.Repo)),
			fmt.Sprintf("Run %s switched to %s", run.ID, targetRunner),
			fmt.Sprintf("/runs/%s", run.ID),
		)
	}

	return SwitchResult{
		RunID:         run.ID,
		FromRunner:    fromRunner,
		ToRunner:      targetRunner,
		CheckpointSHA: sha,
		WIPCreated:    wipCreated,
		HandoffPath:   handoffPath,
		NewSessionID:  newSessionID,
		Automatic:     automatic,
	}, nil
}

func writeDeterministicHandoff(
	run store.Run,
	fromRunner, toRunner, reason, checkpointSHA, diffStat string,
	turns []harness.SemanticTurn,
) (string, error) {
	stateDir := filepath.Join(run.WorktreePath, ".darkfactory", "state", run.ID)
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		return "", err
	}

	var md strings.Builder
	fmt.Fprintf(&md, "# darkfactory Canonical Handoff\n\n")
	fmt.Fprintf(&md, "- **Run ID:** `%s`\n", run.ID)
	if run.TaskID != "" {
		fmt.Fprintf(&md, "- **Shared Task ID:** `%s` (lease & scope locks preserved)\n", run.TaskID)
	}
	fmt.Fprintf(&md, "- **Repository:** `%s` (branch `%s`)\n", run.Repo, run.Branch)
	fmt.Fprintf(&md, "- **Handoff:** `%s` -> `%s` (%s)\n", fromRunner, toRunner, reason)
	if checkpointSHA != "" {
		fmt.Fprintf(&md, "- **WIP Checkpoint Commit:** `%s`\n", checkpointSHA)
	}
	if len(run.LinkedWorktrees) > 0 {
		fmt.Fprintf(&md, "- **Linked Sibling Worktrees:** %s\n", strings.Join(run.LinkedWorktrees, ", "))
	}
	fmt.Fprintf(&md, "\n## Original Task Specification\n\n%s\n", run.Prompt)
	if diffStat != "" {
		fmt.Fprintf(&md, "\n## Current Worktree Diff Summary\n\n```\n%s\n```\n", diffStat)
	}
	if len(turns) > 0 {
		fmt.Fprintf(&md, "\n## Recent Execution Turns (Local Transcript)\n\n")
		for _, turn := range turns {
			tool := ""
			if turn.ToolName != "" {
				tool = " [" + turn.ToolName + "]"
			}
			fmt.Fprintf(&md, "- **%s%s:** %s\n", turn.Role, tool, turn.Summary)
		}
	}
	fmt.Fprintf(&md, "\n## Instructions for Incoming Runner\n\n")
	fmt.Fprintf(&md, "Continue seamlessly in this worktree without redoing completed edits. Inspect `git log -n 5` and `git diff` if needed, keep changes within your claimed task scope, and report progress via the `darkfactory-tasks` MCP tools.\n")

	mdPath := filepath.Join(stateDir, "handoff.md")
	if err := os.WriteFile(mdPath, []byte(md.String()), 0o600); err != nil {
		return "", err
	}

	jsonPayload, _ := json.MarshalIndent(map[string]any{
		"run_id":         run.ID,
		"task_id":        run.TaskID,
		"repo":           run.Repo,
		"branch":         run.Branch,
		"from_runner":    fromRunner,
		"to_runner":      toRunner,
		"reason":         reason,
		"checkpoint_sha": checkpointSHA,
		"recent_turns":   turns,
	}, "", "  ")
	_ = os.WriteFile(filepath.Join(stateDir, "handoff.json"), jsonPayload, 0o600)
	return mdPath, nil
}

func filterWithinLastHour(timestamps []string, now time.Time) []string {
	cutoff := now.Add(-1 * time.Hour)
	var recent []string
	for _, raw := range timestamps {
		ts, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			ts, err = time.Parse(time.RFC3339, raw)
		}
		if err == nil && ts.After(cutoff) {
			recent = append(recent, raw)
		}
	}
	return recent
}
