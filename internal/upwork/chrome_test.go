package upwork_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	tabPageTimeout = 2 * time.Second
	tabSearchURL   = "https://www.upwork.com/nx/search/jobs/?q=golang&sort=recency&per_page=50"
	expires2027    = 1798761600
)

type tabLocation struct {
	url string
	err error
}

// fakeTab answers like a chromedp tab. Navigate and WaitFor block until ctx ends when
// their block flag is set, as a hung page would.
type fakeTab struct {
	mu            sync.Mutex
	navigateErr   error
	blockNavigate bool
	waitErrs      []error
	blockWait     bool
	html          string
	htmlErr       error
	locations     []tabLocation
	setErr        error
	cookies       []*network.Cookie
	cookiesErr    error

	navigated  []string
	waits      int
	htmlReads  int
	setParams  []*network.CookieParam
	cookieURLs [][]string
}

func (f *fakeTab) Navigate(ctx context.Context, url string) error {
	f.mu.Lock()
	f.navigated = append(f.navigated, url)
	block, err := f.blockNavigate, f.navigateErr
	f.mu.Unlock()
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	return err
}

func (f *fakeTab) WaitFor(ctx context.Context, _ string) error {
	f.mu.Lock()
	f.waits++
	if f.blockWait {
		f.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	defer f.mu.Unlock()
	if len(f.waitErrs) == 0 {
		return nil
	}
	err := f.waitErrs[0]
	if len(f.waitErrs) > 1 {
		f.waitErrs = f.waitErrs[1:]
	}
	return err
}

func (f *fakeTab) HTML(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.htmlReads++
	return f.html, f.htmlErr
}

func (f *fakeTab) Location(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.locations) == 0 {
		return "", errors.New("fake tab has no location")
	}
	loc := f.locations[0]
	if len(f.locations) > 1 {
		f.locations = f.locations[1:]
	}
	return loc.url, loc.err
}

func (f *fakeTab) SetCookies(_ context.Context, cookies []*network.CookieParam) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setParams = cookies
	return f.setErr
}

func (f *fakeTab) Cookies(_ context.Context, urls []string) ([]*network.Cookie, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cookieURLs = append(f.cookieURLs, urls)
	return f.cookies, f.cookiesErr
}

func TestChromeSetCookiesGivesEveryCookieToTheTab(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)
	cookies := []upwork.Cookie{
		{Name: "master_access_token", Value: "v1", Domain: ".upwork.com", Path: "/", Expires: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Secure: true, HTTPOnly: true},
		{Name: "visitor_id", Value: "v2", Domain: "www.upwork.com", Path: "/jobs"},
	}

	require.NoError(t, chrome.SetCookies(context.Background(), cookies))

	assert.Equal(t, []*network.CookieParam{
		{Name: "master_access_token", Value: "v1", Domain: ".upwork.com", Path: "/", Expires: cdp.TimeSinceEpoch(expires2027), Secure: true, HTTPOnly: true},
		{Name: "visitor_id", Value: "v2", Domain: "www.upwork.com", Path: "/jobs"},
	}, tab.setParams)
}

func TestChromeSetCookiesReturnsTabError(t *testing.T) {
	t.Parallel()
	setErr := errors.New("browser did not start")
	chrome := upwork.NewChromeOnTab(context.Background(), &fakeTab{setErr: setErr}, tabPageTimeout)

	err := chrome.SetCookies(context.Background(), []upwork.Cookie{{Name: "a", Value: sessionSecret, Domain: ".upwork.com"}})

	require.ErrorIs(t, err, setErr)
	assert.NotContains(t, err.Error(), sessionSecret)
}

func TestChromeOpenReturnsPageOnceReady(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{html: "<html>tiles</html>"}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	page, err := chrome.Open(context.Background(), tabSearchURL)

	require.NoError(t, err)
	assert.Equal(t, "<html>tiles</html>", page)
	assert.Equal(t, []string{tabSearchURL}, tab.navigated)
	assert.Equal(t, 1, tab.waits)
}

func TestChromeOpenWaitsAgainAfterInterruptedWait(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{html: "<html>tiles</html>", waitErrs: []error{errors.New("navigation interrupted the poll"), nil}}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	page, err := chrome.Open(context.Background(), tabSearchURL)

	require.NoError(t, err)
	assert.Equal(t, "<html>tiles</html>", page)
	assert.Equal(t, 2, tab.waits)
}

