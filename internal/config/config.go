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

// Upwork holds the settings of `jobseeker upwork search`, read from the environment.
type Upwork struct {
	LoginFile string   `env:"JOBSEEKER_UPWORK_LOGIN_FILE" envDefault:"/secrets/upwork-session.json"`
	CacheFile string   `env:"JOBSEEKER_UPWORK_CACHE_FILE" envDefault:"/data/upwork-session.json"`
	Queries   []string `env:"JOBSEEKER_UPWORK_QUERIES,notEmpty" envSeparator:","`
	Chrome    string   `env:"JOBSEEKER_CHROME" envDefault:"/headless-shell/headless-shell"`
}

func LoadUpwork() (Upwork, error) {
	cfg, err := env.ParseAs[Upwork]()
	if err != nil {
		return Upwork{}, fmt.Errorf("cannot read the Upwork settings: %w", err)
	}
	return cfg, nil
}
