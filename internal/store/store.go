package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const (
	PortBaseStart = 20000
	PortBlockSize = 10
	MaxPortSlots  = 1000
)

// Event represents an append-only control plane event for WebSocket replay.
type Event struct {
	ID          int64           `json:"id"`
	TS          string          `json:"ts"`
	OwnerUID    int             `json:"owner_uid"`
	RunID       string          `json:"run_id,omitempty"`
	Kind        string          `json:"kind"`
	PayloadJSON json.RawMessage `json:"payload"`
}

// Run represents a persistent agent session & isolated worktree.
type Run struct {
	ID                 string            `json:"id"`
	TaskID             string            `json:"task_id,omitempty"`
	OwnerUID           int               `json:"owner_uid"`
	OwnerLogin         string            `json:"owner_login"`
	Repo               string            `json:"repo"`
	Branch             string            `json:"branch"`
	WorktreePath       string            `json:"worktree_path"`
	LinkedWorktrees    []string          `json:"linked_worktrees"`
	Title              string            `json:"title"`
	Prompt             string            `json:"prompt"`
	Backend            string            `json:"backend"` // herdr | tmux
	BackendSessionID   string            `json:"backend_session_id"`
	ActiveRunner       string            `json:"active_runner"` // claude-max | gemini-ultra
	ActiveModel        string            `json:"active_model"`
	ResumeIDs          map[string]string `json:"resume_ids"`
	State              string            `json:"state"`
	PortBase           int               `json:"port_base"`
	ComposeProject     string            `json:"compose_project"`
	PreviewURL         string            `json:"preview_url,omitempty"`
	FailoverTimestamps []string          `json:"failover_timestamps"`
	CreatedAt          string            `json:"created_at"`
	UpdatedAt          string            `json:"updated_at"`
}

// Approval represents a human-in-the-loop approval request.
type Approval struct {
	ID             string `json:"id"`
	RunID          string `json:"run_id"`
	OwnerUID       int    `json:"owner_uid"`
	Kind           string `json:"kind"` // destructive_cmd | pr_merge | deploy_staging | custom_prompt
	Summary        string `json:"summary"`
	CommandPreview string `json:"command_preview,omitempty"`
	DiffStat       string `json:"diff_stat,omitempty"`
	Status         string `json:"status"` // pending | approved | denied | expired
	DecisionNote   string `json:"decision_note,omitempty"`
	CreatedAt      string `json:"created_at"`
	ResolvedAt     string `json:"resolved_at,omitempty"`
}

// ShareLink represents an expiring opt-in read-only share link for a run.
type ShareLink struct {
	TokenHash    string `json:"token_hash"`
	RunID        string `json:"run_id"`
	CreatedByUID int    `json:"created_by_uid"`
	ExpiresAt    string `json:"expires_at"`
	RevokedAt    string `json:"revoked_at,omitempty"`
}

// PushSubscription represents a device's VAPID Web Push subscription.
type PushSubscription struct {
	ID          string `json:"id"`
	OwnerUID    int    `json:"owner_uid"`
	Endpoint    string `json:"endpoint"`
	P256dh      string `json:"p256dh"`
	Auth        string `json:"auth"`
	DeviceLabel string `json:"device_label,omitempty"`
	CreatedAt   string `json:"created_at"`
}

