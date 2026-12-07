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
)

const shutdownTimeout = 10 * time.Second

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
	}, nil
}

func closeBot(ctx context.Context, bot *Bot) {
	if bot == nil {
		return
	}
	if err := bot.Close(); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("cannot close the bot")
	}
}
