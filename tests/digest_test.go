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

const (
	digestFeedPath  = "/jobs.xml"
	digestSiteTitle = "Remote Go Jobs"
	headerDay1      = "Jobs for Tue, 8 Dec"
	upReaction      = "+1"
	downReaction    = "-1"
)

type DigestSuite struct {
	tests.Suite
}

func TestDigestSuite(t *testing.T) {
	suite.Run(t, &DigestSuite{})
}

// startWithJobs starts a bot whose one site lists the jobs.
func (s *DigestSuite) startWithJobs(d app.BotData, jobs ...tests.Job) *app.Bot {
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed(digestFeedPath, digestSiteTitle, jobs...))
	return bot
}

func (s *DigestSuite) jobs(slugs ...string) []tests.Job {
	jobs := make([]tests.Job, 0, len(slugs))
	for i, slug := range slugs {
		jobs = append(jobs, tests.NewJob(slug, s.At(1, 8, i)))
	}
	return jobs
}

func (s *DigestSuite) candidates() []string {
	var in tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &in)
	return tests.CandidateURLs(in)
}

func (s *DigestSuite) requireNoPostWith(fragment string) {
	for _, post := range s.Slack.Posts() {
		s.Require().NotContains(post.Text, fragment)
	}
}

func (s *DigestSuite) TestOneDigestAtElevenLocal() {
	jobs := s.jobs("daily")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)

	s.RunDigest(bot, s.At(1, 10, 59))
	s.Empty(s.Slack.Posts())

	s.RunDigest(bot, s.At(1, 11, 0))
	posted := len(s.Slack.Posts())
	s.Require().Positive(posted)
	s.Contains(s.Slack.Posts()[0].Text, headerDay1)

	for _, at := range []time.Time{s.At(1, 11, 1), s.At(1, 18, 0), s.At(1, 23, 59), s.At(2, 10, 59)} {
		s.RunDigest(bot, at)
		s.Len(s.Slack.Posts(), posted, "after a tick at %s", at)
	}

	s.RunDigest(bot, s.At(2, 11, 0))
	s.Len(s.Slack.Posts(), posted+1)
}

func (s *DigestSuite) TestDigestTimeIsInTheConfiguredZone() {
	jobs := s.jobs("zone")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)

	s.RunDigest(bot, time.Date(2026, time.December, 8, 6, 59, 0, 0, time.UTC))
	s.Empty(s.Slack.Posts())

	s.RunDigest(bot, time.Date(2026, time.December, 8, 7, 0, 0, 0, time.UTC))
	s.Require().NotEmpty(s.Slack.Posts())
	s.Contains(s.Slack.Posts()[0].Text, headerDay1)
}

func (s *DigestSuite) TestMissedDigestIsPostedWhenTheBotStarts() {
	jobs := s.jobs("missed")
	first := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)
	s.RunDigest(first, s.At(1, 9, 30))
	s.StopBot(first)

	s.Clock.Set(s.At(1, 15, 0))
	second := s.StartBot(s.BotData())
	second.Tick(s.Ctx)
	posted := len(s.Slack.Posts())

	s.Require().Positive(posted)
	s.Contains(s.Slack.Posts()[0].Text, headerDay1)
	s.Contains(s.PostWith(jobs[0].URL).Text, jobs[0].Title)
	s.RunDigest(second, s.At(1, 15, 1))
	s.Len(s.Slack.Posts(), posted)
}

func (s *DigestSuite) TestRestartAfterTheDigestPostsNoSecondOne() {
	jobs := s.jobs("restart")
	first := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)
	s.RunDigest(first, s.At(1, 11, 0))
	posted := len(s.Slack.Posts())
	s.Require().Positive(posted)
	s.StopBot(first)

	s.Clock.Set(s.At(1, 12, 0))
	second := s.StartBot(s.BotData())
	second.Tick(s.Ctx)

	s.Len(s.Slack.Posts(), posted)
}

