package upwork_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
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
