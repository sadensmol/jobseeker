package regression_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

// AgentConfigSuite pins the flags that keep the agents away from the config of the user they run as.
// For codex, -c mcp_servers={} merges with the user's servers; only --ignore-user-config drops them.
type AgentConfigSuite struct {
	tests.Suite
}

func TestAgentConfigSuite(t *testing.T) {
	suite.Run(t, &AgentConfigSuite{})
}

func (s *AgentConfigSuite) digest() {
	job := tests.NewJob("config", s.At(1, 8, 0))
	s.KeepAndPick(job)
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed("/config.xml", "Config Board", job))
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

// valueOf returns the argument after flag, and false when the flag is missing.
func valueOf(args []string, flag string) (string, bool) {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return "", false
	}
	return args[i+1], true
}

func (s *AgentConfigSuite) TestClaudeIgnoresUserSettingsAndMCPTools() {
	s.digest()

	for _, skill := range []string{tests.ScreenJobs, tests.PickJobs} {
		args := s.Agents.Argv(tests.Claude, skill)
		s.Require().NotEmpty(args, "claude never ran %s", skill)
		sources, ok := valueOf(args, "--setting-sources")
		s.True(ok, "%s has no --setting-sources", skill)
		s.Empty(sources, skill)
		disallowed, ok := valueOf(args, "--disallowedTools")
		s.True(ok, "%s has no --disallowedTools", skill)
		s.Equal("mcp__*", disallowed, skill)
	}
}

func (s *AgentConfigSuite) TestCodexIgnoresUserConfigAndRules() {
	s.Agents.Fail(tests.Claude)

	s.digest()

	for _, skill := range []string{tests.ScreenJobs, tests.PickJobs} {
		args := s.Agents.Argv(tests.Codex, skill)
		s.Require().NotEmpty(args, "codex never ran %s", skill)
		s.Contains(args, "--ignore-user-config", skill)
		s.Contains(args, "--ignore-rules", skill)
	}
}
