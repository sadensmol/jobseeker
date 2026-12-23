package upwork_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	loginPageURL   = "https://www.upwork.com/ab/account-security/login"
	loggedInURL    = "https://www.upwork.com/nx/find-work/best-matches"
	loginTimeoutQA = 10 * time.Second
)

func loggedInTab() *fakeTab {
	return &fakeTab{
		locations: []tabLocation{{err: errors.New("no document during navigation")}, {url: loggedInURL}},
		cookies: []*network.Cookie{
			{Name: "master_access_token", Value: sessionSecret, Domain: ".upwork.com", Path: "/", Expires: expires2027, Secure: true, HTTPOnly: true},
			{Name: "cf_clearance", Value: "cf1", Domain: ".upwork.com", Path: "/", Expires: -1},
		},
	}
}

func TestLoginOnTabSavesUpworkCookiesOnceLoggedIn(t *testing.T) {
	t.Parallel()
	tab := loggedInTab()
	out := filepath.Join(t.TempDir(), "login", "upwork-session.json")
	before := time.Now().UTC()

	require.NoError(t, upwork.LoginOnTab(context.Background(), tab, out, loginTimeoutQA))

	assert.Equal(t, []string{loginPageURL}, tab.navigated)
	info, err := os.Stat(out)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	got, err := upwork.LoadSession(out, filepath.Join(t.TempDir(), "missing-cache.json"))
	require.NoError(t, err)
	assert.Equal(t, []upwork.Cookie{{Name: "master_access_token", Value: sessionSecret, Domain: ".upwork.com", Path: "/", Expires: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Secure: true, HTTPOnly: true}}, got.Cookies)
	assert.False(t, got.SavedAt.Before(before.Truncate(time.Second)))
	assert.False(t, got.SavedAt.After(time.Now().UTC()))
}

func TestLoginOnTabFailsAfterTimeoutWithoutLogin(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{locations: []tabLocation{{url: loginPageURL}}}
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	err := upwork.LoginOnTab(context.Background(), tab, out, 1500*time.Millisecond)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "did not finish in 1.5s")
	_, statErr := os.Stat(out)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestLoginOnTabFailsAfterTimeoutOnHungLoginPage(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{blockNavigate: true}
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	err := upwork.LoginOnTab(context.Background(), tab, out, 200*time.Millisecond)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "did not finish in 200ms")
}

func TestLoginOnTabStopsWhenCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	tab := &fakeTab{locations: []tabLocation{{url: loginPageURL}}}
	out := filepath.Join(t.TempDir(), "upwork-session.json")
	time.AfterFunc(300*time.Millisecond, cancel)

	err := upwork.LoginOnTab(ctx, tab, out, loginTimeoutQA)

	require.ErrorIs(t, err, context.Canceled)
	assert.NotContains(t, err.Error(), "did not finish")
	_, statErr := os.Stat(out)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestLoginOnTabReturnsNavigateError(t *testing.T) {
	t.Parallel()
	navErr := errors.New("net::ERR_INTERNET_DISCONNECTED")
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	err := upwork.LoginOnTab(context.Background(), &fakeTab{navigateErr: navErr}, out, loginTimeoutQA)

	require.ErrorIs(t, err, navErr)
	assert.NotContains(t, err.Error(), "did not finish")
}

