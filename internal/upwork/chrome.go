package upwork

import (
	"context"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/rs/zerolog/log"
)

const (
	pageTimeout  = 60 * time.Second
	pollInterval = 500 * time.Millisecond
)

// pageReady is true once Upwork shows job tiles or a login link. It finds a login link by
// the same rule as isLoginLink: relative, absolute or with a query string.
var pageReady = fmt.Sprintf(`document.querySelector('article[data-test~="JobTile"]') !== null || Array.from(document.links).some(a => a.hostname === "www.upwork.com" && a.pathname === %q)`, loginPath)

// Chrome is a headless browser that runs the Upwork search.
type Chrome struct {
	ctx         context.Context
	tab         ITab
	pageTimeout time.Duration
}

// NewChrome prepares a headless browser at execPath (empty: search PATH), with Chrome's
// sandbox on. As root, it runs Chrome as browserUser. The browser starts on the first call
// and stops with the returned cancel func.
func NewChrome(ctx context.Context, execPath string) (*Chrome, context.CancelFunc) {
	// chromedp adds --no-sandbox for root unless the flag is set
	opts := []chromedp.ExecAllocatorOption{chromedp.Flag("no-sandbox", false)}
	if execPath != "" {
		opts = append(opts, chromedp.ExecPath(execPath))
	}
	removeProfile := func() {}
	if os.Geteuid() == 0 {
		userOpts, removeDir, err := browserUserOptions()
		if err != nil {
			// Chrome then refuses to start as root with its sandbox, and the search reports it
			log.Ctx(ctx).Warn().Err(err).Msgf("cannot run Chrome as the user %s", browserUser)
		} else {
			opts = append(opts, userOpts...)
			removeProfile = removeDir
		}
	}
	browserCtx, tab, cancel := newChromedpTab(ctx, opts...)
	return NewChromeOnTab(browserCtx, tab, pageTimeout), func() {
		cancel()
		removeProfile()
	}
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
// and a reload interrupts the wait. At the page timeout it logs the last failed wait at
// Warn, since a crashed page fails every wait and that cause would be lost otherwise.
// When the browser context ends, the browser process died or the command stopped: the
// wait error then holds the cause, such as the process exit status, so it is returned.
func (c *Chrome) waitReady(ctx context.Context) error {
	var lastErr error
	for {
		err := c.tab.WaitFor(ctx, pageReady)
		switch {
		case err == nil:
			return nil
		case c.ctx.Err() != nil:
			return fmt.Errorf("the browser stopped during the wait for job tiles or a login link: %w", err)
		case ctx.Err() != nil:
			if lastErr != nil {
				log.Ctx(ctx).Warn().Err(lastErr).Msgf("the last wait for job tiles or a login link failed")
			}
			return fmt.Errorf("no job tiles and no login link in %s: %w", c.pageTimeout, ctx.Err())
		}
		lastErr = err
		log.Ctx(ctx).Debug().Err(err).Msgf("the wait for job tiles or a login link failed, waiting again")
		select {
		case <-ctx.Done():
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
