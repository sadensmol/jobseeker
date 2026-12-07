package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	refreshedSecret = "qa-secret-refreshed-value-91c2"
	twoJobsPage     = `<html><body>
<article data-ev-job-uid="11" data-test="JobTile"><a href="/jobs/~0211/" data-test="job-tile-title-link UpCLink">Go job</a></article>
<article data-ev-job-uid="12" data-test="JobTile"><a href="/jobs/~0212/" data-test="job-tile-title-link UpCLink">MCP job</a></article>
<article data-ev-job-uid="11" data-test="JobTile"><a href="/jobs/~0211/" data-test="job-tile-title-link UpCLink">Go job again</a></article>
</body></html>`
	loggedOutPage = `<html><body><a href="/ab/account-security/login">Log in</a></body></html>`
)

type cliBrowser struct {
	mu       sync.Mutex
	page     string
	openErr  error
	setCooks []upwork.Cookie
	opened   []string
}

func (b *cliBrowser) SetCookies(_ context.Context, cookies []upwork.Cookie) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.setCooks = cookies
	return nil
}

func (b *cliBrowser) Open(_ context.Context, url string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opened = append(b.opened, url)
	return b.page, b.openErr
}

func (b *cliBrowser) Cookies(_ context.Context) ([]upwork.Cookie, error) {
	return []upwork.Cookie{
		{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/", Secure: true, HTTPOnly: true},
		{Name: "cf_clearance", Value: "cf1", Domain: ".upwork.com", Path: "/"},
		{Name: "NID", Value: "g1", Domain: ".google.com", Path: "/"},
	}, nil
}

type browserStarts struct {
	browser   *cliBrowser
	execPaths []string
	closed    int
}

func (s *browserStarts) deps() upworkDeps {
	return upworkDeps{
		login: func(context.Context, string, time.Duration) error {
			return errors.New("login must not run in a search")
		},
		newBrowser: func(_ context.Context, execPath string) (upwork.IBrowser, context.CancelFunc) {
			s.execPaths = append(s.execPaths, execPath)
			return s.browser, func() { s.closed++ }
		},
	}
}

func writeLoginFile(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "secrets"), 0o700))
	content := fmt.Sprintf(`{"saved_at":"2026-12-01T10:00:00Z","cookies":[{"name":"master_access_token","value":%q,"domain":".upwork.com","path":"/","secure":true,"http_only":true}]}`, cookieSecret)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "secrets", "upwork-session.json"), []byte(content), 0o600))
}

func runUpworkCaptured(t *testing.T, deps upworkDeps, args ...string) (int, string, string) {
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

	code := runUpwork(args, deps)

	os.Stdout, os.Stderr = oldOut, oldErr
	require.NoError(t, outW.Close())
	require.NoError(t, errW.Close())
	return code, <-outCh, <-errCh
}

func TestRunUpworkLoginPassesFileAndTenMinuteTimeout(t *testing.T) {
	var gotOut string
	var gotTimeout time.Duration
	deps := upworkDeps{login: func(_ context.Context, out string, timeout time.Duration) error {
		gotOut, gotTimeout = out, timeout
		return nil
	}}

	code, _, _ := runUpworkCaptured(t, deps, "login", "/tmp/x/upwork-session.json")

	assert.Equal(t, 0, code)
	assert.Equal(t, "/tmp/x/upwork-session.json", gotOut)
	assert.Equal(t, 10*time.Minute, gotTimeout)
}

func TestRunUpworkLoginFailureExitsOne(t *testing.T) {
	deps := upworkDeps{login: func(context.Context, string, time.Duration) error {
		return errors.New("the Upwork login did not finish in 10m0s")
	}}

	code, _, stderr := runUpworkCaptured(t, deps, "login", "/tmp/x/upwork-session.json")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "did not finish in 10m0s")
}

