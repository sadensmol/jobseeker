package tests

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path"
	"sync"
)

// SlackProxy stands in front of a FakeSlack: it keeps the raw text of each posted message, answers the methods in
// failing with an error, and passes every other call on.
type SlackProxy struct {
	URL string

	server  *httptest.Server
	proxy   *httputil.ReverseProxy
	failing map[string]bool
	mu      sync.Mutex
	texts   []string
}

func NewSlackProxy(target string, failing ...string) (*SlackProxy, error) {
	targetURL, err := url.Parse(target)
	if err != nil {
		return nil, fmt.Errorf("cannot parse the target %s: %w", target, err)
	}
	p := &SlackProxy{proxy: httputil.NewSingleHostReverseProxy(targetURL), failing: map[string]bool{}}
	for _, method := range failing {
		p.failing[method] = true
	}
	p.server = httptest.NewServer(http.HandlerFunc(p.serve))
	p.URL = p.server.URL
	return p, nil
}

func (p *SlackProxy) APIURL() string {
	return fmt.Sprintf("%s/api/", p.URL)
}

func (p *SlackProxy) Close() {
	p.server.Close()
}

func (p *SlackProxy) serve(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	method := path.Base(r.URL.Path)
	if p.failing[method] {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":false,"error":"fake_failure"}`)
		return
	}
	if method == "chat.postMessage" {
		form, err := requestForm(r.Header.Get("Content-Type"), raw)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		p.texts = append(p.texts, form.Get("text"))
		p.mu.Unlock()
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	p.proxy.ServeHTTP(w, r)
}

// RawTexts returns the text of each message the bot posted, as the bot sent it.
func (p *SlackProxy) RawTexts() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.texts...)
}
