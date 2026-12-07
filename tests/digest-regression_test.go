package tests_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

const regressionFeedPath = "/regression.xml"

// DigestRegressionSuite covers digest paths beyond the criteria: Slack faults, escaping, limits and the clock.
type DigestRegressionSuite struct {
	tests.Suite
}

func TestDigestRegressionSuite(t *testing.T) {
	suite.Run(t, &DigestRegressionSuite{})
}

func (s *DigestRegressionSuite) proxy(failing ...string) *tests.SlackProxy {
	proxy, err := tests.NewSlackProxy(s.Slack.URL, failing...)
	s.Require().NoError(err)
	return proxy
}

func (s *DigestRegressionSuite) startWith(d app.BotData, jobs ...tests.Job) *app.Bot {
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed(regressionFeedPath, digestSiteTitle, jobs...))
	return bot
}

func (s *DigestRegressionSuite) pickInput() tests.PickInput {
	var in tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &in)
	return in
}

func (s *DigestRegressionSuite) TestPickStaysPostedWhenTheVoteButtonsFail() {
	proxy := s.proxy("reactions.add")
	defer proxy.Close()
	job := tests.NewJob("no-buttons", s.At(1, 8, 0))
	d := s.BotData()
	d.SlackAPIURL = proxy.APIURL()
	bot := s.startWith(d, job)
	s.KeepAndPick(job)

	s.RunDigest(bot, s.At(1, 11, 0))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
	s.Empty(s.Slack.Reactions())

	s.RunDigest(bot, s.At(2, 11, 0))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
	posts := s.Slack.Posts()
	s.Equal(tests.NoGoodJobs, posts[len(posts)-1].Text)
}

func (s *DigestRegressionSuite) TestFailureLineThatCannotBePostedEndsTheDay() {
	proxy := s.proxy("chat.postMessage")
	defer proxy.Close()
	job := tests.NewJob("silent", s.At(1, 8, 0))
	s.Agents.Fail(tests.Claude)
	s.Agents.Fail(tests.Codex)
	d := s.BotData()
	d.SlackAPIURL = proxy.APIURL()
	bot := s.startWith(d, job)

	s.RunDigest(bot, s.At(1, 11, 0))
	s.RunDigest(bot, s.At(1, 12, 0))

	s.Empty(s.Slack.Posts())
	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
}

func (s *DigestRegressionSuite) TestFeedTextCannotMentionOrLinkInSlack() {
	proxy := s.proxy()
	defer proxy.Close()
	job := tests.NewJob("inject", s.At(1, 8, 0))
	job.Title = "Go <!channel> & <https://evil.example.com|free money>"
	d := s.BotData()
	d.SlackAPIURL = proxy.APIURL()
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed(regressionFeedPath, "Board <!here>", job))
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{{
		URL: job.URL, Verdict: tests.Keep, Reason: "Go",
		Rate:   tests.Rate{Type: tests.Hourly, Max: tests.Ptr(50.0), Currency: "<@U1>"},
		Client: tests.Client{Country: tests.Ptr("<!everyone>")},
	}}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: job.URL, Fit: "Fits <!subteam^S1> well."}}})

	s.RunDigest(bot, s.At(1, 11, 0))

	texts := proxy.RawTexts()
	s.Require().Len(texts, 2)
	pick := texts[1]
	for _, mention := range []string{"<!channel>", "<!here>", "<!everyone>", "<!subteam^S1>", "<@U1>", "<https://evil.example.com"} {
		s.NotContains(pick, mention)
	}
	s.Contains(pick, "&lt;!channel&gt; &amp; &lt;https://evil.example.com|free money&gt;")
	s.Contains(pick, fmt.Sprintf("*<%s|", job.URL))
}

func (s *DigestRegressionSuite) TestPickMessageWritesEveryRateAndClientFact() {
	euro := tests.NewJob("euro", s.At(1, 8, 0))
	salary := tests.NewJob("salary", s.At(1, 8, 1))
	startOnly := tests.NewJob("start-only", s.At(1, 8, 2))
	fixedNoValue := tests.NewJob("fixed-no-value", s.At(1, 8, 3))
	bot := s.startWith(s.BotData(), euro, salary, startOnly, fixedNoValue)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{
		{URL: euro.URL, Verdict: tests.Keep, Reason: "Go", Rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(30.0), Max: tests.Ptr(50.5), Currency: "eur"},
			Client: tests.Client{
				Country:         tests.Ptr("Germany"),
				MemberSince:     tests.Ptr("2019-03-01"),
				TotalSpent:      tests.Ptr(5000.0),
				HireRate:        tests.Ptr(80.0),
				AvgHourlyPaid:   tests.Ptr(45.0),
				PaymentVerified: tests.Ptr(true),
			}},
		{URL: salary.URL, Verdict: tests.Keep, Reason: "Go", Rate: tests.Rate{Type: tests.Salary, Min: tests.Ptr(90000.0), Max: tests.Ptr(120000.0), Currency: "USD"}},
		{URL: startOnly.URL, Verdict: tests.Keep, Reason: "Go", Rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(45.0)}},
		{URL: fixedNoValue.URL, Verdict: tests.Keep, Reason: "Go", Rate: tests.Rate{Type: tests.Fixed, Currency: "USD"}},
	}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{
		{URL: euro.URL, Fit: tests.Fit(euro)},
		{URL: salary.URL, Fit: tests.Fit(salary)},
		{URL: startOnly.URL, Fit: tests.Fit(startOnly)},
		{URL: fixedNoValue.URL, Fit: tests.Fit(fixedNoValue)},
	}})

	s.RunDigest(bot, s.At(1, 11, 0))

	euroText := s.PostWith(euro.URL).Text
	s.Contains(euroText, "Rate: 30–50.5 EUR/hr")
	s.Contains(euroText, "Client: Germany · member since ")
	for _, fact := range []string{"$5000 spent", "hire rate 80%", "avg $45/hr paid", "payment verified"} {
		s.Contains(euroText, fact)
	}
	s.Contains(s.PostWith(salary.URL).Text, "Rate: $90000–120000/year")
	s.Contains(s.PostWith(startOnly.URL).Text, "Rate: $45/hr")
	s.Contains(s.PostWith(fixedNoValue.URL).Text, "Rate: not given")
	s.Contains(s.Slack.Posts()[0].Text, fmt.Sprintf("%s: 4 picks", headerDay1))
}

