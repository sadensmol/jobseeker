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
	"regexp"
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
	"github.com/sadensmol/jobseeker/internal/upwork"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	upworkCommand      = "/upwork"
	upworkUsage        = "/upwork connect"
	connectedText      = "Upwork is connected."
	notInTimeText      = "The Upwork login did not finish in time. Run /upwork connect again."
	pageOffText        = "The Upwork login page is off"
	loginURLKey        = "JOBSEEKER_UPWORK_LOGIN_URL"
	expiredOrUsedText  = "expired or was used"
	pageCookieName     = "upwork_login"
	linkPathPrefix     = "/upwork/login/"
	viewPath           = "/upwork/login"
	streamPath         = "/upwork/login/ws"
	otherOrigin        = "https://evil.example"
	unknownLinkSecret  = "qa-unknown-link-secret-AAAAAAAAAAAAAAAAAAAAAAAA"
	productionTimeout  = 10 * time.Minute
	longLoginTimeout   = 30 * time.Second
	linkTimeout        = time.Second
	loginTimeout       = 1500 * time.Millisecond
	connectWait        = 10 * time.Second
	connectPoll        = 20 * time.Millisecond
	minLinkSecretChars = 32
)

var linkPattern = regexp.MustCompile(`https://[^\s<>|]+`)

type UpworkConnectSuite struct {
	tests.Suite
	tabs      *tests.FakeUpworkTabs
	logs      *syncBuffer
	loginFile string
	page      *httptest.Server
	pageOf    atomic.Pointer[http.Handler]
}

func TestUpworkConnectSuite(t *testing.T) {
	suite.Run(t, &UpworkConnectSuite{})
}

func (s *UpworkConnectSuite) SetupTest() {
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

func (s *UpworkConnectSuite) TearDownTest() {
	s.Suite.TearDownTest()
	s.page.Close()
}

func (s *UpworkConnectSuite) loginBotData(timeout time.Duration) app.BotData {
	d := s.BotData()
	d.UpworkLoginURL = s.page.URL
	d.UpworkLoginFile = s.loginFile
	d.UpworkLoginTimeout = timeout
	d.NewUpworkTab = s.tabs.New
	return d
}

func (s *UpworkConnectSuite) startLoginBot(timeout time.Duration) *app.Bot {
	bot := s.StartBot(s.loginBotData(timeout))
	page := bot.UpworkLoginPage()
	s.pageOf.Store(&page)
	return bot
}

type upworkAnswer struct {
	text         string
	responseType string
	responseURL  string
}

func (s *UpworkConnectSuite) upwork(bot *app.Bot, userID, text string) upworkAnswer {
	responseURL := s.Slack.NewResponseURL()
	ack := bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     upworkCommand,
		Text:        text,
		UserID:      userID,
		ChannelID:   tests.ChannelID,
		ResponseURL: responseURL,
	})
	bot.Wait()
	raw, err := json.Marshal(ack)
	s.Require().NoError(err)
	responseType, _ := ack["response_type"].(string)
	return upworkAnswer{text: tests.MessageText(raw), responseType: responseType, responseURL: responseURL}
}

// connect runs /upwork connect as the owner and returns the link of the answer.
func (s *UpworkConnectSuite) connect(bot *app.Bot) (string, upworkAnswer) {
	answer := s.upwork(bot, tests.OwnerID, "connect")
	link := linkPattern.FindString(answer.text)
	s.Require().NotEmpty(link, "no link in the answer %q", answer.text)
	return link, answer
}

func (s *UpworkConnectSuite) send(method, target string, cookie *http.Cookie) (*http.Response, string) {
	req, err := http.NewRequestWithContext(s.Ctx, method, target, strings.NewReader(""))
	s.Require().NoError(err)
	req.Header.Set("Origin", s.page.URL)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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

func pageCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == pageCookieName {
			return c
		}
	}
	return nil
}

// start presses Start on the link page and returns the page cookie.
func (s *UpworkConnectSuite) start(link string) *http.Cookie {
	resp, body := s.send(http.MethodPost, link, nil)
	s.Require().Equal(http.StatusSeeOther, resp.StatusCode, body)
	cookie := pageCookie(resp)
	s.Require().NotNil(cookie, "no %s cookie", pageCookieName)
	return cookie
}

func (s *UpworkConnectSuite) waitTab(n int) *tests.FakeUpworkTab {
	s.Require().Eventually(func() bool { return len(s.tabs.Started()) == n }, connectWait, connectPoll)
	return s.tabs.Started()[n-1]
}

