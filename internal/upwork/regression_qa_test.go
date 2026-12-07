package upwork_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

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

func TestSaveSessionOntoFolderFailsWithoutLeftovers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "upwork-session.json")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "keep"), 0o700))

	err := upwork.SaveSession(target, sessionWithSecret())

	require.Error(t, err)
	assert.NotContains(t, err.Error(), sessionSecret)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "upwork-session.json", entries[0].Name())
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
