package tests

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/chromedp/cdproto/network"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	UpworkLoginPage     = "https://www.upwork.com/ab/account-security/login"
	UpworkLoggedInPage  = "https://www.upwork.com/nx/find-work/best-matches"
	UpworkSessionSecret = "qa-upwork-session-secret-5b81"
	upworkAppPage       = `<html><body><h1>Find work</h1></body></html>`
)

// FakeFrame is the screen image every fake tab streams.
var FakeFrame = []byte{0xff, 0xd8, 0xff, 0xe0, 'q', 'a', '-', 'f', 'r', 'a', 'm', 'e'}

// remoteKeys are the keys a real board tab accepts; it refuses every other key.
var remoteKeys = []string{"Enter", "Backspace", "Tab", "Escape", "Delete", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"}

// FakeUpworkTabs starts fake board browser tabs in place of headless Chrome.
type FakeUpworkTabs struct {
	mu   sync.Mutex
	tabs []*FakeUpworkTab
}

func NewFakeUpworkTabs() *FakeUpworkTabs {
	return &FakeUpworkTabs{}
}

// New has the signature of app.BotData.NewUpworkTab.
func (f *FakeUpworkTabs) New(ctx context.Context) (context.Context, upwork.IRemoteTab, context.CancelFunc) {
	tabCtx, cancel := context.WithCancel(ctx)
	tab := &FakeUpworkTab{}
	f.mu.Lock()
	f.tabs = append(f.tabs, tab)
	f.mu.Unlock()
	return tabCtx, tab, func() {
		tab.close()
		cancel()
	}
}

// Started returns the tabs started so far, oldest first.
func (f *FakeUpworkTabs) Started() []*FakeUpworkTab {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.tabs)
}

// FakeUpworkTab shows the Upwork login page until LogIn, then a logged-in Upwork page.
type FakeUpworkTab struct {
	mu        sync.Mutex
	loggedIn  bool
	closed    bool
	navigated []string
	sizes     []upwork.ScreenSize
	inputs    []upwork.InputEvent
}

// LogIn acts as the owner who finished the login in the board browser.
func (t *FakeUpworkTab) LogIn() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loggedIn = true
}

func (t *FakeUpworkTab) Closed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

func (t *FakeUpworkTab) Navigated() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.navigated)
}

func (t *FakeUpworkTab) Sizes() []upwork.ScreenSize {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.sizes)
}

func (t *FakeUpworkTab) Inputs() []upwork.InputEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.inputs)
}

func (t *FakeUpworkTab) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
}

func (t *FakeUpworkTab) Navigate(_ context.Context, url string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.navigated = append(t.navigated, url)
	return nil
}

func (t *FakeUpworkTab) WaitFor(context.Context, string) error {
	return nil
}

func (t *FakeUpworkTab) HTML(context.Context) (string, error) {
	return upworkAppPage, nil
}

func (t *FakeUpworkTab) Location(context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.loggedIn {
		return UpworkLoggedInPage, nil
	}
	return UpworkLoginPage, nil
}

func (t *FakeUpworkTab) SetCookies(context.Context, []*network.CookieParam) error {
	return nil
}

func (t *FakeUpworkTab) Cookies(context.Context, []string) ([]*network.Cookie, error) {
	return []*network.Cookie{
		{Name: "master_access_token", Value: UpworkSessionSecret, Domain: ".upwork.com", Path: "/", Session: true, Secure: true, HTTPOnly: true},
		{Name: "NID", Value: "g1", Domain: ".google.com", Path: "/", Session: true},
	}, nil
}

// Screencast sends one frame and closes the channel when ctx ends, as the real tab does.
func (t *FakeUpworkTab) Screencast(ctx context.Context, size upwork.ScreenSize) (<-chan []byte, error) {
	t.mu.Lock()
	t.sizes = append(t.sizes, size)
	t.mu.Unlock()
	frames := make(chan []byte, 1)
	frames <- FakeFrame
	go func() {
		<-ctx.Done()
		close(frames)
	}()
	return frames, nil
}

func (t *FakeUpworkTab) Input(_ context.Context, e upwork.InputEvent) error {
	if e.Kind == upwork.InputKey && !slices.Contains(remoteKeys, e.Key) {
		return fmt.Errorf("key %q is not allowed", e.Key)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.inputs = append(t.inputs, e)
	return nil
}
