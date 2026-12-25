package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"

	controllerhttp "github.com/sadensmol/jobseeker/internal/controller/http"
	controllerslack "github.com/sadensmol/jobseeker/internal/controller/slack"
	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/feed"
	"github.com/sadensmol/jobseeker/internal/llm"
	"github.com/sadensmol/jobseeker/internal/repository"
	"github.com/sadensmol/jobseeker/internal/scheduler"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/slackpost"
	"github.com/sadensmol/jobseeker/internal/upwork"
	"github.com/sadensmol/jobseeker/internal/usecase"
)

const (
	dbFileName      = "jobseeker.db"
	profileFileName = "profile.md"
	jobsDirName     = "jobs"
	feedTimeout     = 20 * time.Second
	slackTimeout    = 30 * time.Second
	tickEvery       = time.Minute
)

type BotData struct {
	DataDir       string
	SlackAPIURL   string // empty: Slack's own API
	SlackBotToken string
	ChannelID     string
	OwnerID       string
	Backends      []string // "claude", "codex", "codex-oss", in the order they are tried
	ClaudeBin     string
	CodexBin      string
	ClaudeToken   string
	LocalModel    string
	OllamaURL     string
	AgentUser     string // set: the agents run as this user when the bot runs as root
	AgentHome     string // empty: the home of the agent user
	AgentDir      string
	JobsDir       string // empty: the jobs folder in DataDir
	DigestTime    string
	Location      *time.Location
	DigestSize    int
	HourlyOnly    bool
	MinHourlyRate float64
	JobTimeout    time.Duration
	AllowLoopback bool // tests serve feeds on 127.0.0.1
	Now           func() time.Time

	// The Upwork login page is on with UpworkLoginURL or with OpenUpworkTunnel, never both.
	UpworkLoginURL     string // a fixed https address of the login page
	UpworkLoginFile    string
	UpworkLoginTimeout time.Duration
	Chrome             string
	NewUpworkTab       func(ctx context.Context) (context.Context, upwork.IRemoteTab, context.CancelFunc) // nil: upwork.NewRemoteChrome
	// OpenUpworkTunnel opens the tunnel of one login, which lives until ctx ends, and
	// returns its public https address.
	OpenUpworkTunnel func(ctx context.Context) (string, error)
}

func (d BotData) upworkLoginOn() bool {
	return d.UpworkLoginURL != "" || d.OpenUpworkTunnel != nil
}

type Bot struct {
	db          *sql.DB
	handler     *controllerslack.Handler
	scheduler   *scheduler.Scheduler
	upworkLogin *service.UpworkLogin // nil: the login page is off
	loginPage   http.Handler
	cancel      context.CancelFunc
}

func (d BotData) validate() error {
	switch {
	case d.Location == nil:
		return errors.New("the digest time zone is not set")
	case d.DigestSize <= 0:
		return fmt.Errorf("the digest size must be above zero, got %d", d.DigestSize)
	case d.JobTimeout <= 0:
		return fmt.Errorf("the agent job timeout must be above zero, got %s", d.JobTimeout)
	case d.MinHourlyRate < 0:
		return fmt.Errorf("the minimum hourly rate must not be negative, got %v", d.MinHourlyRate)
	case d.Now == nil:
		return errors.New("the clock is not set")
	case d.UpworkLoginURL != "" && d.OpenUpworkTunnel != nil:
		return errors.New("the Upwork login page takes a tunnel or a fixed address, not both")
	case d.upworkLoginOn() && d.UpworkLoginTimeout <= 0:
		return fmt.Errorf("the Upwork login timeout must be above zero, got %s", d.UpworkLoginTimeout)
	case d.upworkLoginOn() && d.UpworkLoginFile == "":
		return errors.New("the Upwork login file is not set")
	}
	return nil
}

