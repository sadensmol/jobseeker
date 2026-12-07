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
	"github.com/rs/zerolog/log"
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

func sessionWithSecret() upwork.Session {
	return upwork.Session{
		SavedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		Cookies: []upwork.Cookie{{Name: "master_access_token", Value: sessionSecret, Domain: ".upwork.com", Path: "/", Secure: true, HTTPOnly: true}},
	}
}

func writeSessionFile(t *testing.T, path string, savedAt string, value string) {
	t.Helper()
	data := fmt.Sprintf(`{"saved_at":%q,"cookies":[{"name":"master_access_token","value":%q,"domain":".upwork.com","path":"/","expires":"2027-01-01T00:00:00Z","secure":true,"http_only":true}]}`, savedAt, value)
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
}

func expectedSession(savedAt time.Time, value string) upwork.Session {
	return upwork.Session{
		SavedAt: savedAt,
		Cookies: []upwork.Cookie{{
			Name:     "master_access_token",
			Value:    value,
			Domain:   ".upwork.com",
			Path:     "/",
			Expires:  time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			Secure:   true,
			HTTPOnly: true,
		}},
	}
}

func captureGlobalLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	logger := zerolog.New(&buf)
	oldGlobal := log.Logger
	oldDefault := zerolog.DefaultContextLogger
	log.Logger = logger
	zerolog.DefaultContextLogger = &logger
	t.Cleanup(func() {
		log.Logger = oldGlobal
		zerolog.DefaultContextLogger = oldDefault
	})
	return &buf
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

func TestNewSessionKeepsOnlyUpworkCookiesWithoutBotCheckCookies(t *testing.T) {
	t.Parallel()
	savedAt := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	apex := upwork.Cookie{Name: "visitor_id", Value: "v1", Domain: "upwork.com", Path: "/"}
	dotted := upwork.Cookie{Name: "master_access_token", Value: "v2", Domain: ".upwork.com", Path: "/", Expires: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Secure: true, HTTPOnly: true}
	www := upwork.Cookie{Name: "XSRF-TOKEN", Value: "v3", Domain: "www.upwork.com", Path: "/", Secure: true}
	cookies := []upwork.Cookie{
		apex,
		{Name: "cf_clearance", Value: "cf1", Domain: ".upwork.com", Path: "/"},
		dotted,
		{Name: "__cf_bm", Value: "cf2", Domain: ".upwork.com", Path: "/"},
		{Name: "_cfuvid", Value: "cf3", Domain: ".upwork.com", Path: "/"},
		{Name: "NID", Value: "g1", Domain: ".google.com", Path: "/"},
		www,
	}

	got := upwork.NewSession(cookies, savedAt)

	assert.Equal(t, upwork.Session{SavedAt: savedAt, Cookies: []upwork.Cookie{apex, dotted, www}}, got)
}

func TestNewSessionDropsLookalikeDomains(t *testing.T) {
	t.Parallel()
	savedAt := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	kept := upwork.Cookie{Name: "visitor_id", Value: "v1", Domain: "upwork.com", Path: "/"}
	cookies := []upwork.Cookie{
		{Name: "a", Value: "x1", Domain: "evilupwork.com", Path: "/"},
		kept,
		{Name: "b", Value: "x2", Domain: "upwork.com.evil.io", Path: "/"},
		{Name: "c", Value: "x3", Domain: ".notupwork.com", Path: "/"},
	}

	got := upwork.NewSession(cookies, savedAt)

	assert.Equal(t, []upwork.Cookie{kept}, got.Cookies)
}

func TestSaveSessionWritesPrivateFileInPrivateFolder(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "secrets")
	path := filepath.Join(dir, "upwork-session.json")

	require.NoError(t, upwork.SaveSession(path, sessionWithSecret()))

	fileInfo, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())
	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
}

func TestSaveSessionReadsBackEqual(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "upwork-session.json")
	want := upwork.Session{
		SavedAt: time.Date(2026, 12, 7, 15, 4, 5, 0, time.UTC),
		Cookies: []upwork.Cookie{
			{Name: "master_access_token", Value: "v2", Domain: ".upwork.com", Path: "/", Expires: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Secure: true, HTTPOnly: true},
			{Name: "visitor_id", Value: "v1", Domain: "upwork.com", Path: "/"},
		},
	}

	require.NoError(t, upwork.SaveSession(path, want))
	got, err := upwork.LoadSession(path, filepath.Join(dir, "missing-cache.json"))

	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestSaveSessionReplacesExistingFileWithoutLeftovers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "upwork-session.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"saved_at":"2020-01-01T00:00:00Z","cookies":[]}`), 0o644))
	want := sessionWithSecret()

	require.NoError(t, upwork.SaveSession(path, want))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	got, err := upwork.LoadSession(path, filepath.Join(t.TempDir(), "missing-cache.json"))
	require.NoError(t, err)
	assert.Equal(t, want, got)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "upwork-session.json", entries[0].Name())
}

