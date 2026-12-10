package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const importSecret = "qa-import-master-token-7b3e"

// importFile writes a browser-exported session with one Upwork cookie, one Cloudflare
// bot-check cookie and one foreign cookie, and returns its path.
func importFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "session.json")
	body := `{"saved_at":"2026-12-10T18:00:00Z","cookies":[` +
		`{"name":"master_access_token","value":"` + importSecret + `","domain":".upwork.com","path":"/","secure":true,"http_only":true},` +
		`{"name":"cf_clearance","value":"cfx","domain":".upwork.com","path":"/"},` +
		`{"name":"NID","value":"g","domain":".google.com","path":"/"}]}`
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func TestUpworkImportInstallsOnlyTheUpworkCookies(t *testing.T) {
	loginFile := filepath.Join(t.TempDir(), "login.json")
	t.Setenv("JOBSEEKER_UPWORK_LOGIN_FILE", loginFile)

	code, stdout, stderr := runUpworkCaptured(t, chromeDeps, "import", importFile(t))

	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stdout, "1 cookies")
	data, err := os.ReadFile(loginFile)
	require.NoError(t, err)
	var s upwork.Session
	require.NoError(t, json.Unmarshal(data, &s))
	require.Len(t, s.Cookies, 1, "only the Upwork cookie is kept")
	assert.Equal(t, "master_access_token", s.Cookies[0].Name)
	assert.Equal(t, importSecret, s.Cookies[0].Value)
	info, err := os.Stat(loginFile)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestUpworkImportWithoutUpworkCookiesFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"saved_at":"2026-12-10T18:00:00Z","cookies":[{"name":"NID","value":"g","domain":".google.com","path":"/"}]}`), 0o600))
	t.Setenv("JOBSEEKER_UPWORK_LOGIN_FILE", filepath.Join(t.TempDir(), "login.json"))

	code, _, stderr := runUpworkCaptured(t, chromeDeps, "import", path)

	require.Equal(t, 1, code)
	assert.Contains(t, stderr, "no Upwork cookies")
}

func TestUpworkImportBadFileFails(t *testing.T) {
	t.Setenv("JOBSEEKER_UPWORK_LOGIN_FILE", filepath.Join(t.TempDir(), "login.json"))

	code, _, stderr := runUpworkCaptured(t, chromeDeps, "import", filepath.Join(t.TempDir(), "missing.json"))

	require.Equal(t, 1, code)
	assert.Contains(t, stderr, "cannot read the session file")
}
