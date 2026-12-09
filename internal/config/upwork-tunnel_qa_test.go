package config_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/config"
)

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

func TestReadmeDescribesTheTunnelAndNoTailscale(t *testing.T) {
	readme := readRepoFile(t, "../../README.md")

	assert.NotContains(t, strings.ToLower(readme), "tailscale")
	assert.Contains(t, readme, envCloudflared)
	assert.Contains(t, readme, envLoginChrome)
	assert.Contains(t, readme, "trycloudflare.com")
	assert.Contains(t, strings.ToLower(readme), "xvfb")
}
