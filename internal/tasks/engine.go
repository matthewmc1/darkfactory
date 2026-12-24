package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/matthewmc1/darkfactory/internal/store"
)

const (
	StatusPlanned    = "planned"
	StatusPickedUp   = "picked_up"
	StatusInProgress = "in_progress"
	StatusBlocked    = "blocked"
	StatusInReview   = "in_review"
	StatusDone       = "done"
	StatusCancelled  = "cancelled"

	LeaseNone         = "none"
	LeaseActive       = "active"
	LeaseApprovalHold = "approval_hold"
	LeaseStale        = "stale"
)

var statusSystemLabels = map[string]string{
	StatusPlanned:    "planned",
	StatusPickedUp:   "picked-up",
	StatusInProgress: "in-progress",
	StatusBlocked:    "blocked",
	StatusInReview:   "in-review",
	StatusDone:       "done",
	StatusCancelled:  "cancelled",
}

// Caller represents the verified identity stamped by dfd-user or Tailscale WhoIs.
type Caller struct {
	UID      int    `json:"uid"`
	Login    string `json:"login"`
	RunID    string `json:"run_id,omitempty"`
	Runner   string `json:"runner,omitempty"` // claude-max | gemini-ultra
	IsHuman  bool   `json:"is_human,omitempty"`
	IsAdmin  bool   `json:"is_admin,omitempty"`
}

// Task represents a shared host-wide AI-native task item.
type Task struct {
	ID             string       `json:"id"`
	ParentID       string       `json:"parent_id,omitempty"`
	Repo           string       `json:"repo"`
	Title          string       `json:"title"`
	SpecMarkdown   string       `json:"spec_markdown"`
	Status         string       `json:"status"`
	Priority       int          `json:"priority"`
	Labels         []string     `json:"labels"`
	ScopePaths     []string     `json:"scope_paths"`
	DependsOn      []string     `json:"depends_on"`
	ActiveLocks    []ScopeLock  `json:"active_locks,omitempty"`
	ClaimedByUID   *int         `json:"claimed_by_uid,omitempty"`
	ClaimedByLogin string       `json:"claimed_by_login,omitempty"`
	ClaimedByRunID string       `json:"claimed_by_run_id,omitempty"`
	LeaseMode      string       `json:"lease_mode"`
	LeaseExpiresAt string       `json:"lease_expires_at,omitempty"`
	Branch            string       `json:"branch,omitempty"`
	PRURL             string       `json:"pr_url,omitempty"`
	GitHubIssueNumber int          `json:"github_issue_number,omitempty"`
	GitHubIssueURL    string       `json:"github_issue_url,omitempty"`
	ADRIDs            []string     `json:"adr_ids"`
	PreferredHarness  string       `json:"preferred_harness,omitempty"`
	CreatedByLogin    string       `json:"created_by_login"`
	CreatedAt         string       `json:"created_at"`
	UpdatedAt         string       `json:"updated_at"`
}

// ScopeLock represents an active file/module lock held by a claimed task.
type ScopeLock struct {
	ID         int64  `json:"id"`
	TaskID     string `json:"task_id"`
	RunID      string `json:"run_id"`
	OwnerUID   int    `json:"owner_uid"`
	Repo       string `json:"repo"`
	PathGlob   string `json:"path_glob"`
	AcquiredAt string `json:"acquired_at"`
}

// ActivityEntry records progress, failovers, claims, and handoff notes on a task.
type ActivityEntry struct {
	ID         int64  `json:"id"`
	TaskID     string `json:"task_id"`
	ActorLogin string `json:"actor_login"`
	Kind       string `json:"kind"`
	Body       string `json:"body"`
	CreatedAt  string `json:"created_at"`
}

// ClaimConflict explains deterministically why a task could not be claimed.
type ClaimConflict struct {
	Type          string   `json:"conflict_type"` // already_claimed | invalid_status | unmet_dependency | scope_lock_overlap
	Message       string   `json:"message"`
	HeldByTaskID  string   `json:"held_by_task_id,omitempty"`
	HeldByLogin   string   `json:"held_by_login,omitempty"`
	HeldByRunID   string   `json:"held_by_run_id,omitempty"`
	LockedGlob    string   `json:"locked_glob,omitempty"`
	BlockingTasks []string `json:"blocking_task_ids,omitempty"`
}

func (c *ClaimConflict) Error() string {
	return c.Message
}

// DriftConflict reports runtime edits overlapping another active task's scope lock.
type DriftConflict struct {
	File         string `json:"file"`
	HeldByTaskID string `json:"held_by_task_id"`
	HeldByRunID  string `json:"held_by_run_id"`
	LockedGlob   string `json:"locked_glob"`
}

// CreateTaskReq defines inputs to create a new task or subtask.
type CreateTaskReq struct {
	ID                string   `json:"id,omitempty"`
	ParentID          string   `json:"parent_id,omitempty"`
	Repo              string   `json:"repo"`
	Title             string   `json:"title"`
	SpecMarkdown      string   `json:"spec_markdown"`
	Priority          int      `json:"priority"`
	Labels            []string `json:"labels,omitempty"`
	ScopePaths        []string `json:"scope_paths,omitempty"`
	DependsOn         []string `json:"depends_on,omitempty"`
	GitHubIssueNumber int      `json:"github_issue_number,omitempty"`
	GitHubIssueURL    string   `json:"github_issue_url,omitempty"`
	ADRIDs            []string `json:"adr_ids,omitempty"`
	PreferredHarness  string   `json:"preferred_harness,omitempty"`
}

