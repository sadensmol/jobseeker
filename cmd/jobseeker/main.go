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

const usage = "usage: jobseeker version | serve | upwork login <file> | upwork search"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	if args[0] == "upwork" {
		return runUpwork(args[1:], chromeDeps)
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Printf("jobseeker %s\n", version)
		return 0
	case "serve":
		cfg, err := config.Load()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		ctx, stop := commandContext()
		defer stop()
		if err := app.Serve(ctx, cfg, version); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
}

// commandContext ends on Ctrl-C or SIGTERM and logs to stderr.
func commandContext() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return zerolog.New(os.Stderr).With().Timestamp().Logger().WithContext(ctx), stop
}
