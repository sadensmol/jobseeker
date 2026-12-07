package tests_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/internal/config"
	"github.com/sadensmol/jobseeker/tests"
)

type BotSettingsSuite struct {
	tests.Suite
}

func TestBotSettingsSuite(t *testing.T) {
	suite.Run(t, &BotSettingsSuite{})
}

// fileInTheWay is a regular file, so no folder can be made below it.
func (s *BotSettingsSuite) fileInTheWay() string {
	path := filepath.Join(s.T().TempDir(), "file")
	s.Require().NoError(os.WriteFile(path, []byte("not a folder"), 0o600))
	return path
}

func (s *BotSettingsSuite) TestNewBotRefusesBadSettings() {
	blocked := s.fileInTheWay()
	storeIsAFolder := s.T().TempDir()
	s.Require().NoError(os.Mkdir(filepath.Join(storeIsAFolder, "jobseeker.db"), 0o700))
	cases := map[string]func(d *app.BotData){
		"no time zone":           func(d *app.BotData) { d.Location = nil },
		"digest size zero":       func(d *app.BotData) { d.DigestSize = 0 },
		"job timeout zero":       func(d *app.BotData) { d.JobTimeout = 0 },
		"negative minimum rate":  func(d *app.BotData) { d.MinHourlyRate = -1 },
		"no clock":               func(d *app.BotData) { d.Now = nil },
		"digest time out of day": func(d *app.BotData) { d.DigestTime = "25:00" },
		"digest time not a time": func(d *app.BotData) { d.DigestTime = "noon" },
		"unknown backend":        func(d *app.BotData) { d.Backends = []string{tests.Claude, "gpt"} },
		"data folder under file": func(d *app.BotData) { d.DataDir = filepath.Join(blocked, "data") },
		"store path is a folder": func(d *app.BotData) { d.DataDir = storeIsAFolder },
	}
	for name, change := range cases {
		s.Run(name, func() {
			d := s.BotData()
			change(&d)

			bot, err := app.NewBot(s.Ctx, d)

			s.Error(err)
			s.Nil(bot)
		})
	}
}

func (s *BotSettingsSuite) serveSettings() config.Serve {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	addr := listener.Addr().String()
	s.Require().NoError(listener.Close())
	return config.Serve{
		HTTPAddr:       addr,
		DataDir:        s.T().TempDir(),
		SlackBotToken:  "xoxb-qa",
		SlackAppToken:  "xapp-qa",
		SlackChannelID: tests.ChannelID,
		SlackOwnerID:   tests.OwnerID,
		DigestTime:     tests.DigestTime,
		TimeZone:       tests.TimeZone,
		DigestSize:     tests.DigestSize,
		Backends:       " claude , codex ,",
		JobTimeout:     time.Minute,
		AgentDir:       s.T().TempDir(),
		ClaudeBin:      s.Agents.ClaudeBin,
		CodexBin:       s.Agents.CodexBin,
		LogLevel:       "info",
	}
}

// serveFails runs Serve with all Slack keys and returns its error; a bot that cannot start never reaches Slack.
func (s *BotSettingsSuite) serveFails(cfg config.Serve) error {
	ctx, cancel := context.WithTimeout(s.Ctx, 5*time.Second)
	defer cancel()
	err := app.Serve(ctx, cfg, "qa")
	s.Require().NoError(ctx.Err(), "Serve ran until the time box ended")
	return err
}

func (s *BotSettingsSuite) TestServeWithAllSlackKeysRefusesADataFolderItCannotCreate() {
	cfg := s.serveSettings()
	cfg.DataDir = filepath.Join(s.fileInTheWay(), "data")

	s.Error(s.serveFails(cfg))
}

func (s *BotSettingsSuite) TestServeWithAllSlackKeysRefusesAnUnknownBackend() {
	cfg := s.serveSettings()
	cfg.Backends = "claude,gpt"

	s.ErrorContains(s.serveFails(cfg), "gpt")
}

func (s *BotSettingsSuite) TestServeWithAllSlackKeysRefusesADigestSizeOfZero() {
	cfg := s.serveSettings()
	cfg.DigestSize = 0

	s.Error(s.serveFails(cfg))
}

func (s *BotSettingsSuite) TestServeOnABusyAddressClosesTheBot() {
	cfg := s.serveSettings()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	defer busy.Close()
	cfg.HTTPAddr = busy.Addr().String()

	s.ErrorContains(s.serveFails(cfg), "cannot listen on")

	d := s.BotData()
	d.DataDir = cfg.DataDir
	s.StartBot(d)
}
