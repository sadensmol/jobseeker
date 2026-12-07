package tests_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/tests"
)

// AgentIsolationSuite: the agents never load the MCP servers of the user they run as, since feed text could call them.
type AgentIsolationSuite struct {
	tests.Suite
}

func TestAgentIsolationSuite(t *testing.T) {
	suite.Run(t, &AgentIsolationSuite{})
}

func (s *AgentIsolationSuite) digest() {
	job := tests.NewJob("isolated", s.At(1, 8, 0))
	s.KeepAndPick(job)
	bot := s.StartBot(s.BotData())
	s.AddSite(bot, s.Feeds.SetFeed(feedPath, siteTitle, job))
	s.RunDigest(bot, s.At(1, 11, 0))
	s.Contains(s.PostWith(job.URL).Text, job.Title)
}

func (s *AgentIsolationSuite) TestClaudeLoadsNoMCPServer() {
	s.digest()

	for _, skill := range []string{tests.ScreenJobs, tests.PickJobs} {
		args := s.Agents.Argv(tests.Claude, skill)
		s.Require().NotEmpty(args, "claude never ran %s", skill)
		s.Contains(args, "--strict-mcp-config", skill)
		s.NotContains(args, "--mcp-config", skill)
	}
}

func (s *AgentIsolationSuite) TestCodexLoadsNoMCPServer() {
	s.Agents.Fail(tests.Claude)

	s.digest()

	for _, skill := range []string{tests.ScreenJobs, tests.PickJobs} {
		args := s.Agents.Argv(tests.Codex, skill)
		s.Require().NotEmpty(args, "codex never ran %s", skill)
		overrides := []string{}
		for i, arg := range args {
			if (arg == "-c" || arg == "--config") && i+1 < len(args) {
				overrides = append(overrides, strings.ReplaceAll(args[i+1], " ", ""))
			}
		}
		s.True(slices.Contains(overrides, "mcp_servers={}"), "%s overrides %q", skill, overrides)
	}
}
