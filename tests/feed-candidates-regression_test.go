package tests_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

// FeedCandidatesSuite: a page that links several feeds gets the first usable one; an Upwork link is skipped unread.
type FeedCandidatesSuite struct {
	tests.Suite
}

func TestFeedCandidatesSuite(t *testing.T) {
	suite.Run(t, &FeedCandidatesSuite{})
}

func (s *FeedCandidatesSuite) pageLinking(path string, feedURLs ...string) string {
	var links strings.Builder
	for _, feedURL := range feedURLs {
		fmt.Fprintf(&links, `<link rel="alternate" type="application/rss+xml" href="%s">`, feedURL)
	}
	s.Feeds.Set(path, tests.HTMLType, fmt.Sprintf(`<html><head>%s</head><body>jobs</body></html>`, links.String()))
	return fmt.Sprintf("%s%s", s.Feeds.URL(), path)
}

func (s *FeedCandidatesSuite) TestPageLinkingUpworkAndAFeedAddsTheFeed() {
	bot := s.StartBot(s.BotData())
	feedURL := s.Feeds.SetFeed("/good.xml", "Good Board")

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", s.pageLinking("/mixed", upworkFeedURL, "/good.xml")))

	s.Contains(answer, "Added 1. Good Board")
	s.Contains(s.Command(bot, tests.OwnerID, "list"), feedURL)
}

func (s *FeedCandidatesSuite) TestPageLinkingABrokenFeedFirstAddsTheWorkingOne() {
	bot := s.StartBot(s.BotData())
	s.Feeds.Set("/broken.xml", tests.RSSType, "<rss><channel>")
	feedURL := s.Feeds.SetFeed("/working.xml", "Working Board")

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", s.pageLinking("/two", "/missing.xml", "/broken.xml", "/working.xml")))

	s.Contains(answer, "Added 1. Working Board")
	s.Contains(s.Command(bot, tests.OwnerID, "list"), feedURL)
	s.Positive(s.Feeds.Requests("/broken.xml"))
}

func (s *FeedCandidatesSuite) TestPageLinkingOnlyBrokenFeedsIsRefused() {
	bot := s.StartBot(s.BotData())
	s.Feeds.Set("/broken.xml", tests.RSSType, "<rss><channel>")

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", s.pageLinking("/none", "/missing.xml", "/broken.xml")))

	s.Contains(answer, "no RSS or Atom feed found")
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}
