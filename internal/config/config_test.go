package config_test

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/config"
)

const (
	envLoginFile = "JOBSEEKER_UPWORK_LOGIN_FILE"
	envCacheFile = "JOBSEEKER_UPWORK_CACHE_FILE"
	envQueries   = "JOBSEEKER_UPWORK_QUERIES"
	envChrome    = "JOBSEEKER_CHROME"
)

func unsetEnv(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
}

func TestLoadUpworkReadsQueriesWithDefaults(t *testing.T) {
	unsetEnv(t, envLoginFile, envCacheFile, envChrome)
	t.Setenv(envQueries, "golang,AI agent,MCP server")

	got, err := config.LoadUpwork()

	require.NoError(t, err)
	assert.Equal(t, config.Upwork{
		LoginFile: "/secrets/upwork-session.json",
		CacheFile: "/data/upwork-session.json",
		Queries:   []string{"golang", "AI agent", "MCP server"},
		Chrome:    "/headless-shell/headless-shell",
	}, got)
}

func TestLoadUpworkReadsEverySetting(t *testing.T) {
	t.Setenv(envLoginFile, "/tmp/login.json")
	t.Setenv(envCacheFile, "/tmp/cache.json")
	t.Setenv(envQueries, "golang")
	t.Setenv(envChrome, "/usr/bin/chromium")

	got, err := config.LoadUpwork()

	require.NoError(t, err)
	assert.Equal(t, config.Upwork{
		LoginFile: "/tmp/login.json",
		CacheFile: "/tmp/cache.json",
		Queries:   []string{"golang"},
		Chrome:    "/usr/bin/chromium",
	}, got)
}

func TestLoadUpworkFailsWithoutQueries(t *testing.T) {
	unsetEnv(t, envQueries)

	_, err := config.LoadUpwork()

	require.Error(t, err)
	assert.Contains(t, err.Error(), envQueries)
}

func TestLoadUpworkFailsWithEmptyQueries(t *testing.T) {
	t.Setenv(envQueries, "")

	_, err := config.LoadUpwork()

	require.Error(t, err)
	assert.Contains(t, err.Error(), envQueries)
}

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

var (
	loginPortMapping   = regexp.MustCompile(`([0-9.]+:)?[0-9]+:8081\b`)
	versionPortMapping = regexp.MustCompile(`(^|[^0-9.:])18110:8080\b`)
)

const (
	envLoginAddr      = "JOBSEEKER_UPWORK_LOGIN_ADDR"
	envLoginURL       = "JOBSEEKER_UPWORK_LOGIN_URL"
	envSlackBotToken  = "SLACK_BOT_TOKEN"
	envSlackChannelID = "SLACK_CHANNEL_ID"
	boardLoginURL     = "https://board.tail1234.ts.net"
	boardHostPart     = "tail1234"
)

func clearLoginPageSettings(t *testing.T) {
	t.Helper()
	clearSettings(t)
	unsetEnv(t, envLoginAddr, envLoginURL, envLoginFile, envChrome)
}

func readRepoFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
}

func TestLoadDefaultsUpworkLoginPageSettings(t *testing.T) {
	clearLoginPageSettings(t)

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, ":8081", cfg.UpworkLoginAddr)
	assert.Empty(t, cfg.UpworkLoginURL)
	assert.Equal(t, "/secrets/upwork-session.json", cfg.UpworkLoginFile)
	assert.Equal(t, "/headless-shell/headless-shell", cfg.Chrome)
	assert.Equal(t, ":8080", cfg.HTTPAddr)
}

func TestLoadReadsAnHTTPSLoginURL(t *testing.T) {
	for _, value := range []string{boardLoginURL, fmt.Sprintf("%s/", boardLoginURL)} {
		t.Run(value, func(t *testing.T) {
			clearLoginPageSettings(t)
			t.Setenv(envLoginURL, value)

			cfg, err := config.Load()

			require.NoError(t, err)
			assert.Equal(t, boardLoginURL, strings.TrimSuffix(cfg.UpworkLoginURL, "/"))
		})
	}
}

func TestLoadRefusesALoginURLThatIsNotHTTPSWithoutPrintingIt(t *testing.T) {
	for _, value := range []string{
		"http://board.tail1234.ts.net",
		"ftp://board.tail1234.ts.net",
		"board.tail1234.ts.net",
		"https://board.tail1234.ts.net/upwork",
		"https://board.tail1234.ts.net?token=tail1234",
		"https://board.tail1234.ts.net#tail1234",
		"https://",
	} {
		t.Run(value, func(t *testing.T) {
			clearLoginPageSettings(t)
			t.Setenv(envLoginURL, value)

			_, err := config.Load()

			require.Error(t, err)
			assert.Contains(t, err.Error(), envLoginURL)
			assert.NotContains(t, err.Error(), boardHostPart)
		})
	}
}

func TestBoardSettingsSaveTheLoginWhereTheSearchReadsIt(t *testing.T) {
	clearLoginPageSettings(t)
	unsetEnv(t, envCacheFile, envQueries)
	f, err := os.Open("../../deploy/settings.env")
	require.NoError(t, err)
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(s.Text()), "=")
		if ok && strings.HasPrefix(key, "JOBSEEKER_") {
			t.Setenv(key, value)
		}
	}
	require.NoError(t, s.Err())

	serve, err := config.Load()
	require.NoError(t, err)
	search, err := config.LoadUpwork()
	require.NoError(t, err)

	assert.Equal(t, "/data/upwork-login.json", serve.UpworkLoginFile)
	assert.Equal(t, search.LoginFile, serve.UpworkLoginFile)
	assert.Equal(t, search.Chrome, serve.Chrome)
}

