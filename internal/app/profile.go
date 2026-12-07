package app

import (
	"context"
	"io"
)

type ProfileCLIData struct {
	DataDir string
	Args    []string
	In      io.Reader
	Out     io.Writer
}

// ProfileCLI runs `jobseeker profile show | set-notes <file|->`.
func ProfileCLI(ctx context.Context, d ProfileCLIData) error {
	return nil
}