func (s *DigestSuite) TestDigestPostsHeaderAndOneMessagePerPick() {
	hourly := tests.NewJob("hourly-api", s.At(1, 8, 0))
	fixed := tests.NewJob("fixed-fix", s.At(1, 8, 5))
	bot := s.startWithJobs(s.BotData(), hourly, fixed)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{
		{
			URL: hourly.URL, Verdict: tests.Keep, Reason: "Go API work",
			Rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(40.0), Max: tests.Ptr(60.0), Currency: "USD"},
			Client: tests.Client{
				Country:         tests.Ptr("Germany"),
				MemberSince:     tests.Ptr("2020-01-15"),
				TotalSpent:      tests.Ptr(5000.0),
				HireRate:        tests.Ptr(80.0),
				AvgHourlyPaid:   tests.Ptr(45.0),
				PaymentVerified: tests.Ptr(true),
			},
		},
		{
			URL: fixed.URL, Verdict: tests.Keep, Reason: "short Go fix",
			Rate: tests.Rate{Type: tests.Fixed, Max: tests.Ptr(500.0), Currency: "USD"},
		},
	}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{
		{URL: hourly.URL, Fit: tests.Fit(hourly)},
		{URL: fixed.URL, Fit: tests.Fit(fixed)},
	}})

	s.RunDigest(bot, s.At(1, 11, 0))

	posts := s.Slack.Posts()
	s.Require().Len(posts, 3)
	s.Contains(posts[0].Text, fmt.Sprintf("%s: 2 picks", headerDay1))
	for _, post := range posts {
		s.Equal(tests.ChannelID, post.Channel)
	}

	hourlyPost := s.PostWith(hourly.URL)
	s.Contains(hourlyPost.Text, fmt.Sprintf("<%s|%s>", hourly.URL, hourly.Title))
	s.Contains(hourlyPost.Text, digestSiteTitle)
	s.Contains(hourlyPost.Text, "Rate: $40–60/hr")
	s.Contains(hourlyPost.Text, "Client:")
	s.Contains(hourlyPost.Text, "Germany")
	s.Contains(hourlyPost.Text, fmt.Sprintf("Why: %s", tests.Fit(hourly)))

	fixedPost := s.PostWith(fixed.URL)
	s.Contains(fixedPost.Text, fmt.Sprintf("<%s|%s>", fixed.URL, fixed.Title))
	s.Contains(fixedPost.Text, "Rate: fixed $500")
	s.NotContains(fixedPost.Text, "Client:")
	s.Contains(fixedPost.Text, fmt.Sprintf("Why: %s", tests.Fit(fixed)))

	s.ElementsMatch([]tests.SlackReaction{
		{Channel: tests.ChannelID, TS: hourlyPost.TS, Name: upReaction},
		{Channel: tests.ChannelID, TS: hourlyPost.TS, Name: downReaction},
		{Channel: tests.ChannelID, TS: fixedPost.TS, Name: upReaction},
		{Channel: tests.ChannelID, TS: fixedPost.TS, Name: downReaction},
	}, s.Slack.Reactions())
}

func (s *DigestSuite) TestDigestWritesEachRateShape() {
	single := tests.NewJob("single-rate", s.At(1, 8, 0))
	topOnly := tests.NewJob("top-only", s.At(1, 8, 1))
	unknown := tests.NewJob("no-rate", s.At(1, 8, 2))
	bot := s.startWithJobs(s.BotData(), single, topOnly, unknown)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{
		{URL: single.URL, Verdict: tests.Keep, Reason: "Go", Rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(50.0), Max: tests.Ptr(50.0), Currency: "USD"}},
		{URL: topOnly.URL, Verdict: tests.Keep, Reason: "Go", Rate: tests.Rate{Type: tests.Hourly, Max: tests.Ptr(70.0), Currency: "USD"}},
		tests.Kept(unknown.URL),
	}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{
		{URL: single.URL, Fit: tests.Fit(single)},
		{URL: topOnly.URL, Fit: tests.Fit(topOnly)},
		{URL: unknown.URL, Fit: tests.Fit(unknown)},
	}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Contains(s.PostWith(single.URL).Text, "Rate: $50/hr")
	s.Contains(s.PostWith(topOnly.URL).Text, "Rate: $70/hr")
	s.Contains(s.PostWith(unknown.URL).Text, "Rate: not given")
}

func (s *DigestSuite) TestDigestPostsAtMostTheDigestSize() {
	jobs := s.jobs("one", "two", "three", "four", "five", "six")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)

	s.RunDigest(bot, s.At(1, 11, 0))

	var in tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &in)
	s.Equal(tests.DigestSize, in.Max)
	s.Require().Len(s.Slack.Posts(), 1+tests.DigestSize)
	s.Contains(s.Slack.Posts()[0].Text, fmt.Sprintf("%s: %d picks", headerDay1, tests.DigestSize))
	s.Len(s.Slack.Reactions(), 2*tests.DigestSize)
}