func (s *UpworkConnectSuite) viewStatus(cookie *http.Cookie) int {
	resp, _ := s.send(http.MethodGet, fmt.Sprintf("%s%s", s.page.URL, viewPath), cookie)
	return resp.StatusCode
}

func (s *UpworkConnectSuite) dialStream(cookie *http.Cookie, origin string) (*websocket.Conn, *http.Response, error) {
	transport, ok := s.page.Client().Transport.(*http.Transport)
	s.Require().True(ok)
	dialer := websocket.Dialer{TLSClientConfig: transport.TLSClientConfig, HandshakeTimeout: connectWait}
	header := http.Header{"Origin": {origin}}
	if cookie != nil {
		header.Set("Cookie", fmt.Sprintf("%s=%s", cookie.Name, cookie.Value))
	}
	streamURL := fmt.Sprintf("wss%s%s", strings.TrimPrefix(s.page.URL, "https"), streamPath)
	return dialer.DialContext(s.Ctx, streamURL, header)
}

func (s *UpworkConnectSuite) openStream(cookie *http.Cookie) *websocket.Conn {
	conn, resp, err := s.dialStream(cookie, s.page.URL)
	if resp != nil {
		s.Require().NoError(resp.Body.Close())
	}
	s.Require().NoError(err)
	s.Require().NoError(conn.SetReadDeadline(time.Now().Add(connectWait)))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "size", "width": 390, "height": 844}))
	return conn
}

func (s *UpworkConnectSuite) closeStream(conn *websocket.Conn) {
	if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		s.Require().NoError(err)
	}
}

func (s *UpworkConnectSuite) replies(answer upworkAnswer) []string {
	return s.Slack.Replies(answer.responseURL)
}

func (s *UpworkConnectSuite) noLoginFile() {
	_, err := os.Stat(s.loginFile)
	s.ErrorIs(err, os.ErrNotExist)
}

func (s *UpworkConnectSuite) TestConnectAnswersTheOwnerPrivatelyWithAOneTimeLink() {
	bot := s.startLoginBot(productionTimeout)

	link, answer := s.connect(bot)

	s.Equal(string(slack.ResponseTypeEphemeral), answer.responseType)
	s.True(strings.HasPrefix(link, fmt.Sprintf("%s%s", s.page.URL, linkPathPrefix)), link)
	s.Contains(answer.text, "works once")
	s.Contains(answer.text, "10 minutes")
	s.Empty(s.tabs.Started())
}

func (s *UpworkConnectSuite) TestEachConnectMakesANewUnguessableLink() {
	bot := s.startLoginBot(longLoginTimeout)
	prefix := fmt.Sprintf("%s%s", s.page.URL, linkPathPrefix)

	first, _ := s.connect(bot)
	second, _ := s.connect(bot)

	s.NotEqual(first, second)
	for _, link := range []string{first, second} {
		s.Require().True(strings.HasPrefix(link, prefix), link)
		s.GreaterOrEqual(len(strings.TrimPrefix(link, prefix)), minLinkSecretChars, link)
	}
}

func (s *UpworkConnectSuite) TestUpworkWithOtherTextAnswersTheUsage() {
	bot := s.startLoginBot(longLoginTimeout)

	for _, text := range []string{"", "disconnect", "connect now", "list"} {
		s.Run(fmt.Sprintf("text %q", text), func() {
			answer := s.upwork(bot, tests.OwnerID, text)

			s.Equal(upworkUsage, answer.text)
		})
	}
	s.Empty(s.tabs.Started())
}

func (s *UpworkConnectSuite) TestUpworkFromAnotherUserIsRefusedAndKeepsTheOwnerLink() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)

	answer := s.upwork(bot, tests.OtherUserID, "connect")

	s.Equal(tests.OwnerOnly, answer.text)
	s.NotRegexp(linkPattern, answer.text)
	resp, body := s.send(http.MethodPost, link, nil)
	s.Equal(http.StatusSeeOther, resp.StatusCode, body)
}

func (s *UpworkConnectSuite) TestConnectWithoutLoginAddressSaysThePageIsOff() {
	d := s.BotData()
	d.UpworkLoginFile = s.loginFile
	d.NewUpworkTab = s.tabs.New
	bot := s.StartBot(d)

	answer := s.upwork(bot, tests.OwnerID, "connect")

	s.Contains(answer.text, pageOffText)
	s.Contains(answer.text, loginURLKey)
	s.NotRegexp(linkPattern, answer.text)
	rec := httptest.NewRecorder()
	bot.UpworkLoginPage().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s%s", linkPathPrefix, unknownLinkSecret), nil))
	s.Equal(http.StatusNotFound, rec.Code)
	s.Empty(s.tabs.Started())
}

