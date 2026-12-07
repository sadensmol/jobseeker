package tests_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

const upworkFeedURL = "https://www.upwork.com/ab/feed/jobs/rss?q=golang"

// UpworkProbeSuite: a page or redirect that leads to Upwork gets the AC4 refusal, and the bot sends no request there.
type UpworkProbeSuite struct {
	tests.Suite
}

func TestUpworkProbeSuite(t *testing.T) {
	suite.Run(t, &UpworkProbeSuite{})
}

func (s *UpworkProbeSuite) pageLinking(path, feedURL string) string {
	s.Feeds.Set(path, tests.HTMLType, fmt.Sprintf(
		`<html><head><link rel="alternate" type="application/rss+xml" href="%s"></head><body>jobs</body></html>`, feedURL))
	return fmt.Sprintf("%s%s", s.Feeds.URL(), path)
}

func (s *UpworkProbeSuite) TestPageThatLinksAnUpworkFeedIsRefused() {
	bot := s.StartBot(s.BotData())

	for path, feedURL := range map[string]string{
		"/links-upwork":       upworkFeedURL,
		"/links-upwork-host":  "https://JOBS.Upwork.com/feed.xml",
		"/links-upwork-plain": "http://upwork.com/ab/feed/jobs/atom",
	} {
		s.Run(path, func() {
			answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s", s.pageLinking(path, feedURL)))

			s.Contains(answer, upworkRefusal)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}

func (s *UpworkProbeSuite) TestRedirectToUpworkIsRefused() {
	bot := s.StartBot(s.BotData())
	redirect := httptest.NewServer(http.RedirectHandler(upworkFeedURL, http.StatusFound))
	defer redirect.Close()

	answer := s.Answers(bot, tests.OwnerID, fmt.Sprintf("add %s/feed.xml", redirect.URL))

	s.Contains(answer, upworkRefusal)
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}
