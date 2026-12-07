package upwork

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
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

// botCheckCookies belong to the browser that passed Cloudflare's check; another browser gets its own.
var botCheckCookies = map[string]bool{"cf_clearance": true, "__cf_bm": true, "_cfuvid": true}

// NewSession keeps only Upwork cookies and drops the Cloudflare bot-check cookies.
func NewSession(cookies []Cookie, savedAt time.Time) Session {
	kept := make([]Cookie, 0, len(cookies))
	for _, c := range cookies {
		domain := strings.TrimPrefix(c.Domain, ".")
		if botCheckCookies[c.Name] || (domain != "upwork.com" && !strings.HasSuffix(domain, ".upwork.com")) {
			continue
		}
		kept = append(kept, c)
	}
	return Session{SavedAt: savedAt, Cookies: kept}
}

// SaveSession writes s to path with mode 0600, replacing the old file in one step.
func SaveSession(path string, s Session) error {
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("cannot encode the Upwork login: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create the folder %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".upwork-session-*.json")
	if err != nil {
		return fmt.Errorf("cannot create a temp file in %s: %w", dir, err)
	}
	if err := writeAndClose(tmp, data); err != nil {
		if rmErr := os.Remove(tmp.Name()); rmErr != nil {
			log.Warn().Err(rmErr).Msgf("cannot remove the temp file %s", tmp.Name())
		}
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		if rmErr := os.Remove(tmp.Name()); rmErr != nil {
			log.Warn().Err(rmErr).Msgf("cannot remove the temp file %s", tmp.Name())
		}
		return fmt.Errorf("cannot replace %s: %w", path, err)
	}
	return nil
}

// closeAfterFailure logs the close error, because the write error is the one to return.
func closeAfterFailure(f *os.File) {
	if err := f.Close(); err != nil {
		log.Warn().Err(err).Msgf("cannot close %s", f.Name())
	}
}

func writeAndClose(f *os.File, data []byte) error {
	if err := f.Chmod(0o600); err != nil {
		closeAfterFailure(f)
		return fmt.Errorf("cannot make %s private: %w", f.Name(), err)
	}
	if _, err := f.Write(data); err != nil {
		closeAfterFailure(f)
		return fmt.Errorf("cannot write %s: %w", f.Name(), err)
	}
	if err := f.Sync(); err != nil {
		closeAfterFailure(f)
		return fmt.Errorf("cannot sync %s: %w", f.Name(), err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("cannot close %s: %w", f.Name(), err)
	}
	return nil
}

// LoadSession returns the newer of the login file and the cache file. A broken cache file
// is skipped, because the next good search rewrites it.
func LoadSession(loginPath, cachePath string) (Session, error) {
	login, hasLogin, err := readSession(loginPath)
	if err != nil {
		return Session{}, err
	}
	cache, hasCache, err := readSession(cachePath)
	if err != nil {
		log.Warn().Err(err).Msgf("skipped the Upwork login cache %s", cachePath)
		hasCache = false
	}
	switch {
	case hasLogin && hasCache && cache.SavedAt.After(login.SavedAt):
		return cache, nil
	case hasLogin:
		return login, nil
	case hasCache:
		return cache, nil
	default:
		return Session{}, ErrNoSession
	}
}

func readSession(path string) (Session, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, fmt.Errorf("cannot read the Upwork login file %s: %w", path, err)
	}
	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return Session{}, false, fmt.Errorf("cannot decode the Upwork login file %s: %w", path, err)
	}
	return s, true, nil
}
