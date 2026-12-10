package store

import (
	"context"
	"encoding/json"
	"errors"
)

// ChangeUnit represents a stable Change-ID patch on a stacked diff graph feeding the Speculative Merge Train.
type ChangeUnit struct {
	ID              string         `json:"id"`
	ChangeID        string         `json:"change_id"`
	StackID         string         `json:"stack_id,omitempty"`
	ParentChangeID  string         `json:"parent_change_id,omitempty"`
	RepoName        string         `json:"repo_name"`
	TaskID          string         `json:"task_id,omitempty"`
	RunID           string         `json:"run_id,omitempty"`
	Title           string         `json:"title"`
	IntentSummary   string         `json:"intent_summary"`
	AuthorHarness   string         `json:"author_harness"`
	ReviewerHarness string         `json:"reviewer_harness,omitempty"`
	ScopePaths      []string       `json:"scope_paths"`
	VCSMode         string         `json:"vcs_mode"`
	RiskTier        string         `json:"risk_tier"`      // tier0_auto | tier1_adversarial | tier2_architect
	RiskReasons     []string       `json:"risk_reasons"`
	ConflictState   string         `json:"conflict_state"` // clean | first_class_conflict | resolved
	TrainState      string         `json:"train_state"`    // draft | needs_architect | verifying | queued | batch_testing | landed | evicted
	BatchID         string         `json:"batch_id,omitempty"`
	Verification    map[string]any `json:"verification"`
	CommitSHA       string         `json:"commit_sha,omitempty"`
	CreatedAt       string         `json:"created_at"`
	UpdatedAt       string         `json:"updated_at"`
	LandedAt        string         `json:"landed_at,omitempty"`
}

// MergeBatch records one speculative batch verification & optional binary bisect run on the Merge Train.
type MergeBatch struct {
	ID                  string   `json:"id"`
	RepoName            string   `json:"repo_name"`
	ChangeIDs           []string `json:"change_ids"`
	Status              string   `json:"status"` // testing | landed | partial_landed | bisecting
	EvictedChangeID     string   `json:"evicted_change_id,omitempty"`
	BisectSteps         int      `json:"bisect_steps"`
	ThroughputPerDayEst int      `json:"throughput_per_day_est"`
	Note                string   `json:"note"`
	CreatedAt           string   `json:"created_at"`
	CompletedAt         string   `json:"completed_at,omitempty"`
}

const changeUnitCols = `id, change_id, stack_id, parent_change_id, repo_name, task_id, run_id, title,
	intent_summary, author_harness, reviewer_harness, scope_paths_json, vcs_mode, risk_tier,
	risk_reasons_json, conflict_state, train_state, batch_id, verification_json, commit_sha,
	created_at, updated_at, landed_at`

func scanChangeUnit(scan func(dest ...any) error) (ChangeUnit, error) {
	var c ChangeUnit
	var scopesRaw, reasonsRaw, verRaw string
	err := scan(
		&c.ID, &c.ChangeID, &c.StackID, &c.ParentChangeID, &c.RepoName, &c.TaskID, &c.RunID, &c.Title,
		&c.IntentSummary, &c.AuthorHarness, &c.ReviewerHarness, &scopesRaw, &c.VCSMode, &c.RiskTier,
		&reasonsRaw, &c.ConflictState, &c.TrainState, &c.BatchID, &verRaw, &c.CommitSHA,
		&c.CreatedAt, &c.UpdatedAt, &c.LandedAt,
	)
	if err != nil {
		return ChangeUnit{}, err
	}
	_ = json.Unmarshal([]byte(scopesRaw), &c.ScopePaths)
	_ = json.Unmarshal([]byte(reasonsRaw), &c.RiskReasons)
	_ = json.Unmarshal([]byte(verRaw), &c.Verification)
	if c.ScopePaths == nil {
		c.ScopePaths = []string{}
	}
	if c.RiskReasons == nil {
		c.RiskReasons = []string{}
	}
	if c.Verification == nil {
		c.Verification = map[string]any{}
	}
	return c, nil
}

