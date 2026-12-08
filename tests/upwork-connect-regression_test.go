package tests_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/internal/upwork"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	loginFailedText = "The Upwork login failed. See the logs."
	failedText      = "Something went wrong. See the logs."
	scriptPath      = "/upwork/login/app.js"
	maxTypedText    = 256
)

type UpworkConnectRegressionSuite struct {
	tests.Suite
	tabs      *tests.FakeUpworkTabs
	logs      *syncBuffer
	loginFile string
	page      *httptest.Server
	pageOf    atomic.Pointer[http.Handler]
}

func TestUpworkConnectRegressionSuite(t *testing.T) {
	suite.Run(t, &UpworkConnectRegressionSuite{})
}

func (s *UpworkConnectRegressionSuite) SetupTest() {
	s.Suite.SetupTest()
	s.logs = &syncBuffer{}
	s.Ctx = zerolog.New(s.logs).WithContext(context.Background())
	s.tabs = tests.NewFakeUpworkTabs()
	s.loginFile = filepath.Join(s.T().TempDir(), "data", "upwork-login.json")
	s.pageOf.Store(nil)
	baseCtx := s.Ctx
	s.page = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := s.pageOf.Load()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		(*h).ServeHTTP(w, r)
	}))
	s.page.Config.BaseContext = func(net.Listener) context.Context { return baseCtx }
	s.page.StartTLS()
	s.page.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}

func (s *UpworkConnectRegressionSuite) TearDownTest() {
	s.Suite.TearDownTest()
	s.page.Close()
}

func (s *UpworkConnectRegressionSuite) loginBotData(timeout time.Duration) app.BotData {
	d := s.BotData()
	d.UpworkLoginURL = s.page.URL
	d.UpworkLoginFile = s.loginFile
	d.UpworkLoginTimeout = timeout
	d.NewUpworkTab = s.tabs.New
	return d
}

func (s *UpworkConnectRegressionSuite) serve(bot *app.Bot) {
	page := bot.UpworkLoginPage()
	s.pageOf.Store(&page)
}

func (s *UpworkConnectRegressionSuite) connectWith(bot *app.Bot, responseURL string) string {
	ack := bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     upworkCommand,
		Text:        "connect",
		UserID:      tests.OwnerID,
		ChannelID:   tests.ChannelID,
		ResponseURL: responseURL,
	})
	bot.Wait()
	raw, err := json.Marshal(ack)
	s.Require().NoError(err)
	return tests.MessageText(raw)
}

func (s *UpworkConnectRegressionSuite) connect(bot *app.Bot) (string, string) {
	responseURL := s.Slack.NewResponseURL()
	answer := s.connectWith(bot, responseURL)
	link := linkPattern.FindString(answer)
	s.Require().NotEmpty(link, "no link in the answer %q", answer)
	return link, responseURL
}