// AuditEntry is appended as JSONL to audit.jsonl.
type AuditEntry struct {
	TS        string         `json:"ts"`
	ActorUID  int            `json:"actor_uid"`
	Actor     string         `json:"actor"`
	Action    string         `json:"action"`
	TargetID  string         `json:"target_id,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// Store wraps SQLite (WAL), event fan-out, and append-only audit logging.
type Store struct {
	db        *sql.DB
	auditPath string
	auditMu   sync.Mutex

	subMu       sync.RWMutex
	subscribers map[uint64]chan Event
	nextSubID   uint64
}

// NewID generates a compact random prefixed identifier (e.g. run_9f3a1c2d4e5b).
func NewID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b[:]))
}

// NowUTC returns the current UTC timestamp in RFC3339Nano format.
func NowUTC() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// Open initializes the SQLite WAL database and runs embedded migrations.
func Open(dbPath, auditPath string) (*Store, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
			return nil, fmt.Errorf("mkdir db dir: %w", err)
		}
	}
	if auditPath != "" {
		if err := os.MkdirAll(filepath.Dir(auditPath), 0o750); err != nil {
			return nil, fmt.Errorf("mkdir audit dir: %w", err)
		}
	}

	dsn := dbPath
	if dbPath != ":memory:" {
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", dbPath)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite handles concurrent readers in WAL, but serializing writers through one pool conn avoids SQLITE_BUSY flakiness.
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", pragma, err)
		}
	}

	s := &Store{
		db:          db,
		auditPath:   auditPath,
		subscribers: make(map[uint64]chan Event),
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// DB exposes the underlying *sql.DB for sibling packages (e.g. internal/tasks).
func (s *Store) DB() *sql.DB {
	return s.db
}

// Close closes the SQLite connection and drains subscribers.
func (s *Store) Close() error {
	s.subMu.Lock()
	for id, ch := range s.subscribers {
		close(ch)
		delete(s.subscribers, id)
	}
	s.subMu.Unlock()
	return s.db.Close()
}

func (s *Store) migrate() error {
	migrations := []struct {
		version int
		file    string
	}{
		{1, "migrations/001_init.sql"},
		{2, "migrations/002_service_probes.sql"},
		{3, "migrations/003_repos.sql"},
	}
	for _, m := range migrations {
		raw, err := migrationsFS.ReadFile(m.file)
		if err != nil {
			return fmt.Errorf("read migration %03d: %w", m.version, err)
		}
		if _, err := s.db.Exec(string(raw)); err != nil {
			return fmt.Errorf("apply migration %03d: %w", m.version, err)
		}
		if _, err := s.db.Exec(
			`INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (?, ?)`,
			m.version, NowUTC(),
		); err != nil {
			return err
		}
	}
	return nil
}

// WriteAudit appends an immutable JSON line to audit.jsonl.
func (s *Store) WriteAudit(entry AuditEntry) error {
	if s.auditPath == "" {
		return nil
	}
	if entry.TS == "" {
		entry.TS = NowUTC()
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	f, err := os.OpenFile(s.auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

// Subscribe returns a live event channel and an unsubscribe callback.
func (s *Store) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 128)
	s.subMu.Lock()
	s.nextSubID++
	id := s.nextSubID
	s.subscribers[id] = ch
	s.subMu.Unlock()

	unsub := func() {
		s.subMu.Lock()
		if existing, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(existing)
		}
		s.subMu.Unlock()
	}
	return ch, unsub
}

func (s *Store) publish(ev Event) {
	s.subMu.RLock()
	defer s.subMu.RUnlock()
	for _, ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
			// Slow consumer will resync via since_event_id on reconnect.
		}
	}
}

// AppendEvent inserts an event into the append-only log and broadcasts it to subscribers.
func (s *Store) AppendEvent(ctx context.Context, ownerUID int, runID, kind string, payload any) (Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, fmt.Errorf("marshal event payload: %w", err)
	}
	ev := Event{
		TS:          NowUTC(),
		OwnerUID:    ownerUID,
		RunID:       runID,
		Kind:        kind,
		PayloadJSON: raw,
	}
	var runNullable any
	if runID != "" {
		runNullable = runID
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO events(ts, owner_uid, run_id, kind, payload_json) VALUES (?, ?, ?, ?, ?)`,
		ev.TS, ev.OwnerUID, runNullable, ev.Kind, string(raw),
	)
	if err != nil {
		return Event{}, fmt.Errorf("insert event: %w", err)
	}
	ev.ID, _ = res.LastInsertId()
	s.publish(ev)
	return ev, nil
}

// NotifyEvent broadcasts an event already committed inside an external transaction (e.g. internal/tasks).
func (s *Store) NotifyEvent(ev Event) {
	s.publish(ev)
}

