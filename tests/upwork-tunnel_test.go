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
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"github.com/slack-go/slack"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

const (
	onItsWayText     = "Opening a private Upwork login link. It comes here in a minute."
	tunnelFailedText = "Cannot open the Upwork login link. See the logs."
	cloudflaredKey   = "JOBSEEKER_CLOUDFLARED"
	tunnelDelay      = time.Second
	slowTunnelDelay  = 1500 * time.Millisecond
	quietWait        = 1500 * time.Millisecond
)

type fakeTunnel struct {
	server *httptest.Server
	ctx    context.Context
}

func (t *fakeTunnel) closed() bool {
	return t.ctx.Err() != nil
}

type fakeTunnels struct {
	mu      sync.Mutex
	page    func(http.ResponseWriter, *http.Request)
	baseCtx context.Context
	err     error
	delay   time.Duration
	opened  []*fakeTunnel
}

func (f *fakeTunnels) open(ctx context.Context) (string, error) {
	f.mu.Lock()
	err, delay := f.err, f.delay
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if err != nil {
		return "", err
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(f.page))
	server.Config.BaseContext = func(net.Listener) context.Context { return f.baseCtx }
	server.StartTLS()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, &fakeTunnel{server: server, ctx: ctx})
	return server.URL, nil
}

func (f *fakeTunnels) all() []*fakeTunnel {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*fakeTunnel(nil), f.opened...)
}

func (f *fakeTunnels) close() {
	for _, t := range f.all() {
		t.server.Close()
	}
}

type UpworkTunnelSuite struct {
	tests.Suite
	tabs      *tests.FakeUpworkTabs
	tunnels   *fakeTunnels
	logs      *syncBuffer
	loginFile string
	client    *http.Client
	trust     *httptest.Server
	pageOf    atomic.Pointer[http.Handler]
}

func TestUpworkTunnelSuite(t *testing.T) {
	suite.Run(t, &UpworkTunnelSuite{})
}

func (s *UpworkTunnelSuite) SetupTest() {
	s.Suite.SetupTest()
	s.logs = &syncBuffer{}
	s.Ctx = zerolog.New(s.logs).WithContext(context.Background())
	s.tabs = tests.NewFakeUpworkTabs()
	s.loginFile = filepath.Join(s.T().TempDir(), "data", "upwork-login.json")
	s.pageOf.Store(nil)
	s.tunnels = &fakeTunnels{baseCtx: s.Ctx, page: func(w http.ResponseWriter, r *http.Request) {
		h := s.pageOf.Load()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		(*h).ServeHTTP(w, r)
	}}
	s.trust = httptest.NewTLSServer(http.NotFoundHandler())
	s.client = s.trust.Client()
	s.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}

func (s *UpworkTunnelSuite) TearDownTest() {
	s.Suite.TearDownTest()
	s.tunnels.close()
	s.trust.Close()
}

func (s *UpworkTunnelSuite) tunnelBotData(timeout time.Duration) app.BotData {
	d := s.BotData()
	d.UpworkLoginFile = s.loginFile
	d.UpworkLoginTimeout = timeout
	d.NewUpworkTab = s.tabs.New
	d.OpenUpworkTunnel = s.tunnels.open
	return d
}

func (s *UpworkTunnelSuite) startTunnelBot(timeout time.Duration) *app.Bot {
	bot := s.StartBot(s.tunnelBotData(timeout))
	page := bot.UpworkLoginPage()
	s.pageOf.Store(&page)
	return bot
}

type tunnelConnect struct {
	ack          string
	responseType string
	responseURL  string
	took         time.Duration
}

func (s *UpworkTunnelSuite) upwork(bot *app.Bot, text string) tunnelConnect {
	responseURL := s.Slack.NewResponseURL()
	started := time.Now()
	ack := bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     upworkCommand,
		Text:        text,
		UserID:      tests.OwnerID,
		ChannelID:   tests.ChannelID,
		ResponseURL: responseURL,
	})
	took := time.Since(started)
	raw, err := json.Marshal(ack)
	s.Require().NoError(err)
	responseType, _ := ack["response_type"].(string)
	return tunnelConnect{ack: tests.MessageText(raw), responseType: responseType, responseURL: responseURL, took: took}
}

func (s *UpworkTunnelSuite) linkReply(c tunnelConnect) (string, string) {
	var reply string
	s.Require().Eventually(func() bool {
		for _, r := range s.Slack.Replies(c.responseURL) {
			if linkPattern.MatchString(r) {
				reply = r
				return true
			}
		}
		return false
	}, connectWait, connectPoll, "no link reply; replies %q", s.Slack.Replies(c.responseURL))
	return linkPattern.FindString(reply), reply
}

func (s *UpworkTunnelSuite) connect(bot *app.Bot) (string, tunnelConnect) {
	c := s.upwork(bot, "connect")
	link, _ := s.linkReply(c)
	return link, c
}