func (s *UpworkConnectRegressionSuite) send(method, target string, cookie *http.Cookie, header http.Header) (*http.Response, string) {
	req, err := http.NewRequestWithContext(s.Ctx, method, target, strings.NewReader(""))
	s.Require().NoError(err)
	req.Header.Set("Origin", s.page.URL)
	for k, v := range header {
		req.Header[k] = v
	}
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	resp, err := s.page.Client().Do(req)
	s.Require().NoError(err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	return resp, string(body)
}

func (s *UpworkConnectRegressionSuite) start(link string) *http.Cookie {
	resp, body := s.send(http.MethodPost, link, nil, nil)
	s.Require().Equal(http.StatusSeeOther, resp.StatusCode, body)
	cookie := pageCookie(resp)
	s.Require().NotNil(cookie)
	return cookie
}

func (s *UpworkConnectRegressionSuite) startLogin(timeout time.Duration) (*http.Cookie, *tests.FakeUpworkTab) {
	bot := s.StartBot(s.loginBotData(timeout))
	s.serve(bot)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	s.Require().Eventually(func() bool { return len(s.tabs.Started()) == 1 }, connectWait, connectPoll)
	return cookie, s.tabs.Started()[0]
}

func (s *UpworkConnectRegressionSuite) viewStatus(cookie *http.Cookie) int {
	resp, _ := s.send(http.MethodGet, fmt.Sprintf("%s%s", s.page.URL, viewPath), cookie, nil)
	return resp.StatusCode
}

func (s *UpworkConnectRegressionSuite) openStream(cookie *http.Cookie) *websocket.Conn {
	transport, ok := s.page.Client().Transport.(*http.Transport)
	s.Require().True(ok)
	dialer := websocket.Dialer{TLSClientConfig: transport.TLSClientConfig, HandshakeTimeout: connectWait}
	header := http.Header{"Origin": {s.page.URL}, "Cookie": {fmt.Sprintf("%s=%s", cookie.Name, cookie.Value)}}
	conn, resp, err := dialer.DialContext(s.Ctx, fmt.Sprintf("wss%s%s", strings.TrimPrefix(s.page.URL, "https"), streamPath), header)
	s.Require().NoError(err)
	s.Require().NoError(resp.Body.Close())
	s.Require().NoError(conn.SetReadDeadline(time.Now().Add(connectWait)))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "size", "width": 390, "height": 844}))
	return conn
}

func (s *UpworkConnectRegressionSuite) closeStream(conn *websocket.Conn) {
	if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		s.Require().NoError(err)
	}
}

func (s *UpworkConnectRegressionSuite) TestBotRefusesAnUnusableLoginPage() {
	for name, change := range map[string]func(*app.BotData){
		"no timeout":         func(d *app.BotData) { d.UpworkLoginTimeout = 0 },
		"no login file":      func(d *app.BotData) { d.UpworkLoginFile = "" },
		"unreadable address": func(d *app.BotData) { d.UpworkLoginURL = "https://%zz" },
	} {
		s.Run(name, func() {
			d := s.loginBotData(longLoginTimeout)
			change(&d)

			bot, err := app.NewBot(s.Ctx, d)

			s.Require().Error(err)
			s.Nil(bot)
		})
	}
}

func (s *UpworkConnectRegressionSuite) TestBoardBrowserThatCannotStartEndsTheLoginAsFailed() {
	d := s.loginBotData(longLoginTimeout)
	d.NewUpworkTab = nil
	d.Chrome = filepath.Join(s.T().TempDir(), "no-such-chrome")
	bot := s.StartBot(d)
	s.serve(bot)
	link, responseURL := s.connect(bot)

	cookie := s.start(link)

	s.Require().Eventually(func() bool { return len(s.Slack.Replies(responseURL)) > 0 }, connectWait, connectPoll)
	s.Equal([]string{loginFailedText}, s.Slack.Replies(responseURL))
	s.Equal(http.StatusForbidden, s.viewStatus(cookie))
	s.Contains(s.logs.String(), `"level":"error"`)
}

func (s *UpworkConnectRegressionSuite) TestUsedLinkPageIsGone() {
	bot := s.StartBot(s.loginBotData(longLoginTimeout))
	s.serve(bot)
	link, _ := s.connect(bot)
	s.start(link)

	resp, body := s.send(http.MethodGet, link, nil, nil)

	s.Equal(http.StatusGone, resp.StatusCode)
	s.Contains(body, expiredOrUsedText)
}

func (s *UpworkConnectRegressionSuite) TestPageScriptIsServedPrivately() {
	bot := s.StartBot(s.loginBotData(longLoginTimeout))
	s.serve(bot)

	resp, body := s.send(http.MethodGet, fmt.Sprintf("%s%s", s.page.URL, scriptPath), nil, nil)

	s.Require().Equal(http.StatusOK, resp.StatusCode)
	s.Contains(resp.Header.Get("Content-Type"), "javascript")
	s.Contains(body, streamPath)
	s.Equal("no-store", resp.Header.Get("Cache-Control"))
	s.Equal("no-referrer", resp.Header.Get("Referrer-Policy"))
	s.Equal("DENY", resp.Header.Get("X-Frame-Options"))
}

