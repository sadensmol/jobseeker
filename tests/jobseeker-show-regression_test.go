package tests_test

import (
	"testing"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

// JobseekerShowRegressionSuite covers /jobseeker-show paths beyond the criteria: the digest lock after a failure and answer escaping.
type JobseekerShowRegressionSuite struct {
	tests.Suite
}

func TestJobseekerShowRegressionSuite(t *testing.T) {
	suite.Run(t, &JobseekerShowRegressionSuite{})
}

func (s *JobseekerShowRegressionSuite) TestFailedShowFreesTheDigestForTheNextOne() {
	job := tests.NewJob("failed-show", s.At(1, 8, 0))
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed(showFeedPath, digestSiteTitle, job))
	s.KeepAndPick(job)
	s.Agents.Fail(tests.Claude)
	s.Agents.Fail(tests.Codex)
	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.Require().Equal(showStartedText, ack)
	s.Require().Equal([]string{tests.DigestFailed}, replies)

	ack, replies = s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.Require().Equal(showStartedText, ack)
	s.Equal([]string{tests.DigestFailed}, replies)

	s.RunDigest(bot, s.At(1, 11, 0))
	s.Equal([]string{tests.DigestFailed}, s.PostTexts(0))
}

func (s *JobseekerShowRegressionSuite) TestAnswersOtherThanTheShowChannelLinkStayEscaped() {
	bot := s.StartBot(s.BotData())
	cases := []struct {
		name, command, text, want string
	}{
		{name: "sites answer", command: tests.SitesCommand, text: "remove a&b<c>", want: "No site a&amp;b&lt;c&gt;."},
		{name: "unknown command", command: "/jobseeker-<x>", want: "Unknown command /jobseeker-&lt;x&gt;."},
	}
	for _, c := range cases {
		s.Run(c.name, func() {
			ack := bot.SlashCommand(s.Ctx, slack.SlashCommand{
				Command:     c.command,
				Text:        c.text,
				UserID:      tests.OwnerID,
				ChannelID:   tests.ChannelID,
				ResponseURL: s.Slack.NewResponseURL(),
			})
			s.Equal(c.want, ack["text"])
		})
	}
}
