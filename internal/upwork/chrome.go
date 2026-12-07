package upwork

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

const pageTimeout = 60 * time.Second

// pageReady is true once Upwork shows job tiles or a login link.
const pageReady = `document.querySelector('article[data-test~="JobTile"], a[href="/ab/account-security/login"]') !== null`

// Chrome is a headless browser that runs the Upwork search.
type Chrome struct {
	ctx context.Context
}

// NewChrome prepares a headless browser at execPath (empty: search PATH). The browser
// starts on the first call and stops with the returned cancel func.
func NewChrome(ctx context.Context, execPath string) (*Chrome, context.CancelFunc) {
	// the container runs as a non-root user without the namespaces the sandbox needs
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.NoSandbox)
	if execPath != "" {
		opts = append(opts, chromedp.ExecPath(execPath))
	}
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	return &Chrome{ctx: browserCtx}, func() {
		cancelBrowser()
		cancelAlloc()
	}
}

// SetCookies runs first, on the browser context without a timeout, so the browser
// outlives each page timeout.
func (c *Chrome) SetCookies(_ context.Context, cookies []Cookie) error {
	params := make([]*network.CookieParam, 0, len(cookies))
	for _, cookie := range cookies {
		params = append(params, sessionCookie(cookie).toParam())
	}
	err := chromedp.Do(c.ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, network.SetCookies, network.SetCookiesParams{Cookies: params})
		return err
	}))
	if err != nil {
		return fmt.Errorf("cannot set the cookies in the browser: %w", err)
	}
	return nil
}

func (c *Chrome) Open(_ context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(c.ctx, pageTimeout)
	defer cancel()
	if err := chromedp.Do(ctx, chromedp.Navigate(url)); err != nil {
		return "", fmt.Errorf("cannot open %s: %w", url, err)
	}
	if err := waitReady(ctx); err != nil {
		return "", fmt.Errorf("cannot load %s: %w", url, err)
	}
	page, err := chromedp.Run(ctx, chromedp.OuterHTML(chromedp.CSS("html")))
	if err != nil {
		return "", fmt.Errorf("cannot read %s: %w", url, err)
	}
	return page, nil
}

// waitReady polls again after a reload, because the bot check can reload the page and a
// poll does not survive a navigation.
func waitReady(ctx context.Context) error {
	for {
		_, err := chromedp.Run(ctx, chromedp.Poll[bool](pageReady, chromedp.WithPollingInterval(500*time.Millisecond), chromedp.WithPollingTimeout(0)))
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no job tiles and no login link in %s: %w", pageTimeout, ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *Chrome) Cookies(_ context.Context) ([]Cookie, error) {
	return upworkCookies(c.ctx)
}

func upworkCookies(ctx context.Context) ([]Cookie, error) {
	res, err := chromedp.Run(ctx, func(ctx context.Context, t *chromedp.Target) (network.GetCookiesResult, error) {
		return cdp.Call(ctx, t, network.GetCookies, network.GetCookiesParams{URLs: []string{upworkOrigin}})
	})
	if err != nil {
		return nil, fmt.Errorf("cannot read the browser cookies: %w", err)
	}
	cookies := make([]Cookie, 0, len(res.Cookies))
	for _, c := range res.Cookies {
		if c != nil {
			cookies = append(cookies, browserCookie(*c).toDomain())
		}
	}
	return cookies, nil
}

type browserCookie network.Cookie

func (c browserCookie) toDomain() Cookie {
	cookie := Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HTTPOnly: c.HTTPOnly}
	if !c.Session && c.Expires > 0 {
		sec, frac := math.Modf(c.Expires)
		cookie.Expires = time.Unix(int64(sec), int64(frac*1e9)).UTC()
	}
	return cookie
}

type sessionCookie Cookie

func (c sessionCookie) toParam() *network.CookieParam {
	param := &network.CookieParam{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HTTPOnly: c.HTTPOnly}
	if !c.Expires.IsZero() {
		param.Expires = cdp.TimeSinceEpoch(float64(c.Expires.UnixNano()) / 1e9)
	}
	return param
}
