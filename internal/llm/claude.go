package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sadensmol/jobseeker/internal/domain"
)

// ClaudeBackend is not named Claude: that name is the Backend value.
type ClaudeBackend struct {
	cfg Config
}

func NewClaude(cfg Config) *ClaudeBackend {
	return &ClaudeBackend{cfg: cfg}
}

func (c *ClaudeBackend) Name() Backend {
	return Claude
}

func (c *ClaudeBackend) Supports(Job) bool {
	return true
}

type claudeEnvelope struct {
	IsError          bool            `json:"is_error"`
	Subtype          string          `json:"subtype"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

func (c *ClaudeBackend) Answer(ctx context.Context, job Job) ([]byte, error) {
	schema, err := os.ReadFile(filepath.Join(job.Dir, schemaFile))
	if err != nil {
		return nil, fmt.Errorf("cannot read schema: %w", err)
	}

	// the agent reads untrusted feed text: it gets no tool at all, no skill or slash command,
	// and none of the MCP servers or settings of the user it runs as
	args := []string{
		"-p", job.Prompt,
		"--output-format", "json",
		"--json-schema", string(schema),
		"--tools", "",
		"--disable-slash-commands",
		"--strict-mcp-config",
		"--setting-sources", "",
		"--disallowedTools", "mcp__*",
		"--no-session-persistence",
	}

	// the native install updates itself; the pinned version is the one the tests saw
	env := []string{"DISABLE_AUTOUPDATER=1"}
	if c.cfg.ClaudeToken != "" {
		env = append(env, fmt.Sprintf("CLAUDE_CODE_OAUTH_TOKEN=%s", c.cfg.ClaudeToken))
	}

	err = runProcess(ctx, processData{
		Bin:     c.cfg.ClaudeBin,
		Args:    args,
		Env:     env,
		RunAs:   c.cfg.RunAs,
		WorkDir: c.cfg.AgentDir,
		JobDir:  job.Dir,
		Timeout: c.cfg.Timeout,
	})
	if err != nil {
		return nil, err
	}

	raw, err := readAgentFile(ctx, filepath.Join(job.Dir, stdoutFile))
	if err != nil {
		return nil, fmt.Errorf("cannot read claude output: %w", err)
	}
	var envelope claudeEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("cannot decode claude envelope: %w", err)
	}
	if envelope.IsError {
		return nil, fmt.Errorf("claude reported an error, subtype %q: %w", envelope.Subtype, domain.ErrBadOutput)
	}
	if len(envelope.StructuredOutput) == 0 || string(envelope.StructuredOutput) == "null" {
		return nil, fmt.Errorf("claude envelope has no structured_output: %w", domain.ErrBadOutput)
	}
	return envelope.StructuredOutput, nil
}
