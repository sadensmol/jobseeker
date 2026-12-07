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

// LoggedIn reports whether pageURL is an Upwork app page. Some app pages, such as the job
// search, also open without a login, so the login wait checks the page for a login link too.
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
	browserCtx, tab, cancel := newChromedpTab(ctx, chromedp.VisibleWindow)
	defer cancel()
	return LoginOnTab(browserCtx, tab, out, timeout)
}

// LoginOnTab opens the Upwork login page on tab, checks the page address every second
// until the owner is logged in, and saves the Upwork cookies to out. It fails after timeout.
func LoginOnTab(ctx context.Context, tab ITab, out string, timeout time.Duration) error {
	loginCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := tab.Navigate(loginCtx, upworkOrigin+loginPath); err != nil {
		return loginError(ctx, timeout, fmt.Errorf("cannot open the Upwork login page: %w", err))
	}
	if err := waitForLogin(loginCtx, tab); err != nil {
		return loginError(ctx, timeout, err)
	}
	cookies, err := upworkCookies(loginCtx, tab)
	if err != nil {
		return err
	}
	if err := SaveSession(out, NewSession(cookies, time.Now().UTC())); err != nil {
		return fmt.Errorf("cannot save the Upwork login: %w", err)
	}
	log.Ctx(ctx).Info().Msgf("saved the Upwork login to %s", out)
	return nil
}

func waitForLogin(ctx context.Context, tab ITab) error {
	ticker := time.NewTicker(loginCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		location, err := tab.Location(ctx)
		if err != nil {
			// a page in the middle of a navigation has no document to read
			log.Ctx(ctx).Debug().Err(err).Msgf("cannot read the login page address yet")
			continue
		}
		if !LoggedIn(location) {
			continue
		}
		page, err := tab.HTML(ctx)
		if err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("cannot read the page at %s yet", location)
			continue
		}
		loggedOut, err := showsLoginLink(page)
		if err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("cannot read the page at %s yet", location)
			continue
		}
		if !loggedOut {
			return nil
		}
		log.Ctx(ctx).Debug().Msgf("%s still shows a login link, waiting for the login", location)
	}
}

func loginError(ctx context.Context, timeout time.Duration, err error) error {
	if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the Upwork login did not finish in %s: %w", timeout, err)
	}
	return err
}