func TestChromeOpenFailsWhenPageNeverGetsReady(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{waitErrs: []error{errors.New("navigation interrupted the poll")}}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, 300*time.Millisecond)
	start := time.Now()

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
	assert.Zero(t, tab.htmlReads)
}

func TestChromeOpenFailsWhenWaitHangsPastPageTimeout(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{blockWait: true}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, 300*time.Millisecond)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Zero(t, tab.htmlReads)
}

func TestChromeOpenReturnsNavigateError(t *testing.T) {
	t.Parallel()
	navErr := errors.New("net::ERR_NAME_NOT_RESOLVED")
	tab := &fakeTab{navigateErr: navErr}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, navErr)
	assert.Zero(t, tab.waits)
}

func TestChromeOpenReturnsHTMLError(t *testing.T) {
	t.Parallel()
	htmlErr := errors.New("document is gone")
	chrome := upwork.NewChromeOnTab(context.Background(), &fakeTab{htmlErr: htmlErr}, tabPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	assert.ErrorIs(t, err, htmlErr)
}

func TestChromeCookiesReadsUpworkCookies(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{cookies: []*network.Cookie{
		{Name: "master_access_token", Value: "v1", Domain: ".upwork.com", Path: "/", Expires: expires2027 + 0.25, Secure: true, HTTPOnly: true},
		nil,
		{Name: "session_only", Value: "v2", Domain: "www.upwork.com", Path: "/", Expires: expires2027, Session: true},
		{Name: "no_expiry", Value: "v3", Domain: "www.upwork.com", Path: "/", Expires: -1},
	}}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	got, err := chrome.Cookies(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []upwork.Cookie{
		{Name: "master_access_token", Value: "v1", Domain: ".upwork.com", Path: "/", Expires: time.Date(2027, 1, 1, 0, 0, 0, 250_000_000, time.UTC), Secure: true, HTTPOnly: true},
		{Name: "session_only", Value: "v2", Domain: "www.upwork.com", Path: "/"},
		{Name: "no_expiry", Value: "v3", Domain: "www.upwork.com", Path: "/"},
	}, got)
	assert.Equal(t, [][]string{{"https://www.upwork.com"}}, tab.cookieURLs)
}

func TestChromeCookiesReturnsTabError(t *testing.T) {
	t.Parallel()
	cookiesErr := errors.New("target closed")
	chrome := upwork.NewChromeOnTab(context.Background(), &fakeTab{cookiesErr: cookiesErr}, tabPageTimeout)

	got, err := chrome.Cookies(context.Background())

	assert.ErrorIs(t, err, cookiesErr)
	assert.Empty(t, got)
}

func TestSearchOnChromeReadsJobsAndRefreshedCookies(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{
		html:    readFixture(t, "search-logged-in.html"),
		cookies: []*network.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/", Expires: -1}},
	}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	jobs, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: chrome, Session: sessionWithSecret(), Queries: []string{"golang"}})

	require.NoError(t, err)
	assert.Equal(t, []string{"2128898587827786733", "2128898587827786734"}, jobIDs(jobs))
	assert.Equal(t, []upwork.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/"}}, cookies)
	require.Len(t, tab.setParams, 1)
	assert.Equal(t, sessionSecret, tab.setParams[0].Value)
}

func TestNewChromeWithMissingBrowserFailsEveryCallWithoutCookieValues(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-chrome")
	chrome, stop := upwork.NewChrome(context.Background(), missing)
	defer stop()

	setErr := chrome.SetCookies(context.Background(), sessionWithSecret().Cookies)
	_, openErr := chrome.Open(context.Background(), "https://www.upwork.com/nx/search/jobs/?q=golang")
	cookies, cookiesErr := chrome.Cookies(context.Background())

	require.Error(t, setErr)
	require.Error(t, openErr)
	require.Error(t, cookiesErr)
	assert.Empty(t, cookies)
	for _, err := range []error{setErr, openErr, cookiesErr} {
		assert.NotContains(t, err.Error(), sessionSecret)
	}
}

const deadBrowser = "#!/bin/sh\nexit 1\n"

func TestChromeThatDiesAtStartFailsEveryCallWithoutPanic(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "chrome")
	require.NoError(t, os.WriteFile(bin, []byte(deadBrowser), 0o755))
	browser, stop := upwork.NewChrome(context.Background(), bin)
	defer stop()

	for range 3 {
		_, err := browser.Open(context.Background(), "about:blank")

		assert.Error(t, err)
	}
	assert.Error(t, browser.SetCookies(context.Background(), []upwork.Cookie{{Name: "a", Value: "b", Domain: ".upwork.com", Path: "/"}}))
	_, err := browser.Cookies(context.Background())
	assert.Error(t, err)
}

