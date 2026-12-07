package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

type Post struct {
	db *sql.DB
}

func NewPost(db *sql.DB) *Post {
	return &Post{db: db}
}

// CreateIfNew stores the post unless its url is stored already; it reports whether it stored it.
func (r *Post) CreateIfNew(ctx context.Context, p domain.Post) (bool, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `
INSERT INTO job_post (site_id, url, title, text, published_at, first_seen_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (url) DO NOTHING
RETURNING id`,
		p.SiteID, p.URL, p.Title, p.Text, formatOptionalTime(p.PublishedAt), formatTime(p.FirstSeenAt),
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot store post %s: %w", p.URL, err)
	}
	return true, nil
}

// ListNotScreenedSeenSince lists the newest posts first seen at or after since that have no screen result.
func (r *Post) ListNotScreenedSeenSince(ctx context.Context, since time.Time, limit int) ([]domain.Post, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT p.id, p.site_id, s.title, p.url, p.title, p.text, p.published_at, p.first_seen_at
FROM job_post p
JOIN site s ON s.id = p.site_id
WHERE p.first_seen_at >= ? AND NOT EXISTS (SELECT 1 FROM screening sc WHERE sc.post_id = p.id)
ORDER BY p.first_seen_at DESC, p.published_at DESC, p.id DESC
LIMIT ?`,
		formatTime(since), limit)
	if err != nil {
		return nil, fmt.Errorf("cannot list posts to screen: %w", err)
	}
	defer rows.Close()

	posts := []domain.Post{}
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot list posts to screen: %w", err)
	}
	return posts, nil
}

func scanPost(row rowScanner, extra ...any) (domain.Post, error) {
	var p domain.Post
	var postURL, firstSeen string
	var published sql.NullString
	dest := append([]any{&p.ID, &p.SiteID, &p.SiteTitle, &postURL, &p.Title, &p.Text, &published, &firstSeen}, extra...)
	if err := row.Scan(dest...); err != nil {
		return domain.Post{}, fmt.Errorf("cannot read post: %w", err)
	}
	p.URL = domain.URL(postURL)
	var err error
	if p.PublishedAt, err = parseOptionalTime(published); err != nil {
		return domain.Post{}, err
	}
	if p.FirstSeenAt, err = parseTime(firstSeen); err != nil {
		return domain.Post{}, err
	}
	return p, nil
}
