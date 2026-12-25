package upwork_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	typedPassword = "qa-typed-password-41d0"
	fakeCDPDirEnv = "JOBSEEKER_QA_FAKE_CDP_DIR"
	fakeTargetID  = "QA-TARGET"
	fakeSessionID = "QA-SESSION"
	fakeFrameData = "qa-real-frame"
	fakeFrameID   = 7
)

// TestMain also runs this test binary as the fake Chrome that buildFakeCDPChrome starts.
func TestMain(m *testing.M) {
	if dir := os.Getenv(fakeCDPDirEnv); dir != "" {
		os.Exit(runFakeCDP(dir))
	}
	os.Exit(m.Run())
}

type cdpMessage struct {
	ID        int64  `json:"id,omitempty"`
	Method    string `json:"method,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Params    any    `json:"params,omitempty"`
	Result    any    `json:"result,omitempty"`
}

// runFakeCDP answers the DevTools protocol on the pipe that chromedp opens (fd 3 in,
// fd 4 out), logs every command in dir/cdp-log, and sends one frame after Page.startScreencast.
func runFakeCDP(dir string) int {
	in := os.NewFile(3, "cdp-in")
	out := os.NewFile(4, "cdp-out")
	logFile, err := os.OpenFile(filepath.Join(dir, "cdp-log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	send := func(m cdpMessage) error {
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		_, err = out.Write(append(raw, 0))
		return err
	}
	reader := bufio.NewReader(in)
	for {
		raw, err := reader.ReadBytes(0)
		if err != nil {
			return 0
		}
		var m cdpMessage
		if err := json.Unmarshal(raw[:len(raw)-1], &m); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		line, err := json.Marshal(cdpMessage{Method: m.Method, SessionID: m.SessionID, Params: m.Params})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if _, err := logFile.Write(append(line, '\n')); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		reply := cdpMessage{ID: m.ID, SessionID: m.SessionID, Result: map[string]any{}}
		switch m.Method {
		case "Browser.getVersion":
			reply.Result = map[string]any{"protocolVersion": "1.3", "product": "QA/1.0", "revision": "", "userAgent": "QA", "jsVersion": ""}
		case "Target.attachToTarget":
			reply.Result = map[string]any{"sessionId": fakeSessionID}
		case "Runtime.evaluate":
			reply.Result = map[string]any{"result": map[string]any{"type": "object", "className": "Window"}}
		}
		if err := send(reply); err != nil {
			return 0
		}
		var event cdpMessage
		switch m.Method {
		case "Target.setDiscoverTargets":
			if m.SessionID != "" {
				continue
			}
			event = cdpMessage{Method: "Target.targetCreated", Params: map[string]any{"targetInfo": map[string]any{
				"targetId": fakeTargetID, "type": "page", "title": "", "url": "about:blank", "attached": false, "canAccessOpener": false,
			}}}
		case "Page.startScreencast":
			event = cdpMessage{Method: "Page.screencastFrame", SessionID: m.SessionID, Params: map[string]any{
				"data":      base64.StdEncoding.EncodeToString([]byte(fakeFrameData)),
				"metadata":  map[string]any{"offsetTop": 0, "pageScaleFactor": 1, "deviceWidth": 390, "deviceHeight": 844, "scrollOffsetX": 0, "scrollOffsetY": 0},
				"sessionId": fakeFrameID,
			}}
		case "Browser.close":
			return 0
		default:
			continue
		}
		if err := send(event); err != nil {
			return 0
		}
	}
}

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
	self, err := filepath.Abs(os.Args[0])
	require.NoError(t, err)
	bin := filepath.Join(dir, "cdp-chrome")
	script := fmt.Sprintf("#!/bin/sh\nexec /usr/bin/env %s='%s' '%s' \"$@\"\n", fakeCDPDirEnv, dir, self)
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o755))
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
		assert.Equal(t, []byte(fakeFrameData), frame)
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

const (
	displayStopWait = 5 * time.Second
	displayPoll     = 20 * time.Millisecond
)

func fakeDisplay(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"chrome", "Xvfb", "xauth"} {
		script, err := os.ReadFile(filepath.Join("testdata", "qa-display", name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), script, 0o755))
	}
	t.Setenv("PATH", strings.Join([]string{dir, os.Getenv("PATH")}, string(os.PathListSeparator)))
	return dir, filepath.Join(dir, "chrome")
}

func readFake(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err, "the fake program did not write %s", name)
	return strings.TrimSpace(string(raw))
}

func envValue(env, key string) string {
	for _, line := range strings.Split(env, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func flagValue(fields []string, flag string) string {
	for i, f := range fields {
		if f == flag && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

func TestRemoteChromeStartsAWindowedChromeOnAPrivateScreen(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	defer stop()

	navErr := tab.Navigate(ctx, "about:blank")

	require.Error(t, navErr, "the fake Chrome cannot serve a page")
	for _, arg := range strings.Split(readFake(t, dir, "chrome-args"), "\n") {
		assert.False(t, strings.HasPrefix(arg, "--headless"), "Chrome got %s", arg)
		assert.False(t, strings.HasPrefix(arg, "--enable-automation"), "Chrome got %s", arg)
	}
	xvfb := strings.Fields(readFake(t, dir, "xvfb-args"))
	require.NotEmpty(t, xvfb)
	display := xvfb[0]
	assert.True(t, strings.HasPrefix(display, ":"), "Xvfb display %q", display)
	assert.Contains(t, strings.Join(xvfb, " "), "-nolisten tcp")
	assert.Contains(t, strings.Join(xvfb, " "), "-nolisten local")
	authFile := flagValue(xvfb, "-auth")
	require.NotEmpty(t, authFile, "Xvfb runs without an auth file")
	chromeEnv := readFake(t, dir, "chrome-env")
	assert.Equal(t, display, envValue(chromeEnv, "DISPLAY"))
	assert.Equal(t, authFile, envValue(chromeEnv, "XAUTHORITY"))
	info, err := os.Stat(authFile)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	assert.Positive(t, info.Size())
}

func TestRemoteChromeStopStopsTheScreenAndRemovesItsAuthFile(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	require.Error(t, tab.Navigate(ctx, "about:blank"))
	pid, err := strconv.Atoi(readFake(t, dir, "xvfb-pid"))
	require.NoError(t, err)
	authFile := flagValue(strings.Fields(readFake(t, dir, "xvfb-args")), "-auth")
	require.NotEmpty(t, authFile)
	require.NoError(t, syscall.Kill(pid, 0), "the screen stopped before the login ended")

	stop()

	assert.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }, displayStopWait, displayPoll)
	assert.Eventually(t, func() bool {
		_, err := os.Stat(authFile)
		return errors.Is(err, os.ErrNotExist)
	}, displayStopWait, displayPoll)
}

func TestRemoteChromeWithoutAScreenNeverStartsChrome(t *testing.T) {
	dir, chrome := fakeDisplay(t)
	require.NoError(t, os.Remove(filepath.Join(dir, "Xvfb")))
	t.Setenv("PATH", dir)
	ctx, tab, stop := upwork.NewRemoteChrome(context.Background(), chrome)
	defer stop()

	_, screenErr := tab.Screencast(ctx, upwork.ScreenSize{Width: 390, Height: 844})

	require.Error(t, screenErr)
	assert.Contains(t, screenErr.Error(), "cannot set the browser screen to 390x844")
	_, err := os.Stat(filepath.Join(dir, "chrome-args"))
	assert.ErrorIs(t, err, os.ErrNotExist, "Chrome started without a screen")
}