// ListEventsSince returns events visible to ownerUID (owner's own events + host-wide events where owner_uid = -1) with id > sinceID.
func (s *Store) ListEventsSince(ctx context.Context, ownerUID int, sinceID int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ts, owner_uid, COALESCE(run_id, ''), kind, payload_json
		 FROM events
		 WHERE id > ? AND (owner_uid = ? OR owner_uid = -1)
		 ORDER BY id ASC
		 LIMIT ?`,
		sinceID, ownerUID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var ev Event
		var raw string
		if err := rows.Scan(&ev.ID, &ev.TS, &ev.OwnerUID, &ev.RunID, &ev.Kind, &raw); err != nil {
			return nil, err
		}
		ev.PayloadJSON = json.RawMessage(raw)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// AllocatePortSlot reserves the lowest free 10-port slot for runID.
func (s *Store) AllocatePortSlot(ctx context.Context, runID string, ownerUID int) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	used := make(map[int]bool)
	rows, err := tx.QueryContext(ctx, `SELECT slot FROM port_slots`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var slot int
		if err := rows.Scan(&slot); err != nil {
			rows.Close()
			return 0, err
		}
		used[slot] = true
	}
	rows.Close()

	chosen := -1
	for i := 0; i < MaxPortSlots; i++ {
		if !used[i] {
			chosen = i
			break
		}
	}
	if chosen < 0 {
		return 0, errors.New("no free port slots available")
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO port_slots(slot, run_id, owner_uid, allocated_at) VALUES (?, ?, ?, ?)`,
		chosen, runID, ownerUID, NowUTC(),
	); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return PortBaseStart + chosen*PortBlockSize, nil
}