func TestLoginOnTabReturnsCookieReadError(t *testing.T) {
	t.Parallel()
	cookiesErr := errors.New("target closed")
	tab := loggedInTab()
	tab.cookiesErr = cookiesErr
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	err := upwork.LoginOnTab(context.Background(), tab, out, loginTimeoutQA)

	require.ErrorIs(t, err, cookiesErr)
	_, statErr := os.Stat(out)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestLoginOnTabSaveErrorHidesCookieValue(t *testing.T) {
	t.Parallel()
	blocker := filepath.Join(t.TempDir(), "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))

	err := upwork.LoginOnTab(context.Background(), loggedInTab(), filepath.Join(blocker, "upwork-session.json"), loginTimeoutQA)

	require.Error(t, err)
	assert.NotContains(t, err.Error(), sessionSecret)
}

const (
	anonymousSearchURL = "https://www.upwork.com/nx/search/jobs/?q=golang"
	appPageNoLoginLink = `<html><body><nav><a href="/nx/find-work/">Find work</a></nav></body></html>`
)

type htmlResult struct {
	page string
	err  error
}

// pagedTab returns its HTML results in order and repeats the last one.
type pagedTab struct {
	*fakeTab
	mu    sync.Mutex
	pages []htmlResult
}

func (p *pagedTab) HTML(_ context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.pages[0]
	if len(p.pages) > 1 {
		p.pages = p.pages[1:]
	}
	return r.page, r.err
}

func TestLoginOnTabDoesNotSaveAppPageWithLoginLink(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]string{
		"relative":   `<html><body><a href="/ab/account-security/login">Log in</a></body></html>`,
		"absolute":   `<html><body><a href="https://www.upwork.com/ab/account-security/login">Log in</a></body></html>`,
		"with query": `<html><body><a href="/ab/account-security/login?redir=%2Fnx%2Fsearch%2Fjobs%2F">Log in</a></body></html>`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tab := loggedInTab()
			tab.locations = []tabLocation{{url: anonymousSearchURL}}
			tab.html = page
			out := filepath.Join(t.TempDir(), "upwork-session.json")

			err := upwork.LoginOnTab(context.Background(), tab, out, 1500*time.Millisecond)

			require.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Contains(t, err.Error(), "did not finish in 1.5s")
			_, statErr := os.Stat(out)
			assert.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}
}

func TestLoginOnTabSavesOnceAppPageLosesLoginLink(t *testing.T) {
	t.Parallel()
	tab := &pagedTab{fakeTab: loggedInTab(), pages: []htmlResult{
		{page: `<html><body><a href="/ab/account-security/login">Log in</a></body></html>`},
		{page: appPageNoLoginLink},
	}}
	tab.locations = []tabLocation{{url: anonymousSearchURL}, {url: loggedInURL}}
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	require.NoError(t, upwork.LoginOnTab(context.Background(), tab, out, loginTimeoutQA))

	got, err := upwork.LoadSession(out, filepath.Join(t.TempDir(), "missing-cache.json"))
	require.NoError(t, err)
	require.Len(t, got.Cookies, 1)
	assert.Equal(t, sessionSecret, got.Cookies[0].Value)
}

func TestLoginOnTabWaitsOnUnreadablePageAndLogsIt(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	tab := &pagedTab{fakeTab: loggedInTab(), pages: []htmlResult{
		{err: errors.New("document is not ready")},
		{page: appPageNoLoginLink},
	}}
	tab.locations = []tabLocation{{url: loggedInURL}}
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	require.NoError(t, upwork.LoginOnTab(ctx, tab, out, loginTimeoutQA))

	_, err := os.Stat(out)
	require.NoError(t, err)
	var logged bool
	for _, l := range linesAt(logs.lines(t), "debug") {
		logged = logged || l.Error == "document is not ready"
	}
	assert.True(t, logged, "the HTML read error is logged at debug")
}

func TestLoggedInAcceptsUpworkAppPages(t *testing.T) {
	t.Parallel()
	for _, pageURL := range []string{
		"https://www.upwork.com/nx/find-work/",
		"https://www.upwork.com/nx/find-work/best-matches",
	} {
		assert.True(t, upwork.LoggedIn(pageURL), pageURL)
	}
}

func TestLoggedInAcceptsAppPageWithQueryAndFragment(t *testing.T) {
	t.Parallel()

	assert.True(t, upwork.LoggedIn("https://www.upwork.com/nx/search/jobs/?q=golang&sort=recency#top"))
}

func TestLoginFailsOnCancelledContextWithoutSavingAFile(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := filepath.Join(t.TempDir(), "upwork-session.json")

	err := upwork.Login(ctx, out, time.Minute)

	require.Error(t, err)
	_, statErr := os.Stat(out)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestLoggedInRejectsPagesOutsideTheUpworkApp(t *testing.T) {
	t.Parallel()
	for _, pageURL := range []string{
		"https://www.upwork.com/ab/account-security/login",
		"https://www.upwork.com/nx",
		"http://www.upwork.com/nx/find-work/",
		"https://example.com/nx/find-work/",
		"https://upwork.com.evil.io/nx/find-work/",
		"https://www.upwork.com.evil.io/nx/find-work/",
		"://no scheme",
		"",
	} {
		assert.False(t, upwork.LoggedIn(pageURL), pageURL)
	}
}
