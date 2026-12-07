package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

type Reaction struct {
	db *sql.DB
}

func NewReaction(db *sql.DB) *Reaction {
	return &Reaction{db: db}
}

func (r *Reaction) Upsert(ctx context.Context, pickID domain.PickID, e domain.ReactionEvent, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO reaction (pick_id, user_id, vote, changed_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (pick_id, user_id, vote) DO UPDATE SET removed_at = NULL, changed_at = excluded.changed_at`,
		pickID, e.UserID, e.Vote, formatTime(now))
	if err != nil {
		return fmt.Errorf("cannot store the vote on pick %d: %w", pickID, err)
	}
	return nil
}

func (r *Reaction) MarkRemoved(ctx context.Context, pickID domain.PickID, e domain.ReactionEvent, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE reaction SET removed_at = ?, changed_at = ?
WHERE pick_id = ? AND user_id = ? AND vote = ? AND removed_at IS NULL`,
		formatTime(now), formatTime(now), pickID, e.UserID, e.Vote)
	if err != nil {
		return fmt.Errorf("cannot remove the vote on pick %d: %w", pickID, err)
	}
	return nil
}

func (r *Reaction) ExistsChangedAfter(ctx context.Context, t time.Time) (bool, error) {
	var exists bool
	if err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM reaction WHERE changed_at > ?)`, formatTime(t)).Scan(&exists); err != nil {
		return false, fmt.Errorf("cannot check for changed votes: %w", err)
	}
	return exists, nil
}

func (r *Reaction) ListLatestNotRemoved(ctx context.Context, limit int) ([]domain.VotedJob, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT r.vote, p.url, p.title, s.title, pk.fit
FROM reaction r
JOIN pick pk ON pk.id = r.pick_id
JOIN job_post p ON p.id = pk.post_id
JOIN site s ON s.id = p.site_id
WHERE r.removed_at IS NULL
ORDER BY r.changed_at DESC, r.id DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list votes: %w", err)
	}
	defer rows.Close()

	votes := []domain.VotedJob{}
	for rows.Next() {
		var v domain.VotedJob
		var postURL string
		if err := rows.Scan(&v.Vote, &postURL, &v.Title, &v.SiteTitle, &v.Fit); err != nil {
			return nil, fmt.Errorf("cannot read vote: %w", err)
		}
		v.URL = domain.URL(postURL)
		votes = append(votes, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot list votes: %w", err)
	}
	return votes, nil
}
