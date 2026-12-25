package controllerslack

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/slack-go/slack"

	"github.com/sadensmol/jobseeker/internal/domain"
	"github.com/sadensmol/jobseeker/internal/llm"
	"github.com/sadensmol/jobseeker/internal/service"
	"github.com/sadensmol/jobseeker/internal/slackpost"
	"github.com/sadensmol/jobseeker/internal/usecase"
)

const (
	sitesCommand  = "/sites"
	ownerOnlyText = "Only the owner can use this bot."
	sitesUsage    = "/sites list | add <feed url> | remove <id|url> | pause <id|url> | resume <id|url>"
	noSitesText   = "No sites yet. Add one with /sites add <feed url>."
	failedText    = "Something went wrong. See the logs."
	upworkText    = "Upwork is not supported: jobseeker never reads Upwork with your login."
	addTimeout    = time.Minute

	upworkCommand = "/upwork"
	upworkUsage   = "/upwork connect"
	upworkOffText = "The Upwork login page is off: set JOBSEEKER_CLOUDFLARED or JOBSEEKER_UPWORK_LOGIN_URL on the board."
	onItsWayText  = "Opening a private Upwork login link. It comes here in a minute."

	showCommand      = "/jobseeker-show"
	showStartedText  = "Looking for jobs now. The picks come here."
	showBusyText     = "A job digest is running now. Its picks come here."
	noActiveSiteText = "No active sites. Add one with /sites add <feed url>."
	noGoodJobsText   = "No good jobs right now."
	noAgentText      = "Job digest failed: no agent could answer. See the logs."
)

type SitesCommand struct{ Action, Arg string }

// ParseSitesCommand takes the text after /sites; Slack may wrap a URL as <url> or <url|label>.
func ParseSitesCommand(text string) (SitesCommand, error) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return SitesCommand{Action: "help"}, nil
	}
	action := strings.ToLower(fields[0])
	switch action {
	case "help", "list":
		if len(fields) != 1 {
			return SitesCommand{}, fmt.Errorf("%s takes no argument", action)
		}
		return SitesCommand{Action: action}, nil
	case "add", "remove", "pause", "resume":
		if len(fields) != 2 {
			return SitesCommand{}, fmt.Errorf("%s takes one argument", action)
		}
		arg := fields[1]
		if strings.HasPrefix(arg, "<") && strings.HasSuffix(arg, ">") {
			arg, _, _ = strings.Cut(arg[1:len(arg)-1], "|")
		}
		return SitesCommand{Action: action, Arg: arg}, nil
	default:
		return SitesCommand{}, fmt.Errorf("unknown action %q", fields[0])
	}
}

type HandlerData struct {
	Sites       *service.Sites
	Votes       *service.Votes
	Poster      *slackpost.Poster
	ChannelID   string
	OwnerID     string
	Background  context.Context      // the bot's context, for the answers sent after the ack
	UpworkLogin *service.UpworkLogin // nil: the Upwork login page is off
	Digest      *usecase.Digest
}

type Handler struct {
	d       HandlerData
	pending sync.WaitGroup
}

func NewHandler(d HandlerData) *Handler {
	return &Handler{d: d}
}

// SlashCommand returns the ack payload at once; an add or a show answers later through the response url.
func (h *Handler) SlashCommand(ctx context.Context, cmd slack.SlashCommand) map[string]any {
	return map[string]any{"response_type": slack.ResponseTypeEphemeral, "text": h.answer(ctx, cmd)}
}

// answer returns Slack markup: only the show answer links a channel, so every other answer is escaped here.
func (h *Handler) answer(ctx context.Context, cmd slack.SlashCommand) string {
	if cmd.UserID != h.d.OwnerID {
		log.Ctx(ctx).Info().Msgf("refused %s from user %s", cmd.Command, cmd.UserID)
		return slackpost.Escape(ownerOnlyText)
	}
	switch cmd.Command {
	case sitesCommand:
		return slackpost.Escape(h.sites(ctx, cmd))
	case upworkCommand:
		return slackpost.Escape(h.upwork(ctx, cmd))
	case showCommand:
		return h.show(ctx, cmd)
	}
	log.Ctx(ctx).Warn().Msgf("unknown slash command %s", cmd.Command)
	return slackpost.Escape(fmt.Sprintf("Unknown command %s.", cmd.Command))
}

// show starts an on-demand digest in the jobs channel and ignores any text after the command.
func (h *Handler) show(ctx context.Context, cmd slack.SlashCommand) string {
	if cmd.ChannelID != h.d.ChannelID {
		return fmt.Sprintf("Use %s in <#%s>.", showCommand, h.d.ChannelID)
	}
	run, ok := h.d.Digest.BeginShow()
	if !ok {
		log.Ctx(ctx).Info().Msgf("%s from %s: a digest is running", showCommand, cmd.UserID)
		return slackpost.Escape(showBusyText)
	}
	h.showLater(run, cmd.UserID, cmd.ResponseURL)
	return slackpost.Escape(showStartedText)
}

func (h *Handler) showLater(run *usecase.Show, userID, responseURL string) {
	h.pending.Go(func() {
		ctx := h.d.Background
		result, err := run.Run(ctx)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("%s from %s failed", showCommand, userID)
		} else {
			log.Ctx(ctx).Info().Msgf("%s from %s: %s", showCommand, userID, result)
		}
		text := showAnswer(result, err)
		if text == "" {
			return
		}
		if err := h.d.Poster.Reply(ctx, responseURL, text); err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("cannot answer %s", showCommand)
		}
	})
}

