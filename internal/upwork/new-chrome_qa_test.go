package upwork_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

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
