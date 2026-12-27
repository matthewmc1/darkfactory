package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// AutomationSessionEntry records one chronological step inside an automation's context session
// (context seeding, execution, verification, adversarial review, Orca handoff, delivery, or human review).
type AutomationSessionEntry struct {
	TS      string `json:"ts"`
	Stage   string `json:"stage"` // context_seeded | execution | verification | adversarial_review | orca_handoff | delivery | human_review | error
	Actor   string `json:"actor"`
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
}

// DeliveryArtifact links a concrete output produced or updated by an automation session.
type DeliveryArtifact struct {
	Kind  string `json:"kind"` // pr | issue | orca_workspace | branch | commit | incident
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
	Ref   string `json:"ref,omitempty"`
}

// AutomationSession is the unified reviewable context, execution transcript, and delivery record
// created for every automation run and shared with all desktop and mobile clients.
type AutomationSession struct {
	ID                string                   `json:"id"`
	Kind              string                   `json:"kind"` // worker_job | pr_review | planner | sre_triage | orca_handoff
	RepoName          string                   `json:"repo_name"`
	AppName           string                   `json:"app_name,omitempty"`
	Title             string                   `json:"title"`
	TriggerSource     string                   `json:"trigger_source"`
	Runner            string                   `json:"runner,omitempty"`
	WorkerID          string                   `json:"worker_id,omitempty"`
	JobID             string                   `json:"job_id,omitempty"`
	PRReviewID        string                   `json:"pr_review_id,omitempty"`
	PRNumber          int                      `json:"pr_number,omitempty"`
	PRURL             string                   `json:"pr_url,omitempty"`
	IssueNumber       int                      `json:"issue_number,omitempty"`
	IssueURL          string                   `json:"issue_url,omitempty"`
	Branch            string                   `json:"branch,omitempty"`
	OrcaWorkspaceID   string                   `json:"orca_workspace_id,omitempty"`
	OrcaSessionID     string                   `json:"orca_session_id,omitempty"`
	ContextPrompt     string                   `json:"context_prompt,omitempty"`
	ObjectiveSnapshot string                   `json:"objective_snapshot,omitempty"`
	Transcript        []AutomationSessionEntry `json:"transcript"`
	DeliveryStatus    string                   `json:"delivery_status"` // in_progress | awaiting_review | changes_requested | delivered | failed
	DeliverySummary   string                   `json:"delivery_summary,omitempty"`
	DeliveryArtifacts []DeliveryArtifact       `json:"delivery_artifacts"`
	ReviewState       string                   `json:"review_state"` // pending | approved | changes_requested | auto_delivered
	ReviewedBy        string                   `json:"reviewed_by,omitempty"`
	ReviewNote        string                   `json:"review_note,omitempty"`
	ReviewedAt        string                   `json:"reviewed_at,omitempty"`
	StartedAt         string                   `json:"started_at"`
	CompletedAt       string                   `json:"completed_at,omitempty"`
	UpdatedAt         string                   `json:"updated_at"`
}

const automationSessionSelect = `
	SELECT id, kind, repo_name, app_name, title, trigger_source, runner, worker_id,
		job_id, pr_review_id, pr_number, pr_url, issue_number, issue_url, branch,
		orca_workspace_id, orca_session_id, context_prompt, objective_snapshot,
		transcript_json, delivery_status, delivery_summary, delivery_artifacts,
		review_state, reviewed_by, review_note, reviewed_at, started_at, completed_at, updated_at
	FROM automation_sessions
`

func scanAutomationSession(s rowScanner) (AutomationSession, error) {
	var out AutomationSession
	var transcriptRaw, artifactsRaw string
	err := s.Scan(
		&out.ID, &out.Kind, &out.RepoName, &out.AppName, &out.Title, &out.TriggerSource, &out.Runner, &out.WorkerID,
		&out.JobID, &out.PRReviewID, &out.PRNumber, &out.PRURL, &out.IssueNumber, &out.IssueURL, &out.Branch,
		&out.OrcaWorkspaceID, &out.OrcaSessionID, &out.ContextPrompt, &out.ObjectiveSnapshot,
		&transcriptRaw, &out.DeliveryStatus, &out.DeliverySummary, &artifactsRaw,
		&out.ReviewState, &out.ReviewedBy, &out.ReviewNote, &out.ReviewedAt, &out.StartedAt, &out.CompletedAt, &out.UpdatedAt,
	)
	if err != nil {
		return AutomationSession{}, err
	}
	_ = json.Unmarshal([]byte(transcriptRaw), &out.Transcript)
	_ = json.Unmarshal([]byte(artifactsRaw), &out.DeliveryArtifacts)
	if out.Transcript == nil {
		out.Transcript = []AutomationSessionEntry{}
	}
	if out.DeliveryArtifacts == nil {
		out.DeliveryArtifacts = []DeliveryArtifact{}
	}
	return out, nil
}

