package upwork

import (
	"context"
	"fmt"
	"sync"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// ITab is one browser tab. Each method runs one browser command; the logic around the
// commands lives in Chrome and LoginOnTab, so tests can drive it with a fake tab.
type ITab interface {
	Navigate(ctx context.Context, url string) error
	// WaitFor returns when the JavaScript expression is true; a navigation interrupts it with an error.
	WaitFor(ctx context.Context, expression string) error
	HTML(ctx context.Context) (string, error)
	Location(ctx context.Context) (string, error)
	SetCookies(ctx context.Context, cookies []*network.CookieParam) error
	Cookies(ctx context.Context, urls []string) ([]*network.Cookie, error)
}

// chromedpTab drives a chromedp browser. The ctx of each call must come from the
// context that newChromedpTab returns.
type chromedpTab struct {
	start *browserStart
}

// browserStart starts the browser once and keeps the result. After a failed start,
// chromedp starts another browser on the next call and panics when both have exited
// ("close of closed channel"), so a failed start must fail every later call.
type browserStart struct {
	once sync.Once
	err  error
}

func (s *browserStart) run(ctx context.Context) error {
	s.once.Do(func() {
		if s.err != nil {
			return
		}
		if err := chromedp.Do(ctx); err != nil {
			s.err = fmt.Errorf("the browser did not start: %w", err)
		}
	})
	return s.err
}

// newChromedpTab prepares a browser with Chrome's sandbox on. The browser starts on the
// first call and stops with the returned cancel func.
func newChromedpTab(ctx context.Context, opts ...chromedp.ExecAllocatorOption) (context.Context, chromedpTab, context.CancelFunc) {
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, append(chromedp.DefaultExecAllocatorOptions[:], opts...)...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	return browserCtx, chromedpTab{start: &browserStart{}}, func() {
		cancelBrowser()
		cancelAlloc()
	}
}

func (t chromedpTab) Navigate(ctx context.Context, url string) error {
	if err := t.start.run(ctx); err != nil {
		return err
	}
	return chromedp.Do(ctx, chromedp.Navigate(url))
}

func (t chromedpTab) WaitFor(ctx context.Context, expression string) error {
	if err := t.start.run(ctx); err != nil {
		return err
	}
	_, err := chromedp.Run(ctx, chromedp.Poll[bool](expression, chromedp.WithPollingInterval(pollInterval), chromedp.WithPollingTimeout(0)))
	return err
}

func (t chromedpTab) HTML(ctx context.Context) (string, error) {
	if err := t.start.run(ctx); err != nil {
		return "", err
	}
	return chromedp.Run(ctx, chromedp.OuterHTML(chromedp.CSS("html")))
}

func (t chromedpTab) Location(ctx context.Context) (string, error) {
	if err := t.start.run(ctx); err != nil {
		return "", err
	}
	return chromedp.Run(ctx, chromedp.Location())
}

func (t chromedpTab) SetCookies(ctx context.Context, cookies []*network.CookieParam) error {
	if err := t.start.run(ctx); err != nil {
		return err
	}
	return chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		_, err := cdp.Call(ctx, target, network.SetCookies, network.SetCookiesParams{Cookies: cookies})
		return err
	}))
}

func (t chromedpTab) Cookies(ctx context.Context, urls []string) ([]*network.Cookie, error) {
	if err := t.start.run(ctx); err != nil {
		return nil, err
	}
	res, err := chromedp.Run(ctx, func(ctx context.Context, target *chromedp.Target) (network.GetCookiesResult, error) {
		return cdp.Call(ctx, target, network.GetCookies, network.GetCookiesParams{URLs: urls})
	})
	return res.Cookies, err
}
