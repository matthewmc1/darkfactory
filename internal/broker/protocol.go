package broker

import (
	"context"
	"io"

	"github.com/matthewmc1/darkfactory/internal/harness"
	"github.com/matthewmc1/darkfactory/internal/harness/failover"
	"github.com/matthewmc1/darkfactory/internal/sandbox"
	"github.com/matthewmc1/darkfactory/internal/store"
)

// SpawnRunReq asks a user's dfd-user broker to provision a worktree and launch an agent session.
type SpawnRunReq struct {
	TaskID       string   `json:"task_id,omitempty"`
	OwnerUID     int      `json:"owner_uid"`
	OwnerLogin   string   `json:"owner_login"`
	Repo         string   `json:"repo"`
	RepoPath     string   `json:"repo_path,omitempty"`
	BaseBranch   string   `json:"base_branch,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	Title        string   `json:"title"`
	Prompt       string   `json:"prompt"`
	Runner       string   `json:"runner,omitempty"`  // claude-max | gemini-ultra
	Backend      string   `json:"backend,omitempty"` // herdr | tmux
	ScopePaths   []string `json:"scope_paths,omitempty"`
	SimulateOnly bool     `json:"simulate_only,omitempty"` // launches safe shell in --dev mode when claude/agy aren't needed
}

// SwitchModelReq requests a manual or automatic model switch on an existing run.
type SwitchModelReq struct {
	RunID        string `json:"run_id"`
	TargetRunner string `json:"target_runner,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Automatic    bool   `json:"automatic,omitempty"`
}

// SquashReq squashes top-of-branch wip(df) checkpoints into a single clean commit.
type SquashReq struct {
	RunID        string `json:"run_id"`
	BaseBranch   string `json:"base_branch,omitempty"`
	FinalMessage string `json:"final_message"`
}

// SessionInspectResp returns semantic turns, commits, unified diff, handoff bundle, snapshot, and changed files.
type SessionInspectResp struct {
	Run             store.Run              `json:"run"`
	Turns           []harness.SemanticTurn `json:"turns"`
	DiffStat        string                 `json:"diff_stat"`
	UnifiedDiff     string                 `json:"unified_diff"`
	Commits         []sandbox.CommitInfo   `json:"commits"`
	HandoffMarkdown string                 `json:"handoff_markdown,omitempty"`
	ChangedFiles    []string               `json:"changed_files"`
	Snapshot        string                 `json:"snapshot"`
}

// Broker defines the control boundary implemented by dfd-user (and usable in-process in `df dev`).
type Broker interface {
	SpawnRun(ctx context.Context, req SpawnRunReq) (store.Run, error)
	SendInput(ctx context.Context, runID, text string) error
	InterruptRun(ctx context.Context, runID string) error
	ResumeRun(ctx context.Context, runID string) error
	StopRun(ctx context.Context, runID string) error
	SwitchModel(ctx context.Context, req SwitchModelReq) (failover.SwitchResult, error)
	SquashWIP(ctx context.Context, req SquashReq) (string, error)
	InspectRun(ctx context.Context, runID string) (SessionInspectResp, error)
	AttachPTY(ctx context.Context, runID string, cols, rows int) (io.ReadWriteCloser, error)
}