type logLine struct {
	Level string `json:"level"`
	Error string `json:"error"`
}

// syncBuffer lets the test read the log while the logger may still write to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) lines(t *testing.T) []logLine {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []logLine
	for _, raw := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var l logLine
		require.NoError(t, json.Unmarshal([]byte(raw), &l), raw)
		out = append(out, l)
	}
	return out
}

func linesAt(lines []logLine, level string) []logLine {
	var out []logLine
	for _, l := range lines {
		if l.Level == level {
			out = append(out, l)
		}
	}
	return out
}

func loggingContext() (context.Context, *syncBuffer) {
	logs := &syncBuffer{}
	return zerolog.New(logs).WithContext(context.Background()), logs
}

func TestChromeOpenLogsEveryFailedWait(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	tab := &fakeTab{html: "<html>tiles</html>", waitErrs: []error{errors.New("reload interrupted the poll"), errors.New("execution context was destroyed"), nil}}
	chrome := upwork.NewChromeOnTab(ctx, tab, tabPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.NoError(t, err)
	debug := linesAt(logs.lines(t), "debug")
	require.Len(t, debug, 2)
	assert.Equal(t, "reload interrupted the poll", debug[0].Error)
	assert.Equal(t, "execution context was destroyed", debug[1].Error)
	assert.Empty(t, linesAt(logs.lines(t), "warn"))
}

func TestChromeOpenLogsCauseAtWarnOnPageTimeout(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	tab := &fakeTab{waitErrs: []error{errors.New("first failure"), errors.New("renderer crashed")}}
	chrome := upwork.NewChromeOnTab(ctx, tab, 1200*time.Millisecond)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	lines := logs.lines(t)
	warn := linesAt(lines, "warn")
	require.Len(t, warn, 1)
	assert.Equal(t, "renderer crashed", warn[0].Error)
	assert.NotEmpty(t, linesAt(lines, "debug"))
}

func TestChromeOpenHungWaitLogsNoWarn(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	chrome := upwork.NewChromeOnTab(ctx, &fakeTab{blockWait: true}, 300*time.Millisecond)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, linesAt(logs.lines(t), "warn"))
}

type expressionTab struct {
	*fakeTab
	mu          sync.Mutex
	expressions []string
}

func (e *expressionTab) WaitFor(ctx context.Context, expression string) error {
	e.mu.Lock()
	e.expressions = append(e.expressions, expression)
	e.mu.Unlock()
	return e.fakeTab.WaitFor(ctx, expression)
}

func TestChromeOpenWaitsForAnyUpworkLoginLink(t *testing.T) {
	t.Parallel()
	tab := &expressionTab{fakeTab: &fakeTab{html: "<html></html>"}}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.NoError(t, err)
	require.Len(t, tab.expressions, 1)
	expression := tab.expressions[0]
	assert.Contains(t, expression, "JobTile")
	assert.Contains(t, expression, "www.upwork.com")
	assert.Contains(t, expression, "/ab/account-security/login")
}

func TestSearchOnPageWithOnlyAbsoluteLoginLinksIsLoggedOut(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]string{
		"absolute":   `<html><body><a href="https://www.upwork.com/ab/account-security/login">Log in</a></body></html>`,
		"with query": `<html><body><a href="/ab/account-security/login?redir=%2Fnx%2Fsearch%2Fjobs%2F">Log in</a></body></html>`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			chrome := upwork.NewChromeOnTab(context.Background(), &fakeTab{html: page}, tabPageTimeout)

			_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: chrome, Session: sessionWithSecret(), Queries: []string{"golang"}})

			require.ErrorIs(t, err, upwork.ErrLoggedOut)
			assert.NotErrorIs(t, err, context.DeadlineExceeded)
			assert.Empty(t, cookies)
		})
	}
}

const (
	browserExitPageTimeout = 5 * time.Second
	browserStoppedText     = "the browser stopped during the wait for job tiles or a login link"
	pageTimeoutText        = "no job tiles and no login link in"
)

var errBrowserKilled = errors.New("browser process exited: signal: killed")