// showAnswer is empty when the picks are in the channel.
func showAnswer(result usecase.DigestResult, err error) string {
	switch {
	case errors.Is(err, llm.ErrAllBackendsFailed):
		return noAgentText
	case err != nil:
		return failedText
	}
	switch result {
	case usecase.DigestNoActiveSite:
		return noActiveSiteText
	case usecase.DigestNoGoodJobs:
		return noGoodJobsText
	case usecase.DigestPosted:
	}
	return ""
}

func (h *Handler) sites(ctx context.Context, cmd slack.SlashCommand) string {
	c, err := ParseSitesCommand(cmd.Text)
	if err != nil {
		log.Ctx(ctx).Debug().Err(err).Msgf("bad /sites text %q", cmd.Text)
		return sitesUsage
	}
	switch c.Action {
	case "list":
		return h.list(ctx)
	case "add":
		h.addLater(cmd.ResponseURL, c.Arg)
		return fmt.Sprintf("Checking %s…", c.Arg)
	case "remove", "pause", "resume":
		return h.change(ctx, c)
	}
	return sitesUsage
}

// upwork answers /upwork connect with a one-time link to the Upwork login page.
func (h *Handler) upwork(ctx context.Context, cmd slack.SlashCommand) string {
	fields := strings.Fields(cmd.Text)
	if len(fields) != 1 || !strings.EqualFold(fields[0], "connect") {
		return upworkUsage
	}
	if h.d.UpworkLogin == nil {
		return upworkOffText
	}
	link, err := h.d.UpworkLogin.Start(ctx, cmd.ResponseURL)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("/upwork connect failed")
		return failedText
	}
	if link == "" {
		return onItsWayText
	}
	return h.d.UpworkLogin.LinkText(link)
}

func (h *Handler) list(ctx context.Context) string {
	sites, err := h.d.Sites.List(ctx)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("/sites list failed")
		return failedText
	}
	if len(sites) == 0 {
		return noSitesText
	}
	lines := make([]string, 0, len(sites))
	for _, s := range sites {
		lines = append(lines, siteLine(s))
	}
	return strings.Join(lines, "\n")
}

func siteLine(s domain.Site) string {
	if s.URL != s.FeedURL {
		return fmt.Sprintf("%d. %s · %s (page %s) · %s", s.ID, s.Title, s.FeedURL, s.URL, s.Status)
	}
	return fmt.Sprintf("%d. %s · %s · %s", s.ID, s.Title, s.FeedURL, s.Status)
}

func (h *Handler) change(ctx context.Context, c SitesCommand) string {
	ref, err := domain.ParseSiteRef(c.Arg)
	if err != nil {
		return fmt.Sprintf("No site %s.", c.Arg)
	}
	var site domain.Site
	var done string
	switch c.Action {
	case "remove":
		site, err = h.d.Sites.Remove(ctx, ref)
		done = "Removed"
	case "pause":
		site, err = h.d.Sites.Pause(ctx, ref)
		done = "Paused"
	default:
		site, err = h.d.Sites.Resume(ctx, ref)
		done = "Resumed"
	}
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Sprintf("No site %s.", c.Arg)
	}
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("/sites %s %s failed", c.Action, c.Arg)
		return failedText
	}
	log.Ctx(ctx).Info().Msgf("/sites %s: site %d", c.Action, site.ID)
	return fmt.Sprintf("%s %d. %s.", done, site.ID, site.Title)
}

// Wait returns when every /sites add and show started so far has answered.
func (h *Handler) Wait() {
	h.pending.Wait()
}

func (h *Handler) addLater(responseURL, raw string) {
	h.pending.Go(func() {
		ctx, cancel := context.WithTimeout(h.d.Background, addTimeout)
		defer cancel()

		site, err := h.d.Sites.Add(ctx, raw)
		text, known := addAnswer(site, err, raw)
		switch {
		case err == nil:
			log.Ctx(ctx).Info().Msgf("/sites add: site %d %s", site.ID, site.FeedURL)
		case known:
			log.Ctx(ctx).Info().Err(err).Msgf("/sites add %s refused", raw)
		default:
			log.Ctx(ctx).Error().Err(err).Msgf("/sites add %s failed", raw)
		}
		if err := h.d.Poster.Reply(ctx, responseURL, text); err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("cannot answer /sites add %s", raw)
		}
	})
}

// addAnswer reports false for an error it does not name: the page could not be read, or the store failed.
func addAnswer(site domain.Site, err error, raw string) (string, bool) {
	switch {
	case err == nil:
		return fmt.Sprintf("Added %d. %s · %s", site.ID, site.Title, site.FeedURL), true
	case errors.Is(err, domain.ErrUpwork):
		return upworkText, true
	case errors.Is(err, domain.ErrBadURL):
		return fmt.Sprintf("Cannot add %s: use an http or https URL.", raw), true
	case errors.Is(err, domain.ErrAlreadyExists):
		return fmt.Sprintf("Already in the list: %s.", raw), true
	case errors.Is(err, domain.ErrBlocked):
		return fmt.Sprintf("Cannot add %s: the site blocks automated reading.", raw), true
	case errors.Is(err, domain.ErrNotPublic):
		return fmt.Sprintf("Cannot add %s: the address is not public.", raw), true
	case errors.Is(err, domain.ErrNotFound):
		return fmt.Sprintf("Cannot add %s: no RSS or Atom feed found there.", raw), true
	}
	return fmt.Sprintf("Cannot add %s: the page cannot be read.", raw), false
}
