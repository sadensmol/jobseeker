package tests_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"
	_ "modernc.org/sqlite"

	"github.com/sadensmol/jobseeker/db"
	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	showFeedPath      = "/show.xml"
	showSize          = 10
	showStartedText   = "Looking for jobs now. The picks come here."
	showNoSitesText   = "No active sites. Add one with /sites add <feed url>."
	showNoGoodJobs    = "No good jobs right now."
	showBusyText      = "A job digest is running now. Its picks come here."
	showHeaderPrefix  = "Jobs now:"
	slowAgentTimeout  = time.Second
	slowStartDeadline = 5 * time.Second
	pollEvery         = 10 * time.Millisecond
)

type JobseekerShowSuite struct {
	tests.Suite
}

func TestJobseekerShowSuite(t *testing.T) {
	suite.Run(t, &JobseekerShowSuite{})
}

func (s *JobseekerShowSuite) startWith(d app.BotData, jobs ...tests.Job) *app.Bot {
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed(showFeedPath, digestSiteTitle, jobs...))
	return bot
}

func (s *JobseekerShowSuite) jobs(prefix string, n int) []tests.Job {
	jobs := make([]tests.Job, 0, n)
	for i := range n {
		jobs = append(jobs, tests.NewJob(fmt.Sprintf("%s-%02d", prefix, i), s.At(1, 8, i)))
	}
	return jobs
}

func (s *JobseekerShowSuite) candidates() []string {
	var in tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &in)
	return tests.CandidateURLs(in)
}

func (s *JobseekerShowSuite) showHeader(picks int) string {
	if picks == 1 {
		return fmt.Sprintf("%s 1 pick", showHeaderPrefix)
	}
	return fmt.Sprintf("%s %d picks", showHeaderPrefix, picks)
}

// slowBotData makes claude hang past a short job timeout, so each digest runs long and codex answers it.
func (s *JobseekerShowSuite) slowBotData() app.BotData {
	d := s.BotData()
	d.ClaudeBin = s.Agents.Script("fake-slow.sh")
	d.JobTimeout = slowAgentTimeout
	return d
}

func (s *JobseekerShowSuite) waitForSlowAgent() {
	s.Require().Eventually(func() bool {
		started, _ := s.Agents.SlowRuns()
		return started > 0
	}, slowStartDeadline, pollEvery)
}

// requireOnlyPrivateLine checks that the owner got the started ack and then the one line, and the channel got nothing.
func (s *JobseekerShowSuite) requireOnlyPrivateLine(ack string, replies []string, line string) {
	s.Equal(showStartedText, ack)
	s.Equal([]string{line}, replies)
	s.Empty(s.Slack.Posts())
	s.Empty(s.Slack.Reactions())
}

func (s *JobseekerShowSuite) TestShowPostsHeaderAndOnePickMessageEach() {
	first := tests.NewJob("now-first", s.At(1, 8, 0))
	second := tests.NewJob("now-second", s.At(1, 8, 1))
	bot := s.startWith(s.BotData(), first, second)
	s.KeepAndPick(first, second)
	s.Clock.Set(s.At(1, 9, 30))

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.Equal(showStartedText, ack)
	s.Empty(replies)
	posts := s.Slack.Posts()
	s.Require().Len(posts, 3)
	s.Equal(s.showHeader(2), posts[0].Text)
	for _, post := range posts {
		s.Equal(tests.ChannelID, post.Channel)
	}
	for _, job := range []tests.Job{first, second} {
		text := s.PostWith(job.URL).Text
		s.Contains(text, fmt.Sprintf("<%s|%s>", job.URL, job.Title))
		s.Contains(text, digestSiteTitle)
		s.Contains(text, "Rate: not given")
		s.Contains(text, fmt.Sprintf("Why: %s", tests.Fit(job)))
	}
	firstPost := s.PostWith(first.URL)
	secondPost := s.PostWith(second.URL)
	s.ElementsMatch([]tests.SlackReaction{
		{Channel: tests.ChannelID, TS: firstPost.TS, Name: upReaction},
		{Channel: tests.ChannelID, TS: firstPost.TS, Name: downReaction},
		{Channel: tests.ChannelID, TS: secondPost.TS, Name: upReaction},
		{Channel: tests.ChannelID, TS: secondPost.TS, Name: downReaction},
	}, s.Slack.Reactions())
}