// TransitionReq advances a task's workflow status and labels.
type TransitionReq struct {
	Status       string   `json:"status"`
	LabelsAdd    []string `json:"labels_add,omitempty"`
	LabelsRemove []string `json:"labels_remove,omitempty"`
	Summary      string   `json:"summary,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	PRURL        string   `json:"pr_url,omitempty"`
}

// UpdateTaskReq edits mutable task fields (title, spec, priority, labels, scopes, DAG dependencies).
type UpdateTaskReq struct {
	Title             *string  `json:"title,omitempty"`
	SpecMarkdown      *string  `json:"spec_markdown,omitempty"`
	Priority          *int     `json:"priority,omitempty"`
	Labels            []string `json:"labels,omitempty"`
	ScopePaths        []string `json:"scope_paths,omitempty"`
	DependsOn         []string `json:"depends_on,omitempty"`
	GitHubIssueNumber *int     `json:"github_issue_number,omitempty"`
	GitHubIssueURL    *string  `json:"github_issue_url,omitempty"`
	ADRIDs            []string `json:"adr_ids,omitempty"`
	PreferredHarness  *string  `json:"preferred_harness,omitempty"`
	UpdateScopes      bool     `json:"update_scopes,omitempty"`
	UpdateDeps        bool     `json:"update_deps,omitempty"`
	UpdateLabels      bool     `json:"update_labels,omitempty"`
	UpdateADRs        bool     `json:"update_adrs,omitempty"`
}

// Engine coordinates host-wide atomic task leases, DAG dependencies, and scope locks.
type Engine struct {
	store           *store.Store
	defaultLeaseTTL time.Duration
	nowFn           func() time.Time
}

// NewEngine creates a task engine backed by the shared SQLite WAL store.
func NewEngine(st *store.Store, defaultLeaseTTL time.Duration) *Engine {
	if defaultLeaseTTL <= 0 {
		defaultLeaseTTL = 15 * time.Minute
	}
	return &Engine{
		store:           st,
		defaultLeaseTTL: defaultLeaseTTL,
		nowFn:           func() time.Time { return time.Now().UTC() },
	}
}

// CreateTask creates a new planned task with optional dependencies and scope globs.
func (e *Engine) CreateTask(ctx context.Context, caller Caller, req CreateTaskReq) (Task, error) {
	if strings.TrimSpace(req.Repo) == "" || strings.TrimSpace(req.Title) == "" {
		return Task{}, errors.New("repo and title are required")
	}
	if req.Priority < 0 || req.Priority > 4 {
		req.Priority = 2
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = strings.ToUpper(store.NewID("DF"))
	}
	now := e.nowFn().Format(time.RFC3339Nano)
	labels := normalizeLabels(append([]string{"planned"}, req.Labels...), StatusPlanned, "")

	scopes := make([]string, 0, len(req.ScopePaths))
	for _, raw := range req.ScopePaths {
		sp := ParseScopeSpec(raw, req.Repo)
		scopes = append(scopes, fmt.Sprintf("%s:%s", sp.Repo, sp.PathGlob))
	}

	labelsRaw, _ := json.Marshal(labels)
	scopesRaw, _ := json.Marshal(scopes)
	adrIDs := req.ADRIDs
	if adrIDs == nil {
		adrIDs = []string{}
	}
	adrsRaw, _ := json.Marshal(adrIDs)

	conn, err := e.store.DB().Conn(ctx)
	if err != nil {
		return Task{}, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Task{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()

	var parentNullable any
	if req.ParentID != "" {
		parentNullable = req.ParentID
	}
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO tasks(
			id, parent_id, repo, title, spec_markdown, status, priority,
			labels_json, scope_paths_json, lease_mode, github_issue_number, github_issue_url,
			adr_ids_json, preferred_harness, created_by_login, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, parentNullable, req.Repo, req.Title, req.SpecMarkdown, StatusPlanned, req.Priority,
		string(labelsRaw), string(scopesRaw), LeaseNone, req.GitHubIssueNumber, strings.TrimSpace(req.GitHubIssueURL),
		string(adrsRaw), strings.TrimSpace(req.PreferredHarness), caller.Login, now, now,
	); err != nil {
		return Task{}, fmt.Errorf("insert task: %w", err)
	}

	for _, depID := range req.DependsOn {
		depID = strings.TrimSpace(depID)
		if depID == "" {
			continue
		}
		if depID == id {
			return Task{}, errors.New("task cannot depend on itself")
		}
		// Ensure dependency exists and does not create a cycle.
		var exists int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(1) FROM tasks WHERE id = ?`, depID).Scan(&exists); err != nil {
			return Task{}, err
		}
		if exists == 0 {
			return Task{}, fmt.Errorf("dependency task %q not found", depID)
		}
		if createsCycle, err := wouldCreateCycle(ctx, conn, id, depID); err != nil {
			return Task{}, err
		} else if createsCycle {
			return Task{}, fmt.Errorf("dependency %s -> %s would create a DAG cycle", id, depID)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT OR IGNORE INTO task_dependencies(task_id, depends_on_task_id) VALUES (?, ?)`,
			id, depID,
		); err != nil {
			return Task{}, err
		}
	}

	if _, err := conn.ExecContext(ctx,
		`INSERT INTO task_activity(task_id, actor_login, kind, body, created_at) VALUES (?, ?, 'created', ?, ?)`,
		id, actorName(caller), fmt.Sprintf("Created task %s (%s)", id, req.Title), now,
	); err != nil {
		return Task{}, err
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Task{}, err
	}
	committed = true
	_ = conn.Close()

	task, err := e.GetTask(ctx, id)
	if err != nil {
		return Task{}, err
	}
	_, _ = e.store.AppendEvent(ctx, -1, "", "task_created", task)
	return task, nil
}

// GetTask loads a single task with its dependencies and active scope locks.
func (e *Engine) GetTask(ctx context.Context, id string) (Task, error) {
	row := e.store.DB().QueryRowContext(ctx, `
		SELECT id, COALESCE(parent_id, ''), repo, title, spec_markdown, status, priority,
		       labels_json, scope_paths_json, claimed_by_uid, COALESCE(claimed_by_login, ''),
		       COALESCE(claimed_by_run_id, ''), lease_mode, COALESCE(lease_expires_at, ''),
		       COALESCE(branch, ''), COALESCE(pr_url, ''),
		       COALESCE(github_issue_number, 0), COALESCE(github_issue_url, ''), COALESCE(adr_ids_json, '[]'),
		       COALESCE(preferred_harness, ''), created_by_login, created_at, updated_at
		FROM tasks WHERE id = ?`, id)
	t, err := scanTask(row)
	if err != nil {
		return Task{}, err
	}
	if err := e.hydrateTask(ctx, &t); err != nil {
		return Task{}, err
	}
	return t, nil
}

// ListTasks lists tasks optionally filtered by repo, status, or label.
func (e *Engine) ListTasks(ctx context.Context, repo, status, label string) ([]Task, error) {
	q := `
		SELECT id, COALESCE(parent_id, ''), repo, title, spec_markdown, status, priority,
		       labels_json, scope_paths_json, claimed_by_uid, COALESCE(claimed_by_login, ''),
		       COALESCE(claimed_by_run_id, ''), lease_mode, COALESCE(lease_expires_at, ''),
		       COALESCE(branch, ''), COALESCE(pr_url, ''),
		       COALESCE(github_issue_number, 0), COALESCE(github_issue_url, ''), COALESCE(adr_ids_json, '[]'),
		       COALESCE(preferred_harness, ''), created_by_login, created_at, updated_at
		FROM tasks WHERE 1=1`
	var args []any
	if repo != "" {
		q += ` AND repo = ?`
		args = append(args, repo)
	}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY priority ASC, created_at ASC`

	rows, err := e.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		if label != "" && !slices.Contains(t.Labels, label) {
			continue
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		if err := e.hydrateTask(ctx, &list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// ListReadyTasks returns unclaimed planned tasks with all dependencies done and zero overlapping active scope locks.
func (e *Engine) ListReadyTasks(ctx context.Context, repo string, requiredLabels []string) ([]Task, error) {
	candidates, err := e.ListTasks(ctx, repo, StatusPlanned, "")
	if err != nil {
		return nil, err
	}
	activeLocks, err := e.ListActiveScopeLocks(ctx, repo)
	if err != nil {
		return nil, err
	}

	var ready []Task
	for _, t := range candidates {
		if t.ClaimedByRunID != "" {
			continue
		}
		if len(requiredLabels) > 0 && !hasAllLabels(t.Labels, requiredLabels) {
			continue
		}
		blocking, err := e.unmetDependencies(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		if len(blocking) > 0 {
			continue
		}
		if hasScopeOverlapWithLocks(t, activeLocks) != nil {
			continue
		}
		ready = append(ready, t)
	}
	return ready, nil
}

// ClaimTask atomically claims a task using SQLite BEGIN IMMEDIATE, checking dependencies and active scope locks across all users.
func (e *Engine) ClaimTask(ctx context.Context, caller Caller, taskID string, leaseTTL time.Duration, branch string) (Task, error) {
	if caller.RunID == "" {
		return Task{}, errors.New("caller run_id is required to claim a task")
	}
	if leaseTTL <= 0 {
		leaseTTL = e.defaultLeaseTTL
	}
	now := e.nowFn()
	nowStr := now.Format(time.RFC3339Nano)
	expStr := now.Add(leaseTTL).Format(time.RFC3339Nano)

	conn, err := e.store.DB().Conn(ctx)
	if err != nil {
		return Task{}, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Task{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()

	row := conn.QueryRowContext(ctx, `
		SELECT id, COALESCE(parent_id, ''), repo, title, spec_markdown, status, priority,
		       labels_json, scope_paths_json, claimed_by_uid, COALESCE(claimed_by_login, ''),
		       COALESCE(claimed_by_run_id, ''), lease_mode, COALESCE(lease_expires_at, ''),
		       COALESCE(branch, ''), COALESCE(pr_url, ''),
		       COALESCE(github_issue_number, 0), COALESCE(github_issue_url, ''), COALESCE(adr_ids_json, '[]'),
		       COALESCE(preferred_harness, ''), created_by_login, created_at, updated_at
		FROM tasks WHERE id = ?`, taskID)
	t, err := scanTask(row)
	if err != nil {
		return Task{}, fmt.Errorf("load task %s: %w", taskID, err)
	}

	if t.ClaimedByRunID != "" {
		return Task{}, &ClaimConflict{
			Type:         "already_claimed",
			Message:      fmt.Sprintf("task %s is already claimed by %s (run %s)", t.ID, t.ClaimedByLogin, t.ClaimedByRunID),
			HeldByTaskID: t.ID,
			HeldByLogin:  t.ClaimedByLogin,
			HeldByRunID:  t.ClaimedByRunID,
		}
	}
	if t.Status != StatusPlanned {
		return Task{}, &ClaimConflict{
			Type:    "invalid_status",
			Message: fmt.Sprintf("task %s is in status %q and cannot be claimed", t.ID, t.Status),
		}
	}

	// Check DAG dependencies inside the same serialized transaction.
	depRows, err := conn.QueryContext(ctx, `
		SELECT d.depends_on_task_id
		FROM task_dependencies d
		JOIN tasks dep ON dep.id = d.depends_on_task_id
		WHERE d.task_id = ? AND dep.status <> ?`, taskID, StatusDone)
	if err != nil {
		return Task{}, err
	}
	var blocking []string
	for depRows.Next() {
		var depID string
		if err := depRows.Scan(&depID); err != nil {
			depRows.Close()
			return Task{}, err
		}
		blocking = append(blocking, depID)
	}
	depRows.Close()
	if len(blocking) > 0 {
		return Task{}, &ClaimConflict{
			Type:          "unmet_dependency",
			Message:       fmt.Sprintf("task %s is blocked by incomplete dependencies: %s", taskID, strings.Join(blocking, ", ")),
			BlockingTasks: blocking,
		}
	}

	// Check bidirectional glob overlap against all active host-wide scope locks.
	lockRows, err := conn.QueryContext(ctx, `
		SELECT l.id, l.task_id, l.run_id, l.owner_uid, l.repo, l.path_glob, l.acquired_at, COALESCE(tk.claimed_by_login, '')
		FROM task_scope_locks l
		LEFT JOIN tasks tk ON tk.id = l.task_id`)
	if err != nil {
		return Task{}, err
	}
	type lockWithOwner struct {
		ScopeLock
		OwnerLogin string
	}
	var active []lockWithOwner
	for lockRows.Next() {
		var item lockWithOwner
		if err := lockRows.Scan(&item.ID, &item.TaskID, &item.RunID, &item.OwnerUID, &item.Repo, &item.PathGlob, &item.AcquiredAt, &item.OwnerLogin); err != nil {
			lockRows.Close()
			return Task{}, err
		}
		active = append(active, item)
	}
	lockRows.Close()

	parsedScopes := make([]ScopeSpec, 0, len(t.ScopePaths))
	for _, raw := range t.ScopePaths {
		sp := ParseScopeSpec(raw, t.Repo)
		parsedScopes = append(parsedScopes, sp)
		for _, held := range active {
			if held.Repo == sp.Repo && GlobsOverlap(sp.PathGlob, held.PathGlob) {
				conflict := &ClaimConflict{
					Type:         "scope_lock_overlap",
					Message:      fmt.Sprintf("scope %s:%s overlaps active lock %s:%s held by task %s (%s)", sp.Repo, sp.PathGlob, held.Repo, held.PathGlob, held.TaskID, held.OwnerLogin),
					HeldByTaskID: held.TaskID,
					HeldByLogin:  held.OwnerLogin,
					HeldByRunID:  held.RunID,
					LockedGlob:   fmt.Sprintf("%s:%s", held.Repo, held.PathGlob),
				}
				return Task{}, conflict
			}
		}
	}

	newLabels := normalizeLabels(t.Labels, StatusPickedUp, caller.Runner)
	labelsRaw, _ := json.Marshal(newLabels)
	finalBranch := t.Branch
	if branch != "" {
		finalBranch = branch
	}

	if _, err := conn.ExecContext(ctx, `
		UPDATE tasks SET
			status = ?,
			labels_json = ?,
			claimed_by_uid = ?,
			claimed_by_login = ?,
			claimed_by_run_id = ?,
			lease_mode = ?,
			lease_expires_at = ?,
			branch = ?,
			updated_at = ?
		WHERE id = ?`,
		StatusPickedUp, string(labelsRaw), caller.UID, caller.Login, caller.RunID,
		LeaseActive, expStr, finalBranch, nowStr, taskID,
	); err != nil {
		return Task{}, err
	}

	for _, sp := range parsedScopes {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO task_scope_locks(task_id, run_id, owner_uid, repo, path_glob, acquired_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			taskID, caller.RunID, caller.UID, sp.Repo, sp.PathGlob, nowStr,
		); err != nil {
			return Task{}, err
		}
	}

	if _, err := conn.ExecContext(ctx, `
		INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
		VALUES (?, ?, 'claimed', ?, ?)`,
		taskID, actorName(caller), fmt.Sprintf("Claimed by %s (run %s, runner %s)", caller.Login, caller.RunID, caller.Runner), nowStr,
	); err != nil {
		return Task{}, err
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Task{}, err
	}
	committed = true
	_ = conn.Close()

	claimed, err := e.GetTask(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	_, _ = e.store.AppendEvent(ctx, -1, caller.RunID, "task_claimed", claimed)
	return claimed, nil
}

// Heartbeat extends the active lease for a task owned by caller.RunID and optionally moves picked_up -> in_progress.
func (e *Engine) Heartbeat(ctx context.Context, caller Caller, taskID, progressNote, stage string) (Task, error) {
	t, err := e.GetTask(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	if err := checkTaskMutationAuth(t, caller); err != nil {
		return Task{}, err
	}

	now := e.nowFn()
	nowStr := now.Format(time.RFC3339Nano)
	expStr := now.Add(e.defaultLeaseTTL).Format(time.RFC3339Nano)

	nextStatus := t.Status
	if nextStatus == StatusPickedUp {
		nextStatus = StatusInProgress
	}
	labels := normalizeLabels(t.Labels, nextStatus, caller.Runner)
	labels = removeLabel(labels, "stale-claim")
	if stage != "" {
		labels = replacePrefixedLabel(labels, "stage:", "stage:"+stage)
	}
	labelsRaw, _ := json.Marshal(labels)

	leaseMode := t.LeaseMode
	if leaseMode == LeaseStale || leaseMode == LeaseNone {
		leaseMode = LeaseActive
	}

	if _, err := e.store.DB().ExecContext(ctx, `
		UPDATE tasks SET status = ?, labels_json = ?, lease_mode = ?, lease_expires_at = ?, updated_at = ?
		WHERE id = ?`,
		nextStatus, string(labelsRaw), leaseMode, expStr, nowStr, taskID,
	); err != nil {
		return Task{}, err
	}
	if progressNote != "" {
		_, _ = e.store.DB().ExecContext(ctx, `
			INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
			VALUES (?, ?, 'progress', ?, ?)`,
			taskID, actorName(caller), progressNote, nowStr,
		)
	}
	return e.GetTask(ctx, taskID)
}

// Transition moves a task to a new workflow status, updates labels, and releases scope locks on terminal states.
func (e *Engine) Transition(ctx context.Context, caller Caller, taskID string, req TransitionReq) (Task, error) {
	if _, ok := statusSystemLabels[req.Status]; !ok {
		return Task{}, fmt.Errorf("invalid target status %q", req.Status)
	}
	t, err := e.GetTask(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	if err := checkTaskMutationAuth(t, caller); err != nil {
		return Task{}, err
	}

	nowStr := e.nowFn().Format(time.RFC3339Nano)
	labels := append([]string(nil), t.Labels...)
	for _, rm := range req.LabelsRemove {
		labels = removeLabel(labels, rm)
	}
	labels = append(labels, req.LabelsAdd...)
	labels = normalizeLabels(labels, req.Status, caller.Runner)
	labelsRaw, _ := json.Marshal(labels)

	leaseMode := t.LeaseMode
	leaseExp := t.LeaseExpiresAt
	branch := t.Branch
	if req.Branch != "" {
		branch = req.Branch
	}
	prURL := t.PRURL
	if req.PRURL != "" {
		prURL = req.PRURL
	}

	releaseLocks := req.Status == StatusDone || req.Status == StatusCancelled || req.Status == StatusPlanned
	if releaseLocks {
		leaseMode = LeaseNone
		leaseExp = ""
	} else if req.Status == StatusBlocked {
		leaseMode = LeaseApprovalHold
	}

	conn, err := e.store.DB().Conn(ctx)
	if err != nil {
		return Task{}, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Task{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()

	if req.Status == StatusPlanned {
		if _, err := conn.ExecContext(ctx, `
			UPDATE tasks SET
				status = ?, labels_json = ?, claimed_by_uid = NULL, claimed_by_login = NULL,
				claimed_by_run_id = NULL, lease_mode = ?, lease_expires_at = NULL,
				branch = ?, pr_url = ?, updated_at = ?
			WHERE id = ?`,
			req.Status, string(labelsRaw), LeaseNone, branch, prURL, nowStr, taskID,
		); err != nil {
			return Task{}, err
		}
	} else {
		if _, err := conn.ExecContext(ctx, `
			UPDATE tasks SET
				status = ?, labels_json = ?, lease_mode = ?, lease_expires_at = ?,
				branch = ?, pr_url = ?, updated_at = ?
			WHERE id = ?`,
			req.Status, string(labelsRaw), leaseMode, nullableStr(leaseExp), branch, prURL, nowStr, taskID,
		); err != nil {
			return Task{}, err
		}
	}

	if releaseLocks {
		if _, err := conn.ExecContext(ctx, `DELETE FROM task_scope_locks WHERE task_id = ?`, taskID); err != nil {
			return Task{}, err
		}
	}

	body := fmt.Sprintf("Transitioned %s -> %s", t.Status, req.Status)
	if req.Summary != "" {
		body += ": " + req.Summary
	}
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
		VALUES (?, ?, 'stage_change', ?, ?)`,
		taskID, actorName(caller), body, nowStr,
	); err != nil {
		return Task{}, err
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Task{}, err
	}
	committed = true
	_ = conn.Close()

	updated, err := e.GetTask(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	_, _ = e.store.AppendEvent(ctx, -1, t.ClaimedByRunID, "task_transitioned", updated)
	return updated, nil
}

// ReleaseTask releases a task's claim and scope locks, returning it to planned while preserving its branch reference.
func (e *Engine) ReleaseTask(ctx context.Context, caller Caller, taskID, reason string, needsHuman bool) (Task, error) {
	req := TransitionReq{
		Status:  StatusPlanned,
		Summary: reason,
	}
	if needsHuman {
		req.LabelsAdd = []string{"needs-human"}
	}
	t, err := e.Transition(ctx, caller, taskID, req)
	if err != nil {
		return Task{}, err
	}
	_, _ = e.store.AppendEvent(ctx, -1, caller.RunID, "task_released", map[string]any{
		"task_id": taskID,
		"reason":  reason,
		"actor":   actorName(caller),
	})
	return t, nil
}

// SetApprovalHold pauses or resumes TTL expiration on any task currently leased by runID.
func (e *Engine) SetApprovalHold(ctx context.Context, runID string, holding bool) error {
	rows, err := e.store.DB().QueryContext(ctx, `SELECT id FROM tasks WHERE claimed_by_run_id = ?`, runID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	now := e.nowFn()
	nowStr := now.Format(time.RFC3339Nano)
	for _, id := range ids {
		t, err := e.GetTask(ctx, id)
		if err != nil {
			continue
		}
		if holding {
			labels := normalizeLabels(append(t.Labels, "needs-human"), StatusBlocked, "")
			raw, _ := json.Marshal(labels)
			_, _ = e.store.DB().ExecContext(ctx, `
				UPDATE tasks SET status = ?, labels_json = ?, lease_mode = ?, updated_at = ?
				WHERE id = ?`, StatusBlocked, string(raw), LeaseApprovalHold, nowStr, id)
		} else {
			labels := removeLabel(t.Labels, "needs-human")
			labels = normalizeLabels(labels, StatusInProgress, "")
			raw, _ := json.Marshal(labels)
			expStr := now.Add(e.defaultLeaseTTL).Format(time.RFC3339Nano)
			_, _ = e.store.DB().ExecContext(ctx, `
				UPDATE tasks SET status = ?, labels_json = ?, lease_mode = ?, lease_expires_at = ?, updated_at = ?
				WHERE id = ?`, StatusInProgress, string(raw), LeaseActive, expStr, nowStr, id)
		}
	}
	return nil
}

// OnModelFailover preserves the task lease and swaps runner:* labels seamlessly across failover.
func (e *Engine) OnModelFailover(ctx context.Context, runID, fromRunner, toRunner string) error {
	rows, err := e.store.DB().QueryContext(ctx, `SELECT id FROM tasks WHERE claimed_by_run_id = ?`, runID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	now := e.nowFn()
	nowStr := now.Format(time.RFC3339Nano)
	expStr := now.Add(e.defaultLeaseTTL).Format(time.RFC3339Nano)
	for _, id := range ids {
		t, err := e.GetTask(ctx, id)
		if err != nil {
			continue
		}
		labels := normalizeLabels(t.Labels, t.Status, toRunner)
		raw, _ := json.Marshal(labels)
		_, _ = e.store.DB().ExecContext(ctx, `
			UPDATE tasks SET labels_json = ?, lease_expires_at = ?, updated_at = ? WHERE id = ?`,
			string(raw), expStr, nowStr, id)
		_, _ = e.store.DB().ExecContext(ctx, `
			INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
			VALUES (?, ?, 'failover', ?, ?)`,
			id, fmt.Sprintf("agent:%s:%s", toRunner, runID),
			fmt.Sprintf("Preserved task lease & scope locks across failover (%s -> %s)", fromRunner, toRunner), nowStr)
	}
	return nil
}

// CheckScopeDrift verifies whether changedFiles in runID touch paths locked by another active task on the same repo.
func (e *Engine) CheckScopeDrift(ctx context.Context, runID, repo string, changedFiles []string) ([]DriftConflict, error) {
	locks, err := e.ListActiveScopeLocks(ctx, repo)
	if err != nil {
		return nil, err
	}
	var conflicts []DriftConflict
	for _, f := range changedFiles {
		nf := NormalizeGlob(f)
		for _, lock := range locks {
			if lock.RunID == runID {
				continue
			}
			if MatchGlob(lock.PathGlob, nf) {
				conflicts = append(conflicts, DriftConflict{
					File:         nf,
					HeldByTaskID: lock.TaskID,
					HeldByRunID:  lock.RunID,
					LockedGlob:   lock.PathGlob,
				})
			}
		}
	}
	if len(conflicts) > 0 {
		// Tag any task owned by runID with scope-drift.
		rows, err := e.store.DB().QueryContext(ctx, `SELECT id FROM tasks WHERE claimed_by_run_id = ?`, runID)
		if err == nil {
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			nowStr := e.nowFn().Format(time.RFC3339Nano)
			for _, id := range ids {
				if t, err := e.GetTask(ctx, id); err == nil {
					labels := addUniqueLabel(t.Labels, "scope-drift")
					raw, _ := json.Marshal(labels)
					_, _ = e.store.DB().ExecContext(ctx, `UPDATE tasks SET labels_json = ?, updated_at = ? WHERE id = ?`, string(raw), nowStr, id)
					_, _ = e.store.DB().ExecContext(ctx, `
						INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
						VALUES (?, 'system', 'scope_drift', ?, ?)`,
						id, fmt.Sprintf("Detected %d file(s) overlapping other active scope locks", len(conflicts)), nowStr)
				}
			}
		}
	}
	return conflicts, nil
}

// SweepStaleLeases marks expired active leases as stale (strictly ignoring approval_hold leases).
func (e *Engine) SweepStaleLeases(ctx context.Context) ([]Task, error) {
	now := e.nowFn()
	nowStr := now.Format(time.RFC3339Nano)
	rows, err := e.store.DB().QueryContext(ctx, `
		SELECT id, COALESCE(lease_expires_at, '')
		FROM tasks
		WHERE lease_mode = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <> ''`, LeaseActive)
	if err != nil {
		return nil, err
	}
	var expiredIDs []string
	for rows.Next() {
		var id, expStr string
		if err := rows.Scan(&id, &expStr); err != nil {
			rows.Close()
			return nil, err
		}
		exp, err := time.Parse(time.RFC3339Nano, expStr)
		if err != nil {
			exp, err = time.Parse(time.RFC3339, expStr)
		}
		if err == nil && now.After(exp) {
			expiredIDs = append(expiredIDs, id)
		}
	}
	rows.Close()

	var marked []Task
	for _, id := range expiredIDs {
		t, err := e.GetTask(ctx, id)
		if err != nil {
			continue
		}
		labels := addUniqueLabel(t.Labels, "stale-claim")
		raw, _ := json.Marshal(labels)
		if _, err := e.store.DB().ExecContext(ctx, `
			UPDATE tasks SET lease_mode = ?, labels_json = ?, updated_at = ? WHERE id = ?`,
			LeaseStale, string(raw), nowStr, id,
		); err != nil {
			continue
		}
		updated, err := e.GetTask(ctx, id)
		if err == nil {
			marked = append(marked, updated)
			_, _ = e.store.AppendEvent(ctx, -1, updated.ClaimedByRunID, "task_lease_stale", updated)
		}
	}
	return marked, nil
}

// ListActiveScopeLocks returns all active host-wide scope locks (optionally filtered by repo).
func (e *Engine) ListActiveScopeLocks(ctx context.Context, repo string) ([]ScopeLock, error) {
	q := `SELECT id, task_id, run_id, owner_uid, repo, path_glob, acquired_at FROM task_scope_locks`
	var args []any
	if repo != "" {
		q += ` WHERE repo = ?`
		args = append(args, repo)
	}
	q += ` ORDER BY id ASC`
	rows, err := e.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScopeLock
	for rows.Next() {
		var l ScopeLock
		if err := rows.Scan(&l.ID, &l.TaskID, &l.RunID, &l.OwnerUID, &l.Repo, &l.PathGlob, &l.AcquiredAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListActivity returns chronological activity entries for a task.
func (e *Engine) ListActivity(ctx context.Context, taskID string) ([]ActivityEntry, error) {
	rows, err := e.store.DB().QueryContext(ctx, `
		SELECT id, task_id, actor_login, kind, body, created_at
		FROM task_activity WHERE task_id = ? ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActivityEntry
	for rows.Next() {
		var a ActivityEntry
		if err := rows.Scan(&a.ID, &a.TaskID, &a.ActorLogin, &a.Kind, &a.Body, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddComment appends a human or agent note to a task's activity stream.
func (e *Engine) AddComment(ctx context.Context, caller Caller, taskID, body string) (ActivityEntry, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return ActivityEntry{}, errors.New("comment body is required")
	}
	if _, err := e.GetTask(ctx, taskID); err != nil {
		return ActivityEntry{}, err
	}
	nowStr := e.nowFn().Format(time.RFC3339Nano)
	actor := actorName(caller)
	res, err := e.store.DB().ExecContext(ctx, `
		INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
		VALUES (?, ?, 'comment', ?, ?)`, taskID, actor, body, nowStr)
	if err != nil {
		return ActivityEntry{}, err
	}
	id, _ := res.LastInsertId()
	entry := ActivityEntry{
		ID:         id,
		TaskID:     taskID,
		ActorLogin: actor,
		Kind:       "comment",
		Body:       body,
		CreatedAt:  nowStr,
	}
	_, _ = e.store.AppendEvent(ctx, -1, "", "task_commented", entry)
	return entry, nil
}

// UpdateTask updates title, spec, priority, labels, scope_paths, and DAG dependencies with cycle protection.
func (e *Engine) UpdateTask(ctx context.Context, caller Caller, taskID string, req UpdateTaskReq) (Task, error) {
	t, err := e.GetTask(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	if !caller.IsHuman && !caller.IsAdmin && t.ClaimedByRunID != caller.RunID {
		return Task{}, errors.New("unauthorized: only humans or the owning run may edit task details")
	}

	title := t.Title
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		title = strings.TrimSpace(*req.Title)
	}
	spec := t.SpecMarkdown
	if req.SpecMarkdown != nil {
		spec = *req.SpecMarkdown
	}
	prio := t.Priority
	if req.Priority != nil && *req.Priority >= 0 && *req.Priority <= 4 {
		prio = *req.Priority
	}
	labels := t.Labels
	if req.UpdateLabels || req.Labels != nil {
		labels = normalizeLabels(req.Labels, t.Status, "")
	}
	scopes := t.ScopePaths
	if req.UpdateScopes || req.ScopePaths != nil {
		scopes = make([]string, 0, len(req.ScopePaths))
		for _, raw := range req.ScopePaths {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			sp := ParseScopeSpec(raw, t.Repo)
			scopes = append(scopes, fmt.Sprintf("%s:%s", sp.Repo, sp.PathGlob))
		}
	}

	ghNum := t.GitHubIssueNumber
	if req.GitHubIssueNumber != nil {
		ghNum = *req.GitHubIssueNumber
	}
	ghURL := t.GitHubIssueURL
	if req.GitHubIssueURL != nil {
		ghURL = strings.TrimSpace(*req.GitHubIssueURL)
	}
	adrs := t.ADRIDs
	if req.UpdateADRs || req.ADRIDs != nil {
		adrs = req.ADRIDs
		if adrs == nil {
			adrs = []string{}
		}
	}

	prefHarness := t.PreferredHarness
	if req.PreferredHarness != nil {
		prefHarness = strings.TrimSpace(*req.PreferredHarness)
	}

	labelsRaw, _ := json.Marshal(labels)
	scopesRaw, _ := json.Marshal(scopes)
	adrsRaw, _ := json.Marshal(adrs)
	nowStr := e.nowFn().Format(time.RFC3339Nano)

	conn, err := e.store.DB().Conn(ctx)
	if err != nil {
		return Task{}, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Task{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()

	if _, err := conn.ExecContext(ctx, `
		UPDATE tasks SET title = ?, spec_markdown = ?, priority = ?, labels_json = ?, scope_paths_json = ?,
		                 github_issue_number = ?, github_issue_url = ?, adr_ids_json = ?, preferred_harness = ?, updated_at = ?
		WHERE id = ?`,
		title, spec, prio, string(labelsRaw), string(scopesRaw), ghNum, ghURL, string(adrsRaw), prefHarness, nowStr, taskID,
	); err != nil {
		return Task{}, err
	}

	// Update active scope locks if task is currently claimed and scopes changed.
	if (req.UpdateScopes || req.ScopePaths != nil) && t.ClaimedByRunID != "" && t.ClaimedByUID != nil {
		if _, err := conn.ExecContext(ctx, `DELETE FROM task_scope_locks WHERE task_id = ?`, taskID); err != nil {
			return Task{}, err
		}
		for _, raw := range scopes {
			sp := ParseScopeSpec(raw, t.Repo)
			if _, err := conn.ExecContext(ctx, `
				INSERT INTO task_scope_locks(task_id, run_id, owner_uid, repo, path_glob, acquired_at)
				VALUES (?, ?, ?, ?, ?, ?)`,
				taskID, t.ClaimedByRunID, *t.ClaimedByUID, sp.Repo, sp.PathGlob, nowStr,
			); err != nil {
				return Task{}, err
			}
		}
	}

	if req.UpdateDeps || req.DependsOn != nil {
		if _, err := conn.ExecContext(ctx, `DELETE FROM task_dependencies WHERE task_id = ?`, taskID); err != nil {
			return Task{}, err
		}
		for _, depID := range req.DependsOn {
			depID = strings.TrimSpace(depID)
			if depID == "" {
				continue
			}
			if depID == taskID {
				return Task{}, errors.New("task cannot depend on itself")
			}
			var exists int
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(1) FROM tasks WHERE id = ?`, depID).Scan(&exists); err != nil {
				return Task{}, err
			}
			if exists == 0 {
				return Task{}, fmt.Errorf("dependency task %q not found", depID)
			}
			if cyc, err := wouldCreateCycle(ctx, conn, taskID, depID); err != nil {
				return Task{}, err
			} else if cyc {
				return Task{}, fmt.Errorf("dependency %s -> %s would create a DAG cycle", taskID, depID)
			}
			if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO task_dependencies(task_id, depends_on_task_id) VALUES (?, ?)`, taskID, depID); err != nil {
				return Task{}, err
			}
		}
	}

	_, _ = conn.ExecContext(ctx, `
		INSERT INTO task_activity(task_id, actor_login, kind, body, created_at)
		VALUES (?, ?, 'updated', 'Updated task specification/metadata', ?)`,
		taskID, actorName(caller), nowStr)

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Task{}, err
	}
	committed = true
	_ = conn.Close()

	updated, err := e.GetTask(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	_, _ = e.store.AppendEvent(ctx, -1, "", "task_updated", updated)
	return updated, nil
}

// ListSubtasks returns direct child tasks of parentID.
func (e *Engine) ListSubtasks(ctx context.Context, parentID string) ([]Task, error) {
	rows, err := e.store.DB().QueryContext(ctx, `
		SELECT id, COALESCE(parent_id, ''), repo, title, spec_markdown, status, priority,
		       labels_json, scope_paths_json, claimed_by_uid, COALESCE(claimed_by_login, ''),
		       COALESCE(claimed_by_run_id, ''), lease_mode, COALESCE(lease_expires_at, ''),
		       COALESCE(branch, ''), COALESCE(pr_url, ''),
		       COALESCE(github_issue_number, 0), COALESCE(github_issue_url, ''), COALESCE(adr_ids_json, '[]'),
		       COALESCE(preferred_harness, ''), created_by_login, created_at, updated_at
		FROM tasks WHERE parent_id = ? ORDER BY priority ASC, created_at ASC`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		_ = e.hydrateTask(ctx, &out[i])
	}
	return out, nil
}

// DeleteTask deletes an unclaimed/cancelled/done task (humans or admins only).
func (e *Engine) DeleteTask(ctx context.Context, caller Caller, taskID string) error {
	if !caller.IsHuman && !caller.IsAdmin {
		return errors.New("only humans may delete tasks")
	}
	t, err := e.GetTask(ctx, taskID)
	if err != nil {
		return err
	}
	if t.ClaimedByRunID != "" && t.Status != StatusDone && t.Status != StatusCancelled && !caller.IsAdmin {
		return errors.New("release active task lease before deleting")
	}
	_, err = e.store.DB().ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, taskID)
	if err == nil {
		_, _ = e.store.AppendEvent(ctx, -1, "", "task_deleted", map[string]string{"task_id": taskID})
	}
	return err
}

func (e *Engine) hydrateTask(ctx context.Context, t *Task) error {
	depRows, err := e.store.DB().QueryContext(ctx, `SELECT depends_on_task_id FROM task_dependencies WHERE task_id = ? ORDER BY depends_on_task_id`, t.ID)
	if err != nil {
		return err
	}
	t.DependsOn = []string{}
	for depRows.Next() {
		var dep string
		if err := depRows.Scan(&dep); err != nil {
			depRows.Close()
			return err
		}
		t.DependsOn = append(t.DependsOn, dep)
	}
	depRows.Close()

	lockRows, err := e.store.DB().QueryContext(ctx, `
		SELECT id, task_id, run_id, owner_uid, repo, path_glob, acquired_at
		FROM task_scope_locks WHERE task_id = ? ORDER BY id ASC`, t.ID)
	if err != nil {
		return err
	}
	t.ActiveLocks = []ScopeLock{}
	for lockRows.Next() {
		var l ScopeLock
		if err := lockRows.Scan(&l.ID, &l.TaskID, &l.RunID, &l.OwnerUID, &l.Repo, &l.PathGlob, &l.AcquiredAt); err != nil {
			lockRows.Close()
			return err
		}
		t.ActiveLocks = append(t.ActiveLocks, l)
	}
	lockRows.Close()
	return nil
}

func (e *Engine) unmetDependencies(ctx context.Context, taskID string) ([]string, error) {
	rows, err := e.store.DB().QueryContext(ctx, `
		SELECT d.depends_on_task_id
		FROM task_dependencies d
		JOIN tasks dep ON dep.id = d.depends_on_task_id
		WHERE d.task_id = ? AND dep.status <> ?`, taskID, StatusDone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func hasScopeOverlapWithLocks(t Task, locks []ScopeLock) *ScopeLock {
	for _, raw := range t.ScopePaths {
		sp := ParseScopeSpec(raw, t.Repo)
		for i := range locks {
			if locks[i].Repo == sp.Repo && GlobsOverlap(sp.PathGlob, locks[i].PathGlob) {
				return &locks[i]
			}
		}
	}
	return nil
}

func wouldCreateCycle(ctx context.Context, conn *sql.Conn, taskID, dependsOnID string) (bool, error) {
	visited := map[string]bool{}
	stack := []string{dependsOnID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if curr == taskID {
			return true, nil
		}
		if visited[curr] {
			continue
		}
		visited[curr] = true
		rows, err := conn.QueryContext(ctx, `SELECT depends_on_task_id FROM task_dependencies WHERE task_id = ?`, curr)
		if err != nil {
			return false, err
		}
		for rows.Next() {
			var next string
			if err := rows.Scan(&next); err != nil {
				rows.Close()
				return false, err
			}
			stack = append(stack, next)
		}
		rows.Close()
	}
	return false, nil
}

func checkTaskMutationAuth(t Task, caller Caller) error {
	if caller.IsAdmin {
		return nil
	}
	if t.ClaimedByRunID == "" {
		if caller.IsHuman {
			return nil
		}
		return fmt.Errorf("task %s is not claimed by run %s", t.ID, caller.RunID)
	}
	if caller.IsHuman && t.ClaimedByUID != nil && *t.ClaimedByUID == caller.UID {
		return nil
	}
	if caller.RunID != "" && t.ClaimedByRunID == caller.RunID {
		return nil
	}
	return fmt.Errorf("unauthorized: task %s is owned by %s (run %s)", t.ID, t.ClaimedByLogin, t.ClaimedByRunID)
}

func actorName(c Caller) string {
	if c.IsHuman || c.RunID == "" {
		return c.Login
	}
	runner := c.Runner
	if runner == "" {
		runner = "agent"
	}
	return fmt.Sprintf("agent:%s:%s", runner, c.RunID)
}

func normalizeLabels(existing []string, status, runner string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, l := range existing {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		// Strip previous status labels.
		isStatus := false
		for _, sl := range statusSystemLabels {
			if l == sl {
				isStatus = true
				break
			}
		}
		if isStatus {
			continue
		}
		if runner != "" && strings.HasPrefix(l, "runner:") {
			continue
		}
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	if sl, ok := statusSystemLabels[status]; ok && !seen[sl] {
		out = append([]string{sl}, out...)
		seen[sl] = true
	}
	if runner != "" {
		rl := "runner:" + runner
		if !seen[rl] {
			out = append(out, rl)
		}
	}
	return out
}

func addUniqueLabel(labels []string, label string) []string {
	if slices.Contains(labels, label) {
		return labels
	}
	return append(labels, label)
}

func removeLabel(labels []string, target string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if l != target {
			out = append(out, l)
		}
	}
	return out
}

func replacePrefixedLabel(labels []string, prefix, replacement string) []string {
	out := make([]string, 0, len(labels)+1)
	for _, l := range labels {
		if !strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return append(out, replacement)
}

func hasAllLabels(have, need []string) bool {
	for _, n := range need {
		if !slices.Contains(have, n) {
			return false
		}
	}
	return true
}

func nullableStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type taskScanner interface {
	Scan(dest ...any) error
}

// TasksScopeOverlap reports whether two tasks declare overlapping file/module scope globs in the same repo.
func TasksScopeOverlap(a, b Task) bool {
	for _, ra := range a.ScopePaths {
		sa := ParseScopeSpec(ra, a.Repo)
		for _, rb := range b.ScopePaths {
			sb := ParseScopeSpec(rb, b.Repo)
			if sa.Repo == sb.Repo && GlobsOverlap(sa.PathGlob, sb.PathGlob) {
				return true
			}
		}
	}
	return false
}

func taskRequiresHumanTriage(t Task) bool {
	for _, l := range t.Labels {
		low := strings.ToLower(strings.TrimSpace(l))
		if low == "needs-human" || low == "owner-review" {
			return true
		}
	}
	return false
}

// ComputeParallelWave selects a greedy maximal conflict-free set of ready tasks that can be
// launched simultaneously in isolated herdr/tmux worktrees with zero scope-lock collisions.
// Tasks labeled `needs-human` or `owner-review` are excluded until a human approves them.
func (e *Engine) ComputeParallelWave(ctx context.Context, repo string, maxTasks int) ([]Task, error) {
	ready, err := e.ListReadyTasks(ctx, repo, nil)
	if err != nil {
		return nil, err
	}
	if maxTasks <= 0 {
		maxTasks = 4
	}
	var wave []Task
	for _, cand := range ready {
		if len(wave) >= maxTasks {
			break
		}
		if taskRequiresHumanTriage(cand) {
			continue
		}
		conflict := false
		for _, chosen := range wave {
			if TasksScopeOverlap(cand, chosen) {
				conflict = true
				break
			}
		}
		if !conflict {
			wave = append(wave, cand)
		}
	}
	return wave, nil
}

func scanTask(rs taskScanner) (Task, error) {
	var t Task
	var labelsRaw, scopesRaw, adrsRaw string
	var uid sql.NullInt64
	err := rs.Scan(
		&t.ID, &t.ParentID, &t.Repo, &t.Title, &t.SpecMarkdown, &t.Status, &t.Priority,
		&labelsRaw, &scopesRaw, &uid, &t.ClaimedByLogin, &t.ClaimedByRunID,
		&t.LeaseMode, &t.LeaseExpiresAt, &t.Branch, &t.PRURL,
		&t.GitHubIssueNumber, &t.GitHubIssueURL, &adrsRaw, &t.PreferredHarness,
		&t.CreatedByLogin, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return Task{}, err
	}
	if uid.Valid {
		v := int(uid.Int64)
		t.ClaimedByUID = &v
	}
	_ = json.Unmarshal([]byte(labelsRaw), &t.Labels)
	_ = json.Unmarshal([]byte(scopesRaw), &t.ScopePaths)
	_ = json.Unmarshal([]byte(adrsRaw), &t.ADRIDs)
	if t.Labels == nil {
		t.Labels = []string{}
	}
	if t.ScopePaths == nil {
		t.ScopePaths = []string{}
	}
	if t.ADRIDs == nil {
		t.ADRIDs = []string{}
	}
	return t, nil
}
