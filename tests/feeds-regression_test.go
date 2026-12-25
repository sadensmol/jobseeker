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

func (s *FeedsSuite) TestGigsPageWithNewsletterTrackingPartIsStoredWithoutIt() {
	const newsletterID = "8f0c1e2d3b4a5968"
	bot := s.StartBot(s.BotData())
	pageURL, err := s.Feeds.SetEchoJobsPage(tests.EchoJobsPath)
	s.Require().NoError(err)

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s?_bhlid=%s", pageURL, newsletterID))

	s.Equal(fmt.Sprintf("Added 1. %s · %s", tests.EchoJobsTitle, pageURL), answer)
	s.Equal(fmt.Sprintf("1. %s · %s · active", tests.EchoJobsTitle, pageURL), s.Command(bot, tests.OwnerID, "list"))
	for name, again := range map[string]string{"clean link": pageURL, "other newsletter id": fmt.Sprintf("%s?_bhlid=other", pageURL)} {
		s.Run(name, func() {
			s.Contains(s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", again)), alreadyText)
		})
	}
}

func (s *FeedsSuite) TestGigsPageGigsArePostsWithTheirLinkTitleAndDetails() {
	page, err := tests.EchoJobsPage()
	s.Require().NoError(err)

	in := s.digestOf(tests.EchoJobsPath, tests.HTMLType, page)

	got := make([]tests.ScreenPost, 0, len(in.Posts))
	for _, p := range in.Posts {
		got = append(got, tests.ScreenPost{URL: p.URL, Title: p.Title, Site: p.Site, Text: p.Text})
	}
	feeds := s.Feeds.URL()
	s.ElementsMatch([]tests.ScreenPost{
		{
			URL: fmt.Sprintf("%s/go/gig/mercor-mlops-llm-performance", feeds), Title: "MLOps Engineer, LLM Performance", Site: tests.EchoJobsTitle,
			Text: "Mercor · Remote, worldwide · $90–120/hr · For ML infra engineers with 2+ years on GPU kernels, profiling or LLM serving (vLLM, Triton, CUDA, JAX/PyTorch).",
		},
		{
			URL: fmt.Sprintf("%s/go/gig/mercor-network-engineering-expert", feeds), Title: "Network Engineering & Simulation Expert", Site: tests.EchoJobsTitle,
			Text: "Mercor · Remote · $70–90/hr · For network engineers with 5+ years of routing and switching (BGP/OSPF) who can build labs and script in Python or Ansible.",
		},
		{
			URL: fmt.Sprintf("%s/go/gig/dataannotation-software-engineer", feeds), Title: "Software Engineer — AI code review", Site: tests.EchoJobsTitle,
			Text: "DataAnnotation · Remote · Up to $150+/hr · Evaluate and improve AI-written code. Flexible hours.",
		},
		{
			URL: fmt.Sprintf("%s/go/j/2e46a74e4bcc604379088f1016c47617", feeds), Title: "At-Home Video Recorder (LATAM)", Site: tests.EchoJobsTitle,
			Text: "micro1 · other · $6/hr",
		},
		{
			URL: fmt.Sprintf("%s/go/j/dc0268e386ad2cf651c6b5b8cc2ec901", feeds), Title: "Corporate Finance & Financial Modeling Expert", Site: tests.EchoJobsTitle,
			Text: "micro1 · finance · $60–120/hr",
		},
		{
			URL: fmt.Sprintf("%s/go/j/9c0481c00a136345b8bc1d35eea56efe", feeds), Title: "Clinical / Health Domain Expert", Site: tests.EchoJobsTitle,
			Text: "micro1 · healthcare",
		},
		{
			URL: fmt.Sprintf("%s/go/j/bfccf39ff62730d30a4e5fc15000c46f", feeds), Title: "Distinguished Researcher", Site: tests.EchoJobsTitle,
			Text: "micro1 · science · $200–400/hr",
		},
		{
			URL: fmt.Sprintf("%s/go/gig/alignerr-cf2885de-d419-4d5a-9ee3-cb17040e9920", feeds), Title: "Quantitative Developer (OCaml): AI Code and Financial Logic Review (P5)", Site: tests.EchoJobsTitle,
			Text: "Alignerr · eng · $75–200/hr",
		},
	}, got)
}

func (s *FeedsSuite) TestGigsPageEntriesWithoutTitleOrOwnGigLinkAreSkipped() {
	keptRole := tests.NewRole("kept-role")
	untitledRole := tests.NewRole("untitled-role")
	untitledRole.Title = ""
	foreignRole := tests.NewRole("foreign-role")
	foreignRole.Href = "https://other.example.com/go/gig/foreign-role"
	keptGig := tests.NewGig("kept")
	untitledGig := tests.NewGig("untitled")
	untitledGig.Title = ""
	blankGig := tests.NewGig("blank")
	blankGig.Title = "   "
	foreignGig := tests.NewGig("foreign")
	foreignGig.Href = "https://other.example.com/go/j/foreign"
	notAGig := tests.NewGig("not-a-gig")
	notAGig.Href = "/jobs/not-a-gig"
	page, err := tests.GigsPage(tests.GigsTitle,
		[]tests.Role{untitledRole, keptRole, foreignRole},
		[]tests.Gig{untitledGig, keptGig, blankGig, foreignGig, notAGig})
	s.Require().NoError(err)

	in := s.digestOf(tests.EchoJobsPath, tests.HTMLType, page)

	s.ElementsMatch([]string{
		fmt.Sprintf("%s/go/gig/kept-role", s.Feeds.URL()),
		fmt.Sprintf("%s/go/j/kept", s.Feeds.URL()),
	}, tests.ScreenURLs(in))
}

func (s *FeedsSuite) TestGigSeenBeforeIsNotStoredAgain() {
	bot := s.StartBot(s.BotData())
	role := tests.NewRole("picked")
	roleInList := tests.NewGig("picked")
	roleInList.Href = role.Href
	roleInList.Title = "Title of the list entry"
	first := tests.NewGig("first")
	later := tests.NewGig("later")
	roleURL := fmt.Sprintf("%s%s", s.Feeds.URL(), role.Href)
	firstURL := fmt.Sprintf("%s%s", s.Feeds.URL(), first.Href)
	laterURL := fmt.Sprintf("%s%s", s.Feeds.URL(), later.Href)
	dayOne, err := tests.GigsPage(tests.GigsTitle, []tests.Role{role}, []tests.Gig{first, roleInList})
	s.Require().NoError(err)
	dayTwo, err := tests.GigsPage(tests.GigsTitle, []tests.Role{role}, []tests.Gig{later, roleInList, first})
	s.Require().NoError(err)
	s.Feeds.Set(tests.EchoJobsPath, tests.HTMLType, dayOne)
	s.AddSite(bot, fmt.Sprintf("%s%s", s.Feeds.URL(), tests.EchoJobsPath))
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(roleURL), tests.Kept(firstURL)}})
	s.Agents.AnswerAll(tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{}})
	s.RunDigest(bot, s.At(1, 11, 0))
	day1 := s.screenInput()
	s.Agents.ClearRuns()

	s.Feeds.Set(tests.EchoJobsPath, tests.HTMLType, dayTwo)
	s.Agents.AnswerAll(tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(laterURL)}})
	s.RunDigest(bot, s.At(2, 11, 0))
	day2 := s.screenInput()

	titles := map[string]string{}
	for _, p := range day1.Posts {
		titles[p.URL] = p.Title
	}
	s.Equal(map[string]string{roleURL: role.Title, firstURL: first.Title}, titles)
	s.Equal([]string{laterURL}, tests.ScreenURLs(day2))
}