func NewBot(ctx context.Context, d BotData) (*Bot, error) {
	if err := d.validate(); err != nil {
		return nil, fmt.Errorf("cannot start the bot: %w", err)
	}
	at, err := scheduler.ParseDailyTime(d.DigestTime)
	if err != nil {
		return nil, fmt.Errorf("cannot use the digest time: %w", err)
	}
	order := make([]llm.Backend, 0, len(d.Backends))
	for _, name := range d.Backends {
		order = append(order, llm.Backend(name))
	}
	runAs, err := agentRunAs(d)
	if err != nil {
		return nil, err
	}
	backends, err := llm.NewBackends(llm.Config{
		Order:       order,
		ClaudeBin:   d.ClaudeBin,
		CodexBin:    d.CodexBin,
		ClaudeToken: d.ClaudeToken,
		LocalModel:  d.LocalModel,
		OllamaURL:   d.OllamaURL,
		AgentDir:    d.AgentDir,
		RunAs:       runAs,
		Timeout:     d.JobTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot use the agent backends: %w", err)
	}

	if err := os.MkdirAll(d.DataDir, 0o700); err != nil {
		return nil, fmt.Errorf("cannot create the data folder %s: %w", d.DataDir, err)
	}
	db, err := repository.Open(ctx, filepath.Join(d.DataDir, dbFileName))
	if err != nil {
		return nil, err
	}
	runs := service.NewRuns(repository.NewRun(db), d.Now)
	interrupted, err := runs.FailInterrupted(ctx)
	if err != nil {
		closeDB(ctx, db)
		return nil, err
	}
	if interrupted > 0 {
		log.Ctx(ctx).Warn().Msgf("marked %d interrupted digest runs as failed", interrupted)
	}

	jobsDir := d.JobsDir
	if jobsDir == "" {
		jobsDir = filepath.Join(d.DataDir, jobsDirName)
	}
	feeds := feed.NewClient(feedTimeout, d.AllowLoopback)
	sites := service.NewSites(repository.NewSite(db), feeds, d.Now)
	picks := service.NewPicks(repository.NewPick(db), d.Now)
	votes := service.NewVotes(repository.NewReaction(db), picks, d.Now)

	slackHTTP := &http.Client{Timeout: slackTimeout}
	options := []slack.Option{slack.OptionHTTPClient(slackHTTP)}
	if d.SlackAPIURL != "" {
		options = append(options, slack.OptionAPIURL(d.SlackAPIURL))
	}
	poster := slackpost.NewPoster(slack.New(d.SlackBotToken, options...), slackHTTP, d.ChannelID)

	background, cancel := context.WithCancel(ctx)
	upworkLogin, loginPage, err := newUpworkLogin(d, poster, background)
	if err != nil {
		cancel()
		closeDB(ctx, db)
		return nil, err
	}
	digest := usecase.NewDigest(usecase.DigestData{
		Sites:     sites,
		Posts:     service.NewPosts(repository.NewPost(db), repository.NewScreening(db), feeds, d.Now),
		Picks:     picks,
		Votes:     votes,
		Profile:   service.NewProfile(filepath.Join(d.DataDir, profileFileName), repository.NewProfileVersion(db), d.Now),
		Runs:      runs,
		LLM:       llm.NewRunner(backends, jobsDir, runAs),
		Poster:    poster,
		ChannelID: d.ChannelID,
		Size:      d.DigestSize,
		Rules:     domain.RateRules{HourlyOnly: d.HourlyOnly, MinHourlyRate: d.MinHourlyRate},
		Location:  d.Location,
		Now:       d.Now,
	})
	return &Bot{
		db:          db,
		upworkLogin: upworkLogin,
		loginPage:   loginPage,
		handler: controllerslack.NewHandler(controllerslack.HandlerData{
			Sites:       sites,
			Votes:       votes,
			Poster:      poster,
			ChannelID:   d.ChannelID,
			OwnerID:     d.OwnerID,
			Background:  background,
			UpworkLogin: upworkLogin,
			Digest:      digest,
		}),
		scheduler: scheduler.New(scheduler.Data{
			Digest:   digest,
			Runs:     runs,
			At:       at,
			Location: d.Location,
			Now:      d.Now,
		}),
		cancel: cancel,
	}, nil
}

// newUpworkLogin returns nil and a page that answers 404 without a tunnel or a login address.
func newUpworkLogin(d BotData, poster *slackpost.Poster, background context.Context) (*service.UpworkLogin, http.Handler, error) {
	if !d.upworkLoginOn() {
		return nil, http.NotFoundHandler(), nil
	}
	if d.UpworkLoginURL != "" {
		if _, err := url.Parse(d.UpworkLoginURL); err != nil {
			return nil, nil, fmt.Errorf("cannot serve the Upwork login page: %w", err)
		}
	}
	newTab := d.NewUpworkTab
	if newTab == nil {
		newTab = func(ctx context.Context) (context.Context, upwork.IRemoteTab, context.CancelFunc) {
			return upwork.NewRemoteChrome(ctx, d.Chrome)
		}
	}
	logins := service.NewUpworkLogin(service.UpworkLoginData{
		LoginURL:   d.UpworkLoginURL,
		OpenTunnel: d.OpenUpworkTunnel,
		LoginFile:  d.UpworkLoginFile,
		Timeout:    d.UpworkLoginTimeout,
		NewTab:     newTab,
		Poster:     poster,
		Background: background,
	})
	return logins, controllerhttp.NewUpworkLogin(logins), nil
}

// agentRunAs takes the agent user when the bot runs as root; AgentHome replaces the home of the user.
func agentRunAs(d BotData) (llm.RunAs, error) {
	runAs, err := llm.NewRunAs(d.AgentUser, os.Geteuid())
	if err != nil {
		return llm.RunAs{}, fmt.Errorf("cannot use the agent user: %w", err)
	}
	if d.AgentHome != "" {
		runAs.Home = d.AgentHome
	}
	return runAs, nil
}

func closeDB(ctx context.Context, db *sql.DB) {
	if err := db.Close(); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("cannot close the database")
	}
}

