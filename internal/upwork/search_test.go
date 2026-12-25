package upwork_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	sessionSecret   = "qa-secret-session-value-7f3a"
	refreshedSecret = "qa-secret-refreshed-value-91c2"
	callSetCookies  = "set-cookies"
	callCookies     = "cookies"
)

type fakeBrowser struct {
	mu            sync.Mutex
	pages         map[string]string
	openErrs      map[string]error
	setCookiesErr error
	refreshed     []upwork.Cookie
	calls         []string
	opened        []string
	setCookies    []upwork.Cookie
}

func (f *fakeBrowser) SetCookies(_ context.Context, cookies []upwork.Cookie) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, callSetCookies)
	f.setCookies = cookies
	return f.setCookiesErr
}

func (f *fakeBrowser) Open(_ context.Context, rawURL string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("open %s", rawURL))
	f.opened = append(f.opened, rawURL)
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("fake browser cannot parse %q: %w", rawURL, err)
	}
	q := u.Query().Get("q")
	if err := f.openErrs[q]; err != nil {
		return "", err
	}
	page, ok := f.pages[q]
	if !ok {
		return "", fmt.Errorf("fake browser has no page for query %q", q)
	}
	return page, nil
}

func (f *fakeBrowser) Cookies(_ context.Context) ([]upwork.Cookie, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, callCookies)
	return f.refreshed, nil
}

func (f *fakeBrowser) calledCookies() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == callCookies {
			return true
		}
	}
	return false
}

func tilePage(jobs ...upwork.Job) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html><body><main>\n")
	for _, j := range jobs {
		fmt.Fprintf(&b, `<article data-ev-job-uid="%s" data-test="JobTile"><h2><a href="/jobs/~02%s/" data-test="job-tile-title-link UpCLink"><span>%s</span></a></h2></article>`, j.ID, j.ID, j.Title)
		b.WriteString("\n")
	}
	b.WriteString("</main></body></html>")
	return b.String()
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "qa", name))
	require.NoError(t, err)
	return string(data)
}

func jobIDs(jobs []upwork.Job) []string {
	ids := make([]string, 0, len(jobs))
	for _, j := range jobs {
		ids = append(ids, j.ID)
	}
	return ids
}

func TestParseSearchPageReadsEveryJobField(t *testing.T) {
	t.Parallel()
	page := readFixture(t, "search-logged-in.html")

	jobs, err := upwork.ParseSearchPage(page)

	require.NoError(t, err)
	assert.Equal(t, []upwork.Job{
		{
			ID:          "2128898587827786733",
			Title:       "Senior Go & gRPC Developer",
			URL:         "https://www.upwork.com/jobs/Senior-Go-gRPC-Developer_~022128898587827786733/",
			Posted:      "Posted 2 hours ago",
			JobType:     "Fixed price",
			Level:       "Expert",
			Budget:      "$1,500.00",
			Skills:      []string{"Golang", "gRPC", "PostgreSQL"},
			Description: "We build a job search service in Go. You will add a gRPC API and tests.",
		},
		{
			ID:          "2128898587827786734",
			Title:       "AI agent for an MCP server",
			URL:         "https://www.upwork.com/jobs/AI-agent-for-an-MCP-server_~022128898587827786734/",
			Posted:      "Posted 15 minutes ago",
			JobType:     "Hourly: $40.00 - $80.00",
			Level:       "Intermediate",
			Skills:      []string{"MCP", "AI Agent Development"},
			Description: "Build an MCP server that lets an AI agent search jobs.",
		},
	}, jobs)
}

func TestParseSearchPageReadsTileWithoutSkillsOrDetails(t *testing.T) {
	t.Parallel()
	page := `<html><body><article data-ev-job-uid="42" data-test="JobTile"><h2><a href="/jobs/~0242/?ref=x" data-test="job-tile-title-link UpCLink">  Bare
		job  </a></h2></article></body></html>`

	jobs, err := upwork.ParseSearchPage(page)

	require.NoError(t, err)
	require.Len(t, jobs, 1)
	assert.Equal(t, "42", jobs[0].ID)
	assert.Equal(t, "Bare job", jobs[0].Title)
	assert.Equal(t, "https://www.upwork.com/jobs/~0242/", jobs[0].URL)
	assert.Empty(t, jobs[0].Budget)
	assert.Empty(t, jobs[0].Skills)
}