func (s *FeedsSuite) TestChallengedGigsSiteIsSkippedAndTheOthersArePosted() {
	bot := s.StartBot(s.BotData())
	working := tests.NewJob("working", s.At(1, 8, 1))
	pageURL, err := s.Feeds.SetEchoJobsPage(tests.EchoJobsPath)
	s.Require().NoError(err)
	s.AddSite(bot, pageURL)
	s.AddSite(bot, s.Feeds.SetFeed("/working.xml", "Working Board", working))
	s.KeepAndPick(working)
	s.Feeds.SetChallenge(tests.EchoJobsPath)
	before := s.Feeds.Requests(tests.EchoJobsPath)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Greater(s.Feeds.Requests(tests.EchoJobsPath), before)
	s.Equal([]string{working.URL}, tests.ScreenURLs(s.screenInput()))
	s.Contains(s.PostWith(working.URL).Text, working.Title)
}

func (s *FeedsSuite) TestGigsPageLinksThatAreNotGigLinksOfThePageAreNotPosted() {
	kept := tests.NewGig("kept")
	hrefs := []string{
		"javascript:alert(1)",
		"mailto:jobs@example.com",
		"//other.example.com/go/j/protocol-relative",
		"http://[::1",
		"/go/gigx/1",
		"/go/j",
	}
	gigs := []tests.Gig{kept}
	for i, href := range hrefs {
		g := tests.NewGig(fmt.Sprintf("unsafe-%d", i))
		g.Href = href
		gigs = append(gigs, g)
	}
	page, err := tests.GigsPage(tests.GigsTitle, nil, gigs)
	s.Require().NoError(err)

	in := s.digestOf(tests.EchoJobsPath, tests.HTMLType, page)

	s.Equal([]string{fmt.Sprintf("%s%s", s.Feeds.URL(), kept.Href)}, tests.ScreenURLs(in))
}