func (s *JobseekerShowSuite) TestShowPicksAtMostTenWhateverTheDailySize() {
	for _, size := range []int{5, 15} {
		s.Run(fmt.Sprintf("daily size %d", size), func() {
			d := s.BotData()
			d.DataDir = s.T().TempDir()
			d.DigestSize = size
			s.Agents.ClearRuns()
			jobs := s.jobs(fmt.Sprintf("size-%d", size), 12)
			bot := s.StartBot(d)
			defer s.StopBot(bot)
			s.AddSite(bot, s.Feeds.SetFeed(fmt.Sprintf("/size-%d.xml", size), digestSiteTitle, jobs...))
			s.KeepAndPick(jobs...)
			before := len(s.Slack.Posts())

			ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)

			s.Require().Equal(showStartedText, ack)
			var in tests.PickInput
			s.Agents.Input(tests.Claude, tests.PickJobs, &in)
			s.Equal(showSize, in.Max)
			texts := s.PostTexts(before)
			s.Require().Len(texts, 1+showSize)
			s.Equal(s.showHeader(showSize), texts[0])
		})
	}
}

func (s *JobseekerShowSuite) TestShowWithOnePickHasASingularHeader() {
	job := tests.NewJob("only-one", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.Require().Equal(showStartedText, ack)
	s.Require().NotEmpty(s.Slack.Posts())
	s.Equal(s.showHeader(1), s.Slack.Posts()[0].Text)
}

func (s *JobseekerShowSuite) TestShowDropsRepeatedAndUnofferedPicks() {
	job := tests.NewJob("offered", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	const strangerURL = "https://jobs.example.com/never-offered"
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(job.URL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{
		{URL: job.URL, Fit: tests.Fit(job)},
		{URL: job.URL, Fit: tests.Fit(job)},
		{URL: strangerURL, Fit: "Not offered."},
	}})

	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.Require().Equal(showStartedText, ack)
	s.Require().Len(s.Slack.Posts(), 2)
	s.Equal(s.showHeader(1), s.Slack.Posts()[0].Text)
	s.Contains(s.PostWith(job.URL).Text, job.Title)
	for _, post := range s.Slack.Posts() {
		s.NotContains(post.Text, strangerURL)
	}
}

func (s *JobseekerShowSuite) TestShowOffersNoJobTheDailyDigestPosted() {
	daily := tests.NewJob("daily-posted", s.At(1, 8, 0))
	fresh := tests.NewJob("after-daily", s.At(1, 12, 0))
	bot := s.startWith(s.BotData(), daily)
	s.KeepAndPick(daily)
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Require().Contains(s.PostWith(daily.URL).Text, daily.Title)
	s.Feeds.SetFeed(showFeedPath, digestSiteTitle, daily, fresh)
	s.KeepAndPick(daily, fresh)
	s.Agents.ClearRuns()
	s.Clock.Set(s.At(1, 13, 0))

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.Equal(showStartedText, ack)
	s.Empty(replies)
	s.Equal([]string{fresh.URL}, s.candidates())
	s.Equal(s.showHeader(1), s.PostWith(showHeaderPrefix).Text)
	s.Contains(s.PostWith(daily.URL).Text, daily.Title)
	s.Contains(s.PostWith(fresh.URL).Text, fresh.Title)
}

func (s *JobseekerShowSuite) TestDailyDigestOffersNoJobTheShowPosted() {
	shown := tests.NewJob("show-posted", s.At(1, 8, 0))
	fresh := tests.NewJob("for-daily", s.At(1, 10, 30))
	bot := s.startWith(s.BotData(), shown)
	s.KeepAndPick(shown)
	s.Clock.Set(s.At(1, 10, 0))
	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.Require().Equal(showStartedText, ack)
	s.Require().Contains(s.PostWith(shown.URL).Text, shown.Title)
	s.Feeds.SetFeed(showFeedPath, digestSiteTitle, shown, fresh)
	s.KeepAndPick(shown, fresh)
	s.Agents.ClearRuns()

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{fresh.URL}, s.candidates())
	s.Equal(fmt.Sprintf("%s: 1 pick", headerDay1), s.PostWith(headerDay1).Text)
	s.Contains(s.PostWith(shown.URL).Text, shown.Title)
	s.Contains(s.PostWith(fresh.URL).Text, fresh.Title)
}

