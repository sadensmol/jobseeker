package upwork

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"

	"github.com/chromedp/chromedp"
	"github.com/rs/zerolog/log"
)

// browserUser runs Chrome when jobseeker runs as root: Chrome's sandbox does not run as
// root, and the agent user must not reach the Upwork cookies in Chrome's profile.
const browserUser = "browser"

// browserOS holds the system calls that prepare Chrome's user, so tests can run them
// without root.
type browserOS struct {
	geteuid    func() int
	lookupUser func(name string) (*user.User, error)
	mkdirTemp  func(dir, pattern string) (string, error)
	chown      func(name string, uid, gid int) error
	removeAll  func(path string) error
}

var systemOS = browserOS{
	geteuid:    os.Geteuid,
	lookupUser: user.Lookup,
	mkdirTemp:  os.MkdirTemp,
	chown:      os.Chown,
	removeAll:  os.RemoveAll,
}

// browserProcess is how Chrome starts as browserUser: its own profile folder, only HOME
// and PATH in its environment (so it never sees the bot's tokens), and that user's ids.
type browserProcess struct {
	profileDir string
	env        []string
	credential *syscall.Credential
}

// chromeOptions are the exec options of Chrome at execPath (empty: search PATH). The
// sandbox stays on; as root, Chrome runs as browserUser. The returned func removes the
// profile folder.
func chromeOptions(ctx context.Context, execPath string, sys browserOS) ([]chromedp.ExecAllocatorOption, func()) {
	// chromedp adds --no-sandbox for root unless the flag is set
	opts := []chromedp.ExecAllocatorOption{chromedp.Flag("no-sandbox", false)}
	if execPath != "" {
		opts = append(opts, chromedp.ExecPath(execPath))
	}
	if sys.geteuid() != 0 {
		return opts, func() {}
	}
	process, removeProfile, err := prepareBrowserUser(sys)
	if err != nil {
		// Chrome then refuses to start as root with its sandbox, and the search reports it
		log.Ctx(ctx).Warn().Err(err).Msgf("cannot run Chrome as the user %s", browserUser)
		return opts, func() {}
	}
	return append(opts, process.options()...), removeProfile
}

// prepareBrowserUser makes a profile folder owned by browserUser. The returned func
// removes it.
func prepareBrowserUser(sys browserOS) (browserProcess, func(), error) {
	u, credential, err := lookupBrowserUser(sys)
	if err != nil {
		return browserProcess{}, nil, err
	}
	dir, err := sys.mkdirTemp("", "jobseeker-chrome-")
	if err != nil {
		return browserProcess{}, nil, fmt.Errorf("cannot create the Chrome profile folder: %w", err)
	}
	removeDir := func() {
		if err := sys.removeAll(dir); err != nil {
			log.Warn().Err(err).Msgf("cannot remove the Chrome profile folder %s", dir)
		}
	}
	if err := sys.chown(dir, int(credential.Uid), int(credential.Gid)); err != nil {
		removeDir()
		return browserProcess{}, nil, fmt.Errorf("cannot give the Chrome profile folder to the user %q: %w", browserUser, err)
	}
	return browserProcess{
		profileDir: dir,
		env:        []string{fmt.Sprintf("HOME=%s", u.HomeDir), "PATH=/usr/local/bin:/usr/bin:/bin"},
		credential: credential,
	}, removeDir, nil
}

// lookupBrowserUser returns browserUser and the ids that a process takes to run as it.
func lookupBrowserUser(sys browserOS) (*user.User, *syscall.Credential, error) {
	u, err := sys.lookupUser(browserUser)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot find the user %q: %w", browserUser, err)
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot parse uid %q of the user %q: %w", u.Uid, browserUser, err)
	}
	gid, err := strconv.ParseUint(u.Gid, 10, 32)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot parse gid %q of the user %q: %w", u.Gid, browserUser, err)
	}
	return u, &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}, nil
}

func (p browserProcess) options() []chromedp.ExecAllocatorOption {
	return []chromedp.ExecAllocatorOption{
		chromedp.UserDataDir(p.profileDir),
		chromedp.NoInheritEnv,
		chromedp.Env(p.env...),
		chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
			// replaces chromedp's default func, so it keeps its kill-on-exit signal
			cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: p.credential}
		}),
	}
}
