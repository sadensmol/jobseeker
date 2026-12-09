package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// SlackKeys are the env names of the Slack app settings; the bot runs only with all of them.
var SlackKeys = []string{"SLACK_BOT_TOKEN", "SLACK_APP_TOKEN", "SLACK_CHANNEL_ID", "SLACK_OWNER_USER_ID"}

// Serve holds the settings of `jobseeker serve`, read from the environment.
type Serve struct {
	HTTPAddr        string        `env:"JOBSEEKER_HTTP_ADDR" envDefault:":8080"`
	DataDir         string        `env:"JOBSEEKER_DATA_DIR" envDefault:"/data"`
	SlackBotToken   string        `env:"SLACK_BOT_TOKEN"`
	SlackAppToken   string        `env:"SLACK_APP_TOKEN"`
	SlackChannelID  string        `env:"SLACK_CHANNEL_ID"`
	SlackOwnerID    string        `env:"SLACK_OWNER_USER_ID"`
	ClaudeToken     string        `env:"CLAUDE_CODE_OAUTH_TOKEN"`
	DigestTime      string        `env:"JOBSEEKER_DIGEST_TIME" envDefault:"11:00"`
	TimeZone        string        `env:"JOBSEEKER_TIME_ZONE" envDefault:"Asia/Tbilisi"`
	DigestSize      int           `env:"JOBSEEKER_DIGEST_SIZE" envDefault:"5"`
	Backends        string        `env:"JOBSEEKER_BACKENDS" envDefault:"claude,codex"`
	JobTimeout      time.Duration `env:"JOBSEEKER_JOB_TIMEOUT" envDefault:"15m"`
	AgentDir        string        `env:"JOBSEEKER_AGENT_DIR" envDefault:"/app/agent"`
	AgentUser       string        `env:"JOBSEEKER_AGENT_USER"`
	JobsDir         string        `env:"JOBSEEKER_JOBS_DIR"` // empty: the jobs folder in JOBSEEKER_DATA_DIR
	ClaudeBin       string        `env:"JOBSEEKER_CLAUDE_BIN" envDefault:"claude"`
	CodexBin        string        `env:"JOBSEEKER_CODEX_BIN" envDefault:"codex"`
	LocalModel      string        `env:"JOBSEEKER_LOCAL_MODEL"`
	OllamaURL       string        `env:"JOBSEEKER_OLLAMA_URL"`
	LogLevel        string        `env:"JOBSEEKER_LOG_LEVEL" envDefault:"info"`
	HourlyOnly      bool          `env:"JOBSEEKER_HOURLY_ONLY" envDefault:"false"`
	MinHourlyRate   float64       `env:"JOBSEEKER_MIN_HOURLY_RATE" envDefault:"0"`
	UpworkLoginAddr string        `env:"JOBSEEKER_UPWORK_LOGIN_ADDR" envDefault:":8081"`
	UpworkLoginURL  string        `env:"JOBSEEKER_UPWORK_LOGIN_URL"` // empty: the Upwork login page is off
	UpworkLoginFile string        `env:"JOBSEEKER_UPWORK_LOGIN_FILE" envDefault:"/secrets/upwork-session.json"`
	Chrome          string        `env:"JOBSEEKER_CHROME" envDefault:"/headless-shell/headless-shell"`
	LoginChrome     string        `env:"JOBSEEKER_LOGIN_CHROME" envDefault:"/usr/bin/google-chrome-stable"`
	Cloudflared     string        `env:"JOBSEEKER_CLOUDFLARED"` // empty: no tunnel to the Upwork login page
}

func Load() (Serve, error) {
	cfg, err := env.ParseAs[Serve]()
	if err != nil {
		return Serve{}, fmt.Errorf("cannot read the settings: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return Serve{}, fmt.Errorf("cannot use the settings: %w", err)
	}
	return cfg, nil
}

// validate checks what env parsing cannot. Serve checks the time zone and the digest time when the bot starts.
func (s Serve) validate() error {
	switch {
	case s.DigestSize <= 0:
		return fmt.Errorf("JOBSEEKER_DIGEST_SIZE must be above zero, got %d", s.DigestSize)
	case s.JobTimeout <= 0:
		return fmt.Errorf("JOBSEEKER_JOB_TIMEOUT must be above zero, got %s", s.JobTimeout)
	case s.MinHourlyRate < 0:
		return fmt.Errorf("JOBSEEKER_MIN_HOURLY_RATE must not be negative, got %v", s.MinHourlyRate)
	case strings.Trim(s.Backends, ", ") == "":
		return fmt.Errorf("JOBSEEKER_BACKENDS must name at least one backend, got %q", s.Backends)
	case strings.TrimSpace(s.ClaudeBin) == "":
		return errors.New("JOBSEEKER_CLAUDE_BIN must not be empty")
	case strings.TrimSpace(s.CodexBin) == "":
		return errors.New("JOBSEEKER_CODEX_BIN must not be empty")
	case s.UpworkLoginURL != "" && !isOriginURL(s.UpworkLoginURL):
		// the value is not printed: it names the board in the owner's tailnet
		return errors.New("JOBSEEKER_UPWORK_LOGIN_URL must be an https URL without a path, query or fragment")
	}
	return nil
}

// isOriginURL reports whether raw is https://<host> with at most a trailing slash.
func isOriginURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Host != "" && u.User == nil && (u.Path == "" || u.Path == "/") &&
		u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && !strings.Contains(raw, "#")
}

// MissingSlackKeys names the Slack settings that are empty; it never shows a value.
func (s Serve) MissingSlackKeys() []string {
	values := []string{s.SlackBotToken, s.SlackAppToken, s.SlackChannelID, s.SlackOwnerID}
	var missing []string
	for i, value := range values {
		if strings.TrimSpace(value) == "" {
			missing = append(missing, SlackKeys[i])
		}
	}
	return missing
}

// Upwork holds the settings of `jobseeker upwork search`, read from the environment.
type Upwork struct {
	LoginFile string   `env:"JOBSEEKER_UPWORK_LOGIN_FILE" envDefault:"/secrets/upwork-session.json"`
	CacheFile string   `env:"JOBSEEKER_UPWORK_CACHE_FILE" envDefault:"/data/upwork-session.json"`
	Queries   []string `env:"JOBSEEKER_UPWORK_QUERIES,notEmpty" envSeparator:","`
	Chrome    string   `env:"JOBSEEKER_CHROME" envDefault:"/headless-shell/headless-shell"`
	// The Slack keys are optional: without them the search posts no notice.
	SlackBotToken  string `env:"SLACK_BOT_TOKEN"`
	SlackChannelID string `env:"SLACK_CHANNEL_ID"`
}

func LoadUpwork() (Upwork, error) {
	cfg, err := env.ParseAs[Upwork]()
	if err != nil {
		return Upwork{}, fmt.Errorf("cannot read the Upwork settings: %w", err)
	}
	return cfg, nil
}
