package tests_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	siteTitle      = "Remote Go Jobs"
	otherSiteTitle = "Backend Board"
	feedPath       = "/feed.xml"
	otherFeedPath  = "/other.xml"
	upworkRefusal  = "Upwork is not supported"
)

type SitesSuite struct {
	tests.Suite
}

func TestSitesSuite(t *testing.T) {
	suite.Run(t, &SitesSuite{})
}

func (s *SitesSuite) TestListWithoutSitesSaysHowToAddOne() {
	bot := s.StartBot(s.BotData())

	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestAddFeedListsIt() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle, tests.NewJob("api", s.At(1, 8, 0)))

	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", feedURL))

	s.Contains(s.Command(bot, tests.OwnerID, "list"), feedURL)
	s.Positive(s.Feeds.Requests(feedPath))
}

func (s *SitesSuite) TestAddPageThatLinksAFeedReadsThatFeed() {
	bot := s.StartBot(s.BotData())
	job := tests.NewJob("page", s.At(1, 8, 0))
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle, job)
	s.Feeds.Set("/jobs", tests.HTMLType, fmt.Sprintf(
		`<html><head><title>Jobs</title><link rel="alternate" type="application/rss+xml" href="%s"></head><body>jobs</body></html>`, feedPath))
	pageURL := fmt.Sprintf("%s/jobs", s.Feeds.URL())
	s.KeepAndPick(job)

	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))
	list := s.Command(bot, tests.OwnerID, "list")
	s.RunDigest(bot, s.At(1, 11, 0))

	s.NotEqual(tests.NoSitesYet, list)
	s.True(strings.Contains(list, pageURL) || strings.Contains(list, feedURL), "list %q", list)
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *SitesSuite) TestAddAcceptsAFeedWithoutItems() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle)

	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", feedURL))

	s.Contains(s.Command(bot, tests.OwnerID, "list"), feedURL)
}