func TestParseSearchPageWithLoginLinkIsLoggedOut(t *testing.T) {
	t.Parallel()

	_, err := upwork.ParseSearchPage(readFixture(t, "search-login-only.html"))

	assert.ErrorIs(t, err, upwork.ErrLoggedOut)
}

func TestParseSearchPageWithTilesAndLoginLinkIsLoggedOut(t *testing.T) {
	t.Parallel()

	_, err := upwork.ParseSearchPage(readFixture(t, "search-anonymous.html"))

	assert.ErrorIs(t, err, upwork.ErrLoggedOut)
}

func TestSearchOpensNewestFirstPagePerQuery(t *testing.T) {
	t.Parallel()
	queries := []string{"golang", "AI agent", "MCP server"}
	browser := &fakeBrowser{pages: map[string]string{
		"golang":     tilePage(upwork.Job{ID: "1", Title: "Job one"}, upwork.Job{ID: "2", Title: "Job two"}),
		"AI agent":   tilePage(upwork.Job{ID: "3", Title: "Job three"}),
		"MCP server": tilePage(upwork.Job{ID: "4", Title: "Job four"}),
	}}
	session := sessionWithSecret()

	jobs, _, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: session, Queries: queries})

	require.NoError(t, err)
	require.NotEmpty(t, browser.calls)
	assert.Equal(t, callSetCookies, browser.calls[0])
	assert.Equal(t, session.Cookies, browser.setCookies)
	require.Len(t, browser.opened, len(queries))
	for i, rawURL := range browser.opened {
		u, err := url.Parse(rawURL)
		require.NoError(t, err)
		assert.Equal(t, "https", u.Scheme)
		assert.Equal(t, "www.upwork.com", u.Host)
		assert.Equal(t, "/nx/search/jobs/", u.Path)
		assert.Equal(t, url.Values{"q": {queries[i]}, "sort": {"recency"}, "per_page": {"50"}}, u.Query())
	}
	assert.Equal(t, []string{"1", "2", "3", "4"}, jobIDs(jobs))
}

func TestSearchEscapesQueryText(t *testing.T) {
	t.Parallel()
	query := "go&sort=client c++/rust #1"
	browser := &fakeBrowser{pages: map[string]string{query: tilePage(upwork.Job{ID: "1", Title: "Job one"})}}

	_, _, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{query}})

	require.NoError(t, err)
	require.Len(t, browser.opened, 1)
	u, err := url.Parse(browser.opened[0])
	require.NoError(t, err)
	assert.Equal(t, url.Values{"q": {query}, "sort": {"recency"}, "per_page": {"50"}}, u.Query())
	assert.Empty(t, u.Fragment)
}

func TestSearchListsJobFoundByTwoQueriesOnce(t *testing.T) {
	t.Parallel()
	browser := &fakeBrowser{pages: map[string]string{
		"golang":   tilePage(upwork.Job{ID: "1", Title: "Job one"}, upwork.Job{ID: "2", Title: "Shared job first"}),
		"AI agent": tilePage(upwork.Job{ID: "2", Title: "Shared job second"}, upwork.Job{ID: "3", Title: "Job three"}),
	}}

	jobs, _, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang", "AI agent"}})

	require.NoError(t, err)
	require.Equal(t, []string{"1", "2", "3"}, jobIDs(jobs))
	assert.Equal(t, "Shared job first", jobs[1].Title)
}

func TestSearchFailsWhenSetCookiesFails(t *testing.T) {
	t.Parallel()
	setErr := errors.New("cannot set cookies")
	browser := &fakeBrowser{setCookiesErr: setErr, pages: map[string]string{"golang": tilePage(upwork.Job{ID: "1", Title: "Job one"})}}

	_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang"}})

	assert.ErrorIs(t, err, setErr)
	assert.Empty(t, cookies)
	assert.Empty(t, browser.opened)
}

