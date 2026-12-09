package upwork

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/rs/zerolog/log"
)

const (
	screenQuality = 60
	minScreenSide = 320
	maxScreenSide = 1920
	stopTimeout   = 2 * time.Second
	windowWidth   = 1280
	windowHeight  = 900
	// frameBuffer keeps the newest frames for a slow page; older frames are dropped.
	frameBuffer = 2
)

// IRemoteTab is a browser tab that the owner sees and drives through the login page.
type IRemoteTab interface {
	ITab
	// Screencast sends the tab's screen as JPEG frames until ctx ends; then it closes the channel.
	Screencast(ctx context.Context, size ScreenSize) (<-chan []byte, error)
	Input(ctx context.Context, e InputEvent) error
}

type ScreenSize struct {
	Width, Height int
}

// clamp keeps each side between the phone and the desktop size.
func (s ScreenSize) clamp() ScreenSize {
	return ScreenSize{Width: min(max(s.Width, minScreenSide), maxScreenSide), Height: min(max(s.Height, minScreenSide), maxScreenSide)}
}

type InputKind string

const (
	InputClick  InputKind = "click"
	InputScroll InputKind = "scroll"
	InputText   InputKind = "text"
	InputKey    InputKind = "key"
)

type InputEvent struct {
	Kind   InputKind
	X, Y   float64
	DeltaY float64
	Text   string
	Key    string
}

type remoteKey struct {
	code        string
	virtualCode int64
	text        string
}

// remoteKeys are the only keys the owner can press; everything else arrives as text.
var remoteKeys = map[string]remoteKey{
	"Enter":      {code: "Enter", virtualCode: 13, text: "\r"},
	"Backspace":  {code: "Backspace", virtualCode: 8},
	"Tab":        {code: "Tab", virtualCode: 9},
	"Escape":     {code: "Escape", virtualCode: 27},
	"Delete":     {code: "Delete", virtualCode: 46},
	"ArrowLeft":  {code: "ArrowLeft", virtualCode: 37},
	"ArrowUp":    {code: "ArrowUp", virtualCode: 38},
	"ArrowRight": {code: "ArrowRight", virtualCode: 39},
	"ArrowDown":  {code: "ArrowDown", virtualCode: 40},
}

// NewRemoteChrome prepares a normal Chrome window at execPath (empty: search PATH) on a
// private virtual screen, with Chrome's sandbox on, as browserUser when root. Calls on the
// tab take the returned context. The screen starts now; Chrome starts on the first call.
// The returned cancel func stops Chrome and the screen. When the screen cannot start,
// Chrome never starts and every call fails with that cause.
func NewRemoteChrome(ctx context.Context, execPath string) (context.Context, IRemoteTab, context.CancelFunc) {
	opts, removeProfile := chromeOptions(ctx, execPath, systemOS)
	screen, screenErr := startDisplay(ctx, systemOS)
	if screenErr == nil {
		opts = append(opts,
			chromedp.Flag("headless", false),
			chromedp.Flag("hide-scrollbars", false),
			chromedp.Flag("mute-audio", false),
			chromedp.Flag("enable-automation", false),
			chromedp.WindowSize(windowWidth, windowHeight),
			chromedp.Env(screen.env()...),
		)
	}
	browserCtx, tab, cancel := newChromedpTab(ctx, opts...)
	if screenErr != nil {
		tab.start.err = fmt.Errorf("cannot start the virtual screen: %w", screenErr)
	}
	return browserCtx, chromedpRemoteTab{chromedpTab: tab}, func() {
		cancel()
		if screen != nil {
			screen.stop()
		}
		removeProfile()
	}
}

type chromedpRemoteTab struct {
	chromedpTab
}

