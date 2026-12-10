package controllerhttp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	cookieName    = "upwork_login"
	maxTextRunes  = 256
	maxMessage    = 4096
	writeTimeout  = 10 * time.Second
	expiredText   = "This link has expired or was used. Run /upwork connect again."
	forbiddenText = "This Upwork login page is closed. Run /upwork connect again."
)

var (
	//go:embed upwork-login-start.html
	startPage string
	//go:embed upwork-login-view.html
	viewPage string
	//go:embed upwork-login.js
	viewScript string
)

// UpworkLogin serves the one-time link, the view of the board browser and its live stream.
type UpworkLogin struct {
	logins   *service.UpworkLogin
	upgrader websocket.Upgrader
}

// NewUpworkLogin serves the login page of logins; each login has its own web origin.
func NewUpworkLogin(logins *service.UpworkLogin) http.Handler {
	h := &UpworkLogin{logins: logins}
	h.upgrader = websocket.Upgrader{CheckOrigin: h.sameOrigin}
	mux := http.NewServeMux()
	mux.HandleFunc(fmt.Sprintf("GET %s/{secret}", service.UpworkLoginPath), h.start)
	mux.HandleFunc(fmt.Sprintf("POST %s/{secret}", service.UpworkLoginPath), h.open)
	mux.HandleFunc(fmt.Sprintf("GET %s", service.UpworkLoginPath), h.view)
	mux.HandleFunc(fmt.Sprintf("GET %s/ws", service.UpworkLoginPath), h.stream)
	mux.HandleFunc(fmt.Sprintf("GET %s/app.js", service.UpworkLoginPath), h.script)
	// the bot probes it through a new tunnel before it posts the link
	mux.HandleFunc(fmt.Sprintf("GET %s", service.UpworkLoginReadyPath), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	})
	return private(mux)
}

// private keeps the pages out of caches, referrers and frames of other sites.
func private(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// sameOrigin accepts only the origin of the current login's address.
func (h *UpworkLogin) sameOrigin(r *http.Request) bool {
	origin := h.logins.Origin()
	return origin != "" && strings.EqualFold(r.Header.Get("Origin"), origin)
}

// start shows the start page and keeps the link: link previews open it with GET too.
func (h *UpworkLogin) start(w http.ResponseWriter, r *http.Request) {
	if !h.logins.Waiting(r.PathValue("secret")) {
		http.Error(w, expiredText, http.StatusGone)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, startPage)
}

func (h *UpworkLogin) open(w http.ResponseWriter, r *http.Request) {
	cookie, err := h.logins.Open(r.Context(), r.PathValue("secret"))
	if errors.Is(err, domain.ErrNotFound) {
		http.Error(w, expiredText, http.StatusGone)
		return
	}
	if err != nil {
		log.Ctx(r.Context()).Error().Err(err).Msg("cannot start the Upwork login")
		http.Error(w, "The Upwork login cannot start. See the logs.", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    cookie,
		Path:     service.UpworkLoginPath,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, service.UpworkLoginPath, http.StatusSeeOther)
}

func (h *UpworkLogin) view(w http.ResponseWriter, r *http.Request) {
	if !h.logins.Authorized(pageCookie(r)) {
		http.Error(w, forbiddenText, http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, viewPage)
}

func (h *UpworkLogin) script(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	fmt.Fprint(w, viewScript)
}

func pageCookie(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// stream sends the browser screen to the page and the page's input to the browser,
// until the login ends, a newer stream replaces it or the page goes away.
func (h *UpworkLogin) stream(w http.ResponseWriter, r *http.Request) {
	if !h.sameOrigin(r) {
		http.Error(w, forbiddenText, http.StatusForbidden)
		return
	}
	s, err := h.logins.Stream(pageCookie(r))
	if err != nil {
		http.Error(w, forbiddenText, http.StatusForbidden)
		return
	}
	defer s.Stop()
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		// the upgrader has answered the page already
		log.Ctx(r.Context()).Debug().Err(err).Msg("cannot open the Upwork login stream")
		return
	}
	conn.SetReadLimit(maxMessage)
	screens := make(chan (<-chan []byte), 1)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		readInput(conn, s, screens)
	}()
	defer func() {
		if err := conn.Close(); err != nil {
			log.Ctx(r.Context()).Debug().Err(err).Msg("cannot close the Upwork login stream")
		}
		<-readDone
	}()
	sendScreen(r.Context(), conn, s, screens, readDone)
}

func sendScreen(ctx context.Context, conn *websocket.Conn, s *service.UpworkLoginStream, screens <-chan (<-chan []byte), readDone <-chan struct{}) {
	var frames <-chan []byte
	for {
		select {
		case f := <-screens:
			frames = f
		case frame, ok := <-frames:
			if !ok {
				frames = nil
				continue
			}
			if err := write(conn, websocket.BinaryMessage, frame); err != nil {
				log.Ctx(ctx).Debug().Err(err).Msg("cannot send a screen frame")
				return
			}
		case <-s.Ended:
			sendDone(ctx, conn, s)
			return
		case <-s.Ctx.Done():
			// the login ends before its tab closes, so a closed tab with no end is a newer stream
			select {
			case <-s.Ended:
				sendDone(ctx, conn, s)
			default:
			}
			return
		case <-readDone:
			return
		}
	}
}

func sendDone(ctx context.Context, conn *websocket.Conn, s *service.UpworkLoginStream) {
	msg, err := json.Marshal(map[string]string{"type": "done", "text": s.EndText()})
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("cannot encode the end of the Upwork login")
		return
	}
	if err := write(conn, websocket.TextMessage, msg); err != nil {
		log.Ctx(ctx).Debug().Err(err).Msg("cannot send the end of the Upwork login")
		return
	}
	closing := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
	if err := conn.WriteControl(websocket.CloseMessage, closing, time.Now().Add(writeTimeout)); err != nil {
		log.Ctx(ctx).Debug().Err(err).Msg("cannot close the Upwork login stream")
	}
}

func write(conn *websocket.Conn, kind int, data []byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return fmt.Errorf("cannot set the write deadline: %w", err)
	}
	if err := conn.WriteMessage(kind, data); err != nil {
		return fmt.Errorf("cannot write to the page: %w", err)
	}
	return nil
}

