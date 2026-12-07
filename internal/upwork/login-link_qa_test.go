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
