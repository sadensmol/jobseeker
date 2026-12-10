package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	loginMessage = "/upwork connect"
	cookieSecret = "qa-secret-session-value-7f3a"
)

func runCaptured(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	require.NoError(t, err)
	errR, errW, err := os.Pipe()
	require.NoError(t, err)
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	outCh := make(chan string, 1)
	errCh := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(outR)
		outCh <- string(data)
	}()
	go func() {
		data, _ := io.ReadAll(errR)
		errCh <- string(data)
	}()

	code := run(args)

	os.Stdout, os.Stderr = oldOut, oldErr
	require.NoError(t, outW.Close())
	require.NoError(t, errW.Close())
	return code, <-outCh, <-errCh
}

func setUpworkEnv(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("JOBSEEKER_UPWORK_LOGIN_FILE", filepath.Join(dir, "secrets", "upwork-session.json"))
	t.Setenv("JOBSEEKER_UPWORK_CACHE_FILE", filepath.Join(dir, "data", "upwork-session.json"))
	t.Setenv("JOBSEEKER_UPWORK_QUERIES", "golang")
	t.Setenv("JOBSEEKER_CHROME", filepath.Join(dir, "no-such-chrome"))
	t.Setenv("SLACK_BOT_TOKEN", "")
	t.Setenv("SLACK_CHANNEL_ID", "")
}

func TestRunUpworkLoginWithoutFilePrintsUsage(t *testing.T) {
	code, _, stderr := runCaptured(t, "upwork", "login")

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "upwork login <file>")
}

func TestRunUpworkLoginWithExtraArgumentsPrintsUsage(t *testing.T) {
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	code, _, stderr := runCaptured(t, "upwork", "login", out, "extra")

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "upwork login <file>")
	_, err := os.Stat(out)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestRunUpworkSearchWithExtraArgumentsPrintsUsage(t *testing.T) {
	setUpworkEnv(t, t.TempDir())

	code, _, stderr := runCaptured(t, "upwork", "search", "golang")

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "upwork search")
}

func TestRunUpworkWithUnknownCommandPrintsUsage(t *testing.T) {
	code, _, stderr := runCaptured(t, "upwork", "logout")

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "upwork login <file> | upwork import <file> | upwork search")
}

func TestRunUpworkSearchWithoutLoginAsksForLogin(t *testing.T) {
	setUpworkEnv(t, t.TempDir())

	code, stdout, stderr := runCaptured(t, "upwork", "search")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, loginMessage)
	assert.Empty(t, stdout)
}

func TestRunUpworkSearchWithBrokenLoginHidesCookieValue(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "secrets"), 0o700))
	content := fmt.Sprintf(`{"saved_at":"2026-12-01T10:00:00Z","cookies":[{"name":"master_access_token","value":%q,"domain":".upwork.com"`, cookieSecret)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "secrets", "upwork-session.json"), []byte(content), 0o600))

	code, stdout, stderr := runCaptured(t, "upwork", "search")

	assert.Equal(t, 1, code)
	assert.NotContains(t, stdout, cookieSecret)
	assert.NotContains(t, stderr, cookieSecret)
}
