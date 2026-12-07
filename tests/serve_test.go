package tests_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/internal/config"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	serveVersion = "qa"
	serveWait    = 5 * time.Second
	servePoll    = 20 * time.Millisecond
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type ServeSuite struct {
	suite.Suite
}

func TestServeSuite(t *testing.T) {
	suite.Run(t, &ServeSuite{})
}

// settings are valid settings of a deployed service, with no Slack key.
func (s *ServeSuite) settings() config.Serve {
	return config.Serve{
		HTTPAddr:   s.freeAddr(),
		DataDir:    s.T().TempDir(),
		DigestTime: tests.DigestTime,
		TimeZone:   tests.TimeZone,
		DigestSize: tests.DigestSize,
		Backends:   "claude,codex",
		JobTimeout: 15 * time.Minute,
		AgentDir:   s.T().TempDir(),
		JobsDir:    s.T().TempDir(),
		ClaudeBin:  "claude",
		CodexBin:   "codex",
		LogLevel:   "info",
	}
}

func (s *ServeSuite) freeAddr() string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	addr := listener.Addr().String()
	s.Require().NoError(listener.Close())
	return addr
}

// serveUntilVersion runs Serve, waits for /version, stops Serve and returns its log.
func (s *ServeSuite) serveUntilVersion(cfg config.Serve) string {
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(zerolog.New(logs).WithContext(context.Background()))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- app.Serve(ctx, cfg, serveVersion)
	}()

	versionURL := fmt.Sprintf("http://%s/version", cfg.HTTPAddr)
	var body string
	s.Require().Eventually(func() bool {
		resp, err := http.Get(versionURL)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			return false
		}
		body = string(raw)
		return true
	}, serveWait, servePoll)
	s.Equal(fmt.Sprintf("jobseeker %s\n", serveVersion), body)

	cancel()
	select {
	case err := <-done:
		s.Require().NoError(err)
	case <-time.After(serveWait):
		s.Require().Fail("Serve did not stop after the context ended")
	}
	return logs.String()
}

func (s *ServeSuite) TestServeWithoutSlackKeysAnswersVersionAndSaysTheBotIsOff() {
	logs := s.serveUntilVersion(s.settings())

	s.Contains(logs, "bot is off")
}

func (s *ServeSuite) TestServeWithSomeSlackKeysNamesOnlyTheMissingKeys() {
	const secretToken = "xoxb-qa-secret-token"
	cfg := s.settings()
	cfg.SlackBotToken = secretToken
	cfg.SlackChannelID = tests.ChannelID

	logs := s.serveUntilVersion(cfg)

	s.Contains(logs, "SLACK_APP_TOKEN")
	s.Contains(logs, "SLACK_OWNER_USER_ID")
	s.NotContains(logs, secretToken)
}

func (s *ServeSuite) serveWithAllSlackKeys(cfg config.Serve) error {
	cfg.SlackBotToken = "xoxb-qa"
	cfg.SlackAppToken = "xapp-qa"
	cfg.SlackChannelID = tests.ChannelID
	cfg.SlackOwnerID = tests.OwnerID
	ctx, cancel := context.WithTimeout(context.Background(), serveWait)
	defer cancel()
	return app.Serve(ctx, cfg, serveVersion)
}

func (s *ServeSuite) TestServeRefusesAnUnknownTimeZone() {
	cfg := s.settings()
	cfg.TimeZone = "Mars/Olympus_Mons"

	err := s.serveWithAllSlackKeys(cfg)

	s.ErrorContains(err, "JOBSEEKER_TIME_ZONE")
}

func (s *ServeSuite) TestServeRefusesABadDigestTime() {
	cfg := s.settings()
	cfg.DigestTime = "25:00"

	err := s.serveWithAllSlackKeys(cfg)

	s.ErrorContains(err, "JOBSEEKER_DIGEST_TIME")
}
