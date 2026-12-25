package usecase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/llm"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/slackpost"
)

const (
	candidateWindow = 72 * time.Hour
	maxScreened     = 100
	maxCandidates   = 50
	updateVotes     = 50
	showSize        = 10
	headerDateForm  = "Mon, 2 Jan"
	upReaction      = "+1"
	downReaction    = "-1"

	noGoodJobsText   = "No good jobs today."
	digestFailedText = "Job digest failed: no agent could answer. See the logs."
)

type DigestData struct {
	Sites     *service.Sites
	Posts     *service.Posts
	Picks     *service.Picks
	Votes     *service.Votes
	Profile   *service.Profile
	Runs      *service.Runs
	LLM       *llm.Runner
	Poster    *slackpost.Poster
	ChannelID string
	Size      int
	Rules     domain.RateRules
	Location  *time.Location
	Now       func() time.Time
}

// DigestResult is what a digest did when it did not fail.
type DigestResult string

const (
	DigestPosted       DigestResult = "posted"
	DigestNoActiveSite DigestResult = "no active site"
	DigestNoGoodJobs   DigestResult = "no good jobs"
)

// Digest runs one digest at a time: two runs at once could pick the same post.
type Digest struct {
	d       DigestData
	running sync.Mutex
}

func NewDigest(d DigestData) *Digest {
	return &Digest{d: d}
}

// Run makes the day's digest and records the run, so the scheduler runs it once a day. It waits for a running digest.
func (g *Digest) Run(ctx context.Context) error {
	g.running.Lock()
	defer g.running.Unlock()

	result, err := g.recorded(ctx, domain.RunKindDaily)
	if err != nil {
		g.failed(ctx, err)
		return err
	}
	switch result {
	case DigestNoGoodJobs:
		return g.noGoodJobs(ctx)
	case DigestNoActiveSite:
		log.Ctx(ctx).Info().Msg("daily digest: no active site, nothing to post")
	case DigestPosted:
	}
	return nil
}

// Show is an on-demand digest that holds the digest lock from BeginShow until Run ends.
type Show struct {
	digest *Digest
}

// BeginShow returns false while a digest runs; otherwise the caller must Run the show to free the digest.
func (g *Digest) BeginShow() (*Show, bool) {
	if !g.running.TryLock() {
		return nil, false
	}
	return &Show{digest: g}, true
}

// Run posts up to 10 picks to the channel; every outcome without picks is left to the caller.
func (s *Show) Run(ctx context.Context) (DigestResult, error) {
	defer s.digest.running.Unlock()
	return s.digest.recorded(ctx, domain.RunKindShow)
}

func (g *Digest) recorded(ctx context.Context, kind domain.RunKind) (DigestResult, error) {
	runID, err := g.d.Runs.Start(ctx, kind)
	if err != nil {
		return "", err
	}
	result, runErr := g.digest(ctx, kind, runID)
	status := domain.RunDone
	if runErr != nil {
		status = domain.RunFailed
	}
	if err := g.d.Runs.Finish(ctx, runID, status); err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("cannot record the end of %s digest run %d", kind, runID)
	}
	if runErr != nil {
		return "", fmt.Errorf("%s digest run %d failed: %w", kind, runID, runErr)
	}
	return result, nil
}

func (g *Digest) digest(ctx context.Context, kind domain.RunKind, runID domain.RunID) (DigestResult, error) {
	sites, err := g.d.Sites.ListActive(ctx)
	if err != nil {
		return "", err
	}
	if len(sites) == 0 {
		return DigestNoActiveSite, nil
	}
	g.d.Posts.FetchNew(ctx, sites)

	profile, err := g.learnedProfile(ctx)
	if err != nil {
		return "", err
	}
	since := g.d.Now().Add(-candidateWindow)
	if err := g.screen(ctx, profile, since); err != nil {
		return "", err
	}

	candidates, err := g.candidates(ctx, since)
	if err != nil {
		return "", err
	}
	if len(candidates) == 0 {
		return DigestNoGoodJobs, nil
	}
	size := g.d.Size
	if kind == domain.RunKindShow {
		size = showSize
	}
	picks, err := g.d.LLM.PickJobs(ctx, profile, candidates, size)
	if err != nil {
		return "", fmt.Errorf("cannot pick jobs: %w", err)
	}
	if len(picks) == 0 {
		return DigestNoGoodJobs, nil
	}
	if err := g.post(ctx, kind, runID, candidates, picks); err != nil {
		return "", err
	}
	return DigestPosted, nil
}

