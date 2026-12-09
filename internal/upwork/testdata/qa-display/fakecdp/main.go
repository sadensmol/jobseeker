// Command fakecdp is a fake Chrome for tests: it answers the DevTools protocol on the
// pipe that chromedp opens (fd 3 in, fd 4 out), logs every command it gets next to
// itself in cdp-log, and sends one screen frame after Page.startScreencast.
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	targetID  = "QA-TARGET"
	sessionID = "QA-SESSION"
	frameData = "qa-real-frame"
	frameID   = 7
)

type message struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    any             `json:"result,omitempty"`
}

func main() {
	in := os.NewFile(3, "cdp-in")
	out := os.NewFile(4, "cdp-out")
	logFile, err := os.OpenFile(filepath.Join(filepath.Dir(os.Args[0]), "cdp-log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	send := func(m message) {
		raw, err := json.Marshal(m)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if _, err := out.Write(append(raw, 0)); err != nil {
			os.Exit(0)
		}
	}
	reader := bufio.NewReader(in)
	for {
		raw, err := reader.ReadBytes(0)
		if err != nil {
			return
		}
		var m message
		if err := json.Unmarshal(raw[:len(raw)-1], &m); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		line, err := json.Marshal(message{Method: m.Method, SessionID: m.SessionID, Params: m.Params})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if _, err := logFile.Write(append(line, '\n')); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		reply := message{ID: m.ID, SessionID: m.SessionID, Result: map[string]any{}}
		switch m.Method {
		case "Browser.getVersion":
			reply.Result = map[string]any{"protocolVersion": "1.3", "product": "QA/1.0", "revision": "", "userAgent": "QA", "jsVersion": ""}
		case "Target.attachToTarget":
			reply.Result = map[string]any{"sessionId": sessionID}
		case "Runtime.evaluate":
			reply.Result = map[string]any{"result": map[string]any{"type": "object", "className": "Window"}}
		}
		send(reply)
		switch m.Method {
		case "Target.setDiscoverTargets":
			if m.SessionID == "" {
				send(message{Method: "Target.targetCreated", Params: mustJSON(map[string]any{"targetInfo": map[string]any{
					"targetId": targetID, "type": "page", "title": "", "url": "about:blank", "attached": false, "canAccessOpener": false,
				}})})
			}
		case "Page.startScreencast":
			send(message{Method: "Page.screencastFrame", SessionID: m.SessionID, Params: mustJSON(map[string]any{
				"data":      base64.StdEncoding.EncodeToString([]byte(frameData)),
				"metadata":  map[string]any{"offsetTop": 0, "pageScaleFactor": 1, "deviceWidth": 390, "deviceHeight": 844, "scrollOffsetX": 0, "scrollOffsetY": 0},
				"sessionId": frameID,
			})})
		case "Browser.close":
			return
		}
	}
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return raw
}