func (s *Store) CreateChangeUnit(ctx context.Context, c *ChangeUnit) error {
	if c.ID == "" {
		c.ID = NewID("chg")
	}
	if c.AuthorHarness == "" {
		c.AuthorHarness = "claude-max"
	}
	if c.VCSMode == "" {
		c.VCSMode = "git-worktree"
	}
	if c.ConflictState == "" {
		c.ConflictState = "clean"
	}
	if c.TrainState == "" {
		c.TrainState = "draft"
	}
	now := NowUTC()
	if c.CreatedAt == "" {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	if c.ScopePaths == nil {
		c.ScopePaths = []string{}
	}
	if c.RiskReasons == nil {
		c.RiskReasons = []string{}
	}
	if c.Verification == nil {
		c.Verification = map[string]any{}
	}
	spRaw, _ := json.Marshal(c.ScopePaths)
	rrRaw, _ := json.Marshal(c.RiskReasons)
	vrRaw, _ := json.Marshal(c.Verification)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO change_units(
			id, change_id, stack_id, parent_change_id, repo_name, task_id, run_id, title,
			intent_summary, author_harness, reviewer_harness, scope_paths_json, vcs_mode, risk_tier,
			risk_reasons_json, conflict_state, train_state, batch_id, verification_json, commit_sha,
			created_at, updated_at, landed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ChangeID, c.StackID, c.ParentChangeID, c.RepoName, c.TaskID, c.RunID, c.Title,
		c.IntentSummary, c.AuthorHarness, c.ReviewerHarness, string(spRaw), c.VCSMode, c.RiskTier,
		string(rrRaw), c.ConflictState, c.TrainState, c.BatchID, string(vrRaw), c.CommitSHA,
		c.CreatedAt, c.UpdatedAt, c.LandedAt,
	)
	if err != nil {
		return err
	}
	_, _ = s.AppendEvent(ctx, -1, c.RunID, "change_created", c)
	return nil
}

func (s *Store) GetChangeUnit(ctx context.Context, idOrChangeID string) (ChangeUnit, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+changeUnitCols+` FROM change_units WHERE id = ? OR change_id = ?`, idOrChangeID, idOrChangeID)
	return scanChangeUnit(row.Scan)
}

func (s *Store) ListChangeUnits(ctx context.Context, repoName, trainState string) ([]ChangeUnit, error) {
	q := `SELECT ` + changeUnitCols + ` FROM change_units WHERE 1=1`
	var args []any
	if repoName != "" {
		q += ` AND repo_name = ?`
		args = append(args, repoName)
	}
	if trainState != "" {
		q += ` AND train_state = ?`
		args = append(args, trainState)
	}
	q += ` ORDER BY CASE train_state
		WHEN 'needs_architect' THEN 0
		WHEN 'queued' THEN 1
		WHEN 'verifying' THEN 2
		WHEN 'draft' THEN 3
		WHEN 'evicted' THEN 4
		WHEN 'landed' THEN 5
		ELSE 6 END, updated_at DESC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChangeUnit
	for rows.Next() {
		c, err := scanChangeUnit(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateChangeUnit(ctx context.Context, c *ChangeUnit) error {
	c.UpdatedAt = NowUTC()
	spRaw, _ := json.Marshal(c.ScopePaths)
	rrRaw, _ := json.Marshal(c.RiskReasons)
	vrRaw, _ := json.Marshal(c.Verification)
	res, err := s.db.ExecContext(ctx, `
		UPDATE change_units SET
			reviewer_harness = ?, scope_paths_json = ?, risk_tier = ?, risk_reasons_json = ?,
			conflict_state = ?, train_state = ?, batch_id = ?, verification_json = ?,
			commit_sha = ?, updated_at = ?, landed_at = ?
		WHERE id = ?`,
		c.ReviewerHarness, string(spRaw), c.RiskTier, string(rrRaw),
		c.ConflictState, c.TrainState, c.BatchID, string(vrRaw),
		c.CommitSHA, c.UpdatedAt, c.LandedAt, c.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("change unit not found")
	}
	_, _ = s.AppendEvent(ctx, -1, c.RunID, "change_updated", c)
	return nil
}

func (s *Store) CreateMergeBatch(ctx context.Context, b *MergeBatch) error {
	if b.ID == "" {
		b.ID = NewID("bat")
	}
	now := NowUTC()
	if b.CreatedAt == "" {
		b.CreatedAt = now
	}
	if b.CompletedAt == "" {
		b.CompletedAt = now
	}
	if b.ChangeIDs == nil {
		b.ChangeIDs = []string{}
	}
	idsRaw, _ := json.Marshal(b.ChangeIDs)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO merge_batches(
			id, repo_name, change_ids_json, status, evicted_change_id, bisect_steps,
			throughput_per_day_est, note, created_at, completed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.RepoName, string(idsRaw), b.Status, b.EvictedChangeID, b.BisectSteps,
		b.ThroughputPerDayEst, b.Note, b.CreatedAt, b.CompletedAt,
	)
	if err != nil {
		return err
	}
	_, _ = s.AppendEvent(ctx, -1, "", "merge_batch_completed", b)
	return nil
}

func (s *Store) ListMergeBatches(ctx context.Context, repoName string, limit int) ([]MergeBatch, error) {
	if limit <= 0 {
		limit = 25
	}
	q := `SELECT id, repo_name, change_ids_json, status, evicted_change_id, bisect_steps,
	             throughput_per_day_est, note, created_at, completed_at
	      FROM merge_batches`
	var args []any
	if repoName != "" {
		q += ` WHERE repo_name = ?`
		args = append(args, repoName)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MergeBatch
	for rows.Next() {
		var b MergeBatch
		var idsRaw string
		if err := rows.Scan(&b.ID, &b.RepoName, &idsRaw, &b.Status, &b.EvictedChangeID,
			&b.BisectSteps, &b.ThroughputPerDayEst, &b.Note, &b.CreatedAt, &b.CompletedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(idsRaw), &b.ChangeIDs)
		if b.ChangeIDs == nil {
			b.ChangeIDs = []string{}
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
