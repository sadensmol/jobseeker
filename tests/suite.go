package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/stretchr/testify/suite"

	"github.com/sadensmol/jobseeker/internal/app"
)

const (
	OwnerID        = "UOWNER"
	OtherUserID    = "UOTHER"
	ChannelID      = "CJOBS"
	OtherChannelID = "COTHER"
	DigestTime     = "11:00"
	DigestSize     = 5
	TimeZone       = "Asia/Tbilisi"
	SitesCommand   = "/sites"
	ShowCommand    = "/jobseeker-show"
	NoSitesYet     = "No sites yet. Add one with /sites add <feed url>."
	OwnerOnly      = "Only the owner can use this bot."
	NoGoodJobs     = "No good jobs today."
	DigestFailed   = "Job digest failed: no agent could answer. See the logs."
	SitesUsage     = "/sites list | add <feed url> | remove <id|url> | pause <id|url> | resume <id|url>"
	agentTimeout   = 10 * time.Second
)

type Clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// Suite runs each test on its own data folder, fake Slack, fake feeds, fake agents and fake clock.
// It declares no test: each feature suite embeds it and has its own runner.
type Suite struct {
	suite.Suite
	Ctx      context.Context
	Location *time.Location
	Clock    *Clock
	Slack    *FakeSlack
	Feeds    *FakeFeeds
	Agents   *FakeAgents
	DataDir  string

	bots []*app.Bot
}

func (s *Suite) SetupTest() {
	s.Ctx = context.Background()
	location, err := time.LoadLocation(TimeZone)
	s.Require().NoError(err)
	s.Location = location
	s.Clock = &Clock{now: s.At(1, 9, 0)}
	s.Slack = NewFakeSlack()
	s.Feeds = NewFakeFeeds()
	s.Agents = NewFakeAgents(s.T())
	s.DataDir = s.T().TempDir()
	s.bots = nil
}

func (s *Suite) TearDownTest() {
	for _, bot := range s.bots {
		s.Require().NoError(bot.Close())
	}
	s.Slack.Close()
	s.Feeds.Close()
}

// At is a local time on day n of the test; day 1 is Tuesday, 8 December 2026.
func (s *Suite) At(day, hour, minute int) time.Time {
	return time.Date(2026, time.December, 7+day, hour, minute, 0, 0, s.Location)
}

func (s *Suite) BotData() app.BotData {
	return app.BotData{
		DataDir:       s.DataDir,
		SlackAPIURL:   s.Slack.APIURL(),
		SlackBotToken: "xoxb-test",
		ChannelID:     ChannelID,
		OwnerID:       OwnerID,
		Backends:      []string{Claude, Codex},
		ClaudeBin:     s.Agents.ClaudeBin,
		CodexBin:      s.Agents.CodexBin,
		AgentHome:     s.Agents.Home,
		AgentDir:      s.Agents.Dir,
		DigestTime:    DigestTime,
		Location:      s.Location,
		DigestSize:    DigestSize,
		JobTimeout:    agentTimeout,
		AllowLoopback: true,
		Now:           s.Clock.Now,
	}
}

func (s *Suite) StartBot(d app.BotData) *app.Bot {
	bot, err := app.NewBot(s.Ctx, d)
	s.Require().NoError(err)
	s.Require().NotNil(bot)
	s.bots = append(s.bots, bot)
	return bot
}

// StopBot closes the bot as the service does at shutdown.
func (s *Suite) StopBot(bot *app.Bot) {
	s.bots = slices.DeleteFunc(s.bots, func(b *app.Bot) bool { return b == bot })
	s.Require().NoError(bot.Close())
}

// Command runs /sites from the user and returns the ack text and every later answer, joined by new lines.
func (s *Suite) Command(bot *app.Bot, userID, text string) string {
	responseURL := s.Slack.NewResponseURL()
	ack := bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     SitesCommand,
		Text:        text,
		UserID:      userID,
		ChannelID:   ChannelID,
		ResponseURL: responseURL,
	})
	bot.Wait()
	answers := []string{s.ackText(ack)}
	answers = append(answers, s.Slack.Replies(responseURL)...)
	return strings.TrimSpace(strings.Join(answers, "\n"))
}

// Answers returns the later answers of a /sites command only, without its ack.
func (s *Suite) Answers(bot *app.Bot, userID, text string) string {
	responseURL := s.Slack.NewResponseURL()
	bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     SitesCommand,
		Text:        text,
		UserID:      userID,
		ChannelID:   ChannelID,
		ResponseURL: responseURL,
	})
	bot.Wait()
	return strings.TrimSpace(strings.Join(s.Slack.Replies(responseURL), "\n"))
}

