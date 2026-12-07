package upwork_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