func (s *DigestSuite) TestDigestDropsRepeatedAndUnknownPicks() {
	jobs := s.jobs("first", "second")
	bot := s.startWithJobs(s.BotData(), jobs...)
	const strangerURL = "https://jobs.example.com/not-a-candidate"
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(jobs[0].URL), tests.Kept(jobs[1].URL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{
		{URL: jobs[0].URL, Fit: tests.Fit(jobs[0])},
		{URL: jobs[0].URL, Fit: tests.Fit(jobs[0])},
		{URL: strangerURL, Fit: "Not offered."},
		{URL: jobs[1].URL, Fit: tests.Fit(jobs[1])},
	}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Require().Len(s.Slack.Posts(), 3)
	s.Contains(s.Slack.Posts()[0].Text, fmt.Sprintf("%s: 2 picks", headerDay1))
	s.Contains(s.PostWith(jobs[0].URL).Text, jobs[0].Title)
	s.Contains(s.PostWith(jobs[1].URL).Text, jobs[1].Title)
	s.requireNoPostWith(strangerURL)
}

// screenScamOffTargetAndKept starts a bot with three jobs the screen marks scam, off-target and keep.
func (s *DigestSuite) screenScamOffTargetAndKept() (*app.Bot, tests.Job, tests.Job, tests.Job) {
	scam := tests.NewJob("scam", s.At(1, 8, 0))
	offTarget := tests.NewJob("off-target", s.At(1, 8, 1))
	kept := tests.NewJob("kept", s.At(1, 8, 2))
	bot := s.startWithJobs(s.BotData(), scam, offTarget, kept)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{
		{URL: scam.URL, Verdict: tests.Scam, Reason: "asks for contact on Telegram", Rate: tests.Rate{Type: tests.UnknownRate, Currency: "USD"}},
		{URL: offTarget.URL, Verdict: tests.OffTarget, Reason: "a design job", Rate: tests.Rate{Type: tests.UnknownRate, Currency: "USD"}},
		tests.Kept(kept.URL),
	}})
	return bot, scam, offTarget, kept
}

func (s *DigestSuite) TestScamAndOffTargetPostsAreNotCandidates() {
	bot, _, _, kept := s.screenScamOffTargetAndKept()
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: kept.URL, Fit: tests.Fit(kept)}}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{kept.URL}, s.candidates())
	s.Contains(s.PostWith(kept.URL).Text, kept.Title)
}

func (s *DigestSuite) TestPickOfAScamOrOffTargetPostIsNotPosted() {
	bot, scam, offTarget, kept := s.screenScamOffTargetAndKept()
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{
		{URL: scam.URL, Fit: tests.Fit(scam)},
		{URL: offTarget.URL, Fit: tests.Fit(offTarget)},
		{URL: kept.URL, Fit: tests.Fit(kept)},
	}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Contains(s.PostWith(kept.URL).Text, kept.Title)
	s.requireNoPostWith(scam.URL)
	s.requireNoPostWith(offTarget.URL)
}

const (
	youngMember = "2026-11-08"
	oldMember   = "2020-01-15"
)

type clientCase struct {
	slug   string
	rate   tests.Rate
	client tests.Client
}

func hourlyUpTo(top float64) tests.Rate {
	return tests.Rate{Type: tests.Hourly, Min: tests.Ptr(top / 2), Max: tests.Ptr(top), Currency: "USD"}
}

var unknownRate = tests.Rate{Type: tests.UnknownRate, Currency: "USD"}

// clientJobs starts a bot with one job per case, all kept by the screen and all picked, and runs the digest.
func (s *DigestSuite) clientJobs(cases []clientCase) []string {
	jobs := make([]tests.Job, 0, len(cases))
	screened := make([]tests.Screened, 0, len(cases))
	picks := make([]tests.Pick, 0, len(cases))
	urls := make([]string, 0, len(cases))
	for i, c := range cases {
		job := tests.NewJob(c.slug, s.At(1, 8, i))
		jobs = append(jobs, job)
		urls = append(urls, job.URL)
		screened = append(screened, tests.Screened{URL: job.URL, Verdict: tests.Keep, Reason: "Go", Rate: c.rate, Client: c.client})
		picks = append(picks, tests.Pick{URL: job.URL, Fit: tests.Fit(job)})
	}
	d := s.BotData()
	d.DigestSize = len(cases)
	bot := s.startWithJobs(d, jobs...)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: screened})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: picks})
	s.RunDigest(bot, s.At(1, 11, 0))
	return urls
}