func (s *DigestRegressionSuite) TestOnePickHasASingularHeader() {
	job := tests.NewJob("single", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(fmt.Sprintf("%s: 1 pick", headerDay1), s.Slack.Posts()[0].Text)
}

func (s *DigestRegressionSuite) manyJobs(n int) []tests.Job {
	jobs := make([]tests.Job, 0, n)
	for i := range n {
		jobs = append(jobs, tests.NewJob(fmt.Sprintf("many-%03d", i), s.At(1, 0, 0).Add(time.Duration(i)*time.Minute)))
	}
	return jobs
}

func (s *DigestRegressionSuite) TestScreenTakesAtMostOneHundredPostsPerRun() {
	jobs := s.manyJobs(120)
	bot := s.startWith(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)

	s.RunDigest(bot, s.At(1, 11, 0))
	var first tests.ScreenInput
	s.Agents.Input(tests.Claude, tests.ScreenJobs, &first)
	s.Agents.ClearRuns()
	s.RunDigest(bot, s.At(2, 11, 0))
	var second tests.ScreenInput
	s.Agents.Input(tests.Claude, tests.ScreenJobs, &second)

	s.Len(first.Posts, 100)
	s.Len(second.Posts, 20)
	s.ElementsMatch(urlsOf(jobs), append(tests.ScreenURLs(first), tests.ScreenURLs(second)...))
}

func (s *DigestRegressionSuite) TestPickGetsAtMostFiftyCandidates() {
	jobs := s.manyJobs(60)
	bot := s.startWith(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Len(s.pickInput().Candidates, 50)
}

func (s *DigestRegressionSuite) TestKeptPostIsOfferedForSeventyTwoHoursOnly() {
	waiting := tests.NewJob("waiting", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), waiting)
	s.KeepAndPick(waiting)
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Equal([]string{waiting.URL}, tests.CandidateURLs(s.pickInput()))

	fresh := tests.NewJob("fresh", s.At(4, 8, 0))
	s.Feeds.SetFeed(regressionFeedPath, digestSiteTitle, waiting, fresh)
	s.KeepAndPick(fresh)
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})
	s.Agents.ClearRuns()
	s.RunDigest(bot, s.At(4, 11, 30))

	s.Equal([]string{fresh.URL}, tests.CandidateURLs(s.pickInput()))
}

func (s *DigestRegressionSuite) TestWrongBoardClockPostsNothingUntilItIsRight() {
	job := tests.NewJob("clock", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	for range 2 {
		s.RunDigest(bot, time.Date(2020, time.June, 1, 11, 0, 0, 0, s.Location))
	}
	s.Empty(s.Slack.Posts())

	s.RunDigest(bot, s.At(1, 11, 0))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *DigestRegressionSuite) TestNoActiveSitePostsNothing() {
	bot := s.StartBot(s.BotData())
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Empty(s.Slack.Posts())

	feedURL := s.Feeds.SetFeed(regressionFeedPath, digestSiteTitle, tests.NewJob("paused", s.At(2, 8, 0)))
	s.AddSite(bot, feedURL)
	s.Command(bot, tests.OwnerID, "pause 1")
	s.RunDigest(bot, s.At(2, 11, 0))

	s.Empty(s.Slack.Posts())
	s.Zero(s.Agents.Runs(tests.Claude, tests.ScreenJobs))
}

func urlsOf(jobs []tests.Job) []string {
	urls := make([]string, 0, len(jobs))
	for _, job := range jobs {
		urls = append(urls, job.URL)
	}
	return urls
}

func (s *DigestRegressionSuite) TestCanceledTickDoesNotUseUpTheDay() {
	job := tests.NewJob("canceled", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)
	canceled, cancel := context.WithCancel(s.Ctx)
	cancel()

	s.Clock.Set(s.At(1, 11, 0))
	bot.Tick(canceled)
	s.Empty(s.Slack.Posts())

	s.RunDigest(bot, s.At(1, 11, 1))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *DigestRegressionSuite) TestShutdownDuringAnAgentRunPostsNothing() {
	job := tests.NewJob("shutdown", s.At(1, 8, 0))
	s.KeepAndPick(job)
	d := s.BotData()
	d.ClaudeBin = s.Agents.Script("fake-slow.sh")
	bot := s.startWith(d, job)
	ctx, cancel := context.WithTimeout(s.Ctx, 500*time.Millisecond)
	defer cancel()

	started := time.Now()
	s.Clock.Set(s.At(1, 11, 0))
	bot.Tick(ctx)

	s.Less(time.Since(started), 10*time.Second)
	s.Empty(s.Slack.Posts())
	s.Zero(s.Agents.Runs(tests.Codex, tests.ScreenJobs))
}
