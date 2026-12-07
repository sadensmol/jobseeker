package service

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/repository"
)

type Votes struct {
	reactions *repository.Reaction
	picks     *Picks
	now       func() time.Time
}

func NewVotes(reactions *repository.Reaction, picks *Picks, now func() time.Time) *Votes {
	return &Votes{reactions: reactions, picks: picks, now: now}
}

func (v *Votes) Add(ctx context.Context, e domain.ReactionEvent) error {
	return v.apply(ctx, e, v.reactions.Upsert)
}

func (v *Votes) Remove(ctx context.Context, e domain.ReactionEvent) error {
	return v.apply(ctx, e, v.reactions.MarkRemoved)
}

func (v *Votes) ChangedSince(ctx context.Context, t time.Time) (bool, error) {
	return v.reactions.ExistsChangedAfter(ctx, t)
}

func (v *Votes) Recent(ctx context.Context, limit int) ([]domain.VotedJob, error) {
	return v.reactions.ListLatestNotRemoved(ctx, limit)
}

// apply ignores a reaction on a message that is not a pick, such as the digest header.
func (v *Votes) apply(
	ctx context.Context,
	e domain.ReactionEvent,
	write func(context.Context, domain.PickID, domain.ReactionEvent, time.Time) error,
) error {
	pick, err := v.picks.FindByMessage(ctx, e.ChannelID, e.MessageTS)
	if errors.Is(err, domain.ErrNotFound) {
		log.Ctx(ctx).Debug().Msgf("ignoring a reaction on message %s %s: not a pick", e.ChannelID, e.MessageTS)
		return nil
	}
	if err != nil {
		return err
	}
	return write(ctx, pick.ID, e, v.now())
}
