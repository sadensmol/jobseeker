package upwork

import (
	"context"
	"time"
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
// with the browser's cookies after the last page.
func Search(ctx context.Context, d SearchData) ([]Job, []Cookie, error) {
	return []Job{}, []Cookie{}, nil
}
