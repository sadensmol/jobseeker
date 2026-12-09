package config_test

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/config"
)

const (
	envLoginAddr      = "JOBSEEKER_UPWORK_LOGIN_ADDR"
	envLoginURL       = "JOBSEEKER_UPWORK_LOGIN_URL"
	envSlackBotToken  = "SLACK_BOT_TOKEN"
	envSlackChannelID = "SLACK_CHANNEL_ID"
	boardLoginURL     = "https://board.tail1234.ts.net"
	boardHostPart     = "tail1234"
)

var (
	loginPortMapping   = regexp.MustCompile(`([0-9.]+:)?[0-9]+:8081\b`)
	versionPortMapping = regexp.MustCompile(`(^|[^0-9.:])18110:8080\b`)
	upworkSlashCommand = regexp.MustCompile(`(?m)^\s*-\s*command:\s*"?/upwork"?\s*$`)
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

func TestLocalLoginTargetAndScriptAreGone(t *testing.T) {
	makefile := readRepoFile(t, "../../Makefile")

	assert.NotContains(t, makefile, "upwork-login")
	_, err := os.Stat("../../deploy/upwork-login.sh")
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestSlackManifestsDeclareUpwork(t *testing.T) {
	for _, path := range []string{"../../deploy/slack-manifest.yaml", "../../deploy/slack-manifest-dev.yaml"} {
		t.Run(path, func(t *testing.T) {
			manifest := readRepoFile(t, path)

			assert.Regexp(t, upworkSlashCommand, manifest)
			assert.Contains(t, manifest, "command: /sites")
		})
	}
}
