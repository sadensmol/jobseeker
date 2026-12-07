package service

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/feed"
	"github.com/sadensmol/jobseeker/internal/repository"
)

type Posts struct {
	posts      *repository.Post
	screenings *repository.Screening
	feeds      *feed.Client
	now        func() time.Time
}

func NewPosts(posts *repository.Post, screenings *repository.Screening, feeds *feed.Client, now func() time.Time) *Posts {
	return &Posts{posts: posts, screenings: screenings, feeds: feeds, now: now}
}

// FetchNew reads each site and stores the posts it has not seen; a site that fails is logged and skipped.
func (p *Posts) FetchNew(ctx context.Context, sites []domain.Site) {
	for _, site := range sites {
		items, err := p.feeds.Fetch(ctx, site.FeedURL)
		if err != nil {
			log.Ctx(ctx).Warn().Err(err).Msgf("cannot read site %d %s", site.ID, site.FeedURL)
			continue
		}
		added := 0
		for _, item := range items {
			isNew, err := p.posts.CreateIfNew(ctx, domain.Post{
				SiteID:      site.ID,
				URL:         item.URL,
				Title:       item.Title,
				Text:        item.Text,
				PublishedAt: item.PublishedAt,
				FirstSeenAt: p.now(),
			})
			if err != nil {
				log.Ctx(ctx).Error().Err(err).Msgf("cannot store a post of site %d", site.ID)
				continue
			}
			if isNew {
				added++
			}
		}
		log.Ctx(ctx).Info().Msgf("site %d %s: %d posts, %d new", site.ID, site.FeedURL, len(items), added)
	}
}

func (p *Posts) NotScreenedSeenSince(ctx context.Context, since time.Time, limit int) ([]domain.Post, error) {
	return p.posts.ListNotScreenedSeenSince(ctx, since, limit)
}

func (p *Posts) SaveScreenings(ctx context.Context, screenings []domain.Screening) error {
	for _, s := range screenings {
		if err := p.screenings.CreateIfNew(ctx, s, p.now()); err != nil {
			return fmt.Errorf("cannot save screen results: %w", err)
		}
	}
	return nil
}

func (p *Posts) KeptNotPickedSeenSince(ctx context.Context, since time.Time) ([]domain.Candidate, error) {
	return p.screenings.ListKeptNotPickedSeenSince(ctx, since)
}
