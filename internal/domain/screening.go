package domain

import (
	"fmt"
	"time"
)

const (
	newClientAge    = 90 * 24 * time.Hour
	baitRateFactor  = 2
	memberSinceForm = time.DateOnly
)

type Verdict string

const (
	VerdictKeep      Verdict = "keep"
	VerdictScam      Verdict = "scam"
	VerdictOffTarget Verdict = "off-target"
)

func ParseVerdict(s string) (Verdict, error) {
	switch v := Verdict(s); v {
	case VerdictKeep, VerdictScam, VerdictOffTarget:
		return v, nil
	}
	return "", fmt.Errorf("unknown verdict %q: %w", s, ErrBadOutput)
}

type RateType string

const (
	RateHourly  RateType = "hourly"
	RateFixed   RateType = "fixed"
	RateSalary  RateType = "salary"
	RateUnknown RateType = "unknown"
)

func ParseRateType(s string) (RateType, error) {
	switch t := RateType(s); t {
	case RateHourly, RateFixed, RateSalary, RateUnknown:
		return t, nil
	}
	return "", fmt.Errorf("unknown rate type %q: %w", s, ErrBadOutput)
}

// Rate is what the post offers; nil bounds are unknown.
type Rate struct {
	Type     RateType
	Min      *float64
	Max      *float64
	Currency string
}

// Top is the highest offered amount: the upper bound, else the lower one.
func (r Rate) Top() (float64, bool) {
	switch {
	case r.Max != nil:
		return *r.Max, true
	case r.Min != nil:
		return *r.Min, true
	}
	return 0, false
}

// Client holds the facts about the client that the screen found; nil is unknown.
type Client struct {
	Country         *string
	MemberSince     *time.Time
	TotalSpent      *float64
	HireRate        *float64 // percent, 0 to 100
	AvgHourlyPaid   *float64
	PaymentVerified *bool
}

func ParseMemberSince(s string) (time.Time, error) {
	t, err := time.Parse(memberSinceForm, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("cannot parse member since %q: %w", s, ErrBadOutput)
	}
	return t, nil
}

func FormatMemberSince(t time.Time) string {
	return t.Format(memberSinceForm)
}

type Screening struct {
	PostID  PostID
	Verdict Verdict
	Reason  string
	Rate    Rate
	Client  Client
}

// RateRules are the owner's own limits on the offered rate.
type RateRules struct {
	HourlyOnly    bool
	MinHourlyRate float64 // 0: no minimum
}

// DropReason names the first client or rate rule the candidate breaks at now. A rule needs all its facts known.
func (c Candidate) DropReason(rules RateRules, now time.Time) (string, bool) {
	rate, client := c.Screening.Rate, c.Screening.Client
	top, topKnown := rate.Top()
	switch {
	case client.MemberSince != nil && client.TotalSpent != nil && now.Sub(*client.MemberSince) < newClientAge && *client.TotalSpent == 0:
		return "new client account with no money spent", true
	case client.PaymentVerified != nil && !*client.PaymentVerified:
		return "payment method not verified", true
	case rate.Type == RateHourly && topKnown && client.AvgHourlyPaid != nil && *client.AvgHourlyPaid > 0 && top > baitRateFactor*(*client.AvgHourlyPaid):
		return "offered rate far above the rate the client pays", true
	case rules.HourlyOnly && rate.Type != RateHourly:
		return "not an hourly job", true
	case rules.MinHourlyRate > 0 && rate.Type == RateHourly && topKnown && top < rules.MinHourlyRate:
		return "hourly rate below the minimum", true
	}
	return "", false
}
