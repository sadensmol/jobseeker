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
	"os"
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
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/tunnel"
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

func (s *UpworkConnectRegressionSuite) TestTheReadyPathAnswersWithNoLogin() {
	bot := s.StartBot(s.loginBotData(longLoginTimeout))
	s.serve(bot)

	resp, body := s.send(http.MethodGet, fmt.Sprintf("%s%s", s.page.URL, service.UpworkLoginReadyPath), nil, nil)

	s.Equal(http.StatusOK, resp.StatusCode, "the bot probes this path through a new tunnel before it posts the link")
	s.Equal("ok", body)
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

const (
	qaTunnelAddress = "https://qa-regression-name.trycloudflare.com"
	tunnelOrigin    = "http://127.0.0.1:8081"
	tunnelWait      = 10 * time.Second
)

func fakeTunnelProgram(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "cloudflared")
	s := fmt.Sprintf("#!/bin/sh\n%s\n", body)
	if err := os.WriteFile(bin, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestTunnelOpenIgnoresOutputAfterTheAddress(t *testing.T) {
	bin := fakeTunnelProgram(t, fmt.Sprintf("echo 'INF |  %s  |' >&2\necho 'INF Registered tunnel connection' >&2\necho 'INF Updated to new configuration' >&2\nexec /bin/sleep 600", qaTunnelAddress))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	address, err := tunnel.Open(ctx, tunnel.OpenData{Bin: bin, Origin: tunnelOrigin, Wait: tunnelWait})

	if err != nil || address != qaTunnelAddress {
		t.Fatalf("want %s, got %q and %v", qaTunnelAddress, address, err)
	}
}

func TestTunnelOpenThatExitsWithoutAnAddressShowsTheLastLines(t *testing.T) {
	bin := fakeTunnelProgram(t, "for n in 1 2 3 4 5 6 7; do echo \"ERR line $n\" >&2; done\nexit 0")

	address, err := tunnel.Open(context.Background(), tunnel.OpenData{Bin: bin, Origin: tunnelOrigin, Wait: tunnelWait})

	if err == nil || address != "" {
		t.Fatalf("want an error, got %q and %v", address, err)
	}
	for _, want := range []string{"line 3", "line 7"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error %q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "line 2") {
		t.Errorf("the error %q keeps more than the last 5 lines", err)
	}
}

func TestTunnelOpenStopsWaitingWhenTheContextEnds(t *testing.T) {
	bin := fakeTunnelProgram(t, "exec /bin/sleep 600")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	started := time.Now()

	_, err := tunnel.Open(ctx, tunnel.OpenData{Bin: bin, Origin: tunnelOrigin, Wait: tunnelWait})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if time.Since(started) >= tunnelWait {
		t.Errorf("Open waited %s after the context ended", time.Since(started))
	}
}

func TestTunnelGetsTheTempFolderAsHomeWithoutAHome(t *testing.T) {
	t.Setenv("HOME", "")
	bin := fakeTunnelProgram(t, fmt.Sprintf("printf '%%s' \"$HOME\" > \"${0%%/*}/home\"\necho 'INF %s' >&2\nexec /bin/sleep 600", qaTunnelAddress))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, err := tunnel.Open(ctx, tunnel.OpenData{Bin: bin, Origin: tunnelOrigin, Wait: tunnelWait})

	if err != nil {
		t.Fatal(err)
	}
	home, err := os.ReadFile(filepath.Join(filepath.Dir(bin), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if string(home) != os.TempDir() {
		t.Errorf("want HOME %s, got %q", os.TempDir(), home)
	}
}

type UpworkTunnelRegressionSuite struct {
	tests.Suite
	tabs    *tests.FakeUpworkTabs
	tunnels *fakeTunnels
	logs    *syncBuffer
	pageOf  atomic.Pointer[http.Handler]
}

func TestUpworkTunnelRegressionSuite(t *testing.T) {
	suite.Run(t, &UpworkTunnelRegressionSuite{})
}

func (s *UpworkTunnelRegressionSuite) SetupTest() {
	s.Suite.SetupTest()
	s.logs = &syncBuffer{}
	s.Ctx = zerolog.New(s.logs).WithContext(context.Background())
	s.tabs = tests.NewFakeUpworkTabs()
	s.pageOf.Store(nil)
	s.tunnels = &fakeTunnels{baseCtx: s.Ctx, page: func(w http.ResponseWriter, r *http.Request) {
		h := s.pageOf.Load()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		(*h).ServeHTTP(w, r)
	}}
}

func (s *UpworkTunnelRegressionSuite) TearDownTest() {
	s.Suite.TearDownTest()
	s.tunnels.close()
}

func (s *UpworkTunnelRegressionSuite) startBot(delay time.Duration) *app.Bot {
	s.tunnels.delay = delay
	d := s.BotData()
	d.UpworkLoginFile = filepath.Join(s.T().TempDir(), "upwork-login.json")
	d.UpworkLoginTimeout = longLoginTimeout
	d.NewUpworkTab = s.tabs.New
	d.OpenUpworkTunnel = s.tunnels.open
	bot := s.StartBot(d)
	page := bot.UpworkLoginPage()
	s.pageOf.Store(&page)
	return bot
}

func (s *UpworkTunnelRegressionSuite) connect(bot *app.Bot, responseURL string) {
	bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     upworkCommand,
		Text:        "connect",
		UserID:      tests.OwnerID,
		ChannelID:   tests.ChannelID,
		ResponseURL: responseURL,
	})
}

func (s *UpworkTunnelRegressionSuite) streamStatus(base string) int {
	srv := s.tunnels.all()[0].server
	transport, ok := srv.Client().Transport.(*http.Transport)
	s.Require().True(ok)
	dialer := websocket.Dialer{TLSClientConfig: transport.TLSClientConfig, HandshakeTimeout: connectWait}
	header := http.Header{"Origin": {base}, "Cookie": {fmt.Sprintf("%s=qa-no-login", pageCookieName)}}
	conn, resp, err := dialer.DialContext(s.Ctx, fmt.Sprintf("wss%s%s", strings.TrimPrefix(base, "https"), streamPath), header)
	if err == nil {
		s.closeConn(conn)
	}
	s.Require().NotNil(resp)
	return resp.StatusCode
}

func (s *UpworkTunnelRegressionSuite) closeConn(conn *websocket.Conn) {
	if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		s.Require().NoError(err)
	}
}

func (s *UpworkTunnelRegressionSuite) TestStreamWithoutALoginOrWhileTheTunnelOpensIsRefused() {
	bot := s.startBot(0)
	base, err := s.tunnels.open(s.Ctx)
	s.Require().NoError(err)

	s.Equal(http.StatusForbidden, s.streamStatus(base), "no login")

	s.tunnels.delay = slowTunnelDelay
	s.connect(bot, s.Slack.NewResponseURL())

	s.Equal(http.StatusForbidden, s.streamStatus(base), "the tunnel still opens")
}

func (s *UpworkTunnelRegressionSuite) TestLoginReplacedWhileItsTunnelOpensSendsNoLink() {
	bot := s.startBot(slowTunnelDelay)
	older := s.Slack.NewResponseURL()
	newer := s.Slack.NewResponseURL()

	s.connect(bot, older)
	s.connect(bot, newer)

	s.Require().Eventually(func() bool { return len(s.Slack.Replies(newer)) > 0 }, connectWait, connectPoll)
	s.Regexp(linkPattern, s.Slack.Replies(newer)[0])
	time.Sleep(quietWait)
	s.Empty(s.Slack.Replies(older))
	s.Len(s.tunnels.all(), 1)
}

func (s *UpworkTunnelRegressionSuite) TestFailedLinkReplyIsLogged() {
	responses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer responses.Close()
	bot := s.startBot(0)

	s.connect(bot, fmt.Sprintf("%s/response/1", responses.URL))

	s.Eventually(func() bool { return strings.Contains(s.logs.String(), `"level":"error"`) }, connectWait, connectPoll)
	s.Len(s.tunnels.all(), 1)
	s.Empty(s.tabs.Started())
}
