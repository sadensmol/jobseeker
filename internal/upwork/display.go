package upwork

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	firstDisplay = 90
	lastDisplay  = 199
	screenSpec   = "1920x1080x24"
	cookieBytes  = 16
	displayWait  = 2 * time.Second
	displayPoll  = 50 * time.Millisecond
	minimalPATH  = "PATH=/usr/local/bin:/usr/bin:/bin"
)

// display is a private virtual screen (Xvfb) for the window of one board browser.
type display struct {
	name     string // such as ":90"
	authFile string
	dir      string
	cmd      *exec.Cmd
	exited   chan struct{}
	sys      browserOS
}

// startDisplay starts Xvfb on the first free display. It takes no network connections,
// and only a client with the cookie in its private auth file may use it. As root, Xvfb
// runs as browserUser, who owns the auth file.
func startDisplay(ctx context.Context, sys browserOS) (*display, error) {
	dir, err := sys.mkdirTemp("", "jobseeker-display-")
	if err != nil {
		return nil, fmt.Errorf("cannot create the folder of the virtual screen: %w", err)
	}
	d := &display{name: freeDisplay(), authFile: filepath.Join(dir, "Xauthority"), dir: dir, exited: make(chan struct{}), sys: sys}
	if err := d.start(ctx); err != nil {
		d.stop()
		return nil, err
	}
	return d, nil
}

func (d *display) start(ctx context.Context) error {
	var credential *syscall.Credential
	home := os.TempDir()
	if d.sys.geteuid() == 0 {
		u, c, err := lookupBrowserUser(d.sys)
		if err != nil {
			return err
		}
		credential, home = c, u.HomeDir
	}
	if err := d.writeCookie(ctx); err != nil {
		return err
	}
	if credential != nil {
		for _, path := range []string{d.dir, d.authFile} {
			if err := d.sys.chown(path, int(credential.Uid), int(credential.Gid)); err != nil {
				return fmt.Errorf("cannot give %s to the user %q: %w", path, browserUser, err)
			}
		}
	}
	d.cmd = exec.Command("Xvfb", d.name, "-screen", "0", screenSpec, "-nolisten", "tcp", "-nolisten", "local", "-auth", d.authFile)
	d.cmd.Env = []string{fmt.Sprintf("HOME=%s", home), minimalPATH}
	d.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: credential}
	if err := d.cmd.Start(); err != nil {
		return fmt.Errorf("cannot start the virtual screen %s: %w", d.name, err)
	}
	go func() {
		if err := d.cmd.Wait(); err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("the virtual screen %s stopped", d.name)
		}
		close(d.exited)
	}()
	return d.waitReady(ctx)
}

// writeCookie writes a fresh cookie for the display to the auth file, mode 600. The
// cookie goes through stdin, so other users never see it in the process list.
func (d *display) writeCookie(ctx context.Context) error {
	raw := make([]byte, cookieBytes)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("cannot make the cookie of the virtual screen: %w", err)
	}
	cmd := exec.CommandContext(ctx, "xauth", "-q", "-f", d.authFile, "source", "-")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add %s . %s\n", d.name, hex.EncodeToString(raw)))
	cmd.Env = []string{fmt.Sprintf("HOME=%s", d.dir), minimalPATH}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("cannot write the auth file of the virtual screen: %w: %s", err, out)
	}
	if err := os.Chmod(d.authFile, 0o600); err != nil {
		return fmt.Errorf("cannot make the auth file of the virtual screen private: %w", err)
	}
	return nil
}

// waitReady waits for the screen's socket. When the socket does not show in time, Chrome
// starts anyway and reports a screen that is not ready.
func (d *display) waitReady(ctx context.Context) error {
	socket := fmt.Sprintf("/tmp/.X11-unix/X%s", d.name[1:])
	deadline := time.Now().Add(displayWait)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(socket); err == nil {
			return nil
		}
		select {
		case <-d.exited:
			return fmt.Errorf("the virtual screen %s stopped at start", d.name)
		case <-ctx.Done():
			return fmt.Errorf("the virtual screen %s did not start: %w", d.name, ctx.Err())
		case <-time.After(displayPoll):
		}
	}
	log.Ctx(ctx).Warn().Msgf("the virtual screen %s shows no socket after %s", d.name, displayWait)
	return nil
}

// env is what Chrome needs to open a window on the screen.
func (d *display) env() []string {
	return []string{fmt.Sprintf("DISPLAY=%s", d.name), fmt.Sprintf("XAUTHORITY=%s", d.authFile)}
}

// stop stops Xvfb and removes the auth file with its folder.
func (d *display) stop() {
	if d.cmd != nil && d.cmd.Process != nil {
		if err := d.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			log.Warn().Err(err).Msgf("cannot stop the virtual screen %s", d.name)
		}
		<-d.exited
	}
	d.removeDir()
}

func (d *display) removeDir() {
	if err := d.sys.removeAll(d.dir); err != nil {
		log.Warn().Err(err).Msgf("cannot remove the folder of the virtual screen %s", d.dir)
	}
}

// freeDisplay returns the first display without a lock file; only one login runs at a time.
func freeDisplay() string {
	for n := firstDisplay; n <= lastDisplay; n++ {
		if _, err := os.Stat(fmt.Sprintf("/tmp/.X%d-lock", n)); errors.Is(err, fs.ErrNotExist) {
			return fmt.Sprintf(":%d", n)
		}
	}
	return fmt.Sprintf(":%d", firstDisplay)
}
