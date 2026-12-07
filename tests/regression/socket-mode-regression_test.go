package regression_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
	"github.com/stretchr/testify/suite"

	controllerslack "github.com/sadensmol/jobseeker/internal/controller/slack"
	"github.com/sadensmol/jobseeker/internal/feed"
	"github.com/sadensmol/jobseeker/internal/repository"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/slackpost"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	socketWait = 10 * time.Second
	socketPoll = 20 * time.Millisecond
)

// SocketModeSuite drives the Socket Mode listener of the service with a fake Slack socket.
type SocketModeSuite struct {
	tests.Suite
	socket  *tests.FakeSocket
	handler *controllerslack.Handler
	db      *sql.DB
	cancel  context.CancelFunc
	done    chan error
	stopped chan struct{}
}

func TestSocketModeSuite(t *testing.T) {
	suite.Run(t, &SocketModeSuite{})
}

func (s *SocketModeSuite) SetupTest() {
	s.Suite.SetupTest()
	db, err := repository.Open(s.Ctx, filepath.Join(s.DataDir, "socket.db"))
	s.Require().NoError(err)
	s.db = db
	sites := service.NewSites(repository.NewSite(db), feed.NewClient(5*time.Second, true), s.Clock.Now)
	picks := service.NewPicks(repository.NewPick(db), s.Clock.Now)
	slackHTTP := &http.Client{Timeout: 5 * time.Second}
	s.socket = tests.NewFakeSocket()
	ctx, cancel := context.WithCancel(s.Ctx)
	s.cancel = cancel
	s.handler = controllerslack.NewHandler(controllerslack.HandlerData{
		Sites:      sites,
		Votes:      service.NewVotes(repository.NewReaction(db), picks, s.Clock.Now),
		Poster:     slackpost.NewPoster(slack.New("xoxb-qa", slack.OptionAPIURL(s.Slack.APIURL()), slack.OptionHTTPClient(slackHTTP)), slackHTTP, tests.ChannelID),
		ChannelID:  tests.ChannelID,
		OwnerID:    tests.OwnerID,
		Background: ctx,
	})
	api := slack.New("xoxb-qa", slack.OptionAppLevelToken("xapp-qa"), slack.OptionAPIURL(s.socket.APIURL()))
	s.done = make(chan error, 1)
	s.stopped = make(chan struct{})
	go func() {
		defer close(s.stopped)
		s.done <- controllerslack.Listen(ctx, socketmode.New(api), s.handler)
	}()
}

func (s *SocketModeSuite) TearDownTest() {
	s.cancel()
	<-s.stopped
	s.handler.Wait()
	s.socket.Close()
	s.Require().NoError(s.db.Close())
	s.Suite.TearDownTest()
}

func (s *SocketModeSuite) waitForAck(envelopeID string) tests.SocketAck {
	var ack tests.SocketAck
	s.Require().Eventually(func() bool {
		var ok bool
		ack, ok = s.socket.Ack(envelopeID)
		return ok
	}, socketWait, socketPoll, "no ack for %s", envelopeID)
	return ack
}

func (s *SocketModeSuite) slashEnvelope(envelopeID, userID, text, responseURL string) string {
	payload, err := json.Marshal(slack.SlashCommand{Command: tests.SitesCommand, Text: text, UserID: userID, ChannelID: tests.ChannelID, ResponseURL: responseURL})
	s.Require().NoError(err)
	return fmt.Sprintf(`{"envelope_id":%q,"type":"slash_commands","accepts_response_payload":true,"payload":%s}`, envelopeID, payload)
}

func (s *SocketModeSuite) ackText(ack tests.SocketAck) string {
	return tests.MessageText(ack.Payload)
}

func (s *SocketModeSuite) TestSlashCommandIsAnsweredInTheAck() {
	s.socket.Send(s.slashEnvelope("env-list", tests.OwnerID, "list", s.Slack.NewResponseURL()))

	s.Equal(tests.NoSitesYet, s.ackText(s.waitForAck("env-list")))
}