func (s *SitesSuite) TestAddRefusesAPageWithoutAFeed() {
	bot := s.StartBot(s.BotData())
	bare := tests.NewFakeFeeds()
	defer bare.Close()
	bare.Set("/plain", tests.HTMLType, `<html><head><title>Plain</title></head><body>no feed here</body></html>`)
	pageURL := fmt.Sprintf("%s/plain", bare.URL())

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))

	s.NotEmpty(answer)
	s.Positive(bare.Requests("/plain"))
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestAddRefusesAMissingPage() {
	bot := s.StartBot(s.BotData())
	bare := tests.NewFakeFeeds()
	defer bare.Close()

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s/gone.xml", bare.URL()))

	s.NotEmpty(answer)
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestAddTwiceKeepsOneSite() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle)

	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", feedURL))
	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", feedURL))
	s.Command(bot, tests.OwnerID, fmt.Sprintf("remove %s", feedURL))

	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestUnknownActionOrNoTextShowsUsage() {
	bot := s.StartBot(s.BotData())

	for _, text := range []string{"", "delete everything", "add"} {
		s.Run(fmt.Sprintf("text %q", text), func() {
			s.Contains(s.Command(bot, tests.OwnerID, text), tests.SitesUsage)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestPausedSiteIsNotReadByTheDigest() {
	bot := s.StartBot(s.BotData())
	pausedJob := tests.NewJob("paused", s.At(1, 8, 0))
	activeJob := tests.NewJob("active", s.At(1, 8, 0))
	pausedURL := s.Feeds.SetFeed(feedPath, siteTitle, pausedJob)
	activeURL := s.Feeds.SetFeed(otherFeedPath, otherSiteTitle, activeJob)
	s.AddSite(bot, pausedURL)
	s.AddSite(bot, activeURL)
	s.KeepAndPick(pausedJob, activeJob)

	s.Command(bot, tests.OwnerID, fmt.Sprintf("pause %s", pausedURL))
	pausedBefore, activeBefore := s.Feeds.Requests(feedPath), s.Feeds.Requests(otherFeedPath)
	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(pausedBefore, s.Feeds.Requests(feedPath))
	s.Greater(s.Feeds.Requests(otherFeedPath), activeBefore)
	s.Contains(s.PostWith(activeJob.URL).Text, activeJob.Title)
	for _, post := range s.Slack.Posts() {
		s.NotContains(post.Text, pausedJob.URL)
	}
}

func (s *SitesSuite) TestPauseAndResumeByID() {
	bot := s.StartBot(s.BotData())
	job := tests.NewJob("resumed", s.At(2, 8, 0))
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle, job)
	s.AddSite(bot, feedURL)
	s.KeepAndPick(job)

	s.Command(bot, tests.OwnerID, "pause 1")
	before := s.Feeds.Requests(feedPath)
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Equal(before, s.Feeds.Requests(feedPath))

	s.Command(bot, tests.OwnerID, "resume 1")
	s.RunDigest(bot, s.At(2, 11, 0))

	s.Greater(s.Feeds.Requests(feedPath), before)
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *SitesSuite) TestRemoveByURLAndByID() {
	bot := s.StartBot(s.BotData())
	firstURL := s.Feeds.SetFeed(feedPath, siteTitle)
	secondURL := s.Feeds.SetFeed(otherFeedPath, otherSiteTitle)
	s.AddSite(bot, firstURL)
	s.AddSite(bot, secondURL)

	s.Command(bot, tests.OwnerID, fmt.Sprintf("remove %s", firstURL))
	list := s.Command(bot, tests.OwnerID, "list")
	s.NotContains(list, firstURL)
	s.Contains(list, secondURL)

	s.Command(bot, tests.OwnerID, "remove 2")
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestRemovedSiteIsNotReadByTheDigest() {
	bot := s.StartBot(s.BotData())
	removedURL := s.Feeds.SetFeed(feedPath, siteTitle, tests.NewJob("removed", s.At(1, 8, 0)))
	job := tests.NewJob("kept", s.At(1, 8, 0))
	keptURL := s.Feeds.SetFeed(otherFeedPath, otherSiteTitle, job)
	s.AddSite(bot, removedURL)
	s.AddSite(bot, keptURL)
	s.KeepAndPick(job)

	s.Command(bot, tests.OwnerID, fmt.Sprintf("remove %s", removedURL))
	before := s.Feeds.Requests(feedPath)
	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal(before, s.Feeds.Requests(feedPath))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *SitesSuite) TestUnknownRefIsRefusedAndChangesNothing() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle)
	s.AddSite(bot, feedURL)
	const unknownURL = "https://nowhere.example.com/feed.xml"

	for _, text := range []string{"pause 999", "resume 999", "remove 999", fmt.Sprintf("remove %s", unknownURL)} {
		s.Run(text, func() {
			answer := s.Command(bot, tests.OwnerID, text)

			s.NotEmpty(answer)
			s.NotContains(answer, tests.OwnerOnly)
		})
	}
	s.Contains(s.Command(bot, tests.OwnerID, "list"), feedURL)
}

func (s *SitesSuite) TestUpworkURLIsRefused() {
	bot := s.StartBot(s.BotData())

	answer := s.Command(bot, tests.OwnerID, "add https://www.upwork.com/nx/search/jobs/?q=golang")

	s.Contains(answer, upworkRefusal)
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestUpworkHostVariantsAreRefused() {
	bot := s.StartBot(s.BotData())
	upworkURLs := []string{
		"https://upwork.com/ab/feed/jobs/rss?q=go",
		"https://WWW.UPWORK.COM/freelance-jobs/go/",
		"http://community.upwork.com/feed.xml",
	}

	for _, upworkURL := range upworkURLs {
		s.Run(upworkURL, func() {
			s.Contains(s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", upworkURL)), upworkRefusal)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) loopbackRefusingBot() *app.Bot {
	d := s.BotData()
	d.AllowLoopback = false
	return s.StartBot(d)
}

func (s *SitesSuite) TestLoopbackFeedIsRefused() {
	bot := s.loopbackRefusingBot()
	loopbackURL := s.Feeds.SetFeed(feedPath, siteTitle, tests.NewJob("local", s.At(1, 8, 0)))

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", loopbackURL))

	s.NotEmpty(answer)
	s.Zero(s.Feeds.Requests(feedPath))
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestPrivateAndLocalAddressesAreRefused() {
	bot := s.loopbackRefusingBot()
	s.Feeds.SetFeed(feedPath, siteTitle, tests.NewJob("local", s.At(1, 8, 0)))
	feedsURL, err := url.Parse(s.Feeds.URL())
	s.Require().NoError(err)
	privateURLs := []string{
		fmt.Sprintf("http://localhost:%s%s", feedsURL.Port(), feedPath),
		fmt.Sprintf("http://[::1]:%s%s", feedsURL.Port(), feedPath),
		"http://10.0.0.1/feed.xml",
		"http://192.168.1.10/feed.xml",
		"http://169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
	}

	for _, privateURL := range privateURLs {
		s.Run(privateURL, func() {
			s.NotEmpty(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", privateURL)))
		})
	}
	s.Zero(s.Feeds.Requests(feedPath))
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestNonOwnerIsRefusedAndChangesNothing() {
	bot := s.StartBot(s.BotData())
	ownerURL := s.Feeds.SetFeed(feedPath, siteTitle)
	otherURL := s.Feeds.SetFeed(otherFeedPath, otherSiteTitle)
	s.AddSite(bot, ownerURL)
	otherBefore := s.Feeds.Requests(otherFeedPath)

	for _, text := range []string{"list", "", fmt.Sprintf("add %s", otherURL), fmt.Sprintf("remove %s", ownerURL), "pause 1", "remove 1"} {
		s.Run(fmt.Sprintf("text %q", text), func() {
			s.Equal(tests.OwnerOnly, s.Command(bot, tests.OtherUserID, text))
		})
	}

	list := s.Command(bot, tests.OwnerID, "list")
	s.Contains(list, ownerURL)
	s.NotContains(list, otherURL)
	s.Equal(otherBefore, s.Feeds.Requests(otherFeedPath))
}

func (s *SitesSuite) TestNonOwnerPauseKeepsTheSiteRead() {
	bot := s.StartBot(s.BotData())
	job := tests.NewJob("owner", s.At(1, 8, 0))
	feedURL := s.Feeds.SetFeed(feedPath, siteTitle, job)
	s.AddSite(bot, feedURL)
	s.KeepAndPick(job)

	s.Equal(tests.OwnerOnly, s.Command(bot, tests.OtherUserID, fmt.Sprintf("pause %s", feedURL)))
	s.RunDigest(bot, s.At(1, 11, 0))

	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *SitesSuite) TestAddGigsPageAddsThePageWithItsTitle() {
	bot := s.StartBot(s.BotData())
	pageURL, err := s.Feeds.SetEchoJobsPage(tests.EchoJobsPath)
	s.Require().NoError(err)

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))

	s.Equal(fmt.Sprintf("Added 1. %s · %s", tests.EchoJobsTitle, pageURL), answer)
	s.Equal(fmt.Sprintf("1. %s · %s · active", tests.EchoJobsTitle, pageURL), s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestAddGigsPageAgainIsAlreadyInTheList() {
	bot := s.StartBot(s.BotData())
	pageURL, err := s.Feeds.SetEchoJobsPage(tests.EchoJobsPath)
	s.Require().NoError(err)
	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))

	s.Equal(fmt.Sprintf("Already in the list: %s.", pageURL), answer)
	s.Len(strings.Split(s.Command(bot, tests.OwnerID, "list"), "\n"), 1)
}

func (s *SitesSuite) TestAddRateLimitedSiteNamesOnlyTheBotChallenge() {
	bot := s.StartBot(s.BotData())
	cases := []struct {
		name, path, refusal string
		serve               func(path string) string
	}{
		{name: "vercel bot challenge", path: "/challenged", refusal: "the site blocks automated reading", serve: s.Feeds.SetChallenge},
		{name: "rate limit without a challenge", path: "/limited", refusal: unreadableText, serve: s.Feeds.SetTooManyRequests},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			pageURL := tc.serve(tc.path)

			answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))

			s.Equal(fmt.Sprintf("Cannot add %s: %s.", pageURL, tc.refusal), answer)
			s.Positive(s.Feeds.Requests(tc.path))
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *SitesSuite) TestAddGigsPageWithBrokenDataBlockIsRefused() {
	bot := s.StartBot(s.BotData())
	cases := []struct {
		name, path, script string
	}{
		{name: "flight chunk that is not json", path: "/broken-json", script: `<script>self.__next_f.push([1,"cut)</script>`},
		{name: "flight chunk that is not a text", path: "/broken-chunk", script: `<script>self.__next_f.push([1,{"gigs":[]}])</script>`},
		{name: "gigs that are not a list", path: "/broken-gigs", script: `<script>self.__next_f.push([1,"0:{\"gigs\":\"$L5\"}\n"])</script>`},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.Feeds.Set(tc.path, tests.HTMLType, fmt.Sprintf(`<!DOCTYPE html><html><head><title>Broken gigs</title></head><body><main></main>%s</body></html>`, tc.script))
			pageURL := fmt.Sprintf("%s%s", s.Feeds.URL(), tc.path)

			answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", pageURL))

			s.Equal(fmt.Sprintf("Cannot add %s: no RSS or Atom feed found there.", pageURL), answer)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}