func (g *Digest) screen(ctx context.Context, profile domain.Profile, since time.Time) error {
	posts, err := g.d.Posts.NotScreenedSeenSince(ctx, since, maxScreened)
	if err != nil {
		return err
	}
	if len(posts) == 0 {
		return nil
	}
	screenings, err := g.d.LLM.ScreenJobs(ctx, profile, posts)
	if err != nil {
		return fmt.Errorf("cannot screen posts: %w", err)
	}
	return g.d.Posts.SaveScreenings(ctx, screenings)
}

// candidates are the kept posts that break no client or rate rule, newest first.
func (g *Digest) candidates(ctx context.Context, since time.Time) ([]domain.Candidate, error) {
	kept, err := g.d.Posts.KeptNotPickedSeenSince(ctx, since)
	if err != nil {
		return nil, err
	}
	candidates := make([]domain.Candidate, 0, len(kept))
	for _, c := range kept {
		if reason, drop := c.DropReason(g.d.Rules, g.d.Now()); drop {
			log.Ctx(ctx).Info().Msgf("dropped post %d %s: %s", c.Post.ID, c.Post.URL, reason)
			continue
		}
		candidates = append(candidates, c)
		if len(candidates) == maxCandidates {
			break
		}
	}
	return candidates, nil
}

// learnedProfile updates the learned part of the profile when votes changed since the last update.
// A failed update keeps the old profile: the digest still goes out.
func (g *Digest) learnedProfile(ctx context.Context) (domain.Profile, error) {
	current, err := g.currentProfile(ctx)
	if err != nil {
		return "", err
	}
	lastLearned, err := g.d.Profile.LastLearnedAt(ctx)
	if err != nil {
		return "", err
	}
	changed, err := g.d.Votes.ChangedSince(ctx, lastLearned)
	if err != nil {
		return "", err
	}
	if !changed {
		return current, nil
	}
	votes, err := g.d.Votes.Recent(ctx, updateVotes)
	if err != nil {
		return "", err
	}
	next, err := g.d.LLM.UpdateProfile(ctx, current, votes)
	if err != nil {
		log.Ctx(ctx).Warn().Err(err).Msg("cannot learn from the votes: the digest uses the old profile")
		return current, nil
	}
	if err := g.d.Profile.Save(ctx, next, domain.ProfileUpdate); err != nil {
		return "", fmt.Errorf("cannot save the learned profile: %w", err)
	}
	return g.currentProfile(ctx)
}

func (g *Digest) currentProfile(ctx context.Context) (domain.Profile, error) {
	profile, err := g.d.Profile.Current(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return profile, nil
}

func (g *Digest) post(ctx context.Context, kind domain.RunKind, runID domain.RunID, candidates []domain.Candidate, picks []domain.Pick) error {
	byURL := make(map[domain.URL]domain.Candidate, len(candidates))
	for _, c := range candidates {
		byURL[c.Post.URL] = c
	}
	if _, err := g.d.Poster.Text(ctx, g.header(kind, len(picks))); err != nil {
		return err
	}
	for _, pick := range picks {
		candidate := byURL[pick.URL]
		ts, err := g.d.Poster.Pick(ctx, candidate, pick.Fit)
		if err != nil {
			return err
		}
		if err := g.d.Picks.Create(ctx, service.CreatePickData{
			PostID:    candidate.Post.ID,
			RunID:     runID,
			ChannelID: g.d.ChannelID,
			MessageTS: ts,
			Fit:       pick.Fit,
		}); err != nil {
			return err
		}
		for _, name := range []string{upReaction, downReaction} {
			if err := g.d.Poster.React(ctx, ts, name); err != nil {
				log.Ctx(ctx).Warn().Err(err).Msgf("cannot add the vote buttons to pick %s", ts)
			}
		}
	}
	log.Ctx(ctx).Info().Msgf("%s digest run %d posted %d picks", kind, runID, len(picks))
	return nil
}

func (g *Digest) header(kind domain.RunKind, picks int) string {
	noun := "picks"
	if picks == 1 {
		noun = "pick"
	}
	if kind == domain.RunKindShow {
		return fmt.Sprintf("Jobs now: %d %s", picks, noun)
	}
	return fmt.Sprintf("Jobs for %s: %d %s", g.d.Now().In(g.d.Location).Format(headerDateForm), picks, noun)
}

func (g *Digest) noGoodJobs(ctx context.Context) error {
	_, err := g.d.Poster.Text(ctx, noGoodJobsText)
	return err
}

// failed tells the channel when no agent could answer; the error goes to the run and the log.
func (g *Digest) failed(ctx context.Context, err error) {
	if errors.Is(err, llm.ErrAllBackendsFailed) {
		if _, postErr := g.d.Poster.Text(ctx, digestFailedText); postErr != nil {
			log.Ctx(ctx).Error().Err(postErr).Msg("cannot tell the channel that the digest failed")
		}
	}
}
