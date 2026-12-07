package slackpost

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/slack-go/slack"

	"github.com/sadensmol/jobseeker/internal/domain"
)

const usd = "USD"

var (
	escaper    = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	urlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "%7C", " ", "%20", "\t", "%09", "\n", "%0A", "\r", "%0D")
)

func Escape(s string) string {
	return escaper.Replace(s)
}

type Poster struct {
	api       *slack.Client
	http      *http.Client
	channelID string
}

func NewPoster(api *slack.Client, httpClient *http.Client, channelID string) *Poster {
	return &Poster{api: api, http: httpClient, channelID: channelID}
}

// Text posts plain text to the channel and returns the message ts.
func (p *Poster) Text(ctx context.Context, text string) (string, error) {
	return p.post(ctx, Escape(text))
}

// Pick posts one picked job and returns the message ts.
func (p *Poster) Pick(ctx context.Context, c domain.Candidate, fit string) (string, error) {
	return p.post(ctx, PickText(c, fit))
}

func (p *Poster) post(ctx context.Context, mrkdwn string) (string, error) {
	_, ts, err := p.api.PostMessageContext(ctx, p.channelID, slack.MsgOptionText(mrkdwn, false), slack.MsgOptionDisableLinkUnfurl())
	if err != nil {
		return "", fmt.Errorf("cannot post to channel %s: %w", p.channelID, err)
	}
	return ts, nil
}

func (p *Poster) React(ctx context.Context, ts, name string) error {
	if err := p.api.AddReactionContext(ctx, name, slack.NewRefToMessage(p.channelID, ts)); err != nil {
		return fmt.Errorf("cannot add :%s: to message %s: %w", name, ts, err)
	}
	return nil
}

// Reply answers a slash command privately through its response url.
func (p *Poster) Reply(ctx context.Context, responseURL, text string) error {
	msg := &slack.WebhookMessage{Text: Escape(text), ResponseType: slack.ResponseTypeEphemeral}
	if err := slack.PostWebhookCustomHTTPContext(ctx, responseURL, p.http, msg); err != nil {
		return fmt.Errorf("cannot answer the slash command: %w", err)
	}
	return nil
}

// PickText is the message of one pick: link and site, rate, the known client facts and why it fits.
func PickText(c domain.Candidate, fit string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*<%s|%s>* · %s\n", urlEscaper.Replace(string(c.Post.URL)), Escape(c.Post.Title), Escape(c.Post.SiteTitle))
	fmt.Fprintf(&b, "Rate: %s\n", Escape(rateText(c.Screening.Rate)))
	if facts := clientFacts(c.Screening.Client); len(facts) > 0 {
		fmt.Fprintf(&b, "Client: %s\n", Escape(strings.Join(facts, " · ")))
	}
	fmt.Fprintf(&b, "Why: %s", Escape(fit))
	return b.String()
}

func amount(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// money writes $10 for USD and 10 EUR for another currency.
func money(v string, currency string) string {
	if currency == "" || strings.EqualFold(currency, usd) {
		return fmt.Sprintf("$%s", v)
	}
	return fmt.Sprintf("%s %s", v, strings.ToUpper(currency))
}

func rateText(r domain.Rate) string {
	var span string
	switch {
	case r.Min != nil && r.Max != nil && *r.Min != *r.Max:
		span = fmt.Sprintf("%s–%s", amount(*r.Min), amount(*r.Max))
	case r.Max != nil:
		span = amount(*r.Max)
	case r.Min != nil:
		span = amount(*r.Min)
	default:
		return "not given"
	}
	switch r.Type {
	case domain.RateHourly:
		return fmt.Sprintf("%s/hr", money(span, r.Currency))
	case domain.RateFixed:
		return fmt.Sprintf("fixed %s", money(span, r.Currency))
	case domain.RateSalary:
		return fmt.Sprintf("%s/year", money(span, r.Currency))
	case domain.RateUnknown:
		return "not given"
	}
	return "not given"
}

func clientFacts(c domain.Client) []string {
	var facts []string
	if c.Country != nil && *c.Country != "" {
		facts = append(facts, *c.Country)
	}
	if c.MemberSince != nil {
		facts = append(facts, fmt.Sprintf("member since %s", domain.FormatMemberSince(*c.MemberSince)))
	}
	if c.TotalSpent != nil {
		facts = append(facts, fmt.Sprintf("$%s spent", amount(*c.TotalSpent)))
	}
	if c.HireRate != nil {
		facts = append(facts, fmt.Sprintf("hire rate %s%%", amount(*c.HireRate)))
	}
	if c.AvgHourlyPaid != nil {
		facts = append(facts, fmt.Sprintf("avg $%s/hr paid", amount(*c.AvgHourlyPaid)))
	}
	if c.PaymentVerified != nil {
		if *c.PaymentVerified {
			facts = append(facts, "payment verified")
		} else {
			facts = append(facts, "payment not verified")
		}
	}
	return facts
}