func (s *JobseekerShowSuite) TestSecondShowOffersNoJobTheFirstPosted() {
	job := tests.NewJob("shown-once", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)
	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.Require().Equal(showStartedText, ack)
	posted := len(s.Slack.Posts())
	s.Require().Positive(posted)
	s.Agents.ClearRuns()

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.Equal(showStartedText, ack)
	s.Equal([]string{showNoGoodJobs}, replies)
	s.Zero(s.Agents.Runs(tests.Claude, tests.PickJobs))
	s.Len(s.Slack.Posts(), posted)
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *JobseekerShowSuite) TestShowWithoutAnActiveSiteTellsOnlyTheOwner() {
	bot := s.StartBot(s.BotData())

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.requireOnlyPrivateLine(ack, replies, showNoSitesText)

	s.AddSite(bot, s.Feeds.SetFeed(showFeedPath, digestSiteTitle, tests.NewJob("paused", s.At(1, 8, 0))))
	s.Command(bot, tests.OwnerID, "pause 1")
	ack, replies = s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.requireOnlyPrivateLine(ack, replies, showNoSitesText)
	s.Zero(s.Agents.Runs(tests.Claude, tests.ScreenJobs))
}

func (s *JobseekerShowSuite) TestShowWithNothingKeptTellsOnlyTheOwner() {
	job := tests.NewJob("scam-only", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{
		{URL: job.URL, Verdict: tests.Scam, Reason: "unpaid test task", Rate: tests.Rate{Type: tests.UnknownRate, Currency: "USD"}},
	}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: job.URL, Fit: tests.Fit(job)}}})

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.requireOnlyPrivateLine(ack, replies, showNoGoodJobs)
}

