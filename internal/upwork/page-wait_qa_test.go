package upwork_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sadensmol/jobseeker/internal/upwork"
)

type logLine struct {
	Level string `json:"level"`
	Error string `json:"error"`
}

// syncBuffer lets the test read the log while the logger may still write to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) lines(t *testing.T) []logLine {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []logLine
	for _, raw := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var l logLine
		require.NoError(t, json.Unmarshal([]byte(raw), &l), raw)
		out = append(out, l)
	}
	return out
}

func linesAt(lines []logLine, level string) []logLine {
	var out []logLine
	for _, l := range lines {
		if l.Level == level {
			out = append(out, l)
		}
	}
	return out
}

func loggingContext() (context.Context, *syncBuffer) {
	logs := &syncBuffer{}
	return zerolog.New(logs).WithContext(context.Background()), logs
}

func TestChromeOpenLogsEveryFailedWait(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	tab := &fakeTab{html: "<html>tiles</html>", waitErrs: []error{errors.New("reload interrupted the poll"), errors.New("execution context was destroyed"), nil}}
	chrome := upwork.NewChromeOnTab(ctx, tab, tabPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.NoError(t, err)
	debug := linesAt(logs.lines(t), "debug")
	require.Len(t, debug, 2)
	assert.Equal(t, "reload interrupted the poll", debug[0].Error)
	assert.Equal(t, "execution context was destroyed", debug[1].Error)
	assert.Empty(t, linesAt(logs.lines(t), "warn"))
}

func TestChromeOpenLogsCauseAtWarnOnPageTimeout(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	tab := &fakeTab{waitErrs: []error{errors.New("first failure"), errors.New("renderer crashed")}}
	chrome := upwork.NewChromeOnTab(ctx, tab, 1200*time.Millisecond)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	lines := logs.lines(t)
	warn := linesAt(lines, "warn")
	require.Len(t, warn, 1)
	assert.Equal(t, "renderer crashed", warn[0].Error)
	assert.NotEmpty(t, linesAt(lines, "debug"))
}

func TestChromeOpenHungWaitLogsNoWarn(t *testing.T) {
	t.Parallel()
	ctx, logs := loggingContext()
	chrome := upwork.NewChromeOnTab(ctx, &fakeTab{blockWait: true}, 300*time.Millisecond)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, linesAt(logs.lines(t), "warn"))
}

type expressionTab struct {
	*fakeTab
	mu          sync.Mutex
	expressions []string
}

func (e *expressionTab) WaitFor(ctx context.Context, expression string) error {
	e.mu.Lock()
	e.expressions = append(e.expressions, expression)
	e.mu.Unlock()
	return e.fakeTab.WaitFor(ctx, expression)
}

func TestChromeOpenWaitsForAnyUpworkLoginLink(t *testing.T) {
	t.Parallel()
	tab := &expressionTab{fakeTab: &fakeTab{html: "<html></html>"}}
	chrome := upwork.NewChromeOnTab(context.Background(), tab, tabPageTimeout)

	_, err := chrome.Open(context.Background(), tabSearchURL)

	require.NoError(t, err)
	require.Len(t, tab.expressions, 1)
	expression := tab.expressions[0]
	assert.Contains(t, expression, "JobTile")
	assert.Contains(t, expression, "www.upwork.com")
	assert.Contains(t, expression, "/ab/account-security/login")
}

func TestSearchOnPageWithOnlyAbsoluteLoginLinksIsLoggedOut(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]string{
		"absolute":   `<html><body><a href="https://www.upwork.com/ab/account-security/login">Log in</a></body></html>`,
		"with query": `<html><body><a href="/ab/account-security/login?redir=%2Fnx%2Fsearch%2Fjobs%2F">Log in</a></body></html>`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			chrome := upwork.NewChromeOnTab(context.Background(), &fakeTab{html: page}, tabPageTimeout)

			_, cookies, err := upwork.Search(context.Background(), upwork.SearchData{Browser: chrome, Session: sessionWithSecret(), Queries: []string{"golang"}})

			require.ErrorIs(t, err, upwork.ErrLoggedOut)
			assert.NotErrorIs(t, err, context.DeadlineExceeded)
			assert.Empty(t, cookies)
		})
	}
}