func (s *UpworkConnectSuite) TestOpeningTheLinkShowsAStartPageAndKeepsTheLink() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)

	for range 2 {
		resp, body := s.send(http.MethodGet, link, nil)

		s.Require().Equal(http.StatusOK, resp.StatusCode, body)
		s.Contains(strings.ToLower(body), "<form")
		s.Contains(strings.ToLower(body), `method="post"`)
		s.Nil(pageCookie(resp))
	}
	s.Empty(s.tabs.Started())
	s.start(link)
}

func (s *UpworkConnectSuite) TestStartUsesTheLinkSetsAPrivateCookieAndOpensTheView() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)

	resp, body := s.send(http.MethodPost, link, nil)

	s.Require().Equal(http.StatusSeeOther, resp.StatusCode, body)
	s.Equal(viewPath, resp.Header.Get("Location"))
	cookie := pageCookie(resp)
	s.Require().NotNil(cookie)
	s.NotEmpty(cookie.Value)
	s.True(cookie.HttpOnly)
	s.True(cookie.Secure)
	s.Equal(http.SameSiteStrictMode, cookie.SameSite)
	tab := s.waitTab(1)
	s.Eventually(func() bool { return len(tab.Navigated()) > 0 }, connectWait, connectPoll)
	s.Equal(tests.UpworkLoginPage, tab.Navigated()[0])
	s.Equal(http.StatusOK, s.viewStatus(cookie))
}

func (s *UpworkConnectSuite) TestUsedLinkIsRefused() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	s.start(link)

	resp, body := s.send(http.MethodPost, link, nil)

	s.Equal(http.StatusGone, resp.StatusCode)
	s.Contains(body, expiredOrUsedText)
	s.Nil(pageCookie(resp))
	s.Len(s.tabs.Started(), 1)
}

func (s *UpworkConnectSuite) TestUnknownLinkIsRefused() {
	bot := s.startLoginBot(longLoginTimeout)
	s.connect(bot)

	resp, body := s.send(http.MethodPost, fmt.Sprintf("%s%s%s", s.page.URL, linkPathPrefix, unknownLinkSecret), nil)

	s.Equal(http.StatusGone, resp.StatusCode)
	s.Contains(body, expiredOrUsedText)
	s.Nil(pageCookie(resp))
	s.Empty(s.tabs.Started())
}

func (s *UpworkConnectSuite) TestExpiredLinkIsRefused() {
	bot := s.startLoginBot(linkTimeout)
	link, answer := s.connect(bot)
	s.Require().Eventually(func() bool { return len(s.replies(answer)) > 0 }, connectWait, connectPoll)

	resp, body := s.send(http.MethodPost, link, nil)

	s.Equal(http.StatusGone, resp.StatusCode)
	s.Contains(body, expiredOrUsedText)
	s.Nil(pageCookie(resp))
	s.Empty(s.tabs.Started())
}

func (s *UpworkConnectSuite) TestNewConnectEndsTheWaitingLogin() {
	bot := s.startLoginBot(longLoginTimeout)
	first, _ := s.connect(bot)
	second, _ := s.connect(bot)

	resp, body := s.send(http.MethodPost, first, nil)

	s.Equal(http.StatusGone, resp.StatusCode, body)
	s.Empty(s.tabs.Started())
	s.start(second)
	s.waitTab(1)
}

func (s *UpworkConnectSuite) TestNewConnectEndsTheRunningLogin() {
	bot := s.startLoginBot(longLoginTimeout)
	first, _ := s.connect(bot)
	cookie := s.start(first)
	tab := s.waitTab(1)
	s.Require().Equal(http.StatusOK, s.viewStatus(cookie))

	s.connect(bot)

	s.Eventually(tab.Closed, connectWait, connectPoll)
	s.Equal(http.StatusForbidden, s.viewStatus(cookie))
	tab.LogIn()
	s.noLoginFile()
}

func (s *UpworkConnectSuite) TestViewWithoutTheCurrentCookieIsForbidden() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)

	s.Equal(http.StatusForbidden, s.viewStatus(nil))
	s.Equal(http.StatusForbidden, s.viewStatus(&http.Cookie{Name: pageCookieName, Value: fmt.Sprintf("%sx", cookie.Value)}))
	s.Equal(http.StatusOK, s.viewStatus(cookie))
}

