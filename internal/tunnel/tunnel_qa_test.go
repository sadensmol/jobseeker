package tunnel_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/tunnel"
)

const (
	loginOrigin   = "http://127.0.0.1:8081"
	tunnelAddress = "https://qa-fresh-tunnel-name.trycloudflare.com"
	secretEnvKey  = "SLACK_BOT_TOKEN"
	secretValue   = "xoxb-qa-tunnel-canary-6e1f"
	openWait      = 5 * time.Second
	shortWait     = 500 * time.Millisecond
	stopWait      = 5 * time.Second
	stopPoll      = 20 * time.Millisecond
)

func fakeCloudflared(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	script, err := os.ReadFile(filepath.Join("testdata", "qa", "cloudflared"))
	require.NoError(t, err)
	bin := filepath.Join(dir, "cloudflared")
	require.NoError(t, os.WriteFile(bin, script, 0o755))
	if mode != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "mode"), []byte(mode), 0o600))
	}
	return bin
}

func recorded(t *testing.T, bin, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(bin), name))
	require.NoError(t, err, "the fake cloudflared did not write %s", name)
	return strings.TrimSpace(string(raw))
}

func processGone(t *testing.T, bin string) func() bool {
	t.Helper()
	pid, err := strconv.Atoi(recorded(t, bin, "pid"))
	require.NoError(t, err)
	return func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
}

func TestOpenRunsTheQuickTunnelAndReturnsItsAddress(t *testing.T) {
	bin := fakeCloudflared(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	address, err := tunnel.Open(ctx, tunnel.OpenData{Bin: bin, Origin: loginOrigin, Wait: openWait})

	require.NoError(t, err)
	assert.Equal(t, tunnelAddress, address)
	assert.Equal(t, "tunnel --no-autoupdate --url http://127.0.0.1:8081", recorded(t, bin, "args"))
}

func TestOpenGivesTheTunnelOnlyHomeAndPath(t *testing.T) {
	t.Setenv(secretEnvKey, secretValue)
	bin := fakeCloudflared(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, err := tunnel.Open(ctx, tunnel.OpenData{Bin: bin, Origin: loginOrigin, Wait: openWait})

	require.NoError(t, err)
	env := recorded(t, bin, "env")
	assert.NotContains(t, env, secretValue)
	keys := map[string]string{}
	for _, line := range strings.Split(env, "\n") {
		key, value, _ := strings.Cut(line, "=")
		keys[key] = value
	}
	assert.Equal(t, "/usr/local/bin:/usr/bin:/bin", keys["PATH"])
	assert.Contains(t, keys, "HOME")
	for key := range keys {
		assert.Contains(t, []string{"HOME", "PATH", "PWD"}, key, "the tunnel got %s from the bot", key)
	}
}

func TestOpenStopsTheTunnelWhenTheContextEnds(t *testing.T) {
	bin := fakeCloudflared(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	_, err := tunnel.Open(ctx, tunnel.OpenData{Bin: bin, Origin: loginOrigin, Wait: openWait})
	require.NoError(t, err)
	gone := processGone(t, bin)
	require.False(t, gone(), "the tunnel stopped before its context ended")

	cancel()

	assert.Eventually(t, gone, stopWait, stopPoll)
}

func TestOpenFailsWhenTheTunnelExitsAndShowsItsOutput(t *testing.T) {
	bin := fakeCloudflared(t, "fail")

	address, err := tunnel.Open(context.Background(), tunnel.OpenData{Bin: bin, Origin: loginOrigin, Wait: openWait})

	require.Error(t, err)
	assert.Empty(t, address)
	assert.Contains(t, err.Error(), "429 Too Many Requests")
}

func TestOpenFailsWithoutAnAddressInTimeAndStopsTheTunnel(t *testing.T) {
	bin := fakeCloudflared(t, "silent")
	started := time.Now()

	address, err := tunnel.Open(context.Background(), tunnel.OpenData{Bin: bin, Origin: loginOrigin, Wait: shortWait})

	require.Error(t, err)
	assert.Empty(t, address)
	assert.Less(t, time.Since(started), openWait)
	assert.Eventually(t, processGone(t, bin), stopWait, stopPoll)
}

func TestOpenFailsWhenTheProgramIsMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-cloudflared")

	address, err := tunnel.Open(context.Background(), tunnel.OpenData{Bin: missing, Origin: loginOrigin, Wait: openWait})

	require.Error(t, err)
	assert.Empty(t, address)
}