func TestSearchPrintsEachJobOnceAndKeepsRefreshedCookies(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	starts := &browserStarts{browser: &cliBrowser{page: twoJobsPage}}
	before := time.Now().UTC().Truncate(time.Second)

	code, stdout, stderr := runUpworkCaptured(t, starts.deps(), "search")

	require.Equal(t, 0, code, stderr)
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	require.Len(t, lines, 2)
	var ids []string
	for _, line := range lines {
		var job upwork.Job
		require.NoError(t, json.Unmarshal([]byte(line), &job))
		ids = append(ids, job.ID)
	}
	assert.Equal(t, []string{"11", "12"}, ids)
	assert.Equal(t, []string{filepath.Join(dir, "no-such-chrome")}, starts.execPaths)
	assert.Equal(t, 1, starts.closed)
	require.Len(t, starts.browser.setCooks, 1)
	assert.Equal(t, cookieSecret, starts.browser.setCooks[0].Value)

	cache := filepath.Join(dir, "data", "upwork-session.json")
	info, err := os.Stat(cache)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	saved, err := upwork.LoadSession(filepath.Join(dir, "missing-login.json"), cache)
	require.NoError(t, err)
	assert.Equal(t, []upwork.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/", Secure: true, HTTPOnly: true}}, saved.Cookies)
	assert.False(t, saved.SavedAt.Before(before))

	for _, out := range []string{stdout, stderr} {
		assert.NotContains(t, out, cookieSecret)
		assert.NotContains(t, out, refreshedSecret)
	}
}

func TestSearchUsesNewerCacheOnNextRun(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	starts := &browserStarts{browser: &cliBrowser{page: twoJobsPage}}
	code, _, stderr := runUpworkCaptured(t, starts.deps(), "search")
	require.Equal(t, 0, code, stderr)

	next := &browserStarts{browser: &cliBrowser{page: twoJobsPage}}
	code, _, stderr = runUpworkCaptured(t, next.deps(), "search")

	require.Equal(t, 0, code, stderr)
	require.Len(t, next.browser.setCooks, 1)
	assert.Equal(t, refreshedSecret, next.browser.setCooks[0].Value)
}

func TestSearchOnLoggedOutPageAsksForLogin(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	starts := &browserStarts{browser: &cliBrowser{page: loggedOutPage}}

	code, stdout, stderr := runUpworkCaptured(t, starts.deps(), "search")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, loginMessage)
	assert.Empty(t, stdout)
	_, err := os.Stat(filepath.Join(dir, "data", "upwork-session.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestSearchBrowserErrorExitsOneWithoutCookieValues(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	starts := &browserStarts{browser: &cliBrowser{openErr: errors.New("chrome failed to start: No usable sandbox")}}

	code, stdout, stderr := runUpworkCaptured(t, starts.deps(), "search")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "No usable sandbox")
	assert.NotContains(t, stderr, loginMessage)
	assert.NotContains(t, stderr, cookieSecret)
	assert.Empty(t, stdout)
	_, err := os.Stat(filepath.Join(dir, "data", "upwork-session.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestSearchCacheSaveFailureKeepsExitZero(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "data", "upwork-session.json", "keep"), 0o700))
	starts := &browserStarts{browser: &cliBrowser{page: twoJobsPage}}

	code, stdout, stderr := runUpworkCaptured(t, starts.deps(), "search")

	assert.Equal(t, 0, code)
	assert.Len(t, strings.Split(strings.TrimSpace(stdout), "\n"), 2)
	assert.Contains(t, stderr, `"level":"warn"`)
	assert.NotContains(t, stderr, refreshedSecret)
}

func TestSearchWithoutQueriesExitsOneBeforeBrowser(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	t.Setenv("JOBSEEKER_UPWORK_QUERIES", "")
	starts := &browserStarts{browser: &cliBrowser{page: twoJobsPage}}

	code, _, stderr := runUpworkCaptured(t, starts.deps(), "search")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "JOBSEEKER_UPWORK_QUERIES")
	assert.Empty(t, starts.execPaths)
}

func TestRunWithoutArgumentsPrintsUsage(t *testing.T) {
	code, _, stderr := runCaptured(t)

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "upwork search")
}
