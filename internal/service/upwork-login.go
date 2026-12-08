package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/slackpost"
	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	UpworkLoginPath     = "/upwork/login"
	UpworkConnectedText = "Upwork is connected."
	UpworkNotInTimeText = "The Upwork login did not finish in time. Run /upwork connect again."
	upworkFailedText    = "The Upwork login failed. See the logs."
	upworkEndedText     = "This Upwork login has ended."
	secretBytes         = 32
)

type UpworkLoginData struct {
	LoginURL   string // the https origin of the login page
	LoginFile  string
	Timeout    time.Duration // how long the link waits for Start, and then how long the login may take
	NewTab     func(ctx context.Context) (context.Context, upwork.IRemoteTab, context.CancelFunc)
	Poster     *slackpost.Poster
	Background context.Context // the bot's context: the login runs and answers on it
}

// UpworkLogin runs at most one Upwork login at a time. A one-time link starts it; the
// page cookie that the link gives then opens the view of the board browser.
type UpworkLogin struct {
	d      UpworkLoginData
	mu     sync.Mutex
	run    *upworkLoginRun // nil: no login
	closed bool
	runs   sync.WaitGroup
}

type upworkLoginState int

const (
	upworkLoginWaiting upworkLoginState = iota
	upworkLoginRunning
	upworkLoginEnded
)

// upworkLoginRun keeps only hashes of the link and cookie secrets. The fields after state
// change under UpworkLogin.mu; ended closes after endText is set.
type upworkLoginRun struct {
	link        [sha256.Size]byte
	responseURL string
	ctx         context.Context
	cancel      context.CancelFunc
	opened      chan struct{}
	ended       chan struct{}
	finished    chan struct{}

	state      upworkLoginState
	cookie     [sha256.Size]byte
	tabCtx     context.Context
	tab        upwork.IRemoteTab
	closeTab   context.CancelFunc
	stopStream context.CancelFunc
	endText    string
}

// UpworkLoginStream is one live view of the running login. Calls on Tab take Ctx, which
// ends when a newer view replaces this one or when the login ends.
type UpworkLoginStream struct {
	Tab   upwork.IRemoteTab
	Ctx   context.Context
	Stop  context.CancelFunc
	Ended <-chan struct{}
	run   *upworkLoginRun
}

// EndText is the page's last message; it is empty until Ended closes.
func (s *UpworkLoginStream) EndText() string {
	select {
	case <-s.Ended:
		return s.run.endText
	default:
		return ""
	}
}

func NewUpworkLogin(d UpworkLoginData) *UpworkLogin {
	return &UpworkLogin{d: d}
}

func (l *UpworkLogin) Timeout() time.Duration {
	return l.d.Timeout
}

// Start ends the current login without an answer and makes a new one-time link.
// responseURL gets the answer when the new login ends.
func (l *UpworkLogin) Start(ctx context.Context, responseURL string) (string, error) {
	secret, hash, err := newSecret()
	if err != nil {
		return "", fmt.Errorf("cannot make the Upwork login link: %w", err)
	}
	runCtx, cancel := context.WithCancel(l.d.Background)
	r := &upworkLoginRun{
		link:        hash,
		responseURL: responseURL,
		ctx:         runCtx,
		cancel:      cancel,
		opened:      make(chan struct{}),
		ended:       make(chan struct{}),
		finished:    make(chan struct{}),
	}
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		cancel()
		return "", errors.New("cannot start an Upwork login: the bot is stopping")
	}
	old := l.run
	l.run = r
	l.mu.Unlock()
	if old != nil {
		old.cancel()
		<-old.finished
	}
	l.runs.Go(func() { l.wait(r) })
	log.Ctx(ctx).Info().Msgf("made an Upwork login link; it works until %s", time.Now().Add(l.d.Timeout).UTC().Format(time.RFC3339))
	return fmt.Sprintf("%s%s/%s", strings.TrimSuffix(l.d.LoginURL, "/"), UpworkLoginPath, secret), nil
}

// Waiting reports whether secret is the link of the login that waits for Start.
func (l *UpworkLogin) Waiting(secret string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.run != nil && l.run.state == upworkLoginWaiting && sameSecret(secret, l.run.link)
}