func TestSearchStopsAtBrowserError(t *testing.T) {
	t.Parallel()
	openErr := errors.New("page load timed out")
	browser := &fakeBrowser{
		pages:     map[string]string{"AI agent": tilePage(upwork.Job{ID: "3", Title: "Job three"})},
		openErrs:  map[string]error{"golang": openErr},
		refreshed: []upwork.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/"}},
	}

	_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang", "AI agent"}})

	assert.ErrorIs(t, err, openErr)
	assert.Empty(t, cookies)
	assert.Len(t, browser.opened, 1)
	assert.False(t, browser.calledCookies())
}

func TestSearchStopsAtLoggedOutPage(t *testing.T) {
	t.Parallel()
	browser := &fakeBrowser{
		pages: map[string]string{
			"golang":     tilePage(upwork.Job{ID: "1", Title: "Job one"}),
			"AI agent":   readFixture(t, "search-login-only.html"),
			"MCP server": tilePage(upwork.Job{ID: "4", Title: "Job four"}),
		},
		refreshed: []upwork.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/"}},
	}

	_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang", "AI agent", "MCP server"}})

	assert.ErrorIs(t, err, upwork.ErrLoggedOut)
	assert.Empty(t, cookies)
	assert.Len(t, browser.opened, 2)
	assert.False(t, browser.calledCookies())
}