type pageMessage struct {
	Type   string  `json:"type"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	DY     float64 `json:"dy"`
	Text   string  `json:"text"`
	Key    string  `json:"key"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
}

// readInput starts the screen on the first size message and passes every input message
// to the tab in order. It never logs what the owner types.
func readInput(conn *websocket.Conn, s *service.UpworkLoginStream, screens chan<- (<-chan []byte)) {
	ctx := s.Ctx
	sized := false
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var m pageMessage
		if kind != websocket.TextMessage || json.Unmarshal(data, &m) != nil {
			log.Ctx(ctx).Debug().Msg("ignored a page message that is not JSON")
			continue
		}
		if m.Type == "size" {
			if sized {
				continue
			}
			sized = true
			frames, err := s.Tab.Screencast(ctx, upwork.ScreenSize{Width: m.Width, Height: m.Height})
			if err != nil {
				log.Ctx(ctx).Warn().Err(err).Msg("cannot stream the Upwork login browser")
				continue
			}
			screens <- frames
			continue
		}
		e, ok := m.toInput()
		if !ok {
			log.Ctx(ctx).Debug().Msg("ignored a page message of an unknown type or with too much text")
			continue
		}
		if err := s.Tab.Input(ctx, e); err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("cannot pass a %s to the Upwork login browser", e.Kind)
		}
	}
}

func (m pageMessage) toInput() (upwork.InputEvent, bool) {
	switch upwork.InputKind(m.Type) {
	case upwork.InputClick:
		return upwork.InputEvent{Kind: upwork.InputClick, X: m.X, Y: m.Y}, true
	case upwork.InputScroll:
		return upwork.InputEvent{Kind: upwork.InputScroll, X: m.X, Y: m.Y, DeltaY: m.DY}, true
	case upwork.InputText:
		n := len([]rune(m.Text))
		return upwork.InputEvent{Kind: upwork.InputText, Text: m.Text}, n > 0 && n <= maxTextRunes
	case upwork.InputKey:
		return upwork.InputEvent{Kind: upwork.InputKey, Key: m.Key}, m.Key != ""
	}
	return upwork.InputEvent{}, false
}
