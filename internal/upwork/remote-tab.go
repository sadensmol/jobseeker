package upwork

import (
	"context"

	"github.com/chromedp/cdproto/network"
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

// NewRemoteChrome prepares a headless browser tab at execPath (empty: search PATH) with
// Chrome's sandbox on, as browserUser when root. Calls on the tab take the returned context.
func NewRemoteChrome(ctx context.Context, execPath string) (context.Context, IRemoteTab, context.CancelFunc) {
	// contract stub: the chromedp tab comes with the implementation
	return ctx, stubRemoteTab{}, func() {}
}

type stubRemoteTab struct{}

func (stubRemoteTab) Navigate(context.Context, string) error { return nil }

func (stubRemoteTab) WaitFor(context.Context, string) error { return nil }

func (stubRemoteTab) HTML(context.Context) (string, error) { return "", nil }

func (stubRemoteTab) Location(context.Context) (string, error) { return "", nil }

func (stubRemoteTab) SetCookies(context.Context, []*network.CookieParam) error { return nil }

func (stubRemoteTab) Cookies(context.Context, []string) ([]*network.Cookie, error) { return nil, nil }

func (stubRemoteTab) Screencast(context.Context, ScreenSize) (<-chan []byte, error) {
	frames := make(chan []byte)
	close(frames)
	return frames, nil
}

func (stubRemoteTab) Input(context.Context, InputEvent) error { return nil }