// SlashCommand returns the ack payload; work that needs the network answers later through the response URL.
func (b *Bot) SlashCommand(ctx context.Context, cmd slack.SlashCommand) map[string]any {
	return b.handler.SlashCommand(ctx, cmd)
}

func (b *Bot) ReactionAdded(ctx context.Context, ev *slackevents.ReactionAddedEvent) error {
	return b.handler.ReactionAdded(ctx, ev)
}

func (b *Bot) ReactionRemoved(ctx context.Context, ev *slackevents.ReactionRemovedEvent) error {
	return b.handler.ReactionRemoved(ctx, ev)
}

// UpworkLoginPage serves the one-time login link, the remote view page and its live stream.
func (b *Bot) UpworkLoginPage() http.Handler {
	return b.loginPage
}

// Tick is one scheduler step: a due digest runs to its end before Tick returns.
func (b *Bot) Tick(ctx context.Context) {
	b.scheduler.Tick(ctx)
}

// Wait returns when every answer started after a slash-command ack is sent.
func (b *Bot) Wait() {
	b.handler.Wait()
}

// runSchedule ticks every minute until ctx ends.
func (b *Bot) runSchedule(ctx context.Context) {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()
	for {
		b.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Close stops the answers and the Upwork login still under way and closes the store.
func (b *Bot) Close() error {
	b.cancel()
	if b.upworkLogin != nil {
		b.upworkLogin.Close()
	}
	b.handler.Wait()
	if err := b.db.Close(); err != nil {
		return fmt.Errorf("cannot close the database: %w", err)
	}
	return nil
}

// run connects to Slack in Socket Mode and runs the daily schedule until ctx ends or the connection fails.
func (b *Bot) run(ctx context.Context, botToken, appToken string) error {
	api := slack.New(botToken, slack.OptionAppLevelToken(appToken), slack.OptionHTTPClient(&http.Client{Timeout: slackTimeout}))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var schedule sync.WaitGroup
	schedule.Go(func() { b.runSchedule(ctx) })
	err := controllerslack.Listen(ctx, socketmode.New(api), b.handler)
	cancel()
	schedule.Wait()
	return err
}
