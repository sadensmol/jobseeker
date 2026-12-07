package config

import (
	"fmt"

	"github.com/caarlos0/env/v11"
)

// Serve holds the settings of `jobseeker serve`, read from the environment.
type Serve struct {
	HTTPAddr string `env:"JOBSEEKER_HTTP_ADDR" envDefault:":8080"`
}

func Load() (Serve, error) {
	cfg, err := env.ParseAs[Serve]()
	if err != nil {
		return Serve{}, fmt.Errorf("cannot read the settings: %w", err)
	}
	return cfg, nil
}
