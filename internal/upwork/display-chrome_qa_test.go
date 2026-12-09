package upwork_test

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

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	displayStopWait = 5 * time.Second
	displayPoll     = 20 * time.Millisecond
)

func fakeDisplay(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"chrome", "Xvfb", "xauth"} {
		script, err := os.ReadFile(filepath.Join("testdata", "qa-display", name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), script, 0o755))
	}
	t.Setenv("PATH", strings.Join([]string{dir, os.Getenv("PATH")}, string(os.PathListSeparator)))
	return dir, filepath.Join(dir, "chrome")
}

func readFake(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err, "the fake program did not write %s", name)
	return strings.TrimSpace(string(raw))
}

func envValue(env, key string) string {
	for _, line := range strings.Split(env, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func flagValue(fields []string, flag string) string {
	for i, f := range fields {
		if f == flag && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

func TestRemoteChromeStartsAWindowedChromeOnAPrivateScreen(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	defer stop()

	navErr := tab.Navigate(ctx, "about:blank")

	require.Error(t, navErr, "the fake Chrome cannot serve a page")
	for _, arg := range strings.Split(readFake(t, dir, "chrome-args"), "\n") {
		assert.False(t, strings.HasPrefix(arg, "--headless"), "Chrome got %s", arg)
		assert.False(t, strings.HasPrefix(arg, "--enable-automation"), "Chrome got %s", arg)
	}
	xvfb := strings.Fields(readFake(t, dir, "xvfb-args"))
	require.NotEmpty(t, xvfb)
	display := xvfb[0]
	assert.True(t, strings.HasPrefix(display, ":"), "Xvfb display %q", display)
	assert.Contains(t, strings.Join(xvfb, " "), "-nolisten tcp")
	assert.Contains(t, strings.Join(xvfb, " "), "-nolisten local")
	authFile := flagValue(xvfb, "-auth")
	require.NotEmpty(t, authFile, "Xvfb runs without an auth file")
	chromeEnv := readFake(t, dir, "chrome-env")
	assert.Equal(t, display, envValue(chromeEnv, "DISPLAY"))
	assert.Equal(t, authFile, envValue(chromeEnv, "XAUTHORITY"))
	info, err := os.Stat(authFile)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Positive(t, info.Size())
}

func TestRemoteChromeStopStopsTheScreenAndRemovesItsAuthFile(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	require.Error(t, tab.Navigate(ctx, "about:blank"))
	pid, err := strconv.Atoi(readFake(t, dir, "xvfb-pid"))
	require.NoError(t, err)
	authFile := flagValue(strings.Fields(readFake(t, dir, "xvfb-args")), "-auth")
	require.NotEmpty(t, authFile)
	require.NoError(t, syscall.Kill(pid, 0), "the screen stopped before the login ended")

	stop()

	assert.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }, displayStopWait, displayPoll)
	assert.Eventually(t, func() bool {
		_, err := os.Stat(authFile)
		return errors.Is(err, os.ErrNotExist)
	}, displayStopWait, displayPoll)
}

func TestRemoteChromeWithoutAScreenNeverStartsChrome(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	require.NoError(t, os.Remove(filepath.Join(dir, "Xvfb")))
	t.Setenv("PATH", dir)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	defer stop()

	_, screenErr := tab.Screencast(ctx, upwork.ScreenSize{Width: 390, Height: 844})

	require.Error(t, screenErr)
	assert.Contains(t, screenErr.Error(), "cannot set the browser screen to 390x844")
	_, err := os.Stat(filepath.Join(dir, "chrome-args"))
	assert.ErrorIs(t, err, os.ErrNotExist, "Chrome started without a screen")
}
