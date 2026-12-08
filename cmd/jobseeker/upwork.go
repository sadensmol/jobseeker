package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/sadensmol/jobseeker/internal/config"
	"github.com/sadensmol/jobseeker/internal/upwork"
)

const (
	loginTimeout = 10 * time.Minute
	searchPause  = 5 * time.Second
	loginNeeded  = "the Upwork login is missing or expired: run make upwork-login on your computer"
)

// upworkDeps holds what the upwork commands start a browser with, so tests can replace it.
type upworkDeps struct {
	login      func(ctx context.Context, out string, timeout time.Duration) error
	newBrowser func(ctx context.Context, execPath string) (upwork.IBrowser, context.CancelFunc)
	// notify posts text to the Slack channel; nil posts nothing. Contract stub: not called yet.
	notify     func(ctx context.Context, text string) error
}

var chromeDeps = upworkDeps{
	login: upwork.Login,
	newBrowser: func(ctx context.Context, execPath string) (upwork.IBrowser, context.CancelFunc) {
		return upwork.NewChrome(ctx, execPath)
	},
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
	case len(args) == 1 && args[0] == "search":
		ctx, stop := commandContext()
		defer stop()
		return searchUpwork(ctx, deps)
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
}

func searchUpwork(ctx context.Context, deps upworkDeps) int {
	cfg, err := config.LoadUpwork()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	session, err := upwork.LoadSession(cfg.LoginFile, cfg.CacheFile)
	if errors.Is(err, upwork.ErrNoSession) {
		fmt.Fprintln(os.Stderr, loginNeeded)
		return 1
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	browser, closeBrowser := deps.newBrowser(ctx, cfg.Chrome)
	defer closeBrowser()
	jobs, cookies, err := upwork.Search(ctx, upwork.SearchData{Browser: browser, Session: session, Queries: cfg.Queries, Pause: searchPause})
	if errors.Is(err, upwork.ErrLoggedOut) {
		fmt.Fprintln(os.Stderr, loginNeeded)
		return 1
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
