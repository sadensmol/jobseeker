package upwork_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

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

func TestLoadSessionReturnsTheNewerReadableFile(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		loginAt string
		cacheAt string
		cache   func(t *testing.T, path string)
		want    upwork.Session
	}{
		"newer cache": {
			loginAt: "2026-12-01T10:00:00Z",
			cacheAt: "2026-12-05T10:00:00Z",
			want:    expectedSession(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), "cache-value"),
		},
		"newer login": {
			loginAt: "2026-12-06T10:00:00Z",
			cacheAt: "2026-12-05T10:00:00Z",
			want:    expectedSession(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC), "login-value"),
		},
		"cache missing": {
			loginAt: "2026-12-01T10:00:00Z",
			want:    expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"),
		},
		"login missing": {
			cacheAt: "2026-12-05T10:00:00Z",
			want:    expectedSession(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), "cache-value"),
		},
		"broken cache": {
			loginAt: "2026-12-01T10:00:00Z",
			cache: func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, []byte(`{"saved_at":"2026-12-09T10:00:00Z","cookies":[{"name"`), 0o600))
			},
			want: expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"),
		},
		"unreadable cache": {
			loginAt: "2026-12-01T10:00:00Z",
			cache: func(t *testing.T, path string) {
				require.NoError(t, os.Mkdir(path, 0o700))
			},
			want: expectedSession(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "login-value"),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			login := filepath.Join(dir, "login.json")
			cache := filepath.Join(dir, "cache.json")
			if tc.loginAt != "" {
				writeSessionFile(t, login, tc.loginAt, "login-value")
			}
			if tc.cacheAt != "" {
				writeSessionFile(t, cache, tc.cacheAt, "cache-value")
			}
			if tc.cache != nil {
				tc.cache(t, cache)
			}

			got, err := upwork.LoadSession(login, cache)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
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