// dyingTab runs onWait on each WaitFor call, so a test can end the browser context the
// way chromedp does when the browser process dies.
type dyingTab struct {
	*fakeTab
	mu     sync.Mutex
	calls  int
	onWait func(ctx context.Context, call int) error
}

func (d *dyingTab) WaitFor(ctx context.Context, _ string) error {
	d.mu.Lock()
	d.calls++
	call := d.calls
	d.mu.Unlock()
	return d.onWait(ctx, call)
}

func TestChromeOpenNamesBrowserExitCauseWhenBrowserDiesDuringWait(t *testing.T) {
	t.Parallel()
	browserCtx, killBrowser := context.WithCancel(context.Background())
	defer killBrowser()
	tab := &dyingTab{fakeTab: &fakeTab{html: "<html></html>"}, onWait: func(context.Context, int) error {
		killBrowser()
		return fmt.Errorf("%w: %w", errBrowserKilled, context.Canceled)
	}}
	chrome := upwork.NewChromeOnTab(browserCtx, tab, browserExitPageTimeout)
	start := time.Now()

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.Error(t, err)
	assert.ErrorIs(t, err, errBrowserKilled)
	assert.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "browser process exited: signal: killed")
	assert.Contains(t, err.Error(), browserStoppedText)
	assert.NotContains(t, err.Error(), pageTimeoutText)
	assert.Less(t, time.Since(start), 2*time.Second)
	assert.Zero(t, tab.htmlReads)
}

func TestChromeOpenNamesBrowserExitCauseWhenBrowserDiesBetweenWaits(t *testing.T) {
	t.Parallel()
	browserCtx, killBrowser := context.WithCancel(context.Background())
	defer killBrowser()
	tab := &dyingTab{fakeTab: &fakeTab{}, onWait: func(_ context.Context, call int) error {
		if call == 1 {
			time.AfterFunc(100*time.Millisecond, killBrowser)
			return errors.New("reload interrupted the poll")
		}
		return fmt.Errorf("%w: %w", errBrowserKilled, context.Canceled)
	}}
	chrome := upwork.NewChromeOnTab(browserCtx, tab, browserExitPageTimeout)
	start := time.Now()

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, errBrowserKilled)
	assert.Contains(t, err.Error(), browserStoppedText)
	assert.NotErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 2*time.Second)
	assert.Zero(t, tab.htmlReads)
}

func TestChromeOpenStoppedCommandSaysBrowserStopped(t *testing.T) {
	t.Parallel()
	browserCtx, stopCommand := context.WithCancel(context.Background())
	defer stopCommand()
	tab := &fakeTab{blockWait: true}
	chrome := upwork.NewChromeOnTab(browserCtx, tab, browserExitPageTimeout)
	time.AfterFunc(200*time.Millisecond, stopCommand)
	start := time.Now()

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), browserStoppedText)
	assert.NotContains(t, err.Error(), pageTimeoutText)
	assert.Less(t, time.Since(start), 2*time.Second)
}

func TestChromeOpenOnStoppedBrowserFailsAtNavigate(t *testing.T) {
	t.Parallel()
	browserCtx, stop := context.WithCancel(context.Background())
	stop()
	tab := &fakeTab{blockNavigate: true}
	chrome := upwork.NewChromeOnTab(browserCtx, tab, browserExitPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, tab.waits)
}

func TestChromeOpenPageTimeoutKeepsTimeoutError(t *testing.T) {
	t.Parallel()
	tab := &fakeTab{blockWait: true}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, 300*time.Millisecond)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), pageTimeoutText)
	assert.NotContains(t, err.Error(), browserStoppedText)
}

func TestSearchReportsBrowserExitCause(t *testing.T) {
	t.Parallel()
	browserCtx, killBrowser := context.WithCancel(context.Background())
	defer killBrowser()
	tab := &dyingTab{fakeTab: &fakeTab{}, onWait: func(context.Context, int) error {
		killBrowser()
		return fmt.Errorf("%w: %w", errBrowserKilled, context.Canceled)
	}}
	chrome := upwork.NewChromeOnTab(browserCtx, tab, browserExitPageTimeout)

	_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: chrome, Session: sessionWithSecret(), Queries: []string{"golang"}})

	require.ErrorIs(t, err, errBrowserKilled)
	assert.NotErrorIs(t, err, upwork.ErrLoggedOut)
	assert.NotContains(t, err.Error(), sessionSecret)
	assert.Empty(t, cookies)
}