func (t chromedpRemoteTab) Screencast(ctx context.Context, size ScreenSize) (<-chan []byte, error) {
	size = size.clamp()
	if err := t.start.run(ctx); err != nil {
		return nil, fmt.Errorf("cannot set the browser screen to %dx%d: %w", size.Width, size.Height, err)
	}
	if _, err := chromedp.Call(ctx, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
		Width:             int64(size.Width),
		Height:            int64(size.Height),
		DeviceScaleFactor: 1,
	}); err != nil {
		return nil, fmt.Errorf("cannot set the browser screen to %dx%d: %w", size.Width, size.Height, err)
	}
	events := chromedp.Events(ctx, page.ScreencastFrame)
	quality := int64(screenQuality)
	if _, err := chromedp.Call(ctx, page.StartScreencast, page.StartScreencastParams{
		Format:    page.StartScreencastFormatJpeg,
		Quality:   &quality,
		MaxWidth:  int64(size.Width),
		MaxHeight: int64(size.Height),
	}); err != nil {
		return nil, fmt.Errorf("cannot start the browser screen stream: %w", err)
	}
	frames := make(chan []byte, frameBuffer)
	go func() {
		defer close(frames)
		for ev, err := range events {
			if err != nil {
				log.Ctx(ctx).Debug().Err(err).Msgf("the browser screen stream ended")
				break
			}
			if _, err := chromedp.Call(ctx, page.ScreencastFrameAck, page.ScreencastFrameAckParams{SessionID: ev.SessionID}); err != nil {
				log.Ctx(ctx).Debug().Err(err).Msgf("cannot confirm screen frame %d", ev.SessionID)
			}
			keepNewest(frames, ev.Data)
		}
		// ctx has ended; the browser may still run and keep streaming
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
		defer cancel()
		if _, err := chromedp.Call(stopCtx, page.StopScreencast, cdp.Empty{}); err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("cannot stop the browser screen stream")
		}
	}()
	return frames, nil
}

// keepNewest puts frame into frames without waiting for the page. When the page lags and
// frames is full, it drops the oldest frame: the newest one shows the current screen, and
// Chrome may send no further frame while the screen stays still.
func keepNewest(frames chan []byte, frame []byte) {
	select {
	case frames <- frame:
		return
	default:
	}
	select {
	case <-frames:
	default:
	}
	// this goroutine is the only sender, so the slot freed above is still free
	frames <- frame
}

func (t chromedpRemoteTab) Input(ctx context.Context, e InputEvent) error {
	if e.Kind == InputKey {
		if _, ok := remoteKeys[e.Key]; !ok {
			return fmt.Errorf("the key %q is not allowed", e.Key)
		}
	}
	if !slices.Contains([]InputKind{InputClick, InputScroll, InputText, InputKey}, e.Kind) {
		return fmt.Errorf("unknown input kind %q", e.Kind)
	}
	if err := t.start.run(ctx); err != nil {
		return fmt.Errorf("cannot pass a %s to the browser: %w", e.Kind, err)
	}
	switch e.Kind {
	case InputClick:
		for _, t := range []input.DispatchMouseEventType{input.DispatchMouseEventTypeMousePressed, input.DispatchMouseEventTypeMouseReleased} {
			if _, err := chromedp.Call(ctx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
				Type: t, X: e.X, Y: e.Y, Button: input.MouseButtonLeft, ClickCount: 1,
			}); err != nil {
				return fmt.Errorf("cannot click at %v,%v: %w", e.X, e.Y, err)
			}
		}
		return nil
	case InputScroll:
		if _, err := chromedp.Call(ctx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
			Type: input.DispatchMouseEventTypeMouseWheel, X: e.X, Y: e.Y, DeltaY: e.DeltaY,
		}); err != nil {
			return fmt.Errorf("cannot scroll at %v,%v: %w", e.X, e.Y, err)
		}
		return nil
	case InputText:
		if _, err := chromedp.Call(ctx, input.InsertText, input.InsertTextParams{Text: e.Text}); err != nil {
			return fmt.Errorf("cannot type %d characters: %w", len([]rune(e.Text)), err)
		}
		return nil
	case InputKey:
		return pressKey(ctx, e.Key)
	}
	return fmt.Errorf("unknown input kind %q", e.Kind)
}

func pressKey(ctx context.Context, name string) error {
	key, ok := remoteKeys[name]
	if !ok {
		return fmt.Errorf("the key %q is not allowed", name)
	}
	down := input.DispatchKeyEventTypeRawKeyDown
	if key.text != "" {
		down = input.DispatchKeyEventTypeKeyDown
	}
	for _, p := range []input.DispatchKeyEventParams{
		{Type: down, Key: name, Code: key.code, WindowsVirtualKeyCode: key.virtualCode, Text: key.text},
		{Type: input.DispatchKeyEventTypeKeyUp, Key: name, Code: key.code, WindowsVirtualKeyCode: key.virtualCode},
	} {
		if _, err := chromedp.Call(ctx, input.DispatchKeyEvent, p); err != nil {
			return fmt.Errorf("cannot press %s: %w", name, err)
		}
	}
	return nil
}
