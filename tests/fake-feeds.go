package tests

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

const (
	RSSType  = "application/rss+xml"
	HTMLType = "text/html; charset=utf-8"
)

type fakeFeed struct {
	contentType, body string
}

type FakeFeeds struct {
	server   *httptest.Server
	mu       sync.Mutex
	feeds    map[string]fakeFeed
	requests map[string]int
}

func NewFakeFeeds() *FakeFeeds {
	f := &FakeFeeds{feeds: map[string]fakeFeed{}, requests: map[string]int{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

func (f *FakeFeeds) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests[r.URL.Path]++
	page, ok := f.feeds[r.URL.Path]
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", page.contentType)
	_, _ = w.Write([]byte(page.body))
}

func (f *FakeFeeds) URL() string {
	return f.server.URL
}

func (f *FakeFeeds) Close() {
	f.server.Close()
}

func (f *FakeFeeds) Set(path, contentType, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feeds[path] = fakeFeed{contentType: contentType, body: body}
}

// SetFeed serves an RSS feed with the jobs at path and returns its URL.
func (f *FakeFeeds) SetFeed(path, title string, jobs ...Job) string {
	f.Set(path, RSSType, RSS(title, f.URL(), jobs...))
	return fmt.Sprintf("%s%s", f.URL(), path)
}

func (f *FakeFeeds) Requests(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[path]
}

type Job struct {
	URL, Title, Text string
	Published        time.Time
}

func RSS(title, link string, jobs ...Job) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0"?><rss version="2.0"><channel><title>%s</title><link>%s</link><description>jobs</description>`, html.EscapeString(title), html.EscapeString(link))
	for _, j := range jobs {
		fmt.Fprintf(&b, `<item><title>%s</title><link>%s</link><guid>%s</guid><description>%s</description><pubDate>%s</pubDate></item>`,
			html.EscapeString(j.Title), html.EscapeString(j.URL), html.EscapeString(j.URL), html.EscapeString(j.Text), j.Published.UTC().Format(time.RFC1123Z))
	}
	b.WriteString(`</channel></rss>`)
	return b.String()
}