func TestLoadUpworkReadsSlackKeys(t *testing.T) {
	t.Setenv(envQueries, "golang")
	t.Setenv(envSlackBotToken, "xoxb-qa-upwork")
	t.Setenv(envSlackChannelID, "CJOBS")

	got, err := config.LoadUpwork()

	require.NoError(t, err)
	assert.Equal(t, "xoxb-qa-upwork", got.SlackBotToken)
	assert.Equal(t, "CJOBS", got.SlackChannelID)
}

func TestComposePublishesTheLoginPortOnLoopbackOnly(t *testing.T) {
	compose := readRepoFile(t, "../../deploy/compose.yaml")

	mappings := loginPortMapping.FindAllString(compose, -1)

	require.NotEmpty(t, mappings, "no port mapping to the login page port 8081")
	for _, m := range mappings {
		assert.True(t, strings.HasPrefix(m, "127.0.0.1:"), "login port mapping %q is not on loopback", m)
	}
	assert.Regexp(t, versionPortMapping, compose)
}

func TestLoadRefusesAnUnreadableLoginURLWithoutPrintingIt(t *testing.T) {
	clearLoginPageSettings(t)
	t.Setenv(envLoginURL, "https://tail1234%zz")

	_, err := config.Load()

	require.Error(t, err)
	assert.Contains(t, err.Error(), envLoginURL)
	assert.NotContains(t, err.Error(), boardHostPart)
}

func TestBoardSettingsKeepUpworkLoginInDataApartFromCache(t *testing.T) {
	unsetEnv(t, envLoginFile, envCacheFile, envQueries, envChrome)
	f, err := os.Open("../../deploy/settings.env")
	require.NoError(t, err)
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(s.Text()), "=")
		if ok && strings.HasPrefix(key, "JOBSEEKER_") {
			t.Setenv(key, value)
		}
	}
	require.NoError(t, s.Err())

	got, err := config.LoadUpwork()

	require.NoError(t, err)
	assert.Equal(t, "/data/upwork-login.json", got.LoginFile)
	assert.NotEqual(t, got.LoginFile, got.CacheFile)
	assert.True(t, strings.HasPrefix(got.CacheFile, "/data/"), got.CacheFile)
	assert.Equal(t, []string{"golang", "AI agent", "MCP server"}, got.Queries)
}

const (
	envLoginChrome   = "JOBSEEKER_LOGIN_CHROME"
	envCloudflared   = "JOBSEEKER_CLOUDFLARED"
	googleChrome     = "/usr/bin/google-chrome-stable"
	imageCloudflared = "/usr/local/bin/cloudflared"
)

var (
	pinnedCloudflared = regexp.MustCompile(`(?m)^ARG CLOUDFLARED_VERSION=\S+`)
	tunnelUser        = regexp.MustCompile(`useradd[^\n]*\btunnel\b`)
	xvfbPackage       = regexp.MustCompile(`(?i)\bxvfb\b`)
	searchChromeEnv   = regexp.MustCompile(`JOBSEEKER_CHROME=\S*google-chrome`)
)

func clearTunnelSettings(t *testing.T) {
	t.Helper()
	clearLoginPageSettings(t)
	unsetEnv(t, envLoginChrome, envCloudflared)
}

func TestLoadDefaultsLoginChromeAndNoTunnel(t *testing.T) {
	clearTunnelSettings(t)

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, googleChrome, cfg.LoginChrome)
	assert.Empty(t, cfg.Cloudflared)
	assert.Equal(t, "/headless-shell/headless-shell", cfg.Chrome)
}

func TestLoadReadsLoginChromeAndCloudflared(t *testing.T) {
	clearTunnelSettings(t)
	t.Setenv(envLoginChrome, "/opt/chrome/chrome")
	t.Setenv(envCloudflared, imageCloudflared)

	cfg, err := config.Load()

	require.NoError(t, err)
	assert.Equal(t, "/opt/chrome/chrome", cfg.LoginChrome)
	assert.Equal(t, imageCloudflared, cfg.Cloudflared)
}

func TestImageHoldsChromeXvfbAndAPinnedCloudflared(t *testing.T) {
	dockerfile := readRepoFile(t, "../../Dockerfile")

	assert.Contains(t, dockerfile, "google-chrome-stable")
	assert.Contains(t, dockerfile, "arm64")
	assert.Regexp(t, xvfbPackage, dockerfile)
	assert.Regexp(t, pinnedCloudflared, dockerfile)
	assert.Contains(t, dockerfile, "sha256sum")
	assert.Regexp(t, tunnelUser, dockerfile)
	assert.Contains(t, dockerfile, "JOBSEEKER_LOGIN_CHROME=/usr/bin/google-chrome-stable")
	assert.Contains(t, dockerfile, "JOBSEEKER_CLOUDFLARED=/usr/local/bin/cloudflared")
	assert.Contains(t, dockerfile, "headless-shell")
	assert.NotRegexp(t, searchChromeEnv, dockerfile)
}
