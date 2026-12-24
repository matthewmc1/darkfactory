package store

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"time"
)

// UsageMetricSnapshot stores a point-in-time product usage or KPI measurement
// alongside optional qualitative observation notes so darkfactory can detect
// evolving usage patterns (traction, drop-offs, retention decay, regressions).
type UsageMetricSnapshot struct {
	ID          int64   `json:"id"`
	RepoName    string  `json:"repo_name"`
	AppName     string  `json:"app_name"`
	MetricID    string  `json:"metric_id"`
	MetricLabel string  `json:"metric_label"`
	Value       float64 `json:"value"`
	Target      float64 `json:"target"`
	Unit        string  `json:"unit,omitempty"`
	Direction   string  `json:"direction,omitempty"` // higher_is_better | lower_is_better
	Source      string  `json:"source"`              // objective_scan | posthog | bigquery | telemetry | operator
	Note        string  `json:"note,omitempty"`
	CapturedAt  string  `json:"captured_at"`
}

// RecordUsageSnapshot inserts a longitudinal usage/KPI observation.
// Automatic `objective_scan` snapshots deduplicate identical unchanged readings within 6 hours
// to avoid bloating history, whereas operator/telemetry observations or value changes are always recorded.
func (s *Store) RecordUsageSnapshot(ctx context.Context, snap UsageMetricSnapshot) (UsageMetricSnapshot, error) {
	snap.RepoName = strings.TrimSpace(snap.RepoName)
	snap.AppName = strings.TrimSpace(snap.AppName)
	snap.MetricID = strings.TrimSpace(snap.MetricID)
	snap.MetricLabel = strings.TrimSpace(snap.MetricLabel)
	snap.Unit = strings.TrimSpace(snap.Unit)
	snap.Note = strings.TrimSpace(snap.Note)
	if snap.Direction == "" {
		snap.Direction = "higher_is_better"
	}
	if snap.Source == "" {
		snap.Source = "objective_scan"
	}
	if snap.CapturedAt == "" {
		snap.CapturedAt = NowUTC()
	}

	if snap.Source == "objective_scan" && snap.Note == "" {
		var lastID int64
		var lastVal float64
		var lastTS string
		err := s.db.QueryRowContext(ctx, `
			SELECT id, value, captured_at FROM usage_metric_snapshots
			WHERE repo_name = ? AND app_name = ? AND metric_id = ?
			ORDER BY captured_at DESC, id DESC LIMIT 1
		`, snap.RepoName, snap.AppName, snap.MetricID).Scan(&lastID, &lastVal, &lastTS)
		if err == nil && math.Abs(lastVal-snap.Value) < 1e-6 {
			if ts, pErr := time.Parse(time.RFC3339Nano, lastTS); pErr == nil && time.Since(ts) < 6*time.Hour {
				snap.ID = lastID
				snap.CapturedAt = lastTS
				return snap, nil
			}
		}
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO usage_metric_snapshots (
			repo_name, app_name, metric_id, metric_label,
			value, target, unit, direction, source, note, captured_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, snap.RepoName, snap.AppName, snap.MetricID, snap.MetricLabel,
		snap.Value, snap.Target, snap.Unit, snap.Direction, snap.Source, snap.Note, snap.CapturedAt)
	if err != nil {
		return snap, err
	}
	id, _ := res.LastInsertId()
	snap.ID = id
	return snap, nil
}

// RecordObjectiveBaselineSnapshots seeds/records the North Star and every declared KPI
// of an AppObjective into longitudinal snapshot history.
func (s *Store) RecordObjectiveBaselineSnapshots(ctx context.Context, obj AppObjective) {
	now := NowUTC()
	if obj.NorthStarMetric != "" {
		_, _ = s.RecordUsageSnapshot(ctx, UsageMetricSnapshot{
			RepoName:    obj.RepoName,
			AppName:     obj.AppName,
			MetricID:    obj.NorthStarMetric,
			MetricLabel: obj.NorthStarMetric,
			Value:       obj.NorthStarCurrent,
			Target:      obj.NorthStarTarget,
			Unit:        obj.NorthStarUnit,
			Direction:   "higher_is_better",
			Source:      "objective_scan",
			CapturedAt:  now,
		})
	}
	for _, k := range obj.KPIs {
		if strings.TrimSpace(k.ID) == "" {
			continue
		}
		_, _ = s.RecordUsageSnapshot(ctx, UsageMetricSnapshot{
			RepoName:    obj.RepoName,
			AppName:     obj.AppName,
			MetricID:    k.ID,
			MetricLabel: k.Label,
			Value:       k.Current,
			Target:      k.Target,
			Unit:        k.Unit,
			Direction:   k.Direction,
			Source:      "objective_scan",
			CapturedAt:  now,
		})
	}
}

// ListUsageSnapshots returns snapshots ordered oldest-to-newest (ready for trend & sparkline calculation).
func (s *Store) ListUsageSnapshots(ctx context.Context, repoName, appName string, limit int) ([]UsageMetricSnapshot, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT id, repo_name, app_name, metric_id, metric_label, value, target, unit, direction, source, note, captured_at
	      FROM usage_metric_snapshots WHERE 1=1`
	var args []any
	if strings.TrimSpace(repoName) != "" {
		q += ` AND repo_name = ?`
		args = append(args, strings.TrimSpace(repoName))
	}
	if strings.TrimSpace(appName) != "" {
		q += ` AND app_name = ?`
		args = append(args, strings.TrimSpace(appName))
	}
	q += ` ORDER BY captured_at DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	desc := []UsageMetricSnapshot{}
	for rows.Next() {
		var item UsageMetricSnapshot
		if err := rows.Scan(
			&item.ID, &item.RepoName, &item.AppName, &item.MetricID, &item.MetricLabel,
			&item.Value, &item.Target, &item.Unit, &item.Direction, &item.Source, &item.Note, &item.CapturedAt,
		); err != nil {
			if err == sql.ErrNoRows {
				break
			}
			return nil, err
		}
		desc = append(desc, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse to chronological order (oldest -> newest).
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return desc, nil
}