func (s *UpworkConnectRegressionSuite) TestPlainRequestToTheStreamIsRefusedAndKeepsTheLogin() {
	cookie, tab := s.startLogin(longLoginTimeout)

	resp, _ := s.send(http.MethodGet, fmt.Sprintf("%s%s", s.page.URL, streamPath), cookie, nil)

	s.Equal(http.StatusBadRequest, resp.StatusCode)
	s.Equal(http.StatusOK, s.viewStatus(cookie))
	s.False(tab.Closed())
}

func (s *UpworkConnectRegressionSuite) TestNewerStreamReplacesTheOlder() {
	cookie, tab := s.startLogin(longLoginTimeout)
	older := s.openStream(cookie)
	defer s.closeStream(older)
	_, _, err := older.ReadMessage()
	s.Require().NoError(err)

	newer := s.openStream(cookie)
	defer s.closeStream(newer)

	var readErr error
	for readErr == nil {
		var kind int
		var msg []byte
		kind, msg, readErr = older.ReadMessage()
		s.NotEqual(websocket.TextMessage, kind, "the older stream got %s", msg)
	}
	var netErr net.Error
	s.False(errors.As(readErr, &netErr) && netErr.Timeout(), "the older stream stayed open: %v", readErr)
	s.Require().NoError(newer.WriteJSON(map[string]any{"type": "click", "x": 7, "y": 8}))
	s.Eventually(func() bool { return len(tab.Inputs()) == 1 }, connectWait, connectPoll)
	s.Equal([]upwork.InputEvent{{Kind: upwork.InputClick, X: 7, Y: 8}}, tab.Inputs())
	s.Len(tab.Sizes(), 2)
	s.False(tab.Closed())
}

func (s *UpworkConnectRegressionSuite) TestStreamDropsRefusedAndTooLongInput() {
	cookie, tab := s.startLogin(longLoginTimeout)
	conn := s.openStream(cookie)
	defer s.closeStream(conn)
	longest := strings.Repeat("a", maxTypedText)

	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "size", "width": 800, "height": 600}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "key", "key": "F5"}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "text", "text": fmt.Sprintf("%sb", longest)}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "text", "text": ""}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "text", "text": longest}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "click", "x": 1, "y": 2}))

	want := []upwork.InputEvent{{Kind: upwork.InputText, Text: longest}, {Kind: upwork.InputClick, X: 1, Y: 2}}
	s.Eventually(func() bool { return len(tab.Inputs()) >= len(want) }, connectWait, connectPoll)
	s.Equal(want, tab.Inputs())
	s.Equal([]upwork.ScreenSize{{Width: 390, Height: 844}}, tab.Sizes())
}

func (s *UpworkConnectRegressionSuite) TestFailedSlackReplyIsLogged() {
	responses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer responses.Close()
	bot := s.StartBot(s.loginBotData(linkTimeout))
	s.serve(bot)
	s.Require().NotEmpty(linkPattern.FindString(s.connectWith(bot, fmt.Sprintf("%s/response/1", responses.URL))))

	s.Eventually(func() bool { return strings.Contains(s.logs.String(), `"level":"error"`) }, connectWait, connectPoll)
	s.Empty(s.tabs.Started())
}

func (s *UpworkConnectRegressionSuite) TestOneMinuteLinkSaysOneMinute() {
	bot := s.StartBot(s.loginBotData(time.Minute))
	s.serve(bot)

	answer := s.connectWith(bot, s.Slack.NewResponseURL())

	s.Contains(answer, "expires in 1 minute:")
}

func (s *UpworkConnectRegressionSuite) TestConnectAfterTheBotStoppedStartsNoLogin() {
	bot := s.StartBot(s.loginBotData(longLoginTimeout))
	s.serve(bot)
	s.StopBot(bot)

	answer := s.connectWith(bot, s.Slack.NewResponseURL())

	s.Equal(failedText, answer)
	s.Empty(s.tabs.Started())
}
