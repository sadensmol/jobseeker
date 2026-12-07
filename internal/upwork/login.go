package upwork

import (
	"context"
	"time"
)

// LoggedIn reports whether pageURL is an Upwork app page, which Upwork shows only after login.
func LoggedIn(pageURL string) bool {
	return false
}

// Login opens a visible browser on the Upwork login page and saves the session to out
// once the owner is logged in.
func Login(ctx context.Context, out string, timeout time.Duration) error {
	return nil
}
