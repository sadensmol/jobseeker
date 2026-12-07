package llm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// noTools turns off the codex tools that run commands, browse, search or reach apps, and the user's config with
// its MCP servers and rules: the agent reads untrusted feed text. The login still comes from CODEX_HOME.
var noTools = []string{
	"--ignore-user-config",
	"--ignore-rules",
	"-c", "mcp_servers={}",
	"-c", `web_search="disabled"`,
	"--disable", "shell_tool",
	"--disable", "unified_exec",
	"--disable", "apps",
	"--disable", "plugins",
	"--disable", "skill_search",
	"--disable", "browser_use",
	"--disable", "in_app_browser",
	"--disable", "computer_use",
	"--disable", "image_generation",
}

type CodexBackend struct {
	cfg Config
}

func NewCodex(cfg Config) *CodexBackend {
	return &CodexBackend{cfg: cfg}
}

func (c *CodexBackend) Name() Backend {
	return Codex
}

func (c *CodexBackend) Supports(Job) bool {
	return true
}

func (c *CodexBackend) Answer(ctx context.Context, job Job) ([]byte, error) {
	return c.answer(ctx, job, nil, c.login())
}

func (c *CodexBackend) login() []string {
	return []string{fmt.Sprintf("CODEX_HOME=%s", filepath.Join(c.cfg.RunAs.Home, ".codex"))}
}

// answer puts flags before the prompt; the prompt stays the last argument.
func (c *CodexBackend) answer(ctx context.Context, job Job, flags, login []string) ([]byte, error) {
	output := filepath.Join(job.Dir, outDirName, outputFile)
	if err := os.Remove(output); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("cannot remove old output: %w", err)
	}

	args := []string{
		"exec", "--skip-git-repo-check", "--ephemeral",
		"-s", "read-only",
		"-C", c.cfg.AgentDir,
		"--output-schema", filepath.Join(job.Dir, schemaFile),
		"-o", output,
		"--json",
	}
	args = append(args, noTools...)
	args = append(args, flags...)
	args = append(args, job.Prompt)

	err := runProcess(ctx, processData{
		Bin:     c.cfg.CodexBin,
		Args:    args,
		Env:     login,
		RunAs:   c.cfg.RunAs,
		WorkDir: c.cfg.AgentDir,
		JobDir:  job.Dir,
		Timeout: c.cfg.Timeout,
	})
	if err != nil {
		return nil, err
	}

	raw, err := readAgentFile(ctx, output)
	if err != nil {
		return nil, fmt.Errorf("cannot read codex output: %w", err)
	}
	return raw, nil
}
