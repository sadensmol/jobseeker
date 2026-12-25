package service

import (
	"context"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/repository"
)

type Runs struct {
	repo *repository.Run
	now  func() time.Time
}

func NewRuns(repo *repository.Run, now func() time.Time) *Runs {
	return &Runs{repo: repo, now: now}
}

func (r *Runs) Start(ctx context.Context, kind domain.RunKind) (domain.RunID, error) {
	return r.repo.Create(ctx, kind, r.now())
}

func (r *Runs) Finish(ctx context.Context, id domain.RunID, status domain.RunStatus) error {
	return r.repo.Finish(ctx, id, status, r.now())
}

func (r *Runs) FailInterrupted(ctx context.Context) (int64, error) {
	return r.repo.FailRunning(ctx, r.now())
}

func (r *Runs) LastStartedAt(ctx context.Context, kind domain.RunKind) (time.Time, error) {
	return r.repo.LastStartedAt(ctx, kind)
}
