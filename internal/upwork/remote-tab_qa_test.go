package upwork_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

type cdpCommand struct {
	Method    string         `json:"method"`
	SessionID string         `json:"sessionId"`
	Params    map[string]any `json:"params"`
}

func buildFakeCDPChrome(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "cdp-chrome")
	out, err := exec.Command("go", "build", "-o", bin, "./testdata/qa-display/fakecdp").CombinedOutput()
	require.NoError(t, err, string(out))
	return bin
}

func cdpCommands(t *testing.T, dir, method string) []cdpCommand {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "cdp-log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	var found []cdpCommand
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var c cdpCommand
		require.NoError(t, json.Unmarshal([]byte(line), &c))
		if c.Method == method {
			found = append(found, c)
		}
	}
	return found
}

func TestRemoteChromeStreamsTheScreenAndPassesInputToTheBrowser(t *testing.T) {
	dir, _ := fakeDisplay(t)
	chrome := buildFakeCDPChrome(t, dir)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	defer stop()
	require.NoError(t, tab.SetCookies(ctx, nil), "the browser starts on the login's context, as LoginOnTab does")
	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()

	frames, err := tab.Screencast(streamCtx, upwork.ScreenSize{Width: 100, Height: 5000})
	require.NoError(t, err)
	select {
	case frame := <-frames:
		assert.Equal(t, []byte("qa-real-frame"), frame)
	case <-time.After(displayStopWait):
		require.Fail(t, "no screen frame")
	}
	for _, e := range []upwork.InputEvent{
		{Kind: upwork.InputClick, X: 10, Y: 20},
		{Kind: upwork.InputScroll, X: 5, Y: 6, DeltaY: 120},
		{Kind: upwork.InputText, Text: "owner@example.com"},
		{Kind: upwork.InputKey, Key: "Enter"},
		{Kind: upwork.InputKey, Key: "Backspace"},
	} {
		require.NoError(t, tab.Input(ctx, e), "input %s", e.Kind)
	}

	metrics := cdpCommands(t, dir, "Emulation.setDeviceMetricsOverride")
	require.Len(t, metrics, 1)
	assert.InDelta(t, 320, metrics[0].Params["width"], 0)
	assert.InDelta(t, 1920, metrics[0].Params["height"], 0)
	screencast := cdpCommands(t, dir, "Page.startScreencast")
	require.Len(t, screencast, 1)
	assert.Equal(t, "jpeg", screencast[0].Params["format"])
	assert.InDelta(t, 320, screencast[0].Params["maxWidth"], 0)
	assert.InDelta(t, 1920, screencast[0].Params["maxHeight"], 0)
	assert.Eventually(t, func() bool { return len(cdpCommands(t, dir, "Page.screencastFrameAck")) == 1 }, displayStopWait, displayPoll)
	mouse := cdpCommands(t, dir, "Input.dispatchMouseEvent")
	require.Len(t, mouse, 3)
	for i, want := range []map[string]any{
		{"type": "mousePressed", "x": 10.0, "y": 20.0, "button": "left", "clickCount": 1.0},
		{"type": "mouseReleased", "x": 10.0, "y": 20.0, "button": "left", "clickCount": 1.0},
		{"type": "mouseWheel", "x": 5.0, "y": 6.0, "deltaY": 120.0},
	} {
		for k, v := range want {
			assert.Equal(t, v, mouse[i].Params[k], "mouse event %d %s", i, k)
		}
	}
	text := cdpCommands(t, dir, "Input.insertText")
	require.Len(t, text, 1)
	assert.Equal(t, "owner@example.com", text[0].Params["text"])
	keys := cdpCommands(t, dir, "Input.dispatchKeyEvent")
	require.Len(t, keys, 4)
	for i, want := range []map[string]any{
		{"type": "keyDown", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13.0, "text": "\r"},
		{"type": "keyUp", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13.0},
		{"type": "rawKeyDown", "key": "Backspace", "code": "Backspace", "windowsVirtualKeyCode": 8.0},
		{"type": "keyUp", "key": "Backspace", "code": "Backspace", "windowsVirtualKeyCode": 8.0},
	} {
		for k, v := range want {
			assert.Equal(t, v, keys[i].Params[k], "key event %d %s", i, k)
		}
	}

	stopStream()

	assert.Eventually(t, func() bool {
		select {
		case _, ok := <-frames:
			return !ok
		default:
			return false
		}
	}, displayStopWait, displayPoll)
	assert.Eventually(t, func() bool { return len(cdpCommands(t, dir, "Page.stopScreencast")) == 1 }, displayStopWait, displayPoll)
}

func TestRemoteChromeWithoutAScreenFailsEveryTabCallWithTheScreenCause(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), filepath.Join(t.TempDir(), "no-such-chrome"))
	defer stop()

	_, htmlErr := tab.HTML(ctx)
	_, locationErr := tab.Location(ctx)
	_, cookiesErr := tab.Cookies(ctx, []string{"https://www.upwork.com"})
	for name, err := range map[string]error{
		"navigate":    tab.Navigate(ctx, "https://www.upwork.com/ab/account-security/login"),
		"wait":        tab.WaitFor(ctx, "true"),
		"html":        htmlErr,
		"location":    locationErr,
		"set cookies": tab.SetCookies(ctx, nil),
		"cookies":     cookiesErr,
		"input":       tab.Input(ctx, upwork.InputEvent{Kind: upwork.InputClick, X: 1, Y: 1}),
	} {
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "virtual screen", name)
	}
}

func TestRemoteChromeWhoseScreenStopsAtStartNeverStartsChrome(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Xvfb"), []byte("#!/bin/sh\necho 'Fatal server error: no screens' >&2\nexit 1\n"), 0o755))
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	defer stop()

	err := tab.Navigate(ctx, "about:blank")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "virtual screen")
	_, statErr := os.Stat(filepath.Join(dir, "chrome-args"))
	assert.ErrorIs(t, statErr, os.ErrNotExist, "Chrome started without a screen")
}
