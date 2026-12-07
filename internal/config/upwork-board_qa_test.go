package config_test

import (
	"bufio"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/config"
)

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
