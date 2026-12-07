package llm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/rs/zerolog/log"
)

const killDelay = 10 * time.Second

type processData struct {
	Bin     string
	Args    []string
	Env     []string // the program's own settings and login; HOME, PATH and USER are always set
	RunAs   RunAs
	WorkDir string
	JobDir  string
	Timeout time.Duration
}

// runProcess gives the program the job input on stdin.
// It sends stdout to a file, not a pipe: a killed program's children keep a pipe open, and Wait would block until they exit.
func runProcess(ctx context.Context, d processData) error {
	stdin, err := os.Open(filepath.Join(d.JobDir, inputFile))
	if err != nil {
		return fmt.Errorf("cannot open the job input: %w", err)
	}
	defer closeFile(ctx, stdin)

	stdout, err := os.OpenFile(filepath.Join(d.JobDir, stdoutFile), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cannot create stdout file: %w", err)
	}
	defer closeFile(ctx, stdout)

	stderr, err := os.OpenFile(filepath.Join(d.JobDir, stderrFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cannot open stderr file: %w", err)
	}
	defer closeFile(ctx, stderr)
	if _, err := fmt.Fprintf(stderr, "--- %s\n", d.Bin); err != nil {
		return fmt.Errorf("cannot write stderr file: %w", err)
	}

	runCtx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, d.Bin, d.Args...)
	cmd.Dir = d.WorkDir
	cmd.Env = append([]string{
		fmt.Sprintf("HOME=%s", d.RunAs.Home),
		// the agent finds its own tools in its home; the bot's PATH never includes that folder
		fmt.Sprintf("PATH=%s:%s", filepath.Join(d.RunAs.Home, ".local", "bin"), os.Getenv("PATH")),
		fmt.Sprintf("USER=%s", d.RunAs.Name),
	}, d.Env...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Credential: d.RunAs.Credential}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = killDelay

	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			if cmd.Process != nil {
				killGroup(ctx, cmd.Process.Pid)
			}
			return fmt.Errorf("%s ran longer than %s: %w", d.Bin, d.Timeout, err)
		}
		return fmt.Errorf("%s failed: %w", d.Bin, err)
	}
	return nil
}

// killGroup kills what is left of the program's process group: WaitDelay kills only the program itself.
func killGroup(ctx context.Context, pid int) {
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		log.Ctx(ctx).Warn().Err(err).Msgf("cannot kill process group %d", pid)
	}
}

func closeFile(ctx context.Context, f *os.File) {
	if err := f.Close(); err != nil {
		log.Ctx(ctx).Warn().Err(err).Msgf("cannot close %s", f.Name())
	}
}
