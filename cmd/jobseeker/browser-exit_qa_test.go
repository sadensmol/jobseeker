package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/stretchr/testify/assert"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

var errBrowserKilled = errors.New("browser process exited: signal: killed")

// dyingTab ends the browser context on the first page wait, as chromedp does when the
// browser process dies.
type dyingTab struct {
	killBrowser context.CancelFunc
}

func (d dyingTab) Navigate(context.Context, string) error { return nil }

func (d dyingTab) WaitFor(context.Context, string) error {
	d.killBrowser()
	return fmt.Errorf("%w: %w", errBrowserKilled, context.Canceled)
}

func (d dyingTab) HTML(context.Context) (string, error) { return "", nil }

func (d dyingTab) Location(context.Context) (string, error) { return "", nil }

func (d dyingTab) SetCookies(context.Context, []*network.CookieParam) error { return nil }

func (d dyingTab) Cookies(context.Context, []string) ([]*network.Cookie, error) { return nil, nil }

func TestSearchPrintsBrowserExitCauseWhenBrowserDies(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	deps := upworkDeps{newBrowser: func(ctx context.Context, _ string) (upwork.IBrowser, context.CancelFunc) {
		browserCtx, cancel := context.WithCancel(ctx)
		return upwork.NewChromeOnTab(browserCtx, dyingTab{killBrowser: cancel}, 5*time.Second), cancel
	}}

	code, stdout, stderr := runUpworkCaptured(t, deps, "search")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "browser process exited: signal: killed")
	assert.NotContains(t, stderr, "no job tiles and no login link in")
	assert.NotContains(t, stderr, loginMessage)
	assert.NotContains(t, stderr, cookieSecret)
	assert.Empty(t, stdout)
	_, err := os.Stat(filepath.Join(dir, "data", "upwork-session.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}
