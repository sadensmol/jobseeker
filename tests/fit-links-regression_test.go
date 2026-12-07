package tests_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

// FitLinksSuite: Slack turns a bare domain into a link, so a posted fit line must not carry one.
type FitLinksSuite struct {
	tests.Suite
}

func TestFitLinksSuite(t *testing.T) {
	suite.Run(t, &FitLinksSuite{})
}

func (s *FitLinksSuite) TestFitLineHasNoBareDomain() {
	job := tests.NewJob("bare-domain", s.At(1, 8, 0))
	const fitStart = "Strong Go match"
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(job.URL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{
		URL: job.URL,
		Fit: fmt.Sprintf("%s, reply on evil.example.com or EVIL.EXAMPLE.ORG.", fitStart),
	}}})
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed(feedPath, siteTitle, job))

	s.RunDigest(bot, s.At(1, 11, 0))

	var why string
	for line := range strings.Lines(s.PostWith(job.URL).Text) {
		if strings.HasPrefix(line, whyPrefix) {
			why = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, whyPrefix)))
		}
	}
	s.Require().NotEmpty(why, "the pick has no Why line")
	s.True(strings.HasPrefix(why, strings.ToLower(fitStart)), "why %q", why)
	s.NotContains(why, "evil.example.com")
	s.NotContains(why, "evil.example.org")
}

func (s *FitLinksSuite) TestFitLineKeepsWordsThatAreNotLinks() {
	job := tests.NewJob("tech-words", s.At(1, 8, 0))
	const keptWords = "Your Node.js/TypeScript stack and Go 1.22/1.23 services fit"
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(job.URL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{
		URL: job.URL,
		Fit: fmt.Sprintf("%s, see https://evil.example.com/x or evil.example.org.", keptWords),
	}}})
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed(feedPath, siteTitle, job))

	s.RunDigest(bot, s.At(1, 11, 0))

	var why string
	for line := range strings.Lines(s.PostWith(job.URL).Text) {
		if strings.HasPrefix(line, whyPrefix) {
			why = strings.TrimSpace(strings.TrimPrefix(line, whyPrefix))
		}
	}
	s.Require().NotEmpty(why, "the pick has no Why line")
	s.True(strings.HasPrefix(why, keptWords), "why %q", why)
	for _, link := range []string{"https://", "evil.example.com", "evil.example.org"} {
		s.NotContains(strings.ToLower(why), link)
	}
}
