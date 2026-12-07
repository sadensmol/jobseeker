package upwork

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/rs/zerolog/log"
)

type IBrowser interface {
	SetCookies(ctx context.Context, cookies []Cookie) error
	// Open returns the page HTML after the job tiles or the login link appear.
	Open(ctx context.Context, url string) (string, error)
	Cookies(ctx context.Context) ([]Cookie, error)
}

type SearchData struct {
	Browser IBrowser
	Session Session
	Queries []string
	Pause   time.Duration
}

// Search opens the newest-first job search of each query and returns each job once,
// with the browser's cookies after the last page. It stops at the first failed or
// logged-out page.
func Search(ctx context.Context, d SearchData) ([]Job, []Cookie, error) {
	if err := d.Browser.SetCookies(ctx, d.Session.Cookies); err != nil {
		return nil, nil, fmt.Errorf("cannot give the Upwork login to the browser: %w", err)
	}
	jobs := []Job{}
	seen := map[string]bool{}
	for i, query := range d.Queries {
		if i > 0 {
			if err := pause(ctx, d.Pause); err != nil {
				return nil, nil, err
			}
		}
		page, err := d.Browser.Open(ctx, searchURL(query))
		if err != nil {
			return nil, nil, fmt.Errorf("cannot open the Upwork search for %q: %w", query, err)
		}
		found, err := ParseSearchPage(page)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot read the Upwork search for %q: %w", query, err)
		}
		log.Ctx(ctx).Info().Msgf("upwork search %q: %d jobs", query, len(found))
		for _, job := range found {
			if !seen[job.ID] {
				seen[job.ID] = true
				jobs = append(jobs, job)
			}
		}
	}
	cookies, err := d.Browser.Cookies(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the refreshed Upwork cookies: %w", err)
	}
	return jobs, cookies, nil
}

func searchURL(query string) string {
	params := url.Values{"q": {query}, "sort": {"recency"}, "per_page": {"50"}}
	return fmt.Sprintf("%s/nx/search/jobs/?%s", upworkOrigin, params.Encode())
}

func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("the Upwork search stopped: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}
