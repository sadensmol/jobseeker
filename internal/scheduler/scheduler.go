package scheduler

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/usecase"
)

type Data struct {
	Digest   *usecase.Digest
	Runs     *service.Runs
	At       DailyTime
	Location *time.Location
	Now      func() time.Time
}

type Scheduler struct {
	d           Data
	clockWarned bool
}

func New(d Data) *Scheduler {
	return &Scheduler{d: d}
}

// Tick runs the day's digest when it is due; the digest runs to its end before Tick returns.
func (s *Scheduler) Tick(ctx context.Context) {
	now := s.d.Now()
	if !ClockSane(now) {
		if !s.clockWarned {
			log.Ctx(ctx).Warn().Msgf("board clock is wrong (%s): scheduler waits", now.Format(time.RFC3339))
			s.clockWarned = true
		}
		return
	}
	s.clockWarned = false

	last, err := s.d.Runs.LastStartedAt(ctx, domain.RunKindDaily)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("scheduler cannot check the last digest")
		return
	}
	if !DigestDue(now.In(s.d.Location), s.d.At, last.In(s.d.Location)) {
		return
	}
	if err := s.d.Digest.Run(ctx); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("daily digest failed")
	}
}
