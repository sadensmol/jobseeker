package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/slack-go/slack"

	"github.com/sadensmol/jobseeker/internal/config"
	"github.com/sadensmol/jobseeker/internal/slackpost"
	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	// defaultUpworkLoginFile mirrors config's envDefault for JOBSEEKER_UPWORK_LOGIN_FILE; import
	// reads the env itself so it needs none of the rest of the Upwork config.
	defaultUpworkLoginFile = "/secrets/upwork-session.json"
	loginTimeout           = 10 * time.Minute
	searchPause    = 5 * time.Second
	loginNeeded    = "the Upwork login is missing or expired: run /upwork connect in Slack"
	newLoginNotice = "Upwork needs a new login: run /upwork connect."
	slackTimeout   = 30 * time.Second
)

// upworkDeps holds what the upwork commands start a browser with, so tests can replace it.
type upworkDeps struct {
	login      func(ctx context.Context, out string, timeout time.Duration) error
	newBrowser func(ctx context.Context, execPath string) (upwork.IBrowser, context.CancelFunc)
	notify     func(ctx context.Context, text string) error // posts to the Slack channel; nil posts nothing
}

var chromeDeps = upworkDeps{
	login: upwork.Login,
	newBrowser: func(ctx context.Context, execPath string) (upwork.IBrowser, context.CancelFunc) {
		return upwork.NewChrome(ctx, execPath)
	},
	notify: notifySlack,
}

// notifySlack posts text to the bot's channel. Without the Slack keys it posts nothing.
func notifySlack(ctx context.Context, text string) error {
	cfg, err := config.LoadUpwork()
	if err != nil {
		return err
	}
	if cfg.SlackBotToken == "" || cfg.SlackChannelID == "" {
		log.Ctx(ctx).Warn().Msg("no Slack notice: SLACK_BOT_TOKEN or SLACK_CHANNEL_ID is not set")
		return nil
	}
	httpClient := &http.Client{Timeout: slackTimeout}
	poster := slackpost.NewPoster(slack.New(cfg.SlackBotToken, slack.OptionHTTPClient(httpClient)), httpClient, cfg.SlackChannelID)
	if _, err := poster.Text(ctx, text); err != nil {
		return fmt.Errorf("cannot post the notice: %w", err)
	}
	return nil
}

func runUpwork(args []string, deps upworkDeps) int {
	switch {
	case len(args) == 2 && args[0] == "login":
		ctx, stop := commandContext()
		defer stop()
		if err := deps.login(ctx, args[1], loginTimeout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case len(args) == 2 && args[0] == "import":
		return importSession(args[1])
	case len(args) == 1 && args[0] == "search":
		ctx, stop := commandContext()
		defer stop()
		return searchUpwork(ctx, deps)
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
}

// importSession installs an Upwork login that was exported from a browser already logged in
// to Upwork, so the board needs no login browser of its own, which Cloudflare blocks. It
// reads the session JSON (the Session shape), keeps only the Upwork cookies, and writes it to
// the login file.
func importSession(path string) int {
	// import needs only the login-file path, not the rest of the Upwork config (queries), so a
	// login can be installed before the queries are set.
	loginFile := os.Getenv("JOBSEEKER_UPWORK_LOGIN_FILE")
	if loginFile == "" {
		loginFile = defaultUpworkLoginFile
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, fmt.Errorf("cannot read the session file %s: %w", path, err))
		return 1
	}
	var s upwork.Session
	if err := json.Unmarshal(data, &s); err != nil {
		fmt.Fprintln(os.Stderr, fmt.Errorf("cannot decode the session file %s: %w", path, err))
		return 1
	}
	session := upwork.NewSession(s.Cookies, time.Now().UTC())
	if len(session.Cookies) == 0 {
		fmt.Fprintln(os.Stderr, fmt.Errorf("the session file %s holds no Upwork cookies", path))
		return 1
	}
	if err := upwork.SaveSession(loginFile, session); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("installed the Upwork login: %d cookies\n", len(session.Cookies))
	return 0
}

func searchUpwork(ctx context.Context, deps upworkDeps) int {
	cfg, err := config.LoadUpwork()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	session, err := upwork.LoadSession(cfg.LoginFile, cfg.CacheFile)
	if errors.Is(err, upwork.ErrNoSession) {
		return askForLogin(ctx, deps)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	browser, closeBrowser := deps.newBrowser(ctx, cfg.Chrome)
	defer closeBrowser()
	jobs, cookies, err := upwork.Search(ctx, upwork.SearchData{Browser: browser, Session: session, Queries: cfg.Queries, Pause: searchPause})
	if errors.Is(err, upwork.ErrLoggedOut) {
		return askForLogin(ctx, deps)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	out := json.NewEncoder(os.Stdout)
	for _, job := range jobs {
		if err := out.Encode(job); err != nil {
			fmt.Fprintln(os.Stderr, fmt.Errorf("cannot print the job %s: %w", job.ID, err))
			return 1
		}
	}
	if err := upwork.SaveSession(cfg.CacheFile, upwork.NewSession(cookies, time.Now().UTC())); err != nil {
		log.Ctx(ctx).Warn().Err(err).Msgf("cannot keep the refreshed Upwork login")
	}
	return 0
}

// askForLogin prints the login message and posts the notice; it always exits 1.
func askForLogin(ctx context.Context, deps upworkDeps) int {
	fmt.Fprintln(os.Stderr, loginNeeded)
	if deps.notify == nil {
		return 1
	}
	if err := deps.notify(ctx, newLoginNotice); err != nil {
		log.Ctx(ctx).Warn().Err(err).Msg("cannot tell the owner in Slack that Upwork needs a new login")
	}
	return 1
}
