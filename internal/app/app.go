package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/config"
	"github.com/sadensmol/jobseeker/internal/scheduler"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/tunnel"
)

const (
	shutdownTimeout    = 10 * time.Second
	upworkLoginTimeout = 10 * time.Minute
	tunnelWait         = time.Minute
	// a new quick tunnel's host takes up to some minutes to reach public DNS
	tunnelReadyWait     = 3 * time.Minute
	tunnelReadyInterval = 2 * time.Second
)

// publicResolvers must all know a tunnel's host before its link is posted: the owner's device asks
// a public resolver, and a miss there stays cached.
var publicResolvers = []string{"1.1.1.1:53", "8.8.8.8:53"}

// Handler serves the version and health endpoints. The deploy check reads /version.
func Handler(version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "jobseeker %s\n", version)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	return mux
}

// Serve runs the HTTP server, and the bot when all four Slack keys are set, until ctx ends.
// Without the keys only the bot is off: the deploy check reads /version.
func Serve(ctx context.Context, cfg config.Serve, version string) error {
	bot, err := newServeBot(ctx, cfg)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		closeBot(ctx, bot)
		return fmt.Errorf("cannot listen on %s: %w", cfg.HTTPAddr, err)
	}
	server := &http.Server{Handler: Handler(version), ReadHeaderTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() {
		done <- server.Serve(listener)
	}()
	log.Ctx(ctx).Info().Msgf("jobseeker %s listens on %s", version, listener.Addr())

	// the login page has its own port; on the board only the login's tunnel reaches it
	var loginServer *http.Server
	loginDone := make(chan error, 1) // never written while the login page is off
	if bot != nil && (cfg.UpworkLoginURL != "" || cfg.Cloudflared != "") {
		loginListener, err := net.Listen("tcp", cfg.UpworkLoginAddr)
		if err != nil {
			closeBot(ctx, bot)
			shutdown(ctx, server)
			return fmt.Errorf("cannot listen on %s for the Upwork login page: %w", cfg.UpworkLoginAddr, err)
		}
		loginServer = &http.Server{
			Handler:           bot.UpworkLoginPage(),
			ReadHeaderTimeout: 5 * time.Second,
			BaseContext:       func(net.Listener) context.Context { return ctx },
		}
		go func() {
			loginDone <- loginServer.Serve(loginListener)
		}()
		log.Ctx(ctx).Info().Msgf("the Upwork login page listens on %s", loginListener.Addr())
	}

	botCtx, stopBot := context.WithCancel(ctx)
	defer stopBot()
	var botDone chan error // nil while the bot is off: its case never fires
	if bot != nil {
		botDone = make(chan error, 1)
		go func() {
			botDone <- bot.run(botCtx, cfg.SlackBotToken, cfg.SlackAppToken)
		}()
	}

	var runErr error
	select {
	case err := <-done:
		runErr = fmt.Errorf("the HTTP server stopped: %w", err)
	case err := <-loginDone:
		runErr = fmt.Errorf("the Upwork login page stopped: %w", err)
		loginServer = nil
	case err := <-botDone:
		runErr = err
		botDone = nil
	case <-ctx.Done():
	}
	stopBot()
	if botDone != nil {
		if err := <-botDone; err != nil {
			log.Ctx(ctx).Error().Err(err).Msg("the bot stopped with an error")
		}
	}
	if loginServer != nil {
		shutdown(ctx, loginServer)
	}
	closeBot(ctx, bot)
	if runErr != nil {
		return runErr
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("cannot stop the HTTP server: %w", err)
	}
	if err := <-done; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("the HTTP server stopped: %w", err)
	}
	log.Ctx(ctx).Info().Msgf("jobseeker %s stopped", version)
	return nil
}

