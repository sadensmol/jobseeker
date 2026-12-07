package app

import (
	"context"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
)

type BotData struct {
	DataDir       string
	SlackAPIURL   string // empty: Slack's own API
	SlackBotToken string
	ChannelID     string
	OwnerID       string
	Backends      []string // "claude", "codex", "codex-oss", in the order they are tried
	ClaudeBin     string
	CodexBin      string
	AgentHome     string // empty: the home of the current user
	AgentDir      string
	DigestTime    string
	Location      *time.Location
	DigestSize    int
	HourlyOnly    bool
	MinHourlyRate float64
	JobTimeout    time.Duration
	AllowLoopback bool // tests serve feeds on 127.0.0.1
	Now           func() time.Time
}

type Bot struct{}

func NewBot(ctx context.Context, d BotData) (*Bot, error) {
	return &Bot{}, nil
}

// SlashCommand returns the ack payload; work that needs the network answers later through the response URL.
func (b *Bot) SlashCommand(ctx context.Context, cmd slack.SlashCommand) map[string]any {
	return map[string]any{}
}

func (b *Bot) ReactionAdded(ctx context.Context, ev *slackevents.ReactionAddedEvent) error {
	return nil
}

func (b *Bot) ReactionRemoved(ctx context.Context, ev *slackevents.ReactionRemovedEvent) error {
	return nil
}

// Tick is one scheduler step: a due digest runs to its end before Tick returns.
func (b *Bot) Tick(ctx context.Context) {}

// Wait returns when every answer started after a slash-command ack is sent.
func (b *Bot) Wait() {}

func (b *Bot) Close() error {
	return nil
}