func (s *FeedsSuite) TestHandPickedRoleWithoutMetaOrPayIsPostedWithItsDescription() {
	const page = `<!DOCTYPE html><html><head><title>Bare roles</title></head><body><main>` +
		`<a href="/go/gig/bare-role" class="market-card"><div><h3>Bare role</h3><p>Only a description.</p></div></a>` +
		`<a href="/go/gig/no-title" class="market-card"><div><p>No title here.</p></div><div class="market-meta"><span>Mercor</span></div></a>` +
		`</main></body></html>`

	in := s.digestOf(tests.EchoJobsPath, tests.HTMLType, page)

	s.Require().Len(in.Posts, 1)
	s.Equal(fmt.Sprintf("%s/go/gig/bare-role", s.Feeds.URL()), in.Posts[0].URL)
	s.Equal("Bare role", in.Posts[0].Title)
	s.Equal("Only a description.", in.Posts[0].Text)
}

func (s *FeedsSuite) TestGigsPageThatBreaksLaterIsSkippedAndTheOthersArePosted() {
	bot := s.StartBot(s.BotData())
	working := tests.NewJob("still-working", s.At(1, 8, 1))
	pageURL, err := s.Feeds.SetEchoJobsPage(tests.EchoJobsPath)
	s.Require().NoError(err)
	s.AddSite(bot, pageURL)
	s.AddSite(bot, s.Feeds.SetFeed("/still-working.xml", "Working Board", working))
	s.KeepAndPick(working)
	s.Feeds.Set(tests.EchoJobsPath, tests.HTMLType, `<!DOCTYPE html><html><head><title>Broken gigs</title></head><body><script>self.__next_f.push([1,"0:{\"gigs\":\"$L5\"}\n"])</script></body></html>`)
	before := s.Feeds.Requests(tests.EchoJobsPath)

	s.RunDigest(bot, s.At(1, 11, 0))

	s.Greater(s.Feeds.Requests(tests.EchoJobsPath), before)
	s.Equal([]string{working.URL}, tests.ScreenURLs(s.screenInput()))
	s.Contains(s.PostWith(working.URL).Text, working.Title)
}
