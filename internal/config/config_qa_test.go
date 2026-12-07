package config_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/config"
)

var settingKeys = []string{
	"JOBSEEKER_HTTP_ADDR",
	"SLACK_BOT_TOKEN",
	"SLACK_APP_TOKEN",
	"SLACK_CHANNEL_ID",
	"SLACK_OWNER_USER_ID",
	"CLAUDE_CODE_OAUTH_TOKEN",
	"JOBSEEKER_DATA_DIR",
	"JOBSEEKER_DIGEST_TIME",
	"JOBSEEKER_TIME_ZONE",
	"JOBSEEKER_DIGEST_SIZE",
	"JOBSEEKER_BACKENDS",
	"JOBSEEKER_JOB_TIMEOUT",
	"JOBSEEKER_AGENT_DIR",
	"JOBSEEKER_AGENT_USER",
	"JOBSEEKER_JOBS_DIR",
	"JOBSEEKER_CLAUDE_BIN",
	"JOBSEEKER_CODEX_BIN",
	"JOBSEEKER_LOCAL_MODEL",
	"JOBSEEKER_OLLAMA_URL",
	"JOBSEEKER_LOG_LEVEL",
	"JOBSEEKER_HOURLY_ONLY",
	"JOBSEEKER_MIN_HOURLY_RATE",
}

// clearSettings unsets every setting for the test; t.Setenv restores them after it.
func clearSettings(t *testing.T) {
	t.Helper()

	for _, key := range settingKeys {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
}

func TestLoadDefaultsToElevenInTbilisi(t *testing.T) {
	clearSettings(t)

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "11:00", cfg.DigestTime)
	assert.Equal(t, "Asia/Tbilisi", cfg.TimeZone)
}

func TestLoadReadsDigestTimeAndZone(t *testing.T) {
	clearSettings(t)
	t.Setenv("JOBSEEKER_DIGEST_TIME", "09:30")
	t.Setenv("JOBSEEKER_TIME_ZONE", "Europe/Berlin")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "09:30", cfg.DigestTime)
	assert.Equal(t, "Europe/Berlin", cfg.TimeZone)
}

func TestLoadDefaultsDigestSizeToFive(t *testing.T) {
	clearSettings(t)

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, 5, cfg.DigestSize)
}

func TestLoadRefusesABadDigestSize(t *testing.T) {
	for _, value := range []string{"0", "-2", "five"} {
		t.Run(value, func(t *testing.T) {
			clearSettings(t)
			t.Setenv("JOBSEEKER_DIGEST_SIZE", value)

			_, err := config.Load()

			assert.Error(t, err)
		})
	}
}

func TestLoadReadsRateSettings(t *testing.T) {
	clearSettings(t)
	t.Setenv("JOBSEEKER_HOURLY_ONLY", "true")
	t.Setenv("JOBSEEKER_MIN_HOURLY_RATE", "45.5")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.True(t, cfg.HourlyOnly)
	assert.InDelta(t, 45.5, cfg.MinHourlyRate, 0.0001)
}

func TestLoadRefusesABadRateSetting(t *testing.T) {
	cases := map[string]struct {
		key, value string
	}{
		"negative minimum rate":     {key: "JOBSEEKER_MIN_HOURLY_RATE", value: "-1"},
		"minimum rate not a number": {key: "JOBSEEKER_MIN_HOURLY_RATE", value: "fifty"},
		"hourly only not a bool":    {key: "JOBSEEKER_HOURLY_ONLY", value: "sometimes"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			clearSettings(t)
			t.Setenv(tc.key, tc.value)

			_, err := config.Load()

			assert.Error(t, err)
		})
	}
}

func TestLoadReadsSlackKeys(t *testing.T) {
	clearSettings(t)
	t.Setenv("SLACK_BOT_TOKEN", "xoxb-qa")
	t.Setenv("SLACK_APP_TOKEN", "xapp-qa")
	t.Setenv("SLACK_CHANNEL_ID", "CJOBS")
	t.Setenv("SLACK_OWNER_USER_ID", "UOWNER")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "claude-qa")

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "xoxb-qa", cfg.SlackBotToken)
	assert.Equal(t, "xapp-qa", cfg.SlackAppToken)
	assert.Equal(t, "CJOBS", cfg.SlackChannelID)
	assert.Equal(t, "UOWNER", cfg.SlackOwnerID)
	assert.Equal(t, "claude-qa", cfg.ClaudeToken)
}

func TestLoadDefaultsAgentSettings(t *testing.T) {
	clearSettings(t)

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "claude,codex", cfg.Backends)
	assert.Equal(t, 15*time.Minute, cfg.JobTimeout)
	assert.Equal(t, "claude", cfg.ClaudeBin)
	assert.Equal(t, "codex", cfg.CodexBin)
	assert.Equal(t, "/app/agent", cfg.AgentDir)
}

func TestLoadRefusesABadJobTimeout(t *testing.T) {
	for _, value := range []string{"0s", "-1m", "soon"} {
		t.Run(value, func(t *testing.T) {
			clearSettings(t)
			t.Setenv("JOBSEEKER_JOB_TIMEOUT", value)

			_, err := config.Load()

			assert.Error(t, err)
		})
	}
}

func TestLoadRefusesABackendListWithNoBackend(t *testing.T) {
	for _, value := range []string{" ", ",", " , , "} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			clearSettings(t)
			t.Setenv("JOBSEEKER_BACKENDS", value)

			_, err := config.Load()

			assert.ErrorContains(t, err, "JOBSEEKER_BACKENDS")
		})
	}
}