func origin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s://%s", u.Scheme, u.Host)
}

func (s *UpworkTunnelSuite) send(method, target string, cookie *http.Cookie) (*http.Response, string) {
	req, err := http.NewRequestWithContext(s.Ctx, method, target, strings.NewReader(""))
	s.Require().NoError(err)
	req.Header.Set("Origin", origin(target))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	resp, err := s.client.Do(req)
	s.Require().NoError(err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	return resp, string(body)
}

func (s *UpworkTunnelSuite) start(link string) *http.Cookie {
	resp, body := s.send(http.MethodPost, link, nil)
	s.Require().Equal(http.StatusSeeOther, resp.StatusCode, body)
	cookie := pageCookie(resp)
	s.Require().NotNil(cookie)
	return cookie
}

func (s *UpworkTunnelSuite) waitTunnels(n int) []*fakeTunnel {
	s.Require().Eventually(func() bool { return len(s.tunnels.all()) == n }, connectWait, connectPoll)
	return s.tunnels.all()
}

func (s *UpworkTunnelSuite) dialStream(base string, cookie *http.Cookie, pageOrigin string) (*websocket.Conn, *http.Response, error) {
	transport, ok := s.client.Transport.(*http.Transport)
	s.Require().True(ok)
	dialer := websocket.Dialer{TLSClientConfig: transport.TLSClientConfig, HandshakeTimeout: connectWait}
	header := http.Header{"Origin": {pageOrigin}, "Cookie": {fmt.Sprintf("%s=%s", cookie.Name, cookie.Value)}}
	return dialer.DialContext(s.Ctx, fmt.Sprintf("wss%s%s", strings.TrimPrefix(base, "https"), streamPath), header)
}

func (s *UpworkTunnelSuite) closeStream(conn *websocket.Conn) {
	if err := conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		s.Require().NoError(err)
	}
}

func (s *UpworkTunnelSuite) noLoginFile() {
	_, err := os.Stat(s.loginFile)
	s.ErrorIs(err, os.ErrNotExist)
}

func (s *UpworkTunnelSuite) TestConnectWithoutTunnelOrAddressNamesBothSettings() {
	d := s.BotData()
	d.UpworkLoginFile = s.loginFile
	d.NewUpworkTab = s.tabs.New
	bot := s.StartBot(d)

	c := s.upwork(bot, "connect")

	s.Contains(c.ack, pageOffText)
	s.Contains(c.ack, cloudflaredKey)
	s.Contains(c.ack, loginURLKey)
	s.NotRegexp(linkPattern, c.ack)
	s.Empty(s.tunnels.all())
}

func (s *UpworkTunnelSuite) TestBotWithTunnelAndFixedAddressRefusesToStart() {
	d := s.tunnelBotData(longLoginTimeout)
	d.UpworkLoginURL = s.trust.URL

	bot, err := app.NewBot(s.Ctx, d)

	if bot != nil {
		s.NoError(bot.Close())
	}
	s.Require().Error(err)
	s.Nil(bot)
}

func (s *UpworkTunnelSuite) TestTunnelConnectAnswersAtOnceAndSendsTheLinkLater() {
	s.tunnels.delay = tunnelDelay
	bot := s.startTunnelBot(productionTimeout)

	c := s.upwork(bot, "connect")

	s.Equal(onItsWayText, c.ack)
	s.Equal(string(slack.ResponseTypeEphemeral), c.responseType)
	s.Less(c.took, tunnelDelay)
	link, reply := s.linkReply(c)
	tunnel := s.waitTunnels(1)[0]
	s.True(strings.HasPrefix(link, fmt.Sprintf("%s%s", tunnel.server.URL, linkPathPrefix)), link)
	s.Contains(reply, "works once")
	s.Contains(reply, "10 minutes")
	s.Empty(s.tabs.Started())
	s.start(link)
	s.Require().Eventually(func() bool { return len(s.tabs.Started()) == 1 }, connectWait, connectPoll)
}

func (s *UpworkTunnelSuite) TestTunnelLinkWindowStartsWithTheReply() {
	s.tunnels.delay = slowTunnelDelay
	bot := s.startTunnelBot(linkTimeout)

	link, c := s.connect(bot)

	resp, body := s.send(http.MethodPost, link, nil)
	s.Equal(http.StatusSeeOther, resp.StatusCode, body)
	s.NotContains(s.Slack.Replies(c.responseURL), notInTimeText)
}

func (s *UpworkTunnelSuite) TestTunnelThatFailsAnswersPrivatelyAndStartsNoLogin() {
	s.tunnels.err = errors.New("cloudflared exited: failed to request quick Tunnel: 429 Too Many Requests")
	bot := s.startTunnelBot(linkTimeout)

	c := s.upwork(bot, "connect")

	s.NotRegexp(linkPattern, c.ack)
	s.Require().Eventually(func() bool { return len(s.Slack.Replies(c.responseURL)) > 0 }, connectWait, connectPoll)
	time.Sleep(quietWait)
	s.Equal([]string{tunnelFailedText}, s.Slack.Replies(c.responseURL))
	s.Empty(s.tabs.Started())
	s.Contains(s.logs.String(), `"level":"error"`)
}