func (s *DigestSuite) TestClientRulesDropBaitPosts() {
	urls := s.clientJobs([]clientCase{
		{slug: "clean-client", rate: hourlyUpTo(60), client: tests.Client{MemberSince: tests.Ptr(oldMember), TotalSpent: tests.Ptr(5000.0), AvgHourlyPaid: tests.Ptr(50.0), PaymentVerified: tests.Ptr(true)}},
		{slug: "young-and-unspent", rate: unknownRate, client: tests.Client{MemberSince: tests.Ptr(youngMember), TotalSpent: tests.Ptr(0.0)}},
		{slug: "payment-unverified", rate: unknownRate, client: tests.Client{PaymentVerified: tests.Ptr(false)}},
		{slug: "offer-far-above-paid", rate: hourlyUpTo(100), client: tests.Client{AvgHourlyPaid: tests.Ptr(40.0)}},
	})

	s.Equal(urls[:1], s.candidates())
	s.Contains(s.PostWith(urls[0]).Text, "Why:")
	for _, dropped := range urls[1:] {
		s.requireNoPostWith(dropped)
	}
}

func (s *DigestSuite) TestUnknownOrBorderlineClientFactsKeepThePost() {
	urls := s.clientJobs([]clientCase{
		{slug: "all-unknown", rate: unknownRate},
		{slug: "young-and-spent", rate: unknownRate, client: tests.Client{MemberSince: tests.Ptr(youngMember), TotalSpent: tests.Ptr(1200.0)}},
		{slug: "young-spend-unknown", rate: unknownRate, client: tests.Client{MemberSince: tests.Ptr(youngMember)}},
		{slug: "old-and-unspent", rate: unknownRate, client: tests.Client{MemberSince: tests.Ptr(oldMember), TotalSpent: tests.Ptr(0.0)}},
		{slug: "unspent-age-unknown", rate: unknownRate, client: tests.Client{TotalSpent: tests.Ptr(0.0)}},
		{slug: "offer-twice-paid", rate: hourlyUpTo(80), client: tests.Client{AvgHourlyPaid: tests.Ptr(40.0)}},
		{slug: "paid-average-zero", rate: hourlyUpTo(100), client: tests.Client{AvgHourlyPaid: tests.Ptr(0.0)}},
		{slug: "paid-average-unknown", rate: hourlyUpTo(100)},
		{slug: "fixed-above-paid", rate: tests.Rate{Type: tests.Fixed, Max: tests.Ptr(1000.0), Currency: "USD"}, client: tests.Client{AvgHourlyPaid: tests.Ptr(20.0)}},
	})

	s.ElementsMatch(urls, s.candidates())
}

type rateCase struct {
	slug string
	rate tests.Rate
}

// rateJobs starts a bot with one job per rate case, keeps them all in the screen and runs the digest.
func (s *DigestSuite) rateJobs(d app.BotData, cases []rateCase) map[string]string {
	urls := map[string]string{}
	jobs := make([]tests.Job, 0, len(cases))
	screened := make([]tests.Screened, 0, len(cases))
	for i, c := range cases {
		job := tests.NewJob(c.slug, s.At(1, 8, i))
		jobs = append(jobs, job)
		urls[c.slug] = job.URL
		screened = append(screened, tests.Screened{URL: job.URL, Verdict: tests.Keep, Reason: "Go", Rate: c.rate})
	}
	bot := s.startWithJobs(d, jobs...)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: screened})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})
	s.RunDigest(bot, s.At(1, 11, 0))
	return urls
}

var rateCases = []rateCase{
	{slug: "hourly-low", rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(20.0), Max: tests.Ptr(40.0), Currency: "USD"}},
	{slug: "hourly-start-only", rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(45.0), Currency: "USD"}},
	{slug: "hourly-good", rate: tests.Rate{Type: tests.Hourly, Min: tests.Ptr(40.0), Max: tests.Ptr(60.0), Currency: "USD"}},
	{slug: "fixed", rate: tests.Rate{Type: tests.Fixed, Max: tests.Ptr(300.0), Currency: "USD"}},
	{slug: "salary", rate: tests.Rate{Type: tests.Salary, Min: tests.Ptr(90000.0), Max: tests.Ptr(120000.0), Currency: "USD"}},
	{slug: "unknown", rate: tests.Rate{Type: tests.UnknownRate, Currency: "USD"}},
}

func (s *DigestSuite) TestRateRulesAreOffByDefault() {
	urls := s.rateJobs(s.BotData(), rateCases)

	s.ElementsMatch([]string{urls["hourly-low"], urls["hourly-start-only"], urls["hourly-good"], urls["fixed"], urls["salary"], urls["unknown"]}, s.candidates())
}

func (s *DigestSuite) TestHourlyOnlyDropsFixedSalaryAndUnknownRates() {
	d := s.BotData()
	d.HourlyOnly = true

	urls := s.rateJobs(d, rateCases)

	s.ElementsMatch([]string{urls["hourly-low"], urls["hourly-start-only"], urls["hourly-good"]}, s.candidates())
}

