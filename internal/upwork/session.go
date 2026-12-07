package upwork

import (
	"errors"
	"time"
)

var ErrNoSession = errors.New("no saved Upwork login")

type Cookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain"`
	Path     string    `json:"path"`
	Expires  time.Time `json:"expires,omitzero"`
	Secure   bool      `json:"secure"`
	HTTPOnly bool      `json:"http_only"`
}

type Session struct {
	SavedAt time.Time `json:"saved_at"`
	Cookies []Cookie  `json:"cookies"`
}

// NewSession keeps only Upwork cookies and drops the Cloudflare bot-check cookies.
func NewSession(cookies []Cookie, savedAt time.Time) Session {
	return Session{}
}

// SaveSession writes s to path with mode 0600, replacing the old file in one step.
func SaveSession(path string, s Session) error {
	return nil
}

// LoadSession returns the newer of the login file and the cache file.
func LoadSession(loginPath, cachePath string) (Session, error) {
	return Session{}, nil
}
