package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	controllercli "github.com/sadensmol/jobseeker/internal/controller/cli"
	"github.com/sadensmol/jobseeker/internal/repository"
	"github.com/sadensmol/jobseeker/internal/service"
)

type ProfileCLIData struct {
	DataDir string
	Args    []string
	In      io.Reader
	Out     io.Writer
}

// ProfileCLI runs `jobseeker profile show | set-notes <file|->`.
func ProfileCLI(ctx context.Context, d ProfileCLIData) error {
	if err := os.MkdirAll(d.DataDir, 0o700); err != nil {
		return fmt.Errorf("cannot create the data folder %s: %w", d.DataDir, err)
	}
	db, err := repository.Open(ctx, filepath.Join(d.DataDir, dbFileName))
	if err != nil {
		return err
	}
	defer closeDB(ctx, db)

	svc := service.NewProfile(filepath.Join(d.DataDir, profileFileName), repository.NewProfileVersion(db), time.Now)
	if err := controllercli.Profile(ctx, controllercli.ProfileData{Svc: svc, Args: d.Args, In: d.In, Out: d.Out}); err != nil {
		return fmt.Errorf("profile: %w", err)
	}
	return nil
}
