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

const (
	pageTimeout  = 60 * time.Second
	pollInterval = 500 * time.Millisecond
)

// pageReady is true once Upwork shows job tiles or a login link.
const pageReady = `document.querySelector('article[data-test~="JobTile"], a[href="/ab/account-security/login"]') !== null`

// Chrome is a headless browser that runs the Upwork search.
type Chrome struct {
	ctx         context.Context
	tab         ITab
	pageTimeout time.Duration
}

// NewChrome prepares a headless browser at execPath (empty: search PATH), with Chrome's
// sandbox on. The browser starts on the first call and stops with the returned cancel func.
func NewChrome(ctx context.Context, execPath string) (*Chrome, context.CancelFunc) {
	var opts []chromedp.ExecAllocatorOption
	if execPath != "" {
		opts = append(opts, chromedp.ExecPath(execPath))
	}
	browserCtx, tab, cancel := newChromedpTab(ctx, opts...)
	return NewChromeOnTab(browserCtx, tab, pageTimeout), cancel
}

// NewChromeOnTab runs the search on tab. Every tab call gets ctx, or a context with the
// page timeout made from it.
func NewChromeOnTab(ctx context.Context, tab ITab, pageTimeout time.Duration) *Chrome {
	return &Chrome{ctx: ctx, tab: tab, pageTimeout: pageTimeout}
}

// SetCookies runs first, on the browser context without a timeout, so the browser
// outlives each page timeout.
func (c *Chrome) SetCookies(_ context.Context, cookies []Cookie) error {
	params := make([]*network.CookieParam, 0, len(cookies))
	for _, cookie := range cookies {
		params = append(params, sessionCookie(cookie).toParam())
	}
	if err := c.tab.SetCookies(c.ctx, params); err != nil {
		return fmt.Errorf("cannot set the cookies in the browser: %w", err)
	}
	return nil
}

// Open loads url and returns its HTML once Upwork shows job tiles or a login link, within
// the page timeout.
func (c *Chrome) Open(_ context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(c.ctx, c.pageTimeout)
	defer cancel()
	if err := c.tab.Navigate(ctx, url); err != nil {
		return "", fmt.Errorf("cannot open %s: %w", url, err)
	}
	if err := c.waitReady(ctx); err != nil {
		return "", fmt.Errorf("cannot load %s: %w", url, err)
	}
	page, err := c.tab.HTML(ctx)
	if err != nil {
		return "", fmt.Errorf("cannot read %s: %w", url, err)
	}
	return page, nil
}

// waitReady waits again after a failed wait, because the bot check can reload the page
// and a reload interrupts the wait.
func (c *Chrome) waitReady(ctx context.Context) error {
	for {
		if err := c.tab.WaitFor(ctx, pageReady); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no job tiles and no login link in %s: %w", c.pageTimeout, ctx.Err())
		case <-time.After(pollInterval):
		}
	}
}

func (c *Chrome) Cookies(_ context.Context) ([]Cookie, error) {
	return upworkCookies(c.ctx, c.tab)
}

func upworkCookies(ctx context.Context, tab ITab) ([]Cookie, error) {
	browserCookies, err := tab.Cookies(ctx, []string{upworkOrigin})
	if err != nil {
		return nil, fmt.Errorf("cannot read the browser cookies: %w", err)
	}
	cookies := make([]Cookie, 0, len(browserCookies))
	for _, c := range browserCookies {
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
