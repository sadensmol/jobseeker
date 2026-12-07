package tests_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	ownerNotes    = "Remote Go backend roles only."
	learnedLine   = "Likes Go API work."
	tamperedNotes = "Notes rewritten by the agent."
)

type VotesSuite struct {
	tests.Suite
}

func TestVotesSuite(t *testing.T) {
	suite.Run(t, &VotesSuite{})
}

type votePair struct {
	Vote, URL string
}

// dayOneDigest posts the jobs as day one's picks and returns the header and the pick messages.
func (s *VotesSuite) dayOneDigest(jobs ...tests.Job) (*app.Bot, tests.SlackPost, []tests.SlackPost) {
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed(digestFeedPath, digestSiteTitle, jobs...))
	s.KeepAndPick(jobs...)
	s.RunDigest(bot, s.At(1, 11, 0))

	picks := make([]tests.SlackPost, 0, len(jobs))
	for _, job := range jobs {
		picks = append(picks, s.PostWith(job.URL))
	}
	return bot, s.PostWith(headerDay1), picks
}

// nextDigest adds a fresh job on the day, lets the agents answer and runs that day's digest.
func (s *VotesSuite) nextDigest(bot *app.Bot, day int, earlier []tests.Job) tests.Job {
	fresh := tests.NewJob(s.At(day, 8, 0).Format("fresh-2006-01-02"), s.At(day, 8, 0))
	s.Feeds.SetFeed(digestFeedPath, digestSiteTitle, append(earlier, fresh)...)
	s.KeepAndPick(fresh)
	s.Agents.ClearRuns()
	s.RunDigest(bot, s.At(day, 11, 0))
	return fresh
}

func (s *VotesSuite) updateVotes() []votePair {
	var in tests.UpdateInput
	s.Agents.Input(tests.Claude, tests.UpdateProfile, &in)
	pairs := []votePair{}
	for _, v := range in.Votes {
		pairs = append(pairs, votePair{Vote: v.Vote, URL: v.URL})
	}
	return pairs
}

func (s *VotesSuite) learnedProfile() tests.ProfileAnswer {
	return tests.ProfileAnswer{ProfileMD: fmt.Sprintf("## My notes\n%s\n\n## Learned\n- %s\n", tamperedNotes, learnedLine)}
}

func (s *VotesSuite) TestOwnerVotesReachTheProfileUpdate() {
	jobs := []tests.Job{tests.NewJob("liked", s.At(1, 8, 0)), tests.NewJob("disliked", s.At(1, 8, 1))}
	bot, _, picks := s.dayOneDigest(jobs...)
	s.Agents.AnswerAll(tests.UpdateProfile, s.learnedProfile())

	s.Vote(bot, tests.OwnerID, upReaction, picks[0])
	s.Vote(bot, tests.OwnerID, downReaction, picks[1])
	s.nextDigest(bot, 2, jobs)

	s.ElementsMatch([]votePair{{Vote: tests.VoteUp, URL: jobs[0].URL}, {Vote: tests.VoteDown, URL: jobs[1].URL}}, s.updateVotes())
	var in tests.UpdateInput
	s.Agents.Input(tests.Claude, tests.UpdateProfile, &in)
	for _, v := range in.Votes {
		if v.URL == jobs[0].URL {
			s.Equal(jobs[0].Title, v.Title)
			s.Equal(tests.Fit(jobs[0]), v.Fit)
			s.Equal(digestSiteTitle, v.Site)
		}
	}
}

func (s *VotesSuite) TestRemovedVoteIsDropped() {
	jobs := []tests.Job{tests.NewJob("changed-mind", s.At(1, 8, 0)), tests.NewJob("disliked", s.At(1, 8, 1))}
	bot, _, picks := s.dayOneDigest(jobs...)
	s.Agents.AnswerAll(tests.UpdateProfile, s.learnedProfile())

	s.Vote(bot, tests.OwnerID, upReaction, picks[0])
	s.Unvote(bot, tests.OwnerID, upReaction, picks[0])
	s.Vote(bot, tests.OwnerID, downReaction, picks[1])
	s.nextDigest(bot, 2, jobs)

	s.Equal([]votePair{{Vote: tests.VoteDown, URL: jobs[1].URL}}, s.updateVotes())
}