// newServeBot returns nil when a Slack key is missing; it checks the bot settings before it touches Slack.
func newServeBot(ctx context.Context, cfg config.Serve) (*Bot, error) {
	missing := cfg.MissingSlackKeys()
	switch {
	case len(missing) == len(config.SlackKeys):
		log.Ctx(ctx).Info().Msg("bot is off: no Slack keys")
		return nil, nil
	case len(missing) > 0:
		log.Ctx(ctx).Error().Msgf("bot is off: missing Slack keys %s", strings.Join(missing, ", "))
		return nil, nil
	}
	d, err := serveBotData(cfg)
	if err != nil {
		return nil, err
	}
	bot, err := NewBot(ctx, d)
	if err != nil {
		return nil, err
	}
	log.Ctx(ctx).Info().Msgf("bot is on: digest at %s %s", cfg.DigestTime, d.Location)
	return bot, nil
}

func serveBotData(cfg config.Serve) (BotData, error) {
	location, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		return BotData{}, fmt.Errorf("cannot use JOBSEEKER_TIME_ZONE %q: %w", cfg.TimeZone, err)
	}
	if _, err := scheduler.ParseDailyTime(cfg.DigestTime); err != nil {
		return BotData{}, fmt.Errorf("cannot use JOBSEEKER_DIGEST_TIME: %w", err)
	}
	openTunnel, err := loginTunnel(cfg)
	if err != nil {
		return BotData{}, err
	}
	var backends []string
	for _, name := range strings.Split(cfg.Backends, ",") {
		if name = strings.TrimSpace(name); name != "" {
			backends = append(backends, name)
		}
	}
	return BotData{
		DataDir:       cfg.DataDir,
		SlackBotToken: cfg.SlackBotToken,
		ChannelID:     cfg.SlackChannelID,
		OwnerID:       cfg.SlackOwnerID,
		Backends:      backends,
		ClaudeBin:     cfg.ClaudeBin,
		CodexBin:      cfg.CodexBin,
		ClaudeToken:   cfg.ClaudeToken,
		LocalModel:    cfg.LocalModel,
		OllamaURL:     cfg.OllamaURL,
		AgentUser:     cfg.AgentUser,
		AgentDir:      cfg.AgentDir,
		JobsDir:       cfg.JobsDir,
		DigestTime:    cfg.DigestTime,
		Location:      location,
		DigestSize:    cfg.DigestSize,
		HourlyOnly:    cfg.HourlyOnly,
		MinHourlyRate: cfg.MinHourlyRate,
		JobTimeout:    cfg.JobTimeout,
		Now:           time.Now,

		UpworkLoginURL:     cfg.UpworkLoginURL,
		UpworkLoginFile:    cfg.UpworkLoginFile,
		UpworkLoginTimeout: upworkLoginTimeout,
		Chrome:             cfg.LoginChrome,
		OpenUpworkTunnel:   openTunnel,
	}, nil
}

// loginTunnel opens a quick tunnel to the login page on the loopback address; nil without
// cloudflared.
func loginTunnel(cfg config.Serve) (func(ctx context.Context) (string, error), error) {
	if cfg.Cloudflared == "" {
		return nil, nil
	}
	_, port, err := net.SplitHostPort(cfg.UpworkLoginAddr)
	if err != nil {
		return nil, fmt.Errorf("cannot use JOBSEEKER_UPWORK_LOGIN_ADDR %q: %w", cfg.UpworkLoginAddr, err)
	}
	origin := fmt.Sprintf("http://127.0.0.1:%s", port)
	return func(ctx context.Context) (string, error) {
		address, err := tunnel.Open(ctx, tunnel.OpenData{Bin: cfg.Cloudflared, Origin: origin, Wait: tunnelWait})
		if err != nil {
			return "", err
		}
		// the owner opens the link at once: post it only when public DNS knows the host and the page answers
		if err := tunnel.Ready(ctx, address, tunnel.ReadyData{
			Path: service.UpworkLoginReadyPath, Resolvers: publicResolvers, Wait: tunnelReadyWait, Interval: tunnelReadyInterval,
		}); err != nil {
			return "", err
		}
		return address, nil
	}, nil
}

// shutdown stops a server whose error no longer matters, because another error is returned
// or the server is not the one the deploy check reads.
func shutdown(ctx context.Context, server *http.Server) {
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("cannot stop an HTTP server")
	}
}

func closeBot(ctx context.Context, bot *Bot) {
	if bot == nil {
		return
	}
	if err := bot.Close(); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("cannot close the bot")
	}
}
