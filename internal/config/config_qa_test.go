package config_test

import (
	"os"
	"testing"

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