func (s *DigestSuite) TestMinimumHourlyRateDropsLowerPaidHourlyPosts() {
	d := s.BotData()
	d.MinHourlyRate = 50

	urls := s.rateJobs(d, rateCases)

	s.ElementsMatch([]string{urls["hourly-good"], urls["fixed"], urls["salary"], urls["unknown"]}, s.candidates())
}

func (s *DigestSuite) TestJobIsScreenedOnceAndPostedOnce() {
	picked := tests.NewJob("picked", s.At(1, 8, 0))
	waiting := tests.NewJob("waiting", s.At(1, 8, 1))
	fresh := tests.NewJob("fresh", s.At(2, 8, 0))
	bot := s.startWithJobs(s.BotData(), picked, waiting)
	s.KeepAndPick(picked, waiting)
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: picked.URL, Fit: tests.Fit(picked)}}})
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Contains(s.PostWith(picked.URL).Text, picked.Title)
	s.Agents.ClearRuns()

	s.Feeds.SetFeed(digestFeedPath, digestSiteTitle, picked, waiting, fresh)
	s.KeepAndPick(picked, waiting, fresh)
	s.RunDigest(bot, s.At(2, 11, 0))

	var screen tests.ScreenInput
	s.Agents.Input(tests.Claude, tests.ScreenJobs, &screen)
	s.Equal([]string{fresh.URL}, tests.ScreenURLs(screen))
	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
	s.ElementsMatch([]string{waiting.URL, fresh.URL}, s.candidates())
	s.Contains(s.PostWith(picked.URL).Text, picked.Title)
	s.Contains(s.PostWith(waiting.URL).Text, waiting.Title)
	s.Contains(s.PostWith(fresh.URL).Text, fresh.Title)
}

func (s *DigestSuite) TestFeedWithoutNewPostsIsNotScreenedAgain() {
	jobs := s.jobs("only")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Require().Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))

	s.RunDigest(bot, s.At(2, 11, 0))

	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
	s.Contains(s.PostWith(jobs[0].URL).Text, jobs[0].Title)
}

func (s *DigestSuite) TestCodexAnswersWhenClaudeFails() {
	jobs := s.jobs("fallback")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)
	s.Agents.Fail(tests.Claude)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
	s.Contains(s.PostWith(jobs[0].URL).Text, tests.Fit(jobs[0]))
}

func (s *DigestSuite) TestCodexAnswersWhenClaudeGivesNoAnswer() {
	jobs := s.jobs("bad-answer")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.Agents.Answer(tests.Codex, tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(jobs[0].URL)}})
	s.Agents.Answer(tests.Codex, tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: jobs[0].URL, Fit: tests.Fit(jobs[0])}}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Contains(s.PostWith(jobs[0].URL).Text, tests.Fit(jobs[0]))
}

func (s *DigestSuite) TestAllBackendsFailingPostsOneFailureLine() {
	jobs := s.jobs("all-fail")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.KeepAndPick(jobs...)
	s.Agents.Fail(tests.Claude)
	s.Agents.Fail(tests.Codex)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{tests.DigestFailed}, s.PostTexts(0))
	s.Empty(s.Slack.Reactions())
}

func (s *DigestSuite) TestPickFailingOnAllBackendsPostsOneFailureLine() {
	jobs := s.jobs("pick-fail")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.Agents.Answer(tests.Claude, tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(jobs[0].URL)}})
	s.Agents.Fail(tests.Codex)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(1, s.Agents.Runs(tests.Claude, tests.PickJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
	s.Equal([]string{tests.DigestFailed}, s.PostTexts(0))
	s.Empty(s.Slack.Reactions())
}

func (s *DigestSuite) TestNothingKeptSaysNoGoodJobs() {
	jobs := s.jobs("scam-only")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{
		{URL: jobs[0].URL, Verdict: tests.Scam, Reason: "unpaid test task", Rate: tests.Rate{Type: tests.UnknownRate, Currency: "USD"}},
	}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: jobs[0].URL, Fit: tests.Fit(jobs[0])}}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{tests.NoGoodJobs}, s.PostTexts(0))
	s.Empty(s.Slack.Reactions())
}

func (s *DigestSuite) TestNoPickSaysNoGoodJobs() {
	jobs := s.jobs("not-picked")
	bot := s.startWithJobs(s.BotData(), jobs...)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(jobs[0].URL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{tests.NoGoodJobs}, s.PostTexts(0))
}

func (s *DigestSuite) TestSiteWithoutPostsSaysNoGoodJobs() {
	bot := s.startWithJobs(s.BotData())

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{tests.NoGoodJobs}, s.PostTexts(0))
}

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