func (s *SocketModeSuite) TestSlashCommandFromAnotherUserIsRefusedInTheAck() {
	s.socket.Send(s.slashEnvelope("env-other", tests.OtherUserID, "list", s.Slack.NewResponseURL()))

	s.Equal(tests.OwnerOnly, s.ackText(s.waitForAck("env-other")))
}

func (s *SocketModeSuite) TestAddAnswersThroughTheResponseURL() {
	feedURL := s.Feeds.SetFeed("/socket.xml", "Socket Jobs")
	responseURL := s.Slack.NewResponseURL()

	s.socket.Send(s.slashEnvelope("env-add", tests.OwnerID, fmt.Sprintf("add <%s|feed>", feedURL), responseURL))
	s.waitForAck("env-add")
	s.Require().Eventually(func() bool { return len(s.Slack.Replies(responseURL)) == 1 }, socketWait, socketPoll)

	s.Contains(s.Slack.Replies(responseURL)[0], feedURL)
	s.socket.Send(s.slashEnvelope("env-list", tests.OwnerID, "list", s.Slack.NewResponseURL()))
	s.Contains(s.ackText(s.waitForAck("env-list")), feedURL)
}

func (s *SocketModeSuite) TestReactionEventIsAcked() {
	s.socket.Send(`{"envelope_id":"env-reaction","type":"events_api","payload":{"type":"event_callback","event":` +
		`{"type":"reaction_added","user":"UOWNER","reaction":"+1","item":{"type":"message","channel":"CJOBS","ts":"9.000100"},"event_ts":"9.000200"}}}`)
	s.socket.Send(`{"envelope_id":"env-removed","type":"events_api","payload":{"type":"event_callback","event":` +
		`{"type":"reaction_removed","user":"UOWNER","reaction":"+1","item":{"type":"message","channel":"CJOBS","ts":"9.000100"},"event_ts":"9.000300"}}}`)

	s.waitForAck("env-reaction")
	s.waitForAck("env-removed")
	s.socket.Send(s.slashEnvelope("env-list", tests.OwnerID, "list", s.Slack.NewResponseURL()))
	s.Equal(tests.NoSitesYet, s.ackText(s.waitForAck("env-list")))
}

func (s *SocketModeSuite) TestListenStopsWhenTheContextEnds() {
	s.socket.Send(s.slashEnvelope("env-list", tests.OwnerID, "list", s.Slack.NewResponseURL()))
	s.waitForAck("env-list")

	s.cancel()

	select {
	case err := <-s.done:
		s.NoError(err)
	case <-time.After(socketWait):
		s.Fail("Listen did not stop after the context ended")
	}
}

func (s *SocketModeSuite) TestUnknownEnvelopeIsIgnored() {
	s.socket.Send(`{"envelope_id":"env-odd","type":"unknown_kind","payload":{}}`)
	s.socket.Send(`{"envelope_id":"env-message","type":"events_api","payload":{"type":"event_callback","event":{"type":"message","text":"hi","channel":"CJOBS","ts":"9.1"}}}`)
	s.socket.Send(s.slashEnvelope("env-list", tests.OwnerID, "list", s.Slack.NewResponseURL()))

	s.Equal(tests.NoSitesYet, s.ackText(s.waitForAck("env-list")))
	s.waitForAck("env-message")
}

func (s *SocketModeSuite) TestRevokedAppTokenEndsListen() {
	refused := tests.NewFakeSocket()
	defer refused.Close()
	refused.RefuseConnections()
	api := slack.New("xoxb-qa", slack.OptionAppLevelToken("xapp-revoked"), slack.OptionAPIURL(refused.APIURL()))
	done := make(chan error, 1)

	go func() {
		done <- controllerslack.Listen(s.Ctx, socketmode.New(api), s.handler)
	}()

	select {
	case err := <-done:
		s.ErrorContains(err, "slack connection ended")
	case <-time.After(socketWait):
		s.Fail("Listen kept running after Slack refused the app token")
	}
}
