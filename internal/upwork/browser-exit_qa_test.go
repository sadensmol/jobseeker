package upwork_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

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
