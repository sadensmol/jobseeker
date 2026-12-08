package upwork_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const typedPassword = "qa-typed-password-41d0"

func TestNewRemoteChromeWithMissingBrowserFailsEveryCall(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-chrome")
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), missing)
	defer stop()

	frames, screenErr := tab.Screencast(ctx, upwork.ScreenSize{Width: 100, Height: 5000})

	require.Error(t, screenErr)
	assert.Nil(t, frames)
	assert.Contains(t, screenErr.Error(), "320x1920")
	for _, e := range []upwork.InputEvent{
		{Kind: upwork.InputClick, X: 1, Y: 2},
		{Kind: upwork.InputScroll, X: 1, Y: 2, DeltaY: 100},
		{Kind: upwork.InputText, Text: typedPassword},
		{Kind: upwork.InputKey, Key: "Enter"},
		{Kind: upwork.InputKey, Key: "Backspace"},
	} {
		err := tab.Input(ctx, e)

		require.Error(t, err, "input %s", e.Kind)
		assert.NotContains(t, err.Error(), typedPassword)
	}
}

func TestRemoteTabRefusesOtherKeysAndKindsBeforeTheBrowser(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-chrome")
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), missing)
	defer stop()

	keyErr := tab.Input(ctx, upwork.InputEvent{Kind: upwork.InputKey, Key: "F5"})
	kindErr := tab.Input(ctx, upwork.InputEvent{Kind: "drag"})

	require.Error(t, keyErr)
	assert.Contains(t, keyErr.Error(), "not allowed")
	require.Error(t, kindErr)
	assert.Contains(t, kindErr.Error(), "drag")
}
