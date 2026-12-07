package upwork

import (
	"context"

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
type chromedpTab struct{}

// newChromedpTab prepares a browser with Chrome's sandbox on. The browser starts on the
// first call and stops with the returned cancel func.
func newChromedpTab(ctx context.Context, opts ...chromedp.ExecAllocatorOption) (context.Context, ITab, context.CancelFunc) {
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, append(chromedp.DefaultExecAllocatorOptions[:], opts...)...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	return browserCtx, chromedpTab{}, func() {
		cancelBrowser()
		cancelAlloc()
	}
}

func (chromedpTab) Navigate(ctx context.Context, url string) error {
	return chromedp.Do(ctx, chromedp.Navigate(url))
}

func (chromedpTab) WaitFor(ctx context.Context, expression string) error {
	_, err := chromedp.Run(ctx, chromedp.Poll[bool](expression, chromedp.WithPollingInterval(pollInterval), chromedp.WithPollingTimeout(0)))
	return err
}

func (chromedpTab) HTML(ctx context.Context) (string, error) {
	return chromedp.Run(ctx, chromedp.OuterHTML(chromedp.CSS("html")))
}

func (chromedpTab) Location(ctx context.Context) (string, error) {
	return chromedp.Run(ctx, chromedp.Location())
}

func (chromedpTab) SetCookies(ctx context.Context, cookies []*network.CookieParam) error {
	return chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, network.SetCookies, network.SetCookiesParams{Cookies: cookies})
		return err
	}))
}

func (chromedpTab) Cookies(ctx context.Context, urls []string) ([]*network.Cookie, error) {
	res, err := chromedp.Run(ctx, func(ctx context.Context, t *chromedp.Target) (network.GetCookiesResult, error) {
		return cdp.Call(ctx, t, network.GetCookies, network.GetCookiesParams{URLs: urls})
	})
	return res.Cookies, err
}
