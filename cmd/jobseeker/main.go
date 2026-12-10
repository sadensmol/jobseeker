package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata"

	"github.com/rs/zerolog"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/internal/config"
)

var version = "dev"

const usage = "usage: jobseeker version | serve | profile show | profile set-notes <file|-> | upwork login <file> | upwork import <file> | upwork search"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
		fmt.Printf("jobseeker %s\n", version)
		return 0
	case "serve":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
		return serve()
	case "profile":
		return profile(args[1:])
	case "upwork":
		return runUpwork(args[1:], chromeDeps)
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
}

func serve() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	level, err := zerolog.ParseLevel(cfg.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot use JOBSEEKER_LOG_LEVEL %q: %s\n", cfg.LogLevel, err)
		return 1
	}
	zerolog.SetGlobalLevel(level)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = zerolog.New(os.Stderr).With().Timestamp().Logger().WithContext(ctx)
	if err := app.Serve(ctx, cfg, version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func profile(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx := zerolog.New(os.Stderr).With().Timestamp().Logger().WithContext(context.Background())
	if err := app.ProfileCLI(ctx, app.ProfileCLIData{DataDir: cfg.DataDir, Args: args, In: os.Stdin, Out: os.Stdout}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// commandContext ends on Ctrl-C or SIGTERM and logs to stderr.
func commandContext() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return zerolog.New(os.Stderr).With().Timestamp().Logger().WithContext(ctx), stop
}
