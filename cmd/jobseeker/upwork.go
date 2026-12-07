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

func runUpwork(args []string) int {
	switch {
	case len(args) == 2 && args[0] == "login":
		ctx, stop := commandContext()
		defer stop()
		if err := upwork.Login(ctx, args[1], loginTimeout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case len(args) == 1 && args[0] == "search":
		ctx, stop := commandContext()
		defer stop()
		return searchUpwork(ctx)
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
}

func searchUpwork(ctx context.Context) int {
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

	chrome, closeChrome := upwork.NewChrome(ctx, cfg.Chrome)
	defer closeChrome()
	jobs, cookies, err := upwork.Search(ctx, upwork.SearchData{Browser: chrome, Session: session, Queries: cfg.Queries, Pause: searchPause})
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
