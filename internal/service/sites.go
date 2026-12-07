package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/feed"
	"github.com/sadensmol/jobseeker/internal/repository"
)

type Sites struct {
	repo  *repository.Site
	feeds *feed.Client
	now   func() time.Time
}

func NewSites(repo *repository.Site, feeds *feed.Client, now func() time.Time) *Sites {
	return &Sites{repo: repo, feeds: feeds, now: now}
}

// Add adds the job feed at raw, or the feed the page at raw links. It never reads an Upwork url.
func (s *Sites) Add(ctx context.Context, raw string) (domain.Site, error) {
	siteURL, err := domain.ParseURL(raw)
	if err != nil {
		return domain.Site{}, fmt.Errorf("cannot add %q: %w", raw, domain.ErrBadURL)
	}
	if siteURL.IsUpwork() {
		return domain.Site{}, fmt.Errorf("cannot add %s: %w", siteURL, domain.ErrUpwork)
	}
	existing, err := s.repo.FindByRef(ctx, domain.SiteRef{URL: siteURL})
	switch {
	case err == nil:
		return existing, fmt.Errorf("site %d: %w", existing.ID, domain.ErrAlreadyExists)
	case !errors.Is(err, domain.ErrNotFound):
		return domain.Site{}, err
	}

	info, err := s.feeds.Resolve(ctx, siteURL)
	if err != nil {
		return domain.Site{}, fmt.Errorf("cannot add %s: %w", siteURL, err)
	}
	if info.FeedURL.IsUpwork() {
		return domain.Site{}, fmt.Errorf("cannot add %s: %w", info.FeedURL, domain.ErrUpwork)
	}
	title := info.Title
	if title == "" {
		parsed, err := url.Parse(string(info.FeedURL))
		if err != nil {
			return domain.Site{}, fmt.Errorf("cannot read feed url %s: %w", info.FeedURL, err)
		}
		title = parsed.Hostname()
	}
	site, err := s.repo.Create(ctx, domain.Site{URL: siteURL, FeedURL: info.FeedURL, Title: title, Status: domain.SiteActive}, s.now())
	if err != nil {
		return domain.Site{}, err
	}
	return site, nil
}

func (s *Sites) List(ctx context.Context) ([]domain.Site, error) {
	return s.repo.List(ctx)
}

func (s *Sites) ListActive(ctx context.Context) ([]domain.Site, error) {
	return s.repo.ListActive(ctx)
}

func (s *Sites) Remove(ctx context.Context, ref domain.SiteRef) (domain.Site, error) {
	site, err := s.repo.FindByRef(ctx, ref)
	if err != nil {
		return domain.Site{}, err
	}
	if err := s.repo.Delete(ctx, site.ID); err != nil {
		return domain.Site{}, err
	}
	return site, nil
}

func (s *Sites) Pause(ctx context.Context, ref domain.SiteRef) (domain.Site, error) {
	return s.setStatus(ctx, ref, domain.SitePaused)
}

func (s *Sites) Resume(ctx context.Context, ref domain.SiteRef) (domain.Site, error) {
	return s.setStatus(ctx, ref, domain.SiteActive)
}

func (s *Sites) setStatus(ctx context.Context, ref domain.SiteRef, status domain.SiteStatus) (domain.Site, error) {
	site, err := s.repo.FindByRef(ctx, ref)
	if err != nil {
		return domain.Site{}, err
	}
	if err := s.repo.UpdateStatus(ctx, site.ID, status, s.now()); err != nil {
		return domain.Site{}, err
	}
	site.Status = status
	return site, nil
}