// ReleasePortSlot frees the port slot assigned to runID.
func (s *Store) ReleasePortSlot(ctx context.Context, runID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM port_slots WHERE run_id = ?`, runID)
	return err
}

// CreateRun inserts a new run and allocates a port slot if PortBase == 0.
func (s *Store) CreateRun(ctx context.Context, run *Run) error {
	if run.ID == "" {
		run.ID = NewID("run")
	}
	now := NowUTC()
	if run.CreatedAt == "" {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	if run.LinkedWorktrees == nil {
		run.LinkedWorktrees = []string{}
	}
	if run.ResumeIDs == nil {
		run.ResumeIDs = map[string]string{}
	}
	if run.FailoverTimestamps == nil {
		run.FailoverTimestamps = []string{}
	}

	linkedRaw, _ := json.Marshal(run.LinkedWorktrees)
	resumeRaw, _ := json.Marshal(run.ResumeIDs)
	failoverRaw, _ := json.Marshal(run.FailoverTimestamps)

	var taskNullable any
	if run.TaskID != "" {
		taskNullable = run.TaskID
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if run.PortBase == 0 {
		used := make(map[int]bool)
		rows, err := tx.QueryContext(ctx, `SELECT slot FROM port_slots`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var slot int
			if err := rows.Scan(&slot); err != nil {
				rows.Close()
				return err
			}
			used[slot] = true
		}
		rows.Close()
		chosen := -1
		for i := 0; i < MaxPortSlots; i++ {
			if !used[i] {
				chosen = i
				break
			}
		}
		if chosen < 0 {
			return errors.New("no free port slots available")
		}
		run.PortBase = PortBaseStart + chosen*PortBlockSize
		// Insert run first so FK on port_slots.run_id is satisfied.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO runs(
				id, task_id, owner_uid, owner_login, repo, branch, worktree_path,
				linked_worktrees_json, title, prompt, backend, backend_session_id,
				active_runner, active_model, resume_ids_json, state, port_base,
				compose_project, preview_url, failover_timestamps_json, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, taskNullable, run.OwnerUID, run.OwnerLogin, run.Repo, run.Branch, run.WorktreePath,
			string(linkedRaw), run.Title, run.Prompt, run.Backend, run.BackendSessionID,
			run.ActiveRunner, run.ActiveModel, string(resumeRaw), run.State, run.PortBase,
			run.ComposeProject, run.PreviewURL, string(failoverRaw), run.CreatedAt, run.UpdatedAt,
		); err != nil {
			return fmt.Errorf("insert run: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO port_slots(slot, run_id, owner_uid, allocated_at) VALUES (?, ?, ?, ?)`,
			chosen, run.ID, run.OwnerUID, now,
		); err != nil {
			return fmt.Errorf("insert port slot: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO runs(
				id, task_id, owner_uid, owner_login, repo, branch, worktree_path,
				linked_worktrees_json, title, prompt, backend, backend_session_id,
				active_runner, active_model, resume_ids_json, state, port_base,
				compose_project, preview_url, failover_timestamps_json, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, taskNullable, run.OwnerUID, run.OwnerLogin, run.Repo, run.Branch, run.WorktreePath,
			string(linkedRaw), run.Title, run.Prompt, run.Backend, run.BackendSessionID,
			run.ActiveRunner, run.ActiveModel, string(resumeRaw), run.State, run.PortBase,
			run.ComposeProject, run.PreviewURL, string(failoverRaw), run.CreatedAt, run.UpdatedAt,
		); err != nil {
			return fmt.Errorf("insert run: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	_, _ = s.AppendEvent(ctx, run.OwnerUID, run.ID, "run_created", run)
	return nil
}

// GetRun retrieves a single run by ID.
func (s *Store) GetRun(ctx context.Context, id string) (Run, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, COALESCE(task_id, ''), owner_uid, owner_login, repo, branch, worktree_path,
		       linked_worktrees_json, title, prompt, backend, backend_session_id,
		       active_runner, active_model, resume_ids_json, state, port_base,
		       compose_project, COALESCE(preview_url, ''), failover_timestamps_json,
		       created_at, updated_at
		FROM runs WHERE id = ?`, id)
	return scanRun(row)
}

// ListRunsByOwner returns all runs owned by ownerUID ordered newest first.
func (s *Store) ListRunsByOwner(ctx context.Context, ownerUID int) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(task_id, ''), owner_uid, owner_login, repo, branch, worktree_path,
		       linked_worktrees_json, title, prompt, backend, backend_session_id,
		       active_runner, active_model, resume_ids_json, state, port_base,
		       compose_project, COALESCE(preview_url, ''), failover_timestamps_json,
		       created_at, updated_at
		FROM runs WHERE owner_uid = ? ORDER BY updated_at DESC`, ownerUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListAllActiveRuns returns non-terminal runs across all users (for concurrency & service status).
func (s *Store) ListAllActiveRuns(ctx context.Context) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(task_id, ''), owner_uid, owner_login, repo, branch, worktree_path,
		       linked_worktrees_json, title, prompt, backend, backend_session_id,
		       active_runner, active_model, resume_ids_json, state, port_base,
		       compose_project, COALESCE(preview_url, ''), failover_timestamps_json,
		       created_at, updated_at
		FROM runs
		WHERE state NOT IN ('completed', 'failed')
		ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateRun updates mutable run fields (state, runner, model, session, resume IDs, failovers).
func (s *Store) UpdateRun(ctx context.Context, run *Run, eventKind string) error {
	run.UpdatedAt = NowUTC()
	linkedRaw, _ := json.Marshal(run.LinkedWorktrees)
	resumeRaw, _ := json.Marshal(run.ResumeIDs)
	failoverRaw, _ := json.Marshal(run.FailoverTimestamps)

	res, err := s.db.ExecContext(ctx, `
		UPDATE runs SET
			backend = ?,
			backend_session_id = ?,
			active_runner = ?,
			active_model = ?,
			resume_ids_json = ?,
			linked_worktrees_json = ?,
			state = ?,
			preview_url = ?,
			failover_timestamps_json = ?,
			updated_at = ?
		WHERE id = ?`,
		run.Backend, run.BackendSessionID, run.ActiveRunner, run.ActiveModel,
		string(resumeRaw), string(linkedRaw), run.State,
		run.PreviewURL, string(failoverRaw), run.UpdatedAt, run.ID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	if eventKind != "" {
		_, _ = s.AppendEvent(ctx, run.OwnerUID, run.ID, eventKind, run)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRun(rs rowScanner) (Run, error) {
	var r Run
	var linkedRaw, resumeRaw, failoverRaw string
	err := rs.Scan(
		&r.ID, &r.TaskID, &r.OwnerUID, &r.OwnerLogin, &r.Repo, &r.Branch, &r.WorktreePath,
		&linkedRaw, &r.Title, &r.Prompt, &r.Backend, &r.BackendSessionID,
		&r.ActiveRunner, &r.ActiveModel, &resumeRaw, &r.State, &r.PortBase,
		&r.ComposeProject, &r.PreviewURL, &failoverRaw, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return Run{}, err
	}
	_ = json.Unmarshal([]byte(linkedRaw), &r.LinkedWorktrees)
	_ = json.Unmarshal([]byte(resumeRaw), &r.ResumeIDs)
	_ = json.Unmarshal([]byte(failoverRaw), &r.FailoverTimestamps)
	if r.LinkedWorktrees == nil {
		r.LinkedWorktrees = []string{}
	}
	if r.ResumeIDs == nil {
		r.ResumeIDs = map[string]string{}
	}
	if r.FailoverTimestamps == nil {
		r.FailoverTimestamps = []string{}
	}
	return r, nil
}

// CreateApproval stores a new pending approval request and emits an event.
func (s *Store) CreateApproval(ctx context.Context, ap *Approval) error {
	if ap.ID == "" {
		ap.ID = NewID("apr")
	}
	if ap.Status == "" {
		ap.Status = "pending"
	}
	if ap.CreatedAt == "" {
		ap.CreatedAt = NowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO approvals(id, run_id, owner_uid, kind, summary, command_preview, diff_stat, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ap.ID, ap.RunID, ap.OwnerUID, ap.Kind, ap.Summary, ap.CommandPreview, ap.DiffStat, ap.Status, ap.CreatedAt,
	)
	if err != nil {
		return err
	}
	_, _ = s.AppendEvent(ctx, ap.OwnerUID, ap.RunID, "approval_requested", ap)
	return nil
}

// GetApproval returns an approval by ID.
func (s *Store) GetApproval(ctx context.Context, id string) (Approval, error) {
	var ap Approval
	err := s.db.QueryRowContext(ctx, `
		SELECT id, run_id, owner_uid, kind, summary, COALESCE(command_preview, ''),
		       COALESCE(diff_stat, ''), status, COALESCE(decision_note, ''), created_at, COALESCE(resolved_at, '')
		FROM approvals WHERE id = ?`, id).Scan(
		&ap.ID, &ap.RunID, &ap.OwnerUID, &ap.Kind, &ap.Summary, &ap.CommandPreview,
		&ap.DiffStat, &ap.Status, &ap.DecisionNote, &ap.CreatedAt, &ap.ResolvedAt,
	)
	return ap, err
}

// ListApprovalsByOwner returns approvals for an engineer (optionally filtered to pending).
func (s *Store) ListApprovalsByOwner(ctx context.Context, ownerUID int, pendingOnly bool) ([]Approval, error) {
	q := `
		SELECT id, run_id, owner_uid, kind, summary, COALESCE(command_preview, ''),
		       COALESCE(diff_stat, ''), status, COALESCE(decision_note, ''), created_at, COALESCE(resolved_at, '')
		FROM approvals WHERE owner_uid = ?`
	if pendingOnly {
		q += ` AND status = 'pending'`
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.db.QueryContext(ctx, q, ownerUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Approval
	for rows.Next() {
		var ap Approval
		if err := rows.Scan(
			&ap.ID, &ap.RunID, &ap.OwnerUID, &ap.Kind, &ap.Summary, &ap.CommandPreview,
			&ap.DiffStat, &ap.Status, &ap.DecisionNote, &ap.CreatedAt, &ap.ResolvedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, ap)
	}
	return out, rows.Err()
}

// ResolveApproval atomically transitions a pending approval to approved or denied.
func (s *Store) ResolveApproval(ctx context.Context, id string, ownerUID int, decision, note string) (Approval, error) {
	if decision != "approved" && decision != "denied" {
		return Approval{}, fmt.Errorf("invalid decision %q", decision)
	}
	now := NowUTC()
	res, err := s.db.ExecContext(ctx, `
		UPDATE approvals SET status = ?, decision_note = ?, resolved_at = ?
		WHERE id = ? AND owner_uid = ? AND status = 'pending'`,
		decision, note, now, id, ownerUID,
	)
	if err != nil {
		return Approval{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Approval{}, errors.New("approval not found, unauthorized, or already resolved")
	}
	ap, err := s.GetApproval(ctx, id)
	if err != nil {
		return Approval{}, err
	}
	_, _ = s.AppendEvent(ctx, ap.OwnerUID, ap.RunID, "approval_resolved", ap)
	return ap, nil
}

// CreateShareLink persists a SHA-256 hashed expiring read-only share token.
func (s *Store) CreateShareLink(ctx context.Context, link ShareLink) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO share_links(token_hash, run_id, created_by_uid, expires_at)
		VALUES (?, ?, ?, ?)`,
		link.TokenHash, link.RunID, link.CreatedByUID, link.ExpiresAt,
	)
	return err
}

// LookupActiveShareLink verifies a token hash is non-revoked and unexpired.
func (s *Store) LookupActiveShareLink(ctx context.Context, tokenHash string) (ShareLink, error) {
	var l ShareLink
	err := s.db.QueryRowContext(ctx, `
		SELECT token_hash, run_id, created_by_uid, expires_at, COALESCE(revoked_at, '')
		FROM share_links WHERE token_hash = ?`, tokenHash).Scan(
		&l.TokenHash, &l.RunID, &l.CreatedByUID, &l.ExpiresAt, &l.RevokedAt,
	)
	if err != nil {
		return ShareLink{}, err
	}
	if l.RevokedAt != "" {
		return ShareLink{}, errors.New("share link revoked")
	}
	exp, err := time.Parse(time.RFC3339Nano, l.ExpiresAt)
	if err != nil {
		exp, err = time.Parse(time.RFC3339, l.ExpiresAt)
	}
	if err != nil || time.Now().UTC().After(exp) {
		return ShareLink{}, errors.New("share link expired")
	}
	return l, nil
}

// RevokeShareLink revokes an existing share link owned by ownerUID.
func (s *Store) RevokeShareLink(ctx context.Context, tokenHash string, ownerUID int) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE share_links SET revoked_at = ? WHERE token_hash = ? AND created_by_uid = ?`,
		NowUTC(), tokenHash, ownerUID,
	)
	return err
}

// UpsertPushSubscription stores or updates a VAPID subscription for a user's device.
func (s *Store) UpsertPushSubscription(ctx context.Context, sub PushSubscription) error {
	if sub.ID == "" {
		sub.ID = NewID("sub")
	}
	if sub.CreatedAt == "" {
		sub.CreatedAt = NowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO push_subscriptions(id, owner_uid, endpoint, p256dh, auth, device_label, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET
			owner_uid = excluded.owner_uid,
			p256dh = excluded.p256dh,
			auth = excluded.auth,
			device_label = excluded.device_label`,
		sub.ID, sub.OwnerUID, sub.Endpoint, sub.P256dh, sub.Auth, sub.DeviceLabel, sub.CreatedAt,
	)
	return err
}

// ListPushSubscriptions returns all registered push endpoints for ownerUID.
func (s *Store) ListPushSubscriptions(ctx context.Context, ownerUID int) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, owner_uid, endpoint, p256dh, auth, COALESCE(device_label, ''), created_at
		FROM push_subscriptions WHERE owner_uid = ?`, ownerUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var sub PushSubscription
		if err := rows.Scan(&sub.ID, &sub.OwnerUID, &sub.Endpoint, &sub.P256dh, &sub.Auth, &sub.DeviceLabel, &sub.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// DeletePushSubscription removes an invalid/gone (410) endpoint.
func (s *Store) DeletePushSubscription(ctx context.Context, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ?`, endpoint)
	return err
}

// ServiceProbeConfig stores user-registered service endpoints for live health & latency tracking.
type ServiceProbeConfig struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // staging | preview | external
	ComposeProject string `json:"compose_project,omitempty"`
	DockerHost     string `json:"docker_host,omitempty"`
	HealthURL      string `json:"health_url"`
	PreviewURL     string `json:"preview_url,omitempty"`
	Repo           string `json:"repo,omitempty"`
	OwnerUID       int    `json:"owner_uid"`
	CreatedAt      string `json:"created_at"`
}

// ProbeSample represents one latency/health check tick for sparkline history.
type ProbeSample struct {
	ID        int64  `json:"id"`
	ServiceID string `json:"service_id"`
	Status    string `json:"status"`
	HTTPCode  int    `json:"http_code"`
	LatencyMS int64  `json:"latency_ms"`
	CheckedAt string `json:"checked_at"`
}

// CreateServiceProbe persists a custom service endpoint to monitor.
func (s *Store) CreateServiceProbe(ctx context.Context, p *ServiceProbeConfig) error {
	if p.ID == "" {
		p.ID = NewID("svc")
	}
	if p.Kind == "" {
		p.Kind = "staging"
	}
	if p.CreatedAt == "" {
		p.CreatedAt = NowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO service_probes(id, name, kind, compose_project, docker_host, health_url, preview_url, repo, owner_uid, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Kind, p.ComposeProject, p.DockerHost, p.HealthURL, p.PreviewURL, p.Repo, p.OwnerUID, p.CreatedAt,
	)
	return err
}

// ListServiceProbes returns all custom registered services.
func (s *Store) ListServiceProbes(ctx context.Context) ([]ServiceProbeConfig, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, kind, compose_project, docker_host, health_url, preview_url, repo, owner_uid, created_at
		FROM service_probes ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ServiceProbeConfig
	for rows.Next() {
		var p ServiceProbeConfig
		if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &p.ComposeProject, &p.DockerHost, &p.HealthURL, &p.PreviewURL, &p.Repo, &p.OwnerUID, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteServiceProbe removes a custom service probe and its samples.
func (s *Store) DeleteServiceProbe(ctx context.Context, id string) error {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM service_probe_samples WHERE service_id = ?`, id)
	_, err := s.db.ExecContext(ctx, `DELETE FROM service_probes WHERE id = ?`, id)
	return err
}

// RecordProbeSample appends a health check tick and trims history beyond the newest 30 points per service.
func (s *Store) RecordProbeSample(ctx context.Context, sample ProbeSample) error {
	if sample.CheckedAt == "" {
		sample.CheckedAt = NowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO service_probe_samples(service_id, status, http_code, latency_ms, checked_at)
		VALUES (?, ?, ?, ?, ?)`,
		sample.ServiceID, sample.Status, sample.HTTPCode, sample.LatencyMS, sample.CheckedAt,
	)
	if err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `
		DELETE FROM service_probe_samples
		WHERE service_id = ? AND id NOT IN (
			SELECT id FROM service_probe_samples WHERE service_id = ? ORDER BY id DESC LIMIT 30
		)`, sample.ServiceID, sample.ServiceID)
	return nil
}

// ListProbeSamples returns the newest N samples in chronological (oldest->newest) order for sparklines.
func (s *Store) ListProbeSamples(ctx context.Context, serviceID string, limit int) ([]ProbeSample, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, service_id, status, http_code, latency_ms, checked_at
		FROM (
			SELECT id, service_id, status, http_code, latency_ms, checked_at
			FROM service_probe_samples WHERE service_id = ? ORDER BY id DESC LIMIT ?
		) ORDER BY id ASC`, serviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProbeSample
	for rows.Next() {
		var smp ProbeSample
		if err := rows.Scan(&smp.ID, &smp.ServiceID, &smp.Status, &smp.HTTPCode, &smp.LatencyMS, &smp.CheckedAt); err != nil {
			return nil, err
		}
		out = append(out, smp)
	}
	return out, rows.Err()
}

// DeleteRun removes a completed/failed run record (releasing port slots via CASCADE).
func (s *Store) DeleteRun(ctx context.Context, id string, ownerUID int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM runs WHERE id = ? AND owner_uid = ?`, id, ownerUID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("run not found or forbidden")
	}
	return nil
}

// ListShareLinksByRun returns active non-revoked share links created by ownerUID for a run.
func (s *Store) ListShareLinksByRun(ctx context.Context, runID string, ownerUID int) ([]ShareLink, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT token_hash, run_id, created_by_uid, expires_at, COALESCE(revoked_at, '')
		FROM share_links
		WHERE run_id = ? AND created_by_uid = ? AND revoked_at IS NULL
		ORDER BY expires_at DESC`, runID, ownerUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShareLink
	for rows.Next() {
		var l ShareLink
		if err := rows.Scan(&l.TokenHash, &l.RunID, &l.CreatedByUID, &l.ExpiresAt, &l.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// RegisteredRepo represents a host-registered Git repository eligible for isolated worktree runs.
type RegisteredRepo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	LocalPath     string `json:"local_path"`
	DefaultBranch string `json:"default_branch"`
	DefaultRunner string `json:"default_runner"`
	OwnerUID      int    `json:"owner_uid"`
	CreatedAt     string `json:"created_at"`
}

// UpsertRepo registers or updates a local Git repository in the shared host registry.
func (s *Store) UpsertRepo(ctx context.Context, r *RegisteredRepo) error {
	if r.ID == "" {
		r.ID = NewID("repo")
	}
	if r.DefaultBranch == "" {
		r.DefaultBranch = "main"
	}
	if r.DefaultRunner == "" {
		r.DefaultRunner = "claude-max"
	}
	if r.CreatedAt == "" {
		r.CreatedAt = NowUTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO registered_repos(id, name, local_path, default_branch, default_runner, owner_uid, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			local_path = excluded.local_path,
			default_branch = excluded.default_branch,
			default_runner = excluded.default_runner`,
		r.ID, r.Name, r.LocalPath, r.DefaultBranch, r.DefaultRunner, r.OwnerUID, r.CreatedAt,
	)
	if err != nil {
		return err
	}
	saved, err := s.GetRepoByName(ctx, r.Name)
	if err == nil {
		*r = saved
	}
	return nil
}

// GetRepoByName looks up a registered repository by canonical name (e.g. org/billing-api).
func (s *Store) GetRepoByName(ctx context.Context, name string) (RegisteredRepo, error) {
	var r RegisteredRepo
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, local_path, default_branch, default_runner, owner_uid, created_at
		FROM registered_repos WHERE name = ?`, name).
		Scan(&r.ID, &r.Name, &r.LocalPath, &r.DefaultBranch, &r.DefaultRunner, &r.OwnerUID, &r.CreatedAt)
	return r, err
}

// GetRepoByID looks up a registered repository by ID.
func (s *Store) GetRepoByID(ctx context.Context, id string) (RegisteredRepo, error) {
	var r RegisteredRepo
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, local_path, default_branch, default_runner, owner_uid, created_at
		FROM registered_repos WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.LocalPath, &r.DefaultBranch, &r.DefaultRunner, &r.OwnerUID, &r.CreatedAt)
	return r, err
}

// ListRepos returns all host-registered repositories ordered by name.
func (s *Store) ListRepos(ctx context.Context) ([]RegisteredRepo, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, local_path, default_branch, default_runner, owner_uid, created_at
		FROM registered_repos ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RegisteredRepo
	for rows.Next() {
		var r RegisteredRepo
		if err := rows.Scan(&r.ID, &r.Name, &r.LocalPath, &r.DefaultBranch, &r.DefaultRunner, &r.OwnerUID, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRepo removes a registered repository by ID.
func (s *Store) DeleteRepo(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM registered_repos WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("repository not found")
	}
	return nil
}
