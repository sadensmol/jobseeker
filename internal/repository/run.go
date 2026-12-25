package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

type Run struct {
	db *sql.DB
}

func NewRun(db *sql.DB) *Run {
	return &Run{db: db}
}

func (r *Run) Create(ctx context.Context, kind domain.RunKind, now time.Time) (domain.RunID, error) {
	var id domain.RunID
	err := r.db.QueryRowContext(ctx, `INSERT INTO digest_run (kind, status, started_at) VALUES (?, ?, ?) RETURNING id`,
		kind, domain.RunRunning, formatTime(now)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("cannot create a %s digest run: %w", kind, err)
	}
	return id, nil
}

func (r *Run) Finish(ctx context.Context, id domain.RunID, status domain.RunStatus, now time.Time) error {
	result, err := r.db.ExecContext(ctx, `UPDATE digest_run SET status = ?, finished_at = ? WHERE id = ?`, status, formatTime(now), id)
	if err != nil {
		return fmt.Errorf("cannot finish digest run %d: %w", id, err)
	}
	return requireAffected(result, fmt.Sprintf("digest run %d", id))
}

// FailRunning marks the runs that a stop cut short as failed.
func (r *Run) FailRunning(ctx context.Context, now time.Time) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE digest_run SET status = ?, finished_at = ? WHERE status = ?`,
		domain.RunFailed, formatTime(now), domain.RunRunning)
	if err != nil {
		return 0, fmt.Errorf("cannot fail interrupted digest runs: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("cannot count interrupted digest runs: %w", err)
	}
	return n, nil
}

func (r *Run) LastStartedAt(ctx context.Context, kind domain.RunKind) (time.Time, error) {
	var startedAt sql.NullString
	if err := r.db.QueryRowContext(ctx, `SELECT MAX(started_at) FROM digest_run WHERE kind = ?`, kind).Scan(&startedAt); err != nil {
		return time.Time{}, fmt.Errorf("cannot find the last %s digest run: %w", kind, err)
	}
	return parseOptionalTime(startedAt)
}