func (s *VotesSuite) TestOtherUsersEmojiMessagesAndChannelsAreIgnored() {
	jobs := []tests.Job{tests.NewJob("owner-liked", s.At(1, 8, 0)), tests.NewJob("owner-disliked", s.At(1, 8, 1))}
	bot, header, picks := s.dayOneDigest(jobs...)
	s.Agents.AnswerAll(tests.UpdateProfile, s.learnedProfile())

	s.Vote(bot, tests.OwnerID, upReaction, picks[0])
	s.Unvote(bot, tests.OtherUserID, upReaction, picks[0])
	s.Vote(bot, tests.OtherUserID, upReaction, picks[1])
	s.Vote(bot, tests.OwnerID, "heart", picks[1])
	s.Vote(bot, tests.OwnerID, upReaction, tests.SlackPost{Channel: tests.OtherChannelID, TS: picks[1].TS})
	s.Vote(bot, tests.OwnerID, upReaction, header)
	s.Vote(bot, tests.OwnerID, downReaction, picks[1])
	s.nextDigest(bot, 2, jobs)

	s.ElementsMatch([]votePair{{Vote: tests.VoteUp, URL: jobs[0].URL}, {Vote: tests.VoteDown, URL: jobs[1].URL}}, s.updateVotes())
}

func (s *VotesSuite) TestThumbNamesAndSkinTonesCount() {
	jobs := []tests.Job{tests.NewJob("toned-up", s.At(1, 8, 0)), tests.NewJob("named-down", s.At(1, 8, 1))}
	bot, _, picks := s.dayOneDigest(jobs...)
	s.Agents.AnswerAll(tests.UpdateProfile, s.learnedProfile())

	s.Vote(bot, tests.OwnerID, "thumbsup::skin-tone-3", picks[0])
	s.Vote(bot, tests.OwnerID, "thumbsdown", picks[1])
	s.nextDigest(bot, 2, jobs)

	s.ElementsMatch([]votePair{{Vote: tests.VoteUp, URL: jobs[0].URL}, {Vote: tests.VoteDown, URL: jobs[1].URL}}, s.updateVotes())
}

func (s *VotesSuite) TestVotesUpdateTheLearnedProfileBeforeTheDigest() {
	s.SetNotes(ownerNotes)
	jobs := []tests.Job{tests.NewJob("liked", s.At(1, 8, 0))}
	bot, _, picks := s.dayOneDigest(jobs...)
	s.Agents.AnswerAll(tests.UpdateProfile, s.learnedProfile())

	s.Vote(bot, tests.OwnerID, upReaction, picks[0])
	fresh := s.nextDigest(bot, 2, jobs)

	var update tests.UpdateInput
	s.Agents.Input(tests.Claude, tests.UpdateProfile, &update)
	s.Contains(update.ProfileMD, ownerNotes)
	var screen tests.ScreenInput
	s.Agents.Input(tests.Claude, tests.ScreenJobs, &screen)
	var pick tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &pick)
	for name, profile := range map[string]string{"screen": screen.ProfileMD, "pick": pick.ProfileMD} {
		s.Contains(profile, learnedLine, name)
		s.Contains(profile, ownerNotes, name)
		s.NotContains(profile, tamperedNotes, name)
	}
	s.Contains(s.PostWith(fresh.URL).Text, fresh.Title)

	shown, err := s.Profile("", "show")
	s.Require().NoError(err)
	s.Contains(shown, learnedLine)
	s.Contains(shown, ownerNotes)
	s.NotContains(shown, tamperedNotes)
}

func (s *VotesSuite) TestProfileUpdateRunsOnlyAfterVotesChanged() {
	jobs := []tests.Job{tests.NewJob("liked", s.At(1, 8, 0))}
	bot, _, picks := s.dayOneDigest(jobs...)
	s.Agents.AnswerAll(tests.UpdateProfile, s.learnedProfile())
	s.Equal(0, s.Agents.Runs(tests.Claude, tests.UpdateProfile))

	s.Vote(bot, tests.OwnerID, upReaction, picks[0])
	fresh := s.nextDigest(bot, 2, jobs)
	s.Equal(1, s.Agents.Runs(tests.Claude, tests.UpdateProfile))

	s.nextDigest(bot, 3, append(jobs, fresh))

	s.Equal(0, s.Agents.Runs(tests.Claude, tests.UpdateProfile))
	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
}

func (s *VotesSuite) TestFailedProfileUpdateKeepsTheOldProfileAndPosts() {
	s.SetNotes(ownerNotes)
	jobs := []tests.Job{tests.NewJob("liked", s.At(1, 8, 0))}
	bot, _, picks := s.dayOneDigest(jobs...)

	s.Vote(bot, tests.OwnerID, upReaction, picks[0])
	fresh := s.nextDigest(bot, 2, jobs)

	s.Equal(1, s.Agents.Runs(tests.Claude, tests.UpdateProfile))
	var screen tests.ScreenInput
	s.Agents.Input(tests.Claude, tests.ScreenJobs, &screen)
	s.Contains(screen.ProfileMD, ownerNotes)
	s.Contains(s.PostWith(fresh.URL).Text, fresh.Title)
}
