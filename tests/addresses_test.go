package tests_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

const notPublicAnswer = "the address is not public"

// AddressesSuite: the bot dials only globally routable addresses; every other address gets the AC5 refusal.
type AddressesSuite struct {
	tests.Suite
}

func TestAddressesSuite(t *testing.T) {
	suite.Run(t, &AddressesSuite{})
}

// nonGlobalFeeds are feed URLs on addresses that are not globally routable, by range.
var nonGlobalFeeds = map[string]string{
	"shared address space 100.64.0.0/10":     "http://100.64.0.1/feed.xml",
	"shared address space top":               "http://100.127.255.254/feed.xml",
	"this network 0.0.0.0/8":                 "http://0.1.2.3/feed.xml",
	"IETF protocol assignments 192.0.0.0/24": "http://192.0.0.8/feed.xml",
	"documentation 192.0.2.0/24":             "http://192.0.2.10/feed.xml",
	"benchmarking 198.18.0.0/15":             "http://198.19.0.1/feed.xml",
	"documentation 198.51.100.0/24":          "http://198.51.100.10/feed.xml",
	"documentation 203.0.113.0/24":           "http://203.0.113.10/feed.xml",
	"reserved 240.0.0.0/4":                   "http://240.0.0.1/feed.xml",
	"limited broadcast":                      "http://255.255.255.255/feed.xml",
	"IPv4-mapped shared address space":       "http://[::ffff:100.64.0.1]/feed.xml",
	"IPv4-mapped private address":            "http://[::ffff:10.0.0.1]/feed.xml",
	"NAT64 64:ff9b::/96":                     "http://[64:ff9b::a00:1]/feed.xml",
	"local NAT64 64:ff9b:1::/48":             "http://[64:ff9b:1::a00:1]/feed.xml",
	"6to4 2002::/16":                         "http://[2002:a00:1::1]/feed.xml",
	"Teredo 2001::/32":                       "http://[2001:0:a00:1::1]/feed.xml",
	"documentation 2001:db8::/32":            "http://[2001:db8::1]/feed.xml",
	"unique local fc00::/7":                  "http://[fd12:3456::1]/feed.xml",
	"discard-only 100::/64":                  "http://[100::1]/feed.xml",
	"documentation 3fff::/20":                "http://[3fff::1]/feed.xml",
}

func (s *AddressesSuite) TestNonGlobalAddressesAreRefusedAsNotPublic() {
	d := s.BotData()
	d.AllowLoopback = false
	bot := s.StartBot(d)
	responses := map[string]string{}
	for name, feedURL := range nonGlobalFeeds {
		responses[name] = s.Slack.NewResponseURL()
		bot.SlashCommand(s.Ctx, slack.SlashCommand{
			Command:     tests.SitesCommand,
			Text:        fmt.Sprintf("add %s", feedURL),
			UserID:      tests.OwnerID,
			ChannelID:   tests.ChannelID,
			ResponseURL: responses[name],
		})
	}
	bot.Wait()

	for name, responseURL := range responses {
		s.Run(name, func() {
			s.Contains(strings.Join(s.Slack.Replies(responseURL), "\n"), notPublicAnswer)
		})
	}
	s.Equal(tests.NoSitesYet, s.Command(bot, tests.OwnerID, "list"))
}
