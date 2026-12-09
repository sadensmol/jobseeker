// Package tunnel opens Cloudflare quick tunnels, so a phone outside the board's network reaches a local port.
package tunnel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	// tunnelUser runs cloudflared when the bot runs as root: it needs none of the bot's secrets.
	tunnelUser  = "tunnel"
	minimalPATH = "PATH=/usr/local/bin:/usr/bin:/bin"
	tailLines   = 5
)

var publicURL = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

type OpenData struct {
	Bin    string // the cloudflared program
	Origin string // the local address the tunnel serves, such as http://127.0.0.1:8081
	Wait   time.Duration
}

// Open starts a quick tunnel to d.Origin and returns its public https address. The tunnel
// runs until ctx ends. It fails when cloudflared cannot start, exits first, or prints no
// address within d.Wait; the error then holds the last lines cloudflared printed.
func Open(ctx context.Context, d OpenData) (string, error) {
	process, err := tunnelProcess()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, d.Bin, "tunnel", "--no-autoupdate", "--url", d.Origin)
	cmd.Env = process.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: process.credential}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", fmt.Errorf("cannot read the output of cloudflared: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("cannot start cloudflared for %s: %w", d.Origin, err)
	}

	found := make(chan string, 1)
	exited := make(chan error, 1)
	go func() {
		var tail []string
		sent := false
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			if sent {
				continue
			}
			if address := publicURL.FindString(line); address != "" {
				found <- address
				sent = true
				continue
			}
			tail = append(tail, line)
			if len(tail) > tailLines {
				tail = tail[1:]
			}
		}
		err := cmd.Wait()
		if sent {
			log.Ctx(ctx).Info().Err(err).Msgf("the tunnel to %s ended", d.Origin)
			return
		}
		if err == nil {
			exited <- fmt.Errorf("cloudflared for %s exited without an address: %s", d.Origin, strings.Join(tail, " | "))
			return
		}
		exited <- fmt.Errorf("cloudflared for %s exited without an address: %s: %w", d.Origin, strings.Join(tail, " | "), err)
	}()

	timer := time.NewTimer(d.Wait)
	defer timer.Stop()
	select {
	case address := <-found:
		return address, nil
	case err := <-exited:
		return "", err
	case <-timer.C:
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			log.Ctx(ctx).Warn().Err(err).Msgf("cannot stop cloudflared for %s", d.Origin)
		}
		return "", fmt.Errorf("cloudflared for %s printed no address in %s", d.Origin, d.Wait)
	case <-ctx.Done():
		return "", fmt.Errorf("the tunnel to %s was not opened: %w", d.Origin, ctx.Err())
	}
}

type process struct {
	env        []string
	credential *syscall.Credential
}

// tunnelProcess gives cloudflared only HOME and PATH. As root it runs as tunnelUser and
// never as root.
func tunnelProcess() (process, error) {
	if os.Geteuid() != 0 {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.TempDir()
		}
		return process{env: []string{fmt.Sprintf("HOME=%s", home), minimalPATH}}, nil
	}
	u, err := user.Lookup(tunnelUser)
	if err != nil {
		return process{}, fmt.Errorf("cannot find the user %q: %w", tunnelUser, err)
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return process{}, fmt.Errorf("cannot parse uid %q of the user %q: %w", u.Uid, tunnelUser, err)
	}
	gid, err := strconv.ParseUint(u.Gid, 10, 32)
	if err != nil {
		return process{}, fmt.Errorf("cannot parse gid %q of the user %q: %w", u.Gid, tunnelUser, err)
	}
	return process{
		env:        []string{fmt.Sprintf("HOME=%s", u.HomeDir), minimalPATH},
		credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)},
	}, nil
}