func TestSaveSessionFailsWhenParentIsAFile(t *testing.T) {
	t.Parallel()
	blocker := filepath.Join(t.TempDir(), "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))

	err := upwork.SaveSession(filepath.Join(blocker, "upwork-session.json"), sessionWithSecret())

	assert.Error(t, err)
}

func TestSaveSessionErrorHidesCookieValue(t *testing.T) {
	t.Parallel()
	blocker := filepath.Join(t.TempDir(), "blocker")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))

	err := upwork.SaveSession(filepath.Join(blocker, "upwork-session.json"), sessionWithSecret())

	require.Error(t, err)
	assert.NotContains(t, err.Error(), sessionSecret)
}

func TestLoadSessionWithoutFilesReturnsErrNoSession(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	_, err := upwork.LoadSession(filepath.Join(dir, "login.json"), filepath.Join(dir, "cache.json"))

	assert.ErrorIs(t, err, upwork.ErrNoSession)
}

func TestLoadSessionPrefersNewerCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	cache := filepath.Join(dir, "cache.json")
	writeSessionFile(t, login, "2026-12-01T10:00:00Z", "login-value")
	writeSessionFile(t, cache, "2026-12-05T10:00:00Z", "cache-value")

	got, err := upwork.LoadSession(login, cache)

	require.NoError(t, err)
	assert.Equal(t, expectedSession(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), "cache-value"), got)
}

func TestLoadSessionPrefersNewerLogin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	cache := filepath.Join(dir, "cache.json")
	writeSessionFile(t, login, "2026-12-06T10:00:00Z", "login-value")
	writeSessionFile(t, cache, "2026-12-05T10:00:00Z", "cache-value")

	got, err := upwork.LoadSession(login, cache)

	require.NoError(t, err)
	assert.Equal(t, expectedSession(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC), "login-value"), got)
}

func TestLoadSessionUsesLoginWhenCacheIsMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	writeSessionFile(t, login, "2026-12-01T10:00:00Z", "login-value")

	got, err := upwork.LoadSession(login, filepath.Join(dir, "cache.json"))

	require.NoError(t, err)
	assert.Equal(t, expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"), got)
}

func TestLoadSessionUsesCacheWhenLoginIsMissing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache.json")
	writeSessionFile(t, cache, "2026-12-05T10:00:00Z", "cache-value")

	got, err := upwork.LoadSession(filepath.Join(dir, "login.json"), cache)

	require.NoError(t, err)
	assert.Equal(t, expectedSession(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), "cache-value"), got)
}

func TestLoadSessionSkipsBrokenCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	cache := filepath.Join(dir, "cache.json")
	writeSessionFile(t, login, "2026-12-01T10:00:00Z", "login-value")
	require.NoError(t, os.WriteFile(cache, []byte(`{"saved_at":"2026-12-09T10:00:00Z","cookies":[{"name"`), 0o600))

	got, err := upwork.LoadSession(login, cache)

	require.NoError(t, err)
	assert.Equal(t, expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"), got)
}

func TestLoadSessionSkipsUnreadableCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	cache := filepath.Join(dir, "cache-is-a-folder")
	writeSessionFile(t, login, "2026-12-01T10:00:00Z", "login-value")
	require.NoError(t, os.Mkdir(cache, 0o700))

	got, err := upwork.LoadSession(login, cache)

	require.NoError(t, err)
	assert.Equal(t, expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"), got)
}

func TestLoadSessionFailsOnBrokenLogin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	cache := filepath.Join(dir, "cache.json")
	require.NoError(t, os.WriteFile(login, []byte(`{"saved_at":"2026-12-01T10:00:00Z","cookies":[`), 0o600))
	writeSessionFile(t, cache, "2026-12-05T10:00:00Z", "cache-value")

	_, err := upwork.LoadSession(login, cache)

	require.Error(t, err)
	assert.NotErrorIs(t, err, upwork.ErrNoSession)
}

func TestLoadSessionBrokenLoginErrorHidesCookieValue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	content := fmt.Sprintf(`{"saved_at":"2026-12-01T10:00:00Z","cookies":[{"name":"master_access_token","value":%q,"domain":".upwork.com"`, sessionSecret)
	require.NoError(t, os.WriteFile(login, []byte(content), 0o600))

	_, err := upwork.LoadSession(login, filepath.Join(dir, "cache.json"))

	require.Error(t, err)
	assert.NotContains(t, err.Error(), sessionSecret)
}

func TestLoadSessionBrokenCacheLogHidesCookieValue(t *testing.T) {
	logs := captureGlobalLog(t)
	dir := t.TempDir()
	login := filepath.Join(dir, "login.json")
	cache := filepath.Join(dir, "cache.json")
	writeSessionFile(t, login, "2026-12-01T10:00:00Z", "login-value")
	content := fmt.Sprintf(`{"saved_at":"2026-12-09T10:00:00Z","cookies":[{"name":"master_access_token","value":%q`, sessionSecret)
	require.NoError(t, os.WriteFile(cache, []byte(content), 0o600))

	got, err := upwork.LoadSession(login, cache)

	require.NoError(t, err)
	require.Equal(t, expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"), got)
	assert.NotContains(t, logs.String(), sessionSecret)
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
