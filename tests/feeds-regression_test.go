package tests_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	atomType       = "application/atom+xml"
	maxPostRunes   = 2000
	notPublicText  = "the address is not public"
	badURLText     = "use an http or https URL"
	unreadableText = "the page cannot be read"
	alreadyText    = "Already in the list"
)

// FeedsSuite covers the shapes of feeds and site URLs that the QA criteria tests do not use.
type FeedsSuite struct {
	tests.Suite
}

func TestFeedsSuite(t *testing.T) {
	suite.Run(t, &FeedsSuite{})
}

func (s *FeedsSuite) screenInput() tests.ScreenInput {
	var in tests.ScreenInput
	s.Agents.Input(tests.Claude, tests.ScreenJobs, &in)
	return in
}

// digestOf adds the feed at path, keeps every post, picks none and runs the day's digest.
func (s *FeedsSuite) digestOf(path, contentType, body string) tests.ScreenInput {
	bot := s.StartBot(s.BotData())
	s.Feeds.Set(path, contentType, body)
	s.AddSite(bot, fmt.Sprintf("%s%s", s.Feeds.URL(), path))
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})
	s.RunDigest(bot, s.At(1, 11, 0))
	return s.screenInput()
}

func (s *FeedsSuite) TestAtomEntryWithContentAndUpdatedOnly() {
	const atom = `<?xml version="1.0" encoding="utf-8"?><feed xmlns="http://www.w3.org/2005/Atom"><title>Atom Jobs</title>` +
		`<entry><title>Go engineer</title><link href="https://jobs.example.com/atom-go"/><id>atom-go</id>` +
		`<updated>2026-12-08T04:00:00Z</updated><content type="html">&lt;p&gt;Build &lt;b&gt;Go&lt;/b&gt; services&lt;/p&gt;&lt;p&gt;Remote&lt;/p&gt;</content></entry></feed>`

	in := s.digestOf("/atom.xml", atomType, atom)

	s.Require().Len(in.Posts, 1)
	s.Equal("https://jobs.example.com/atom-go", in.Posts[0].URL)
	s.Equal("Build Go services Remote", in.Posts[0].Text)
	s.NotEmpty(in.Posts[0].Published)
	s.Equal("Atom Jobs", in.Posts[0].Site)
}

func (s *FeedsSuite) TestLongDescriptionIsCut() {
	job := tests.NewJob("long", s.At(1, 8, 0))
	job.Text = strings.Repeat("word ", 1000)

	in := s.digestOf("/long.xml", tests.RSSType, tests.RSS("Long Jobs", s.Feeds.URL(), job))

	s.Require().Len(in.Posts, 1)
	s.Equal(maxPostRunes, utf8.RuneCountInString(in.Posts[0].Text))
}

func (s *FeedsSuite) TestItemLinksAreResolvedAndUnusableOnesSkipped() {
	relative := tests.NewJob("relative", s.At(1, 8, 0))
	relative.URL = "/jobs/42?utm_source=feed#apply"
	mail := tests.NewJob("mail", s.At(1, 8, 1))
	mail.URL = "mailto:jobs@example.com"

	in := s.digestOf("/links.xml", tests.RSSType, tests.RSS("Link Jobs", s.Feeds.URL(), relative, mail))

	s.Equal([]string{fmt.Sprintf("%s/jobs/42", s.Feeds.URL())}, tests.ScreenURLs(in))
}

func (s *FeedsSuite) TestFeedWithoutTitleIsNamedByItsHost() {
	bot := s.StartBot(s.BotData())
	s.Feeds.Set("/untitled.xml", tests.RSSType, `<?xml version="1.0"?><rss version="2.0"><channel><title></title><link>x</link><description>d</description></channel></rss>`)

	answer := s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s/untitled.xml", s.Feeds.URL()))

	s.Contains(answer, "Added 1. 127.0.0.1 ·")
}

func (s *FeedsSuite) TestFailingSiteIsSkippedAndTheOthersArePosted() {
	bot := s.StartBot(s.BotData())
	broken := tests.NewJob("broken", s.At(1, 8, 0))
	working := tests.NewJob("working", s.At(1, 8, 1))
	s.AddSite(bot, s.Feeds.SetFeed("/broken.xml", "Broken Board", broken))
	s.AddSite(bot, s.Feeds.SetFeed("/working.xml", "Working Board", working))
	s.KeepAndPick(broken, working)
	s.Feeds.Set("/broken.xml", tests.RSSType, "<rss><channel><item>")

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Equal([]string{working.URL}, tests.ScreenURLs(s.screenInput()))
	s.Contains(s.PostWith(working.URL).Text, working.Title)
}

