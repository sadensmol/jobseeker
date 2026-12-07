package service

import (
	"context"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/repository"
)

type Picks struct {
	repo *repository.Pick
	now  func() time.Time
}

func NewPicks(repo *repository.Pick, now func() time.Time) *Picks {
	return &Picks{repo: repo, now: now}
}

type CreatePickData struct {
	PostID    domain.PostID
	RunID     domain.RunID
	ChannelID string
	MessageTS string
	Fit       string
}

func (p *Picks) Create(ctx context.Context, d CreatePickData) error {
	return p.repo.Create(ctx, repository.CreatePickData{
		PostID:    d.PostID,
		RunID:     d.RunID,
		ChannelID: d.ChannelID,
		MessageTS: d.MessageTS,
		Fit:       d.Fit,
		Now:       p.now(),
	})
}

func (p *Picks) FindByMessage(ctx context.Context, channelID, messageTS string) (domain.PostedPick, error) {
	return p.repo.FindByMessage(ctx, channelID, messageTS)
}
