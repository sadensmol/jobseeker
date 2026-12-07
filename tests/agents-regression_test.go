package tests_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
	"github.com/sadensmol/jobseeker/tests"
)

// AgentsSuite covers how the bot runs the agent CLIs and reads their answers.
type AgentsSuite struct {
	tests.Suite
}

func TestAgentsSuite(t *testing.T) {
	suite.Run(t, &AgentsSuite{})
}

// digestWith runs day one's digest of one job with the bot settings d; the agents answer as set before.
func (s *AgentsSuite) digestWith(d app.BotData, job tests.Job) *app.Bot {
	bot := s.StartBot(d)
	s.AddSite(bot, s.Feeds.SetFeed("/agents.xml", "Agent Board", job))
	s.RunDigest(bot, s.At(1, 11, 0))
	return bot
}

func (s *AgentsSuite) answerCodex(job tests.Job) {
	s.Agents.Answer(tests.Codex, tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{tests.Kept(job.URL)}})
	s.Agents.Answer(tests.Codex, tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: job.URL, Fit: tests.Fit(job)}}})
}

func (s *AgentsSuite) TestClaudeErrorOrEmptyEnvelopeFallsBackToCodex() {
	job := tests.NewJob("envelope", s.At(1, 8, 0))
	s.Agents.AnswerRaw(tests.Claude, tests.ScreenJobs, []byte(`{"type":"result","subtype":"error_max_turns","is_error":true}`))
	s.Agents.AnswerRaw(tests.Claude, tests.PickJobs, []byte(`{"type":"result","subtype":"success","is_error":false,"structured_output":null}`))
	s.answerCodex(job)

	s.digestWith(s.BotData(), job)

	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

func (s *AgentsSuite) TestAnswerOutsideTheSchemaFallsBackToCodex() {
	job := tests.NewJob("schema", s.At(1, 8, 0))
	s.Agents.Answer(tests.Claude, tests.ScreenJobs, map[string]any{"posts": []tests.Screened{tests.Kept(job.URL)}, "note": "extra field"})
	s.Agents.Answer(tests.Claude, tests.PickJobs, map[string]any{"picks": "not a list"})
	s.answerCodex(job)

	s.digestWith(s.BotData(), job)

	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Codex, tests.PickJobs))
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

func (s *AgentsSuite) TestScreenResultWithBadFactsFallsBackToCodex() {
	job := tests.NewJob("bad-facts", s.At(1, 8, 0))
	bad := tests.Kept(job.URL)
	bad.Client.MemberSince = tests.Ptr("last spring")
	s.Agents.Answer(tests.Claude, tests.ScreenJobs, tests.ScreenAnswer{Posts: []tests.Screened{bad}})
	s.Agents.Answer(tests.Claude, tests.PickJobs, tests.PickAnswer{Picks: []tests.Pick{{URL: job.URL, Fit: tests.Fit(job)}}})
	s.answerCodex(job)

	s.digestWith(s.BotData(), job)

	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

func (s *AgentsSuite) TestAgentsSeeTheClaudeTokenButNoBotSecret() {
	s.T().Setenv("SLACK_BOT_TOKEN", "xoxb-bot-secret")
	s.T().Setenv("SLACK_APP_TOKEN", "xapp-bot-secret")
	job := tests.NewJob("env", s.At(1, 8, 0))
	s.KeepAndPick(job)
	d := s.BotData()
	d.ClaudeBin = s.Agents.Script("fake-claude-env.sh")
	d.ClaudeToken = "claude-oauth-qa"

	s.digestWith(d, job)

	keys := s.Agents.ClaudeEnvKeys()
	s.Contains(keys, "CLAUDE_CODE_OAUTH_TOKEN")
	s.Contains(keys, "HOME")
	s.NotContains(keys, "SLACK_BOT_TOKEN")
	s.NotContains(keys, "SLACK_APP_TOKEN")
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

func (s *AgentsSuite) TestHangingAgentIsStoppedAtTheJobTimeout() {
	job := tests.NewJob("hang", s.At(1, 8, 0))
	s.answerCodex(job)
	d := s.BotData()
	d.ClaudeBin = s.Agents.Script("fake-slow.sh")
	d.JobTimeout = time.Second

	started := time.Now()
	s.digestWith(d, job)

	s.Less(time.Since(started), 20*time.Second)
	runs, finished := s.Agents.SlowRuns()
	s.Equal(2, runs)
	s.False(finished)
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

// linkedAnswer runs the digest with codex alone, whose answer file is a link the bot must not read.
func (s *AgentsSuite) linkedAnswer() {
	job := tests.NewJob("linked", s.At(1, 8, 0))
	s.answerCodex(job)
	d := s.BotData()
	d.Backends = []string{tests.Codex}
	d.CodexBin = s.Agents.Script("fake-codex-link.sh")

	s.digestWith(d, job)

	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal([]string{tests.DigestFailed}, s.PostTexts(0))
}

func (s *AgentsSuite) TestSymlinkedAnswerFileIsRefused() {
	s.linkedAnswer()
}

func (s *AgentsSuite) TestHardLinkedAnswerFileIsRefused() {
	s.Agents.HardLinkAnswers()

	s.linkedAnswer()
}

func (s *AgentsSuite) TestCodexOSSRunsOnlyWithALocalModel() {
	job := tests.NewJob("local", s.At(1, 8, 0))
	s.answerCodex(job)
	d := s.BotData()
	d.Backends = []string{"codex-oss"}
	d.LocalModel = "qwen3:8b"
	d.OllamaURL = "http://127.0.0.1:11434/v1"

	s.digestWith(d, job)

	s.Equal(1, s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

func (s *AgentsSuite) TestCodexOSSWithoutALocalModelIsSkipped() {
	job := tests.NewJob("no-model", s.At(1, 8, 0))
	s.KeepAndPick(job)
	d := s.BotData()
	d.Backends = []string{"codex-oss", tests.Claude}

	s.digestWith(d, job)

	s.Zero(s.Agents.Runs(tests.Codex, tests.ScreenJobs))
	s.Equal(1, s.Agents.Runs(tests.Claude, tests.ScreenJobs))
	s.Contains(s.PostWith(job.URL).Text, tests.Fit(job))
}

func (s *AgentsSuite) TestNoBackendPostsTheFailureLine() {
	job := tests.NewJob("no-backend", s.At(1, 8, 0))
	s.KeepAndPick(job)
	d := s.BotData()
	d.Backends = nil

	s.digestWith(d, job)

	s.Equal([]string{tests.DigestFailed}, s.PostTexts(0))
}