// Open uses the link: it starts the board browser and returns the page cookie. A wrong,
// used or ended link returns domain.ErrNotFound.
func (l *UpworkLogin) Open(ctx context.Context, secret string) (string, error) {
	cookie, cookieHash, err := newSecret()
	if err != nil {
		return "", fmt.Errorf("cannot make the Upwork login page cookie: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.run
	if r == nil || r.state != upworkLoginWaiting || !sameSecret(secret, r.link) {
		return "", fmt.Errorf("no Upwork login waits for this link: %w", domain.ErrNotFound)
	}
	r.state = upworkLoginRunning
	r.cookie = cookieHash
	r.tabCtx, r.tab, r.closeTab = l.d.NewTab(r.ctx)
	close(r.opened)
	log.Ctx(ctx).Info().Msg("started the Upwork login browser")
	return cookie, nil
}

// Authorized reports whether cookie belongs to the running login.
func (l *UpworkLogin) Authorized(cookie string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.authorized(cookie)
}

func (l *UpworkLogin) authorized(cookie string) bool {
	return l.run != nil && l.run.state == upworkLoginRunning && sameSecret(cookie, l.run.cookie)
}

// Stream opens a live view of the running login for cookie and ends the older view.
func (l *UpworkLogin) Stream(cookie string) (*UpworkLoginStream, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.authorized(cookie) {
		return nil, fmt.Errorf("no running Upwork login for this page: %w", domain.ErrNotFound)
	}
	r := l.run
	if r.stopStream != nil {
		r.stopStream()
	}
	ctx, stop := context.WithCancel(r.tabCtx)
	r.stopStream = stop
	return &UpworkLoginStream{Tab: r.tab, Ctx: ctx, Stop: stop, Ended: r.ended, run: r}, nil
}

// Close ends the current login without an answer and waits until its browser is closed.
func (l *UpworkLogin) Close() {
	l.mu.Lock()
	l.closed = true
	r := l.run
	l.mu.Unlock()
	if r != nil {
		r.cancel()
	}
	l.runs.Wait()
}

// wait waits for Start until the timeout, then runs the login on the board browser.
func (l *UpworkLogin) wait(r *upworkLoginRun) {
	timer := time.NewTimer(l.d.Timeout)
	defer timer.Stop()
	select {
	case <-r.opened:
	case <-r.ctx.Done():
		l.end(r, r.ctx.Err())
		return
	case <-timer.C:
		if l.expire(r) {
			l.end(r, fmt.Errorf("nobody opened the Upwork login link in %s: %w", l.d.Timeout, context.DeadlineExceeded))
			return
		}
	}
	l.end(r, upwork.LoginOnTab(r.tabCtx, r.tab, l.d.LoginFile, l.d.Timeout))
}

// expire ends a login whose link was not used; false means Start came first.
func (l *UpworkLogin) expire(r *upworkLoginRun) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.state != upworkLoginWaiting {
		return false
	}
	r.state = upworkLoginEnded
	return true
}

func (l *UpworkLogin) end(r *upworkLoginRun, err error) {
	ctx := r.ctx
	var reply, text string
	switch {
	case err == nil:
		reply, text = UpworkConnectedText, UpworkConnectedText
		log.Ctx(ctx).Info().Msg("the Upwork login is saved")
	case r.ctx.Err() != nil:
		text = upworkEndedText
		log.Ctx(ctx).Info().Msg("the Upwork login ended: a newer login replaced it or the bot stopped")
	case errors.Is(err, context.DeadlineExceeded):
		reply, text = UpworkNotInTimeText, UpworkNotInTimeText
		log.Ctx(ctx).Info().Err(err).Msg("the Upwork login did not finish in time")
	default:
		reply, text = upworkFailedText, upworkFailedText
		log.Ctx(ctx).Error().Err(err).Msg("the Upwork login failed")
	}

	l.mu.Lock()
	r.state = upworkLoginEnded
	r.endText = text
	closeTab := r.closeTab
	if l.run == r {
		l.run = nil
	}
	l.mu.Unlock()
	close(r.ended)
	if closeTab != nil {
		closeTab()
	}
	r.cancel()
	close(r.finished)

	if reply == "" {
		return
	}
	if err := l.d.Poster.Reply(l.d.Background, r.responseURL, reply); err != nil {
		log.Ctx(l.d.Background).Error().Err(err).Msg("cannot tell the owner how the Upwork login ended")
	}
}

// newSecret returns a random URL-safe secret and its hash, which is all that is kept.
func newSecret() (string, [sha256.Size]byte, error) {
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", [sha256.Size]byte{}, fmt.Errorf("cannot read random bytes: %w", err)
	}
	secret := base64.RawURLEncoding.EncodeToString(raw)
	return secret, sha256.Sum256([]byte(secret)), nil
}

func sameSecret(secret string, hash [sha256.Size]byte) bool {
	got := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(got[:], hash[:]) == 1
}