func (s *JobseekerShowSuite) TestShowWithNoPickTellsOnlyTheOwner() {
	job := tests.NewJob("not-picked", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(job.URL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.requireOnlyPrivateLine(ack, replies, showNoGoodJobs)
	s.Equal(1, s.Agents.Runs(tests.Claude, tests.PickJobs))
}

func (s *JobseekerShowSuite) TestShowWhenNoAgentAnswersTellsOnlyTheOwner() {
	job := tests.NewJob("all-fail", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)
	s.Agents.Fail(tests.Claude)
	s.Agents.Fail(tests.Codex)

	ack, replies := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.requireOnlyPrivateLine(ack, replies, tests.DigestFailed)
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
}

// requireDailyAfterShowAt runs /jobseeker-show at the time, then the scheduler step at 11:00 with one new job.
func (s *JobseekerShowSuite) requireDailyAfterShowAt(showAt time.Time) {
	shown := tests.NewJob("shown-first", s.At(1, 8, 0))
	daily := tests.NewJob("daily-later", s.At(1, 8, 30))
	bot := s.startWith(s.BotData(), shown)
	s.KeepAndPick(shown)
	s.Clock.Set(showAt)
	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.Require().Equal(showStartedText, ack)
	s.Require().Contains(s.PostWith(shown.URL).Text, shown.Title)
	s.Feeds.SetFeed(showFeedPath, digestSiteTitle, shown, daily)
	s.KeepAndPick(shown, daily)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(fmt.Sprintf("%s: 1 pick", headerDay1), s.PostWith(headerDay1).Text)
	s.Contains(s.PostWith(daily.URL).Text, daily.Title)
}

func (s *JobseekerShowSuite) TestDailyDigestStillPostsAfterAMorningShow() {
	s.requireDailyAfterShowAt(s.At(1, 10, 0))
}

func (s *JobseekerShowSuite) TestDailyDigestStillPostsAfterAShowAtElevenBeforeTheTick() {
	s.requireDailyAfterShowAt(s.At(1, 11, 0))
}

func (s *JobseekerShowSuite) TestRunStoredBeforeTheUpgradeStillCountsAsDaily() {
	const lastVersionBeforeKind = 7
	store, err := sql.Open("sqlite", filepath.Join(s.DataDir, "jobseeker.db"))
	s.Require().NoError(err)
	migrations, err := fs.Sub(db.Migrations, "migrations")
	s.Require().NoError(err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, store, migrations)
	s.Require().NoError(err)
	_, err = provider.UpTo(s.Ctx, lastVersionBeforeKind)
	s.Require().NoError(err)
	_, err = store.ExecContext(s.Ctx, "INSERT INTO digest_run (status, started_at, finished_at) VALUES ('done', ?, ?)",
		s.At(1, 11, 0).UTC().Format(time.RFC3339), s.At(1, 11, 5).UTC().Format(time.RFC3339))
	s.Require().NoError(err)
	s.Require().NoError(store.Close())
	job := tests.NewJob("after-upgrade", s.At(1, 8, 0))
	s.Clock.Set(s.At(1, 12, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	s.RunDigest(bot, s.At(1, 12, 0))
	s.Require().Empty(s.Slack.Posts())
	s.Clock.Set(s.At(1, 12, 30))
	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)
	s.Require().Equal(showStartedText, ack)
	s.RunDigest(bot, s.At(1, 13, 0))

	s.Equal(s.showHeader(1), s.PostWith(showHeaderPrefix).Text)
	s.Contains(s.PostWith(job.URL).Text, job.Title)
	for _, post := range s.Slack.Posts() {
		s.NotContains(post.Text, headerDay1)
	}
}

func (s *JobseekerShowSuite) TestShowWhileAShowRunsAnswersBusy() {
	job := tests.NewJob("busy-show", s.At(1, 8, 0))
	bot := s.startWith(s.slowBotData(), job)
	s.KeepAndPick(job)
	s.Clock.Set(s.At(1, 9, 30))

	first, firstURL := s.StartShow(bot, tests.OwnerID, tests.ChannelID, "")
	s.Require().Equal(showStartedText, first)
	s.waitForSlowAgent()
	second, secondURL := s.StartShow(bot, tests.OwnerID, tests.ChannelID, "")
	bot.Wait()

	s.Equal(showBusyText, second)
	s.Empty(s.Slack.Replies(secondURL))
	s.Empty(s.Slack.Replies(firstURL))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
	s.Require().Len(s.Slack.Posts(), 2)
	s.Equal(s.showHeader(1), s.Slack.Posts()[0].Text)
}

func (s *JobseekerShowSuite) TestShowWhileTheDailyDigestRunsAnswersBusy() {
	job := tests.NewJob("busy-daily", s.At(1, 8, 0))
	bot := s.startWith(s.slowBotData(), job)
	s.KeepAndPick(job)
	s.Clock.Set(s.At(1, 11, 0))
	var tick sync.WaitGroup
	tick.Go(func() { bot.Tick(s.Ctx) })
	s.waitForSlowAgent()

	ack, responseURL := s.StartShow(bot, tests.OwnerID, tests.ChannelID, "")
	tick.Wait()
	bot.Wait()

	s.Equal(showBusyText, ack)
	s.Empty(s.Slack.Replies(responseURL))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
	s.Require().Len(s.Slack.Posts(), 2)
	s.Equal(fmt.Sprintf("%s: 1 pick", headerDay1), s.Slack.Posts()[0].Text)
}

func (s *JobseekerShowSuite) TestDailyDigestWaitsForARunningShowThenRuns() {
	job := tests.NewJob("show-before-daily", s.At(1, 8, 0))
	bot := s.startWith(s.slowBotData(), job)
	s.KeepAndPick(job)
	s.Clock.Set(s.At(1, 11, 0))

	ack, _ := s.StartShow(bot, tests.OwnerID, tests.ChannelID, "")
	s.Require().Equal(showStartedText, ack)
	s.waitForSlowAgent()
	var tick sync.WaitGroup
	tick.Go(func() { bot.Tick(s.Ctx) })
	tick.Wait()
	bot.Wait()

	texts := s.PostTexts(0)
	s.Require().Len(texts, 3)
	s.Equal(s.showHeader(1), texts[0])
	s.Contains(texts[1], job.URL)
	s.Equal(tests.NoGoodJobs, texts[2])
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
}

func (s *JobseekerShowSuite) TestShowFromTheOwnerIgnoresTextAfterTheCommand() {
	job := tests.NewJob("with-text", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	ack, responseURL := s.StartShow(bot, tests.OwnerID, tests.ChannelID, "20 please")
	bot.Wait()

	s.Equal(showStartedText, ack)
	s.Empty(s.Slack.Replies(responseURL))
	var in tests.PickInput
	s.Agents.Input(tests.Claude, tests.PickJobs, &in)
	s.Equal(showSize, in.Max)
	s.Require().NotEmpty(s.Slack.Posts())
	s.Equal(s.showHeader(1), s.Slack.Posts()[0].Text)
}

// requireRefusalStartsNothing checks a refused /jobseeker-show left no post and no agent run, and held no digest: the owner's next one runs.
func (s *JobseekerShowSuite) requireRefusalStartsNothing(bot *app.Bot, job tests.Job, replies []string) {
	s.Empty(replies)
	s.Empty(s.Slack.Posts())
	s.Zero(s.Agents.Runs(tests.Claude, tests.ScreenJobs))
	s.Zero(s.Agents.Runs(tests.Codex, tests.ScreenJobs))

	ack, _ := s.Show(bot, tests.OwnerID, tests.ChannelID)

	s.Equal(showStartedText, ack)
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *JobseekerShowSuite) TestShowFromAnotherUserStartsNothing() {
	job := tests.NewJob("other-user", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	ack, replies := s.Show(bot, tests.OtherUserID, tests.ChannelID)

	s.Equal(tests.OwnerOnly, ack)
	s.requireRefusalStartsNothing(bot, job, replies)
}

func (s *JobseekerShowSuite) TestShowFromAnotherUserInAnotherChannelIsRefusedAsNotOwner() {
	job := tests.NewJob("other-user-channel", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	ack, replies := s.Show(bot, tests.OtherUserID, tests.OtherChannelID)

	s.Equal(tests.OwnerOnly, ack)
	s.requireRefusalStartsNothing(bot, job, replies)
}

func (s *JobseekerShowSuite) TestShowInAnotherChannelLinksTheJobsChannelAndStartsNothing() {
	job := tests.NewJob("other-channel", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
	s.KeepAndPick(job)

	ack, replies := s.Show(bot, tests.OwnerID, tests.OtherChannelID)

	s.Equal(fmt.Sprintf("Use %s in <#%s>.", tests.ShowCommand, tests.ChannelID), ack)
	s.requireRefusalStartsNothing(bot, job, replies)
}

func (s *JobseekerShowSuite) TestFailedShowFreesTheDigestForTheNextOne() {
	job := tests.NewJob("failed-show", s.At(1, 8, 0))
	bot := s.startWith(s.BotData(), job)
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

func (s *JobseekerShowSuite) TestAnswersOtherThanTheShowChannelLinkStayEscaped() {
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