func (s *UpworkConnectSuite) TestStreamWithTheCurrentCookieOpens() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)

	conn, resp, err := s.dialStream(cookie, s.page.URL)

	s.Require().NoError(err)
	defer s.closeStream(conn)
	s.Equal(http.StatusSwitchingProtocols, resp.StatusCode)
}

func (s *UpworkConnectSuite) TestStreamWithoutTheCurrentCookieIsRefused() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)

	for name, c := range map[string]*http.Cookie{
		"no cookie":    nil,
		"wrong cookie": {Name: pageCookieName, Value: fmt.Sprintf("%sx", cookie.Value)},
	} {
		s.Run(name, func() {
			conn, resp, err := s.dialStream(c, s.page.URL)

			s.Require().Error(err)
			s.Nil(conn)
			s.Require().NotNil(resp)
			s.Equal(http.StatusForbidden, resp.StatusCode)
		})
	}
}

func (s *UpworkConnectSuite) TestStreamFromAnotherOriginIsRefused() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	s.Require().Equal(http.StatusOK, s.viewStatus(cookie))

	conn, resp, err := s.dialStream(cookie, otherOrigin)

	s.Require().Error(err)
	s.Nil(conn)
	s.Require().NotNil(resp)
	s.Equal(http.StatusForbidden, resp.StatusCode)
	tab := s.waitTab(1)
	s.Empty(tab.Sizes())
}

func (s *UpworkConnectSuite) TestStreamSendsTheBrowserScreen() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	tab := s.waitTab(1)

	conn := s.openStream(cookie)
	defer s.closeStream(conn)

	kind, frame, err := conn.ReadMessage()
	s.Require().NoError(err)
	s.Equal(websocket.BinaryMessage, kind)
	s.Equal(tests.FakeFrame, frame)
	s.Equal([]upwork.ScreenSize{{Width: 390, Height: 844}}, tab.Sizes())
}

func (s *UpworkConnectSuite) TestStreamPassesClicksScrollsTextAndKeys() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	tab := s.waitTab(1)
	conn := s.openStream(cookie)
	defer s.closeStream(conn)

	for _, msg := range []map[string]any{
		{"type": "click", "x": 10, "y": 20},
		{"type": "scroll", "x": 5, "y": 6, "dy": 120},
		{"type": "text", "text": "owner@example.com"},
		{"type": "key", "key": "Enter"},
	} {
		s.Require().NoError(conn.WriteJSON(msg))
	}

	want := []upwork.InputEvent{
		{Kind: upwork.InputClick, X: 10, Y: 20},
		{Kind: upwork.InputScroll, X: 5, Y: 6, DeltaY: 120},
		{Kind: upwork.InputText, Text: "owner@example.com"},
		{Kind: upwork.InputKey, Key: "Enter"},
	}
	s.Eventually(func() bool { return len(tab.Inputs()) >= len(want) }, connectWait, connectPoll)
	s.Equal(want, tab.Inputs())
}

func (s *UpworkConnectSuite) TestStreamPassesEveryAllowedKey() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	tab := s.waitTab(1)
	conn := s.openStream(cookie)
	defer s.closeStream(conn)
	keys := []string{"Enter", "Backspace", "Tab", "Escape", "Delete", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"}

	for _, key := range keys {
		s.Require().NoError(conn.WriteJSON(map[string]any{"type": "key", "key": key}))
	}

	want := make([]upwork.InputEvent, 0, len(keys))
	for _, key := range keys {
		want = append(want, upwork.InputEvent{Kind: upwork.InputKey, Key: key})
	}
	s.Eventually(func() bool { return len(tab.Inputs()) >= len(want) }, connectWait, connectPoll)
	s.Equal(want, tab.Inputs())
}

func (s *UpworkConnectSuite) TestStreamIgnoresOtherMessages() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	tab := s.waitTab(1)
	conn := s.openStream(cookie)
	defer s.closeStream(conn)

	s.Require().NoError(conn.WriteMessage(websocket.TextMessage, []byte("not json")))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "drag", "x": 1, "y": 2}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "eval", "text": "document.cookie"}))
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "click", "x": 30, "y": 40}))

	want := []upwork.InputEvent{{Kind: upwork.InputClick, X: 30, Y: 40}}
	s.Eventually(func() bool { return len(tab.Inputs()) >= len(want) }, connectWait, connectPoll)
	s.Equal(want, tab.Inputs())
}

