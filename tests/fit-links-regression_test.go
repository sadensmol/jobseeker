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

// fitWithLink is a fit line with tech names and versions that stay, and one link the bot must remove.
func fitWithLink(link string) string {
	return fmt.Sprintf("Uses Node.js/TypeScript, Go 1.22/1.23, ASP.NET and Socket.io; contact %s today.", link)
}

func (s *FitLinksSuite) TestFitLineDropsEveryDomainButKeepsTechNames() {
	links := map[string]string{
		"example.travel":         "example.travel",
		"evil.museum":            "evil.museum",
		"EVIL.Photography":       "evil.photography",
		"foo,evil.com/x":         "evil.com",
		"(evil.dev)":             "evil.dev",
		"[evil.travel/path]":     "evil.travel",
		"see:evil.shop":          "evil.shop",
		"x;mail.evil.travel":     "evil.travel",
		"\"evil.museum\".":       "evil.museum",
		"jobs/evil.travel/apply": "evil.travel",
	}
	jobs := make([]tests.Job, 0, len(links))
	screened := make([]tests.Screened, 0, len(links))
	picks := make([]tests.Pick, 0, len(links))
	hosts := map[string]string{}
	names := map[string]string{}
	for link, host := range links {
		job := tests.NewJob(fmt.Sprintf("link-%d", len(jobs)), s.At(1, 8, len(jobs)))
		jobs = append(jobs, job)
		hosts[job.URL] = host
		names[job.URL] = link
		screened = append(screened, tests.Kept(job.URL))
		picks = append(picks, tests.Pick{URL: job.URL, Fit: fitWithLink(link)})
	}
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: screened})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: picks})
	d := s.BotData()
	d.DigestSize = len(links)
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed(feedPath, siteTitle, jobs...))

	s.RunDigest(bot, s.At(1, 11, 0))

	for _, job := range jobs {
		s.Run(names[job.URL], func() {
			var why string
			for line := range strings.Lines(s.PostWith(job.URL).Text) {
				if strings.HasPrefix(line, whyPrefix) {
					why = strings.TrimSpace(strings.TrimPrefix(line, whyPrefix))
				}
			}
			s.Require().NotEmpty(why, "the pick has no Why line")
			for _, word := range []string{"Node.js/TypeScript", "1.22/1.23", "ASP.NET", "Socket.io"} {
				s.Contains(why, word)
			}
			s.NotContains(strings.ToLower(why), hosts[job.URL])
		})
	}
}