func TestSearchReturnsBrowserCookiesAfterLastPage(t *testing.T) {
	t.Parallel()
	refreshed := []upwork.Cookie{
		{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/", Expires: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), Secure: true, HTTPOnly: true},
		{Name: "visitor_id", Value: "v1", Domain: "upwork.com", Path: "/"},
	}
	browser := &fakeBrowser{
		pages: map[string]string{
			"golang":   tilePage(upwork.Job{ID: "1", Title: "Job one"}),
			"AI agent": tilePage(upwork.Job{ID: "2", Title: "Job two"}),
		},
		refreshed: refreshed,
	}

	_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang", "AI agent"}})

	require.NoError(t, err)
	assert.Equal(t, refreshed, cookies)
	require.NotEmpty(t, browser.calls)
	assert.Equal(t, callCookies, browser.calls[len(browser.calls)-1])
}

func TestSearchLogsHideCookieValues(t *testing.T) {
	globalLogs := captureGlobalLog(t)
	var ctxLogs bytes.Buffer
	ctx := zerolog.New(&ctxLogs).WithContext(context.Background())
	browser := &fakeBrowser{
		pages:     map[string]string{"golang": tilePage(upwork.Job{ID: "1", Title: "Job one"})},
		refreshed: []upwork.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/"}},
	}

	jobs, _, err := upwork.Search(ctx, upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang"}})

	require.NoError(t, err)
	require.Len(t, jobs, 1)
	for _, logs := range []string{ctxLogs.String(), globalLogs.String()} {
		assert.NotContains(t, logs, sessionSecret)
		assert.NotContains(t, logs, refreshedSecret)
	}
}

func TestSearchErrorAndLogsHideCookieValues(t *testing.T) {
	globalLogs := captureGlobalLog(t)
	var ctxLogs bytes.Buffer
	ctx := zerolog.New(&ctxLogs).WithContext(context.Background())
	browser := &fakeBrowser{
		pages:     map[string]string{"golang": readFixture(t, "search-anonymous.html")},
		refreshed: []upwork.Cookie{{Name: "master_access_token", Value: refreshedSecret, Domain: ".upwork.com", Path: "/"}},
	}

	_, _, err := upwork.Search(ctx, upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang"}})

	require.Error(t, err)
	assert.NotContains(t, err.Error(), sessionSecret)
	for _, logs := range []string{ctxLogs.String(), globalLogs.String()} {
		assert.NotContains(t, logs, sessionSecret)
		assert.NotContains(t, logs, refreshedSecret)
	}
}

type cookiesErrBrowser struct {
	*fakeBrowser
	err error
}

func (b cookiesErrBrowser) Cookies(_ context.Context) ([]upwork.Cookie, error) {
	return nil, b.err
}

type timedBrowser struct {
	*fakeBrowser
	mu     sync.Mutex
	opened []time.Time
}

func (b *timedBrowser) Open(ctx context.Context, rawURL string) (string, error) {
	b.mu.Lock()
	b.opened = append(b.opened, time.Now())
	b.mu.Unlock()
	return b.fakeBrowser.Open(ctx, rawURL)
}

func TestParseSearchPageWithoutTilesOrLoginLinkIsEmpty(t *testing.T) {
	t.Parallel()

	jobs, err := upwork.ParseSearchPage(`<html><body><main><h1>No jobs match your search</h1><a href="/nx/find-work/">Find work</a></main></body></html>`)

	require.NoError(t, err)
	assert.Empty(t, jobs)
}

func TestParseSearchPageDetectsAbsoluteLoginLink(t *testing.T) {
	t.Parallel()

	_, err := upwork.ParseSearchPage(`<html><body><a href="https://www.upwork.com/ab/account-security/login?redir=%2Fnx%2Ffind-work%2F">Log in</a></body></html>`)

	assert.ErrorIs(t, err, upwork.ErrLoggedOut)
}

func TestParseSearchPageIgnoresLoginLinkOfAnotherSite(t *testing.T) {
	t.Parallel()
	page := tilePage(upwork.Job{ID: "1", Title: "Job one"}) + `<a href="https://example.com/ab/account-security/login">Partner login</a>`

	jobs, err := upwork.ParseSearchPage(page)

	require.NoError(t, err)
	assert.Equal(t, []string{"1"}, jobIDs(jobs))
}

func TestParseSearchPageKeepsTileWithBrokenLink(t *testing.T) {
	t.Parallel()
	page := `<html><body><a href="http://[::1">broken</a><article data-ev-job-uid="7" data-test="JobTile"><a href="http://[::1" data-test="job-tile-title-link UpCLink">Broken link job</a></article></body></html>`

	jobs, err := upwork.ParseSearchPage(page)

	require.NoError(t, err)
	require.Len(t, jobs, 1)
	assert.Equal(t, "7", jobs[0].ID)
	assert.Equal(t, "Broken link job", jobs[0].Title)
}

func TestSearchPausesBetweenPagesButNotAfterTheLast(t *testing.T) {
	t.Parallel()
	const pause = 300 * time.Millisecond
	browser := &timedBrowser{fakeBrowser: &fakeBrowser{pages: map[string]string{
		"golang":     tilePage(upwork.Job{ID: "1", Title: "Job one"}),
		"AI agent":   tilePage(upwork.Job{ID: "2", Title: "Job two"}),
		"MCP server": tilePage(upwork.Job{ID: "3", Title: "Job three"}),
	}}}

	_, _, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang", "AI agent", "MCP server"}, Pause: pause})
	returned := time.Now()

	require.NoError(t, err)
	require.Len(t, browser.opened, 3)
	assert.GreaterOrEqual(t, browser.opened[1].Sub(browser.opened[0]), pause)
	assert.GreaterOrEqual(t, browser.opened[2].Sub(browser.opened[1]), pause)
	assert.Less(t, returned.Sub(browser.opened[2]), pause)
}

func TestSearchStopsWhenCancelledDuringPause(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	browser := &fakeBrowser{pages: map[string]string{
		"golang":   tilePage(upwork.Job{ID: "1", Title: "Job one"}),
		"AI agent": tilePage(upwork.Job{ID: "2", Title: "Job two"}),
	}}

	_, cookies, err := upwork.Search(ctx, upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang", "AI agent"}, Pause: time.Minute})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, cookies)
	assert.Len(t, browser.opened, 1)
}

func TestSearchFailsWhenRefreshedCookiesCannotBeRead(t *testing.T) {
	t.Parallel()
	cookiesErr := errors.New("target closed")
	browser := cookiesErrBrowser{fakeBrowser: &fakeBrowser{pages: map[string]string{"golang": tilePage(upwork.Job{ID: "1", Title: "Job one"})}}, err: cookiesErr}

	_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: browser, Session: sessionWithSecret(), Queries: []string{"golang"}})

	assert.ErrorIs(t, err, cookiesErr)
	assert.Empty(t, cookies)
}