func (s *FeedsSuite) TestSameFeedWithTrackingPartsIsAlreadyListed() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed("/same.xml", "Same Board")
	s.Command(bot, tests.OwnerID, fmt.Sprintf("add %s/?utm_source=slack#top", feedURL))
	s.Require().Contains(s.Command(bot, tests.OwnerID, "list"), feedURL)

	for _, again := range []string{feedURL, fmt.Sprintf("%s/", feedURL), strings.Replace(feedURL, "http://", "HTTP://", 1), fmt.Sprintf("<%s>", feedURL)} {
		s.Run(again, func() {
			s.Contains(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", again)), alreadyText)
		})
	}
	s.Command(bot, tests.OwnerID, fmt.Sprintf("remove %s", feedURL))
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *FeedsSuite) TestURLThatIsNotHTTPIsRefused() {
	bot := s.StartBot(s.BotData())

	for _, raw := range []string{"http://", "ftp://jobs.example.com/feed.xml", "jobs.example.com/feed.xml", "http://[::1"} {
		s.Run(raw, func() {
			s.Contains(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", raw)), badURLText)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *FeedsSuite) TestLoopbackOnTheDefaultPortIsNotPublic() {
	d := s.BotData()
	d.AllowLoopback = false
	bot := s.StartBot(d)

	for _, raw := range []string{"http://[::1]/feed.xml", "http://127.0.0.1:80/feed.xml", "https://localhost:443/feed.xml"} {
		s.Run(raw, func() {
			s.Contains(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", raw)), notPublicText)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

// redirects serves /to-feed as a redirect to the feed, and the other paths as redirects the client must not follow.
func (s *FeedsSuite) redirects(feedURL string) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("/to-feed", http.RedirectHandler(feedURL, http.StatusFound))
	mux.Handle("/to-file", http.RedirectHandler("file:///etc/passwd", http.StatusFound))
	mux.Handle("/to-private", http.RedirectHandler("http://10.0.0.1/feed.xml", http.StatusFound))
	mux.Handle("/loop", http.RedirectHandler("/loop", http.StatusFound))
	server := httptest.NewServer(mux)
	return server
}

func (s *FeedsSuite) TestRedirectIsFollowedOnlyToAPublicHTTPFeed() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed("/target.xml", "Target Board")
	server := s.redirects(feedURL)
	defer server.Close()

	for path, refusal := range map[string]string{"/to-file": unreadableText, "/to-private": notPublicText, "/loop": unreadableText} {
		s.Run(path, func() {
			s.Contains(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s%s", server.URL, path)), refusal)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
	s.Zero(s.Feeds.Requests("/target.xml"))

	s.Contains(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s/to-feed", server.URL)), "Target Board")
	s.Contains(s.Command(bot, tests.OwnerID, "list"), "Target Board")
}

func (s *FeedsSuite) TestOversizedFeedIsRefused() {
	bot := s.StartBot(s.BotData())
	s.Feeds.Set("/huge.xml", tests.RSSType, strings.Repeat("x", 33<<20))

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s/huge.xml", s.Feeds.URL()))

	s.NotEmpty(answer)
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *FeedsSuite) TestCommandTextEdgeCases() {
	bot := s.StartBot(s.BotData())

	s.Contains(s.Command(bot, tests.OwnerID, "list everything"), tests.SitesUsage)
	s.Contains(s.Command(bot, tests.OwnerID, "help"), tests.SitesUsage)
	s.Contains(s.Command(bot, tests.OwnerID, "pause"), tests.SitesUsage)
	s.Contains(s.Command(bot, tests.OwnerID, "pause not-an-id"), "No site not-an-id.")

	ack := bot.SlashCommand(s.Ctx, slackCommand("/jobs", "list"))
	s.Equal("Unknown command /jobs.", ack["text"])
}

func (s *FeedsSuite) TestCommandsAfterCloseDoNotHang() {
	d := s.BotData()
	bot, err := app.NewBot(s.Ctx, d)
	s.Require().NoError(err)
	s.Require().NoError(bot.Close())

	s.Contains(s.Command(bot, tests.OwnerID, "list"), "Something went wrong")
}

func slackCommand(command, text string) slack.SlashCommand {
	return slack.SlashCommand{Command: command, Text: text, UserID: tests.OwnerID, ChannelID: tests.ChannelID}
}