func (s *UpworkConnectSuite) TestLoggedInPageSavesTheLoginAndTellsTheOwner() {
	bot := s.startLoginBot(longLoginTimeout)
	link, answer := s.connect(bot)
	s.start(link)
	tab := s.waitTab(1)

	tab.LogIn()

	s.Require().Eventually(func() bool {
		_, err := os.Stat(s.loginFile)
		return err == nil && tab.Closed() && len(s.replies(answer)) > 0
	}, connectWait, connectPoll)
	s.Equal([]string{connectedText}, s.replies(answer))
	info, err := os.Stat(s.loginFile)
	s.Require().NoError(err)
	s.Equal(os.FileMode(0o600), info.Mode().Perm())
	saved, err := upwork.LoadSession(s.loginFile, filepath.Join(s.T().TempDir(), "missing-cache.json"))
	s.Require().NoError(err)
	s.Equal([]upwork.Cookie{{Name: "master_access_token", Value: tests.UpworkSessionSecret, Domain: ".upwork.com", Path: "/", Secure: true, HTTPOnly: true}}, saved.Cookies)
}

func (s *UpworkConnectSuite) TestPageSaysTheLoginIsDone() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	cookie := s.start(link)
	tab := s.waitTab(1)
	conn := s.openStream(cookie)
	defer s.closeStream(conn)

	tab.LogIn()

	var done struct{ Type, Text string }
	for done.Type != "done" {
		kind, msg, err := conn.ReadMessage()
		s.Require().NoError(err, "the stream ended without a done message")
		if kind == websocket.TextMessage {
			s.Require().NoError(json.Unmarshal(msg, &done))
		}
	}
	s.Contains(done.Text, "connected")
}

func (s *UpworkConnectSuite) TestUnusedLinkEndsAfterTheTimeout() {
	bot := s.startLoginBot(linkTimeout)

	_, answer := s.connect(bot)

	s.Require().Eventually(func() bool { return len(s.replies(answer)) > 0 }, connectWait, connectPoll)
	s.Equal([]string{notInTimeText}, s.replies(answer))
	s.Empty(s.tabs.Started())
	s.noLoginFile()
}

func (s *UpworkConnectSuite) TestUnfinishedLoginEndsAfterTheTimeout() {
	bot := s.startLoginBot(loginTimeout)
	link, answer := s.connect(bot)
	cookie := s.start(link)
	tab := s.waitTab(1)

	s.Require().Eventually(func() bool { return tab.Closed() && len(s.replies(answer)) > 0 }, connectWait, connectPoll)

	s.Equal([]string{notInTimeText}, s.replies(answer))
	s.noLoginFile()
	s.Equal(http.StatusForbidden, s.viewStatus(cookie))
}

func (s *UpworkConnectSuite) TestLoginFlowKeepsSecretsOutOfTheLogs() {
	bot := s.startLoginBot(longLoginTimeout)
	link, answer := s.connect(bot)
	resp, body := s.send(http.MethodGet, link, nil)
	s.Require().Equal(http.StatusOK, resp.StatusCode, body)
	cookie := s.start(link)
	s.Require().Equal(http.StatusOK, s.viewStatus(cookie))
	tab := s.waitTab(1)
	conn := s.openStream(cookie)
	defer s.closeStream(conn)
	s.Require().NoError(conn.WriteJSON(map[string]any{"type": "text", "text": "owner-password-qa-77"}))
	s.Require().Eventually(func() bool { return len(tab.Inputs()) == 1 }, connectWait, connectPoll)

	tab.LogIn()

	s.Require().Eventually(func() bool { return len(s.replies(answer)) > 0 }, connectWait, connectPoll)
	logs := s.logs.String()
	s.NotEmpty(logs)
	for _, secret := range []string{strings.TrimPrefix(link, fmt.Sprintf("%s%s", s.page.URL, linkPathPrefix)), cookie.Value, tests.UpworkSessionSecret, "owner-password-qa-77"} {
		s.NotContains(logs, secret)
	}
}

func (s *UpworkConnectSuite) TestStoppingTheBotEndsTheRunningLogin() {
	bot := s.startLoginBot(longLoginTimeout)
	link, _ := s.connect(bot)
	s.start(link)
	tab := s.waitTab(1)

	s.StopBot(bot)

	s.True(tab.Closed())
	tab.LogIn()
	s.noLoginFile()
}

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

func TestUpworkConnectRegressionSuite(t *testing.T) {
	suite.Run(t, &UpworkConnectRegressionSuite{})
}
