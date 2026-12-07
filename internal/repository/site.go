package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

const siteColumns = "id, url, feed_url, title, status"

type Site struct {
	db *sql.DB
}

func NewSite(db *sql.DB) *Site {
	return &Site{db: db}
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSite(row rowScanner) (domain.Site, error) {
	var s domain.Site
	var siteURL, feedURL, status string
	if err := row.Scan(&s.ID, &siteURL, &feedURL, &s.Title, &status); err != nil {
		return domain.Site{}, err
	}
	s.URL, s.FeedURL, s.Status = domain.URL(siteURL), domain.URL(feedURL), domain.SiteStatus(status)
	return s, nil
}

func (r *Site) Create(ctx context.Context, s domain.Site, now time.Time) (domain.Site, error) {
	err := r.db.QueryRowContext(ctx, `
INSERT INTO site (url, feed_url, title, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (feed_url) DO NOTHING
RETURNING id`,
		s.URL, s.FeedURL, s.Title, s.Status, formatTime(now), formatTime(now),
	).Scan(&s.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Site{}, fmt.Errorf("site with feed %s: %w", s.FeedURL, domain.ErrAlreadyExists)
	}
	if err != nil {
		return domain.Site{}, fmt.Errorf("cannot create site %s: %w", s.FeedURL, err)
	}
	return s, nil
}

func (r *Site) List(ctx context.Context) ([]domain.Site, error) {
	return r.list(ctx, fmt.Sprintf("SELECT %s FROM site ORDER BY id", siteColumns))
}

func (r *Site) ListActive(ctx context.Context) ([]domain.Site, error) {
	return r.list(ctx, fmt.Sprintf("SELECT %s FROM site WHERE status = ? ORDER BY id", siteColumns), domain.SiteActive)
}

func (r *Site) list(ctx context.Context, query string, args ...any) ([]domain.Site, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("cannot list sites: %w", err)
	}
	defer rows.Close()

	sites := []domain.Site{}
	for rows.Next() {
		s, err := scanSite(rows)
		if err != nil {
			return nil, fmt.Errorf("cannot read site: %w", err)
		}
		sites = append(sites, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot list sites: %w", err)
	}
	return sites, nil
}

// FindByRef finds the site by its id, or by the url the owner added or its feed url.
func (r *Site) FindByRef(ctx context.Context, ref domain.SiteRef) (domain.Site, error) {
	query := fmt.Sprintf("SELECT %s FROM site WHERE id = ?", siteColumns)
	args := []any{ref.ID}
	if ref.ID == 0 {
		query = fmt.Sprintf("SELECT %s FROM site WHERE url = ? OR feed_url = ? ORDER BY id LIMIT 1", siteColumns)
		args = []any{ref.URL, ref.URL}
	}
	s, err := scanSite(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Site{}, fmt.Errorf("site %s: %w", ref, domain.ErrNotFound)
	}
	if err != nil {
		return domain.Site{}, fmt.Errorf("cannot find site: %w", err)
	}
	return s, nil
}

func (r *Site) UpdateStatus(ctx context.Context, id domain.SiteID, status domain.SiteStatus, now time.Time) error {
	result, err := r.db.ExecContext(ctx, `UPDATE site SET status = ?, updated_at = ? WHERE id = ?`, status, formatTime(now), id)
	if err != nil {
		return fmt.Errorf("cannot set site %d %s: %w", id, status, err)
	}
	return requireAffected(result, fmt.Sprintf("site %d", id))
}

func (r *Site) Delete(ctx context.Context, id domain.SiteID) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM site WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("cannot remove site %d: %w", id, err)
	}
	return requireAffected(result, fmt.Sprintf("site %d", id))
}
