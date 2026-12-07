package tests_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

// ScreenFactsSuite: a client fact the bot cannot read counts as unknown; it never rejects the screen answer (AC10).
type ScreenFactsSuite struct {
	tests.Suite
}

func TestScreenFactsSuite(t *testing.T) {
	suite.Run(t, &ScreenFactsSuite{})
}

func (s *ScreenFactsSuite) TestUnreadableMemberSinceIsUnknownAndTheDigestGoesOut() {
	badDates := map[string]string{
		"month-only":   "2021-05",
		"words":        "May 2021",
		"relative":     "yesterday",
		"out-of-range": "2021-13-45",
	}
	clean := tests.NewJob("clean-client", s.At(1, 8, 0))
	jobs := []tests.Job{clean}
	urls := []string{clean.URL}
	screened := []tests.Screened{tests.Kept(clean.URL)}
	picks := []tests.Pick{{URL: clean.URL, Fit: tests.Fit(clean)}}
	for slug, date := range badDates {
		job := tests.NewJob(slug, s.At(1, 8, len(jobs)))
		jobs = append(jobs, job)
		urls = append(urls, job.URL)
		result := tests.Kept(job.URL)
		result.Client = tests.Client{MemberSince: tests.Ptr(date), TotalSpent: tests.Ptr(0.0)}
		screened = append(screened, result)
		picks = append(picks, tests.Pick{URL: job.URL, Fit: tests.Fit(job)})
	}
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: screened})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: picks})
	d := s.BotData()
	d.DigestSize = len(jobs)
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed(feedPath, siteTitle, jobs...))

	s.RunDigest(bot, s.At(1, 11, 0))

	for _, post := range s.Slack.Posts() {
		s.NotContains(post.Text, tests.DigestFailed)
	}
	var in tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &in)
	s.ElementsMatch(urls, tests.CandidateURLs(in))
	for _, job := range jobs {
		text := s.PostWith(job.URL).Text
		s.Contains(text, tests.Fit(job))
		s.NotContains(text, "member since")
	}
}

func (s *ScreenFactsSuite) TestUnreadableMemberSinceIsNotScreenedAgain() {
	job := tests.NewJob("bad-date-once", s.At(1, 8, 0))
	result := tests.Kept(job.URL)
	result.Client = tests.Client{MemberSince: tests.Ptr("May 2021")}
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{result}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed(feedPath, siteTitle, job))

	s.RunDigest(bot, s.At(1, 11, 0))
	s.RunDigest(bot, s.At(2, 11, 0))

	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
	s.Zero(s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal([]string{tests.NoGoodJobs, tests.NoGoodJobs}, s.PostTexts(0))
}
