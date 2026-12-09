package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGoodSearchPostsNoNotice(t *testing.T) {
	dir := t.TempDir()
	setUpworkEnv(t, dir)
	writeLoginFile(t, dir)
	notices := &noticeRecorder{}

	code, _, stderr := runUpworkCaptured(t, noticeDeps(&cliBrowser{page: twoJobsPage}, notices), "search")

	require.Equal(t, 0, code, stderr)
	assert.Empty(t, notices.sent())
}

func TestNotifySlackWithoutSlackKeysPostsNothing(t *testing.T) {
	setUpworkEnv(t, t.TempDir())

	assert.NoError(t, notifySlack(context.Background(), loginNotice))
}

func TestNotifySlackFailsWhenTheUpworkSettingsCannotLoad(t *testing.T) {
	setUpworkEnv(t, t.TempDir())
	t.Setenv("JOBSEEKER_UPWORK_QUERIES", "")

	err := notifySlack(context.Background(), loginNotice)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "JOBSEEKER_UPWORK_QUERIES")
}