func (s *UpworkTunnelSuite) TestTunnelClosesWhenTheLoginIsSaved() {
	bot := s.startTunnelBot(longLoginTimeout)
	link, c := s.connect(bot)
	s.start(link)
	s.Require().Eventually(func() bool { return len(s.tabs.Started()) == 1 }, connectWait, connectPoll)
	tunnel := s.waitTunnels(1)[0]
	s.Require().False(tunnel.closed(), "the tunnel closed before the login ended")

	s.tabs.Started()[0].LogIn()

	s.Require().Eventually(func() bool {
		return tunnel.closed() && slices.Contains(s.Slack.Replies(c.responseURL), connectedText)
	}, connectWait, connectPoll)
}

func (s *UpworkTunnelSuite) TestTunnelClosesWhenTheLinkTimesOut() {
	bot := s.startTunnelBot(linkTimeout)
	_, c := s.connect(bot)
	tunnel := s.waitTunnels(1)[0]

	s.Require().Eventually(func() bool {
		return tunnel.closed() && slices.Contains(s.Slack.Replies(c.responseURL), notInTimeText)
	}, connectWait, connectPoll)
	s.Empty(s.tabs.Started())
	s.noLoginFile()
}

func (s *UpworkTunnelSuite) TestNewConnectOpensANewTunnelAndClosesTheOlder() {
	bot := s.startTunnelBot(longLoginTimeout)
	first, _ := s.connect(bot)

	second, _ := s.connect(bot)

	tunnels := s.waitTunnels(2)
	s.NotEqual(origin(first), origin(second))
	s.Eventually(tunnels[0].closed, connectWait, connectPoll)
	s.False(tunnels[1].closed())
	resp, _ := s.send(http.MethodPost, first, nil)
	s.Equal(http.StatusGone, resp.StatusCode)
	s.start(second)
}

func (s *UpworkTunnelSuite) TestStoppingTheBotClosesTheTunnel() {
	bot := s.startTunnelBot(longLoginTimeout)
	link, _ := s.connect(bot)
	s.start(link)
	tunnel := s.waitTunnels(1)[0]

	s.StopBot(bot)

	s.True(tunnel.closed())
	s.noLoginFile()
}

func (s *UpworkTunnelSuite) TestStreamAcceptsTheCurrentTunnelOrigin() {
	bot := s.startTunnelBot(longLoginTimeout)
	s.connect(bot)
	link, _ := s.connect(bot)
	cookie := s.start(link)

	conn, resp, err := s.dialStream(origin(link), cookie, origin(link))

	s.Require().NoError(err)
	defer s.closeStream(conn)
	s.Equal(http.StatusSwitchingProtocols, resp.StatusCode)
}

func (s *UpworkTunnelSuite) TestStreamRefusesAnEarlierOrOtherTunnelOrigin() {
	bot := s.startTunnelBot(longLoginTimeout)
	first, _ := s.connect(bot)
	link, _ := s.connect(bot)
	cookie := s.start(link)

	for _, pageOrigin := range []string{origin(first), "https://qa-other-name.trycloudflare.com", otherOrigin} {
		s.Run(pageOrigin, func() {
			conn, resp, err := s.dialStream(origin(link), cookie, pageOrigin)

			s.Require().Error(err)
			s.Nil(conn)
			s.Require().NotNil(resp)
			s.Equal(http.StatusForbidden, resp.StatusCode)
		})
	}
}

func (s *UpworkTunnelSuite) TestTunnelLoginKeepsSecretsOutOfTheLogs() {
	bot := s.startTunnelBot(longLoginTimeout)
	link, c := s.connect(bot)
	cookie := s.start(link)
	s.Require().Eventually(func() bool { return len(s.tabs.Started()) == 1 }, connectWait, connectPoll)

	s.tabs.Started()[0].LogIn()

	s.Require().Eventually(func() bool { return slices.Contains(s.Slack.Replies(c.responseURL), connectedText) }, connectWait, connectPoll)
	logs := s.logs.String()
	s.NotEmpty(logs)
	secret := link[strings.LastIndex(link, "/")+1:]
	for _, value := range []string{secret, cookie.Value, tests.UpworkSessionSecret} {
		s.NotContains(logs, value)
	}
}

type UpworkTunnelRegressionSuite struct {
	tests.Suite
	tabs    *tests.FakeUpworkTabs
	tunnels *fakeTunnels
	logs    *syncBuffer
	pageOf  atomic.Pointer[http.Handler]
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

func TestUpworkTunnelRegressionSuite(t *testing.T) {
	suite.Run(t, &UpworkTunnelRegressionSuite{})
}
