package upwork

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/rs/zerolog/log"
)

const loginCheckInterval = time.Second

// LoggedIn reports whether pageURL is an Upwork app page, which Upwork shows only after login.
func LoggedIn(pageURL string) bool {
	u, err := url.Parse(pageURL)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Host == "www.upwork.com" && strings.HasPrefix(u.Path, "/nx/")
}

// Login opens a visible browser on the Upwork login page and saves the session to out
// once the owner is logged in.
func Login(ctx context.Context, out string, timeout time.Duration) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("the Upwork login was cancelled: %w", err)
	}
	loginCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(loginCtx, append(chromedp.DefaultExecAllocatorOptions[:], chromedp.VisibleWindow)...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()

	if err := chromedp.Do(browserCtx, chromedp.Navigate(upworkOrigin+loginPath)); err != nil {
		return loginError(ctx, timeout, fmt.Errorf("cannot open the Upwork login page: %w", err))
	}
	if err := waitForLogin(browserCtx); err != nil {
		return loginError(ctx, timeout, err)
	}
	cookies, err := upworkCookies(browserCtx)
	if err != nil {
		return err
	}
	if err := SaveSession(out, NewSession(cookies, time.Now().UTC())); err != nil {
		return fmt.Errorf("cannot save the Upwork login: %w", err)
	}
	log.Ctx(ctx).Info().Msgf("saved the Upwork login to %s", out)
	return nil
}

func waitForLogin(ctx context.Context) error {
	ticker := time.NewTicker(loginCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		location, err := chromedp.Run(ctx, chromedp.Location())
		if err != nil {
			// a page in the middle of a navigation has no document to read
			log.Ctx(ctx).Debug().Err(err).Msgf("cannot read the login page address yet")
			continue
		}
		if LoggedIn(location) {
			return nil
		}
	}
}

func loginError(ctx context.Context, timeout time.Duration, err error) error {
	if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the Upwork login did not finish in %s: %w", timeout, err)
	}
	return err
}
