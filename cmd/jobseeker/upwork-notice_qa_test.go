package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	loginNotice = "Upwork needs a new login: run /upwork connect."
	oldLogin    = "make upwork-login"
)

type noticeRecorder struct {
	mu    sync.Mutex
	err   error
	texts []string
}

func (r *noticeRecorder) notify(_ context.Context, text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.texts = append(r.texts, text)
	return r.err
}

func (r *noticeRecorder) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.texts)
}

func noticeDeps(browser *cliBrowser, notices *noticeRecorder) upworkDeps {
	deps := (&browserStarts{browser: browser}).deps()
	deps.notify = notices.notify
	return deps
}

func TestSearchWithoutLoginPostsTheNotice(t *testing.T) {
	setUpworkEnv(t, t.TempDir())
	notices := &noticeRecorder{}

	code, stdout, stderr := runUpworkCaptured(t, noticeDeps(&cliBrowser{page: twoJobsPage}, notices), "search")

	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "/upwork connect")
	assert.NotContains(t, stderr, oldLogin)
	assert.Equal(t, []string{loginNotice}, notices.sent())
}

func TestSearchOnLoggedOutPagePostsTheNotice(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	notices := &noticeRecorder{}

	code, stdout, stderr := runUpworkCaptured(t, noticeDeps(&cliBrowser{page: loggedOutPage}, notices), "search")

	assert.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "/upwork connect")
	assert.NotContains(t, stderr, cookieSecret)
	assert.Equal(t, []string{loginNotice}, notices.sent())
}

func TestSearchKeepsExitOneWhenTheNoticeFails(t *testing.T) {
	setUpworkEnv(t, t.TempDir())
	notices := &noticeRecorder{err: errors.New("slack: channel_not_found")}

	code, stdout, stderr := runUpworkCaptured(t, noticeDeps(&cliBrowser{page: twoJobsPage}, notices), "search")

	require.Equal(t, 1, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "/upwork connect")
	assert.Equal(t, []string{loginNotice}, notices.sent())
}
