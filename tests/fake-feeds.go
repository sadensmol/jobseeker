package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	RSSType       = "application/rss+xml"
	HTMLType      = "text/html; charset=utf-8"
	EchoJobsPath  = "/ai-gigs"
	EchoJobsTitle = "Paid AI Gigs — Remote AI Training & Evaluation Work · EchoJobs"
	GigsTitle     = "EchoJobs AI Gigs"
)

type fakeFeed struct {
	contentType, body string
	status            int
	header            map[string]string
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
	for key, value := range page.header {
		w.Header().Set(key, value)
	}
	w.Header().Set("Content-Type", page.contentType)
	if page.status != 0 {
		w.WriteHeader(page.status)
	}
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

// SetEchoJobsPage serves the trimmed copy of the real echojobs.io AI gigs page at path and returns its URL.
func (f *FakeFeeds) SetEchoJobsPage(path string) (string, error) {
	page, err := EchoJobsPage()
	if err != nil {
		return "", err
	}
	f.Set(path, HTMLType, page)
	return fmt.Sprintf("%s%s", f.URL(), path), nil
}

// EchoJobsPage is the trimmed copy of the real echojobs.io AI gigs page.
func EchoJobsPage() (string, error) {
	page, err := os.ReadFile(filepath.Join("testdata", "echojobs", "ai-gigs.html"))
	if err != nil {
		return "", fmt.Errorf("cannot read the saved echojobs page: %w", err)
	}
	return string(page), nil
}

// SetChallenge answers path as the Vercel bot challenge of echojobs.io does and returns its URL.
func (f *FakeFeeds) SetChallenge(path string) string {
	f.setStatus(path, http.StatusTooManyRequests, map[string]string{"X-Vercel-Mitigated": "challenge"})
	return fmt.Sprintf("%s%s", f.URL(), path)
}

// SetTooManyRequests answers path with a plain 429, without the bot challenge header, and returns its URL.
func (f *FakeFeeds) SetTooManyRequests(path string) string {
	f.setStatus(path, http.StatusTooManyRequests, nil)
	return fmt.Sprintf("%s%s", f.URL(), path)
}

func (f *FakeFeeds) setStatus(path string, status int, header map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feeds[path] = fakeFeed{
		contentType: HTMLType,
		body:        `<!DOCTYPE html><html><head><title>Vercel Security Checkpoint</title></head><body>We're verifying your browser</body></html>`,
		status:      status,
		header:      header,
	}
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

// Gig is one entry of the "gigs" array in the data block of the EchoJobs AI gigs page.
type Gig struct {
	ID, Href, Title, Partner, Field, Pay string
}

// Role is one hand-picked market card of the EchoJobs AI gigs page.
type Role struct {
	Href, Title, Description, Partner, Place, Pay string
}

func NewGig(id string) Gig {
	return Gig{
		ID:      id,
		Href:    fmt.Sprintf("/go/j/%s", id),
		Title:   fmt.Sprintf("AI trainer %s", id),
		Partner: "micro1",
		Field:   "eng",
		Pay:     "$100/hr",
	}
}

func NewRole(name string) Role {
	return Role{
		Href:        fmt.Sprintf("/go/gig/%s", name),
		Title:       fmt.Sprintf("Go code reviewer %s", name),
		Description: "Review AI-written Go code.",
		Partner:     "Mercor",
		Place:       "Remote",
		Pay:         "$90–120/hr",
	}
}

type gigJSON struct {
	ID        string `json:"id"`
	Href      string `json:"href"`
	Sponsored bool   `json:"sponsored"`
	Title     string `json:"title"`
	Partner   string `json:"partner"`
	Fn        string `json:"fn"`
	Pay       string `json:"pay"`
	PayMax    int    `json:"payMax"`
	Easy      bool   `json:"easy"`
}

// GigsPage is an AI gigs page in the format of the saved echojobs.io page: the roles as market cards,
// and the gigs as the "gigs" array of the page's flight data, which Next.js may split over several scripts.
func GigsPage(title string, roles []Role, gigs []Gig) (string, error) {
	entries := make([]gigJSON, 0, len(gigs))
	for _, g := range gigs {
		pay := g.Pay
		if strings.HasPrefix(pay, "$") {
			pay = fmt.Sprintf("$%s", pay)
		}
		entries = append(entries, gigJSON{ID: g.ID, Href: g.Href, Title: g.Title, Partner: g.Partner, Fn: g.Field, Pay: pay})
	}
	var list bytes.Buffer
	encoder := json.NewEncoder(&list)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(entries); err != nil {
		return "", fmt.Errorf("cannot encode gigs: %w", err)
	}
	flight := fmt.Sprintf(`32:[["$","div",null,{"className":"rule ai-rule"}],["$","section",null,{"className":"all-gigs","id":"all-roles","children":["$","div",null,{"id":"ai-list","children":["$","$L37",null,{"gigs":%s,"src":"ej-gigs"}]}]}]]`+"\n", strings.TrimSpace(list.String()))
	cut := strings.Index(flight, `"gigs":`) + list.Len()/2
	for cut > 0 && !utf8.RuneStart(flight[cut]) {
		cut--
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<!DOCTYPE html>`+"\n"+`<html lang="en"><head><meta charset="utf-8"><title>%s</title></head><body><main class="rdp">`, html.EscapeString(title))
	b.WriteString(`<section class="market-group"><div class="eyebrow">Hand-picked</div><h2>Open worldwide</h2><div class="market-grid">`)
	for _, r := range roles {
		fmt.Fprintf(&b, `<a href="%s" target="_blank" rel="sponsored nofollow noopener" class="market-card"><div><h3>%s</h3><p>%s</p></div><div class="market-meta"><span>%s<!-- --> · <!-- -->%s</span><span class="pay">%s</span></div></a>`,
			html.EscapeString(r.Href), html.EscapeString(r.Title), html.EscapeString(r.Description), html.EscapeString(r.Partner), html.EscapeString(r.Place), html.EscapeString(r.Pay))
	}
	b.WriteString(`</div></section><section class="all-gigs" id="all-roles"><h2>All live AI-work roles</h2><div id="ai-list"><div class="ai-list"></div></div></section></main>`)
	b.WriteString(`<script>(self.__next_f=self.__next_f||[]).push([0])</script>`)
	for _, part := range []string{flight[:cut], flight[cut:]} {
		push, err := json.Marshal([]any{1, part})
		if err != nil {
			return "", fmt.Errorf("cannot encode flight data: %w", err)
		}
		fmt.Fprintf(&b, `<script>self.__next_f.push(%s)</script>`, push)
	}
	b.WriteString(`</body></html>`)
	return b.String(), nil
}