// StartShow sends /jobseeker-show from the user in the channel and returns the raw ack text and the response URL; the run may still go on.
func (s *Suite) StartShow(bot *app.Bot, userID, channelID, text string) (string, string) {
	responseURL := s.Slack.NewResponseURL()
	ack := bot.SlashCommand(s.Ctx, slack.SlashCommand{
		Command:     ShowCommand,
		Text:        text,
		UserID:      userID,
		ChannelID:   channelID,
		ResponseURL: responseURL,
	})
	ackText, ok := ack["text"].(string)
	s.Require().True(ok, "ack without a text: %v", ack)
	return ackText, responseURL
}

// Show runs /jobseeker-show from the user in the channel to its end and returns the raw ack text and the later answers.
func (s *Suite) Show(bot *app.Bot, userID, channelID string) (string, []string) {
	ack, responseURL := s.StartShow(bot, userID, channelID, "")
	bot.Wait()
	return ack, s.Slack.Replies(responseURL)
}

// AddSite adds the site as the owner and checks that the list shows it.
func (s *Suite) AddSite(bot *app.Bot, siteURL string) {
	s.Command(bot, OwnerID, fmt.Sprintf("add %s", siteURL))
	s.Require().Contains(s.Command(bot, OwnerID, "list"), siteURL)
}

// RunDigest sets the clock and runs one scheduler step.
func (s *Suite) RunDigest(bot *app.Bot, at time.Time) {
	s.Clock.Set(at)
	bot.Tick(s.Ctx)
}

func (s *Suite) Vote(bot *app.Bot, userID, reaction string, msg SlackPost) {
	s.Require().NoError(bot.ReactionAdded(s.Ctx, &slackevents.ReactionAddedEvent{
		Type:     "reaction_added",
		User:     userID,
		Reaction: reaction,
		Item:     slackevents.Item{Type: "message", Channel: msg.Channel, Timestamp: msg.TS},
	}))
}

func (s *Suite) Unvote(bot *app.Bot, userID, reaction string, msg SlackPost) {
	s.Require().NoError(bot.ReactionRemoved(s.Ctx, &slackevents.ReactionRemovedEvent{
		Type:     "reaction_removed",
		User:     userID,
		Reaction: reaction,
		Item:     slackevents.Item{Type: "message", Channel: msg.Channel, Timestamp: msg.TS},
	}))
}

// PostWith returns the one channel post whose text holds the fragment.
func (s *Suite) PostWith(fragment string) SlackPost {
	var found []SlackPost
	for _, p := range s.Slack.Posts() {
		if strings.Contains(p.Text, fragment) {
			found = append(found, p)
		}
	}
	s.Require().Len(found, 1, "posts with %q", fragment)
	return found[0]
}

// PostTexts returns the texts of the channel posts after the first skip ones.
func (s *Suite) PostTexts(skip int) []string {
	posts := s.Slack.Posts()
	texts := []string{}
	for _, p := range posts[min(skip, len(posts)):] {
		texts = append(texts, p.Text)
	}
	return texts
}

func (s *Suite) ackText(payload map[string]any) string {
	raw, err := json.Marshal(payload)
	s.Require().NoError(err)
	return MessageText(raw)
}

// NewJob is a feed item on a job board that the bot never fetches.
func NewJob(slug string, published time.Time) Job {
	return Job{
		URL:       fmt.Sprintf("https://jobs.example.com/%s", slug),
		Title:     fmt.Sprintf("Go developer %s", slug),
		Text:      fmt.Sprintf("Build Go services for %s.", slug),
		Published: published,
	}
}

// Fit is the line the fake pick agent gives for the job.
func Fit(job Job) string {
	return fmt.Sprintf("Fits the profile: %s.", job.Title)
}

// KeepAndPick makes every backend keep the jobs in the screen and pick all of them.
func (s *Suite) KeepAndPick(jobs ...Job) {
	screened := make([]Screened, 0, len(jobs))
	picks := make([]Pick, 0, len(jobs))
	for _, job := range jobs {
		screened = append(screened, Kept(job.URL))
		picks = append(picks, Pick{URL: job.URL, Fit: Fit(job)})
	}
	s.Agents.AnswerAll(ScreenJobs, ScreenAnswer{Posts: screened})
	s.Agents.AnswerAll(PickJobs, PickAnswer{Picks: picks})
}

// Profile runs `jobseeker profile <args>` on the data folder with stdin and returns its output.
func (s *Suite) Profile(stdin string, args ...string) (string, error) {
	var out bytes.Buffer
	err := app.ProfileCLI(s.Ctx, app.ProfileCLIData{DataDir: s.DataDir, Args: args, In: strings.NewReader(stdin), Out: &out})
	return out.String(), err
}

func (s *Suite) SetNotes(notes string) {
	_, err := s.Profile(notes, "set-notes", "-")
	s.Require().NoError(err)
}
