package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSearchOnPageWithOnlyAbsoluteLoginLinkAsksForLogin(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	page := `<html><body><a href="https://www.upwork.com/ab/account-security/login?redir=%2Fnx%2Fsearch%2Fjobs%2F">Log in</a></body></html>`
	starts := &browserStarts{browser: &cliBrowser{page: page}}

	code, stdout, stderr := runUpworkCaptured(t, starts.deps(), "search")

	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, loginMessage)
	assert.Empty(t, stdout)
	_, err := os.Stat(filepath.Join(dir, "data", "upwork-session.json"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}
