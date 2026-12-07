package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
)

type SlackPost struct {
	Channel, TS, Text string
}

type SlackReaction struct {
	Channel, TS, Name string
}

type FakeSlack struct {
	URL string

	server    *httptest.Server
	mu        sync.Mutex
	posts     []SlackPost
	reactions []SlackReaction
	replies   map[string][]string
	responses int
}

func NewFakeSlack() *FakeSlack {
	f := &FakeSlack{replies: map[string][]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	f.URL = f.server.URL
	return f
}

// APIURL is the Web API base URL the bot takes in place of https://slack.com/api/.
func (f *FakeSlack) APIURL() string {
	return fmt.Sprintf("%s/api/", f.URL)
}

// NewResponseURL returns a fresh response URL for one slash command.
func (f *FakeSlack) NewResponseURL() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses++
	return fmt.Sprintf("%s/response/%d", f.URL, f.responses)
}

func (f *FakeSlack) Close() {
	f.server.Close()
}

func (f *FakeSlack) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/response/") {
		f.replies[r.URL.Path] = append(f.replies[r.URL.Path], MessageText(raw))
		w.WriteHeader(http.StatusOK)
		return
	}

	form, err := requestForm(r.Header.Get("Content-Type"), raw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch path.Base(r.URL.Path) {
	case "chat.postMessage":
		text := form.Get("text")
		if text == "" {
			text = blocksText([]byte(form.Get("blocks")))
		}
		ts := fmt.Sprintf("%d.000100", len(f.posts)+1)
		f.posts = append(f.posts, SlackPost{Channel: form.Get("channel"), TS: ts, Text: Unescape(text)})
		fmt.Fprintf(w, `{"ok":true,"channel":%q,"ts":%q}`, form.Get("channel"), ts)
	case "reactions.add":
		f.reactions = append(f.reactions, SlackReaction{Channel: form.Get("channel"), TS: form.Get("timestamp"), Name: form.Get("name")})
		fmt.Fprint(w, `{"ok":true}`)
	case "auth.test":
		fmt.Fprint(w, `{"ok":true,"user_id":"UBOT"}`)
	default:
		fmt.Fprint(w, `{"ok":false,"error":"unknown_method"}`)
	}
}

// requestForm reads a form body, or a JSON body as a form of its values.
func requestForm(contentType string, raw []byte) (url.Values, error) {
	if !strings.HasPrefix(contentType, "application/json") {
		return url.ParseQuery(string(raw))
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("cannot decode the JSON body: %w", err)
	}
	form := url.Values{}
	for k, v := range body {
		var text string
		if json.Unmarshal(v, &text) == nil {
			form.Set(k, text)
			continue
		}
		form.Set(k, string(v))
	}
	return form, nil
}

func (f *FakeSlack) Posts() []SlackPost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SlackPost(nil), f.posts...)
}

func (f *FakeSlack) Reactions() []SlackReaction {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SlackReaction(nil), f.reactions...)
}

// Replies returns the texts posted to the response URL, oldest first.
func (f *FakeSlack) Replies(responseURL string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.replies[strings.TrimPrefix(responseURL, f.URL)]...)
}

// MessageText takes the text of a JSON message, or the texts of its blocks when it has none.
func MessageText(raw []byte) string {
	var msg struct {
		Text   string          `json:"text"`
		Blocks json.RawMessage `json:"blocks"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return ""
	}
	if msg.Text != "" {
		return Unescape(msg.Text)
	}
	return Unescape(blocksText(msg.Blocks))
}

func blocksText(raw []byte) string {
	var blocks any
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var texts []string
	collectTexts(blocks, &texts)
	return strings.Join(texts, "\n")
}

func collectTexts(node any, texts *[]string) {
	switch v := node.(type) {
	case map[string]any:
		if text, ok := v["text"].(string); ok {
			*texts = append(*texts, text)
		}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			collectTexts(v[key], texts)
		}
	case []any:
		for _, child := range v {
			collectTexts(child, texts)
		}
	}
}

// Unescape undoes Slack's escaping of &, < and >.
func Unescape(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
}
