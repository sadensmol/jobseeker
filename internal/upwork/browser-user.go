package upwork

import (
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

// browserUserOptions start Chrome as browserUser, with its own profile folder and only
// HOME and PATH in its environment, so it never sees the bot's tokens. The returned func
// removes the profile folder.
func browserUserOptions() ([]chromedp.ExecAllocatorOption, func(), error) {
	u, err := user.Lookup(browserUser)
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
	dir, err := os.MkdirTemp("", "jobseeker-chrome-")
	if err != nil {
		return nil, nil, fmt.Errorf("cannot create the Chrome profile folder: %w", err)
	}
	removeDir := func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Warn().Err(err).Msgf("cannot remove the Chrome profile folder %s", dir)
		}
	}
	if err := os.Chown(dir, int(uid), int(gid)); err != nil {
		removeDir()
		return nil, nil, fmt.Errorf("cannot give the Chrome profile folder to the user %q: %w", browserUser, err)
	}
	credential := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	return []chromedp.ExecAllocatorOption{
		chromedp.UserDataDir(dir),
		chromedp.NoInheritEnv,
		chromedp.Env(fmt.Sprintf("HOME=%s", u.HomeDir), "PATH=/usr/local/bin:/usr/bin:/bin"),
		chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
			// replaces chromedp's default func, so it keeps its kill-on-exit signal
			cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: credential}
		}),
	}, removeDir, nil
}
