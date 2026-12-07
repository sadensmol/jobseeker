package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

type Pick struct {
	db *sql.DB
}

func NewPick(db *sql.DB) *Pick {
	return &Pick{db: db}
}

type CreatePickData struct {
	PostID    domain.PostID
	RunID     domain.RunID
	ChannelID string
	MessageTS string
	Fit       string
	Now       time.Time
}

func (r *Pick) Create(ctx context.Context, d CreatePickData) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO pick (post_id, run_id, channel_id, message_ts, fit, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		d.PostID, d.RunID, d.ChannelID, d.MessageTS, d.Fit, formatTime(d.Now))
	if err != nil {
		return fmt.Errorf("cannot store the pick of post %d: %w", d.PostID, err)
	}
	return nil
}

func (r *Pick) FindByMessage(ctx context.Context, channelID, messageTS string) (domain.PostedPick, error) {
	var p domain.PostedPick
	err := r.db.QueryRowContext(ctx, `SELECT id, post_id FROM pick WHERE channel_id = ? AND message_ts = ?`, channelID, messageTS).
		Scan(&p.ID, &p.PostID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PostedPick{}, fmt.Errorf("pick at %s %s: %w", channelID, messageTS, domain.ErrNotFound)
	}
	if err != nil {
		return domain.PostedPick{}, fmt.Errorf("cannot find the pick at %s %s: %w", channelID, messageTS, err)
	}
	return p, nil
}
