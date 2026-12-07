package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

type Screening struct {
	db *sql.DB
}

func NewScreening(db *sql.DB) *Screening {
	return &Screening{db: db}
}

type repositoryScreening domain.Screening

func (s repositoryScreening) memberSince() sql.NullString {
	if s.Client.MemberSince == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: domain.FormatMemberSince(*s.Client.MemberSince), Valid: true}
}

// CreateIfNew keeps the first screen result of a post.
func (r *Screening) CreateIfNew(ctx context.Context, s domain.Screening, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO screening (post_id, verdict, reason, rate_type, rate_min, rate_max, rate_currency,
    client_country, client_member_since, client_total_spent, client_hire_rate, client_avg_hourly_paid,
    client_payment_verified, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (post_id) DO NOTHING`,
		s.PostID, s.Verdict, s.Reason, s.Rate.Type, s.Rate.Min, s.Rate.Max, s.Rate.Currency,
		s.Client.Country, repositoryScreening(s).memberSince(), s.Client.TotalSpent, s.Client.HireRate,
		s.Client.AvgHourlyPaid, s.Client.PaymentVerified, formatTime(now))
	if err != nil {
		return fmt.Errorf("cannot store the screen result of post %d: %w", s.PostID, err)
	}
	return nil
}

// ListKeptNotPickedSeenSince lists the kept posts first seen at or after since that were never picked, newest first.
func (r *Screening) ListKeptNotPickedSeenSince(ctx context.Context, since time.Time) ([]domain.Candidate, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT p.id, p.site_id, s.title, p.url, p.title, p.text, p.published_at, p.first_seen_at,
    sc.verdict, sc.reason, sc.rate_type, sc.rate_min, sc.rate_max, sc.rate_currency,
    sc.client_country, sc.client_member_since, sc.client_total_spent, sc.client_hire_rate,
    sc.client_avg_hourly_paid, sc.client_payment_verified
FROM job_post p
JOIN site s ON s.id = p.site_id
JOIN screening sc ON sc.post_id = p.id
WHERE sc.verdict = ? AND p.first_seen_at >= ? AND NOT EXISTS (SELECT 1 FROM pick pk WHERE pk.post_id = p.id)
ORDER BY p.first_seen_at DESC, p.published_at DESC, p.id DESC`,
		domain.VerdictKeep, formatTime(since))
	if err != nil {
		return nil, fmt.Errorf("cannot list candidates: %w", err)
	}
	defer rows.Close()

	candidates := []domain.Candidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot list candidates: %w", err)
	}
	return candidates, nil
}

func scanCandidate(row rowScanner) (domain.Candidate, error) {
	var sc domain.Screening
	var verdict, rateType string
	var memberSince sql.NullString
	post, err := scanPost(row, &verdict, &sc.Reason, &rateType, &sc.Rate.Min, &sc.Rate.Max, &sc.Rate.Currency,
		&sc.Client.Country, &memberSince, &sc.Client.TotalSpent, &sc.Client.HireRate, &sc.Client.AvgHourlyPaid,
		&sc.Client.PaymentVerified)
	if err != nil {
		return domain.Candidate{}, err
	}
	sc.PostID, sc.Verdict, sc.Rate.Type = post.ID, domain.Verdict(verdict), domain.RateType(rateType)
	if memberSince.Valid {
		since, err := domain.ParseMemberSince(memberSince.String)
		if err != nil {
			return domain.Candidate{}, fmt.Errorf("cannot read post %d: %w", post.ID, err)
		}
		sc.Client.MemberSince = &since
	}
	return domain.Candidate{Post: post, Screening: sc}, nil
}
