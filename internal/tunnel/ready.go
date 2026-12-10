package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// ReadyData is how Ready probes a new tunnel address.
type ReadyData struct {
	Path string // a path of the origin that answers 200
	// Resolvers are DNS servers (host:port) that must all know the address before it counts as
	// ready; empty: the system resolver.
	Resolvers []string
	Wait      time.Duration // how long the address may take to work
	Interval  time.Duration // the pause between two probes
}

// Ready waits until address+d.Path answers 200 through each resolver of d.Resolvers. A new quick
// tunnel's host is not in DNS for some seconds; a device that looks it up then keeps the miss.
func Ready(ctx context.Context, address string, d ReadyData) error {
	u, err := url.Parse(address + d.Path)
	if err != nil {
		return fmt.Errorf("cannot probe the tunnel address %s: %w", address, err)
	}
	resolvers := d.Resolvers
	if len(resolvers) == 0 {
		resolvers = []string{""}
	}
	deadline := time.NewTimer(d.Wait)
	defer deadline.Stop()
	for {
		err = probeAll(ctx, u, resolvers)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("the tunnel address %s was not probed: %w", address, ctx.Err())
		case <-deadline.C:
			return fmt.Errorf("the tunnel address %s did not answer in %s: %w", address, d.Wait, err)
		case <-time.After(d.Interval):
		}
	}
}

func probeAll(ctx context.Context, u *url.URL, resolvers []string) error {
	for _, server := range resolvers {
		if err := probe(ctx, u, server); err != nil {
			return err
		}
	}
	return nil
}

// probe looks the host up on server ("" is the system resolver) and asks that IP for u.
func probe(ctx context.Context, u *url.URL, server string) error {
	resolver := net.DefaultResolver
	if server != "" {
		resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, server)
		}}
	}
	ips, err := resolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil {
		return fmt.Errorf("cannot look up %s on %q: %w", u.Hostname(), server, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("%s has no address on %q", u.Hostname(), server)
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	target := net.JoinHostPort(ips[0].IP.String(), port)
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, target)
		}},
	}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("cannot make the probe of %s: %w", u, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach %s through %q: %w", u, server, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d through %q: %w", u, resp.StatusCode, server, errNotReady)
	}
	return nil
}

var errNotReady = errors.New("the tunnel is not ready")
