package config

import (
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// Serve holds the settings of `jobseeker serve`, read from the environment.
type Serve struct {
	HTTPAddr       string `env:"JOBSEEKER_HTTP_ADDR" envDefault:":8080"`
	DataDir        string
	SlackBotToken  string
	SlackAppToken  string
	SlackChannelID string
	SlackOwnerID   string
	ClaudeToken    string
	DigestTime     string
	TimeZone       string
	DigestSize     int
	Backends       string
	JobTimeout     time.Duration
	AgentDir       string
	AgentUser      string
	JobsDir        string
	ClaudeBin      string
	CodexBin       string
	LocalModel     string
	OllamaURL      string
	LogLevel       string
	HourlyOnly     bool
	MinHourlyRate  float64
}

func Load() (Serve, error) {
	cfg, err := env.ParseAs[Serve]()
	if err != nil {
		return Serve{}, fmt.Errorf("cannot read the settings: %w", err)
	}
	return cfg, nil
}