// UpsertAutomationSession persists an automation context session and broadcasts a live control-plane event.
func (s *Store) UpsertAutomationSession(ctx context.Context, sess AutomationSession) (AutomationSession, error) {
	now := NowUTC()
	if strings.TrimSpace(sess.ID) == "" {
		sess.ID = NewID("asess")
	}
	if strings.TrimSpace(sess.TriggerSource) == "" {
		sess.TriggerSource = "factory_loop"
	}
	if strings.TrimSpace(sess.DeliveryStatus) == "" {
		sess.DeliveryStatus = "in_progress"
	}
	if strings.TrimSpace(sess.ReviewState) == "" {
		sess.ReviewState = "pending"
	}
	if strings.TrimSpace(sess.StartedAt) == "" {
		sess.StartedAt = now
	}
	sess.UpdatedAt = now
	if sess.Transcript == nil {
		sess.Transcript = []AutomationSessionEntry{}
	}
	if len(sess.Transcript) > 60 {
		sess.Transcript = sess.Transcript[len(sess.Transcript)-60:]
	}
	if sess.DeliveryArtifacts == nil {
		sess.DeliveryArtifacts = []DeliveryArtifact{}
	}
	// Cap prompt/snapshot sizes to keep SQLite rows fast for mobile clients.
	if len(sess.ContextPrompt) > 12000 {
		sess.ContextPrompt = sess.ContextPrompt[:12000] + "\n...[truncated]"
	}
	if len(sess.ObjectiveSnapshot) > 4000 {
		sess.ObjectiveSnapshot = sess.ObjectiveSnapshot[:4000] + "\n...[truncated]"
	}

	transcriptJSON, _ := json.Marshal(sess.Transcript)
	artifactsJSON, _ := json.Marshal(sess.DeliveryArtifacts)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO automation_sessions (
			id, kind, repo_name, app_name, title, trigger_source, runner, worker_id,
			job_id, pr_review_id, pr_number, pr_url, issue_number, issue_url, branch,
			orca_workspace_id, orca_session_id, context_prompt, objective_snapshot,
			transcript_json, delivery_status, delivery_summary, delivery_artifacts,
			review_state, reviewed_by, review_note, reviewed_at, started_at, completed_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind = excluded.kind,
			repo_name = excluded.repo_name,
			app_name = excluded.app_name,
			title = excluded.title,
			trigger_source = excluded.trigger_source,
			runner = excluded.runner,
			worker_id = excluded.worker_id,
			job_id = excluded.job_id,
			pr_review_id = excluded.pr_review_id,
			pr_number = excluded.pr_number,
			pr_url = excluded.pr_url,
			issue_number = excluded.issue_number,
			issue_url = excluded.issue_url,
			branch = excluded.branch,
			orca_workspace_id = excluded.orca_workspace_id,
			orca_session_id = excluded.orca_session_id,
			context_prompt = excluded.context_prompt,
			objective_snapshot = excluded.objective_snapshot,
			transcript_json = excluded.transcript_json,
			delivery_status = excluded.delivery_status,
			delivery_summary = excluded.delivery_summary,
			delivery_artifacts = excluded.delivery_artifacts,
			review_state = excluded.review_state,
			reviewed_by = excluded.reviewed_by,
			review_note = excluded.review_note,
			reviewed_at = excluded.reviewed_at,
			completed_at = excluded.completed_at,
			updated_at = excluded.updated_at
	`,
		sess.ID, sess.Kind, sess.RepoName, sess.AppName, sess.Title, sess.TriggerSource, sess.Runner, sess.WorkerID,
		sess.JobID, sess.PRReviewID, sess.PRNumber, sess.PRURL, sess.IssueNumber, sess.IssueURL, sess.Branch,
		sess.OrcaWorkspaceID, sess.OrcaSessionID, sess.ContextPrompt, sess.ObjectiveSnapshot,
		string(transcriptJSON), sess.DeliveryStatus, sess.DeliverySummary, string(artifactsJSON),
		sess.ReviewState, sess.ReviewedBy, sess.ReviewNote, sess.ReviewedAt, sess.StartedAt, sess.CompletedAt, sess.UpdatedAt,
	)
	if err != nil {
		return AutomationSession{}, err
	}
	_, _ = s.AppendEvent(ctx, 0, "", "automation_session_updated", map[string]any{
		"session_id":      sess.ID,
		"kind":            sess.Kind,
		"repo_name":       sess.RepoName,
		"app_name":        sess.AppName,
		"delivery_status": sess.DeliveryStatus,
		"review_state":    sess.ReviewState,
	})
	return sess, nil
}

func (s *Store) GetAutomationSession(ctx context.Context, id string) (AutomationSession, error) {
	row := s.db.QueryRowContext(ctx, automationSessionSelect+` WHERE id = ?`, strings.TrimSpace(id))
	return scanAutomationSession(row)
}

func (s *Store) FindAutomationSessionByJob(ctx context.Context, jobID string) (AutomationSession, error) {
	if strings.TrimSpace(jobID) == "" {
		return AutomationSession{}, sql.ErrNoRows
	}
	row := s.db.QueryRowContext(ctx, automationSessionSelect+` WHERE job_id = ? ORDER BY updated_at DESC LIMIT 1`, strings.TrimSpace(jobID))
	return scanAutomationSession(row)
}

func (s *Store) FindAutomationSessionByPR(ctx context.Context, repoName string, prNumber int) (AutomationSession, error) {
	if strings.TrimSpace(repoName) == "" || prNumber <= 0 {
		return AutomationSession{}, sql.ErrNoRows
	}
	row := s.db.QueryRowContext(ctx, automationSessionSelect+` WHERE repo_name = ? AND pr_number = ? ORDER BY updated_at DESC LIMIT 1`, strings.TrimSpace(repoName), prNumber)
	return scanAutomationSession(row)
}

func (s *Store) FindAutomationSessionByIssue(ctx context.Context, repoName string, issueNumber int) (AutomationSession, error) {
	if strings.TrimSpace(repoName) == "" || issueNumber <= 0 {
		return AutomationSession{}, sql.ErrNoRows
	}
	row := s.db.QueryRowContext(ctx, automationSessionSelect+` WHERE repo_name = ? AND issue_number = ? ORDER BY updated_at DESC LIMIT 1`, strings.TrimSpace(repoName), issueNumber)
	return scanAutomationSession(row)
}

// ListAutomationSessions queries reviewable automation sessions filtered by repo, app workspace, delivery status, or review state.
func (s *Store) ListAutomationSessions(ctx context.Context, repoName, appName, deliveryStatus, reviewState string, limit int) ([]AutomationSession, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := automationSessionSelect + ` WHERE 1=1`
	var args []any
	if strings.TrimSpace(repoName) != "" {
		q += ` AND repo_name = ?`
		args = append(args, strings.TrimSpace(repoName))
	}
	if strings.TrimSpace(appName) != "" {
		q += ` AND app_name = ?`
		args = append(args, strings.TrimSpace(appName))
	}
	if strings.TrimSpace(deliveryStatus) != "" {
		q += ` AND delivery_status = ?`
		args = append(args, strings.TrimSpace(deliveryStatus))
	}
	if strings.TrimSpace(reviewState) != "" {
		q += ` AND review_state = ?`
		args = append(args, strings.TrimSpace(reviewState))
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AutomationSession{}
	for rows.Next() {
		item, err := scanAutomationSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AppendSessionArtifact adds or deduplicates a delivery artifact by (kind, ref/url) cleanly.
func AppendSessionArtifact(list []DeliveryArtifact, item DeliveryArtifact) []DeliveryArtifact {
	for i := range list {
		if list[i].Kind == item.Kind && ((item.URL != "" && list[i].URL == item.URL) || (item.Ref != "" && list[i].Ref == item.Ref)) {
			list[i] = item
			return list
		}
	}
	return append(list, item)
}
