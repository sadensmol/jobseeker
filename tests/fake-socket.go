package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"

	"github.com/gorilla/websocket"
)

// SocketAck is what the client sent back for one envelope.
type SocketAck struct {
	EnvelopeID string          `json:"envelope_id"`
	Payload    json.RawMessage `json:"payload"`
}

// FakeSocket is Slack's Socket Mode: apps.connections.open hands out its websocket, which sends hello and then the
// envelopes of Send.
type FakeSocket struct {
	URL string

	server    *httptest.Server
	envelopes chan string
	mu        sync.Mutex
	acks      []SocketAck
	refuse    bool
}

func NewFakeSocket() *FakeSocket {
	f := &FakeSocket{envelopes: make(chan string, 16)}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	f.URL = f.server.URL
	return f
}

func (f *FakeSocket) APIURL() string {
	return fmt.Sprintf("%s/api/", f.URL)
}

func (f *FakeSocket) Close() {
	f.server.CloseClientConnections()
	f.server.Close()
}

func (f *FakeSocket) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/socket" {
		f.serveSocket(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if path.Base(r.URL.Path) != "apps.connections.open" {
		fmt.Fprint(w, `{"ok":false,"error":"unknown_method"}`)
		return
	}
	f.mu.Lock()
	refuse := f.refuse
	f.mu.Unlock()
	if refuse {
		fmt.Fprint(w, `{"ok":false,"error":"invalid_auth"}`)
		return
	}
	fmt.Fprintf(w, `{"ok":true,"url":"ws%s/socket"}`, strings.TrimPrefix(f.URL, "http"))
}

// RefuseConnections answers apps.connections.open with invalid_auth, as Slack does for a revoked app token.
func (f *FakeSocket) RefuseConnections() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse = true
}

// Send queues a raw envelope for the connected client.
func (f *FakeSocket) Send(raw string) {
	f.envelopes <- raw
}

func (f *FakeSocket) Acks() []SocketAck {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]SocketAck(nil), f.acks...)
}

// Ack returns the ack of the envelope, and false while the client has not sent it.
func (f *FakeSocket) Ack(envelopeID string) (SocketAck, bool) {
	for _, ack := range f.Acks() {
		if ack.EnvelopeID == envelopeID {
			return ack, true
		}
	}
	return SocketAck{}, false
}

func (f *FakeSocket) serveSocket(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{"type": "hello", "num_connections": 1}); err != nil {
		return
	}

	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			var ack SocketAck
			if err := conn.ReadJSON(&ack); err != nil {
				return
			}
			f.mu.Lock()
			f.acks = append(f.acks, ack)
			f.mu.Unlock()
		}
	}()
	for {
		select {
		case raw := <-f.envelopes:
			if err := conn.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
				return
			}
		case <-gone:
			return
		}
	}
}
