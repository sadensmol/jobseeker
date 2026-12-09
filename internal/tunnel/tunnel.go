// Package tunnel opens Cloudflare quick tunnels, so a phone outside the board's network reaches a local port.
package tunnel

import (
	"context"
	"time"
)

type OpenData struct {
	Bin    string // the cloudflared program
	Origin string // the local address the tunnel serves, such as http://127.0.0.1:8081
	Wait   time.Duration
}

// Open starts a quick tunnel to d.Origin and returns its public https address. The tunnel
// runs until ctx ends.
func Open(ctx context.Context, d OpenData) (string, error) {
	// contract stub: cloudflared comes with the implementation
	return "", nil
}
