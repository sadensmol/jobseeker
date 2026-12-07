package llm

import (
	"context"
	"fmt"
	"time"

	"github.com/sadensmol/jobseeker/internal/domain"
)

type rateJSON struct {
	Type     string   `json:"type"`
	Min      *float64 `json:"min"`
	Max      *float64 `json:"max"`
	Currency string   `json:"currency"`
}

type clientJSON struct {
	Country         *string  `json:"country"`
	MemberSince     *string  `json:"member_since"`
	TotalSpent      *float64 `json:"total_spent"`
	HireRate        *float64 `json:"hire_rate"`
	AvgHourlyPaid   *float64 `json:"avg_hourly_paid"`
	PaymentVerified *bool    `json:"payment_verified"`
}

type postJSON struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Site      string `json:"site"`
	Published string `json:"published"`
	Text      string `json:"text"`
}

type llmPost domain.Post

func (p llmPost) toJSON() postJSON {
	published := ""
	if !p.PublishedAt.IsZero() {
		published = p.PublishedAt.UTC().Format(time.RFC3339)
	}
	return postJSON{URL: string(p.URL), Title: p.Title, Site: p.SiteTitle, Published: published, Text: p.Text}
}

type screenJobInput struct {
	ProfileMD string     `json:"profile_md"`
	Posts     []postJSON `json:"posts"`
}

type screenedJSON struct {
	URL     string     `json:"url"`
	Verdict string     `json:"verdict"`
	Reason  string     `json:"reason"`
	Rate    rateJSON   `json:"rate"`
	Client  clientJSON `json:"client"`
}

type screenJobOutput struct {
	Posts []screenedJSON `json:"posts"`
}

func (s screenedJSON) toDomain(postID domain.PostID) (domain.Screening, error) {
	verdict, err := domain.ParseVerdict(s.Verdict)
	if err != nil {
		return domain.Screening{}, err
	}
	rateType, err := domain.ParseRateType(s.Rate.Type)
	if err != nil {
		return domain.Screening{}, err
	}
	client := domain.Client{
		Country:         s.Client.Country,
		TotalSpent:      s.Client.TotalSpent,
		HireRate:        s.Client.HireRate,
		AvgHourlyPaid:   s.Client.AvgHourlyPaid,
		PaymentVerified: s.Client.PaymentVerified,
	}
	// a date the agent could not write as YYYY-MM-DD is an unknown fact, not a bad answer: no rule uses it
	if s.Client.MemberSince != nil {
		if since, err := domain.ParseMemberSince(*s.Client.MemberSince); err == nil {
			client.MemberSince = &since
		}
	}
	return domain.Screening{
		PostID:  postID,
		Verdict: verdict,
		Reason:  domain.PlainLine(s.Reason),
		Rate:    domain.Rate{Type: rateType, Min: s.Rate.Min, Max: s.Rate.Max, Currency: s.Rate.Currency},
		Client:  client,
	}, nil
}

// ScreenJobs returns one result for each post the agent judged; a post it left out has no result.
func (r *Runner) ScreenJobs(ctx context.Context, profile domain.Profile, posts []domain.Post) ([]domain.Screening, error) {
	input := screenJobInput{ProfileMD: string(profile), Posts: make([]postJSON, 0, len(posts))}
	ids := make(map[domain.URL]domain.PostID, len(posts))
	for _, p := range posts {
		input.Posts = append(input.Posts, llmPost(p).toJSON())
		ids[p.URL] = p.ID
	}

	var screenings []domain.Screening
	err := r.run(ctx, SkillScreenJobs, input, func(answer []byte) error {
		var out screenJobOutput
		if err := decodeAnswer(answer, &out); err != nil {
			return err
		}
		seen := map[domain.PostID]bool{}
		screenings = make([]domain.Screening, 0, len(out.Posts))
		for _, s := range out.Posts {
			postID, ok := ids[domain.URL(s.URL)]
			if !ok || seen[postID] {
				continue
			}
			screening, err := s.toDomain(postID)
			if err != nil {
				return fmt.Errorf("cannot use the result for %s: %w", s.URL, err)
			}
			seen[postID] = true
			screenings = append(screenings, screening)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return screenings, nil
}

type candidateJSON struct {
	postJSON
	Rate   rateJSON   `json:"rate"`
	Client clientJSON `json:"client"`
}

type llmCandidate domain.Candidate

func (c llmCandidate) toJSON() candidateJSON {
	rate, client := c.Screening.Rate, c.Screening.Client
	out := candidateJSON{
		postJSON: llmPost(c.Post).toJSON(),
		Rate:     rateJSON{Type: string(rate.Type), Min: rate.Min, Max: rate.Max, Currency: rate.Currency},
		Client: clientJSON{
			Country:         client.Country,
			TotalSpent:      client.TotalSpent,
			HireRate:        client.HireRate,
			AvgHourlyPaid:   client.AvgHourlyPaid,
			PaymentVerified: client.PaymentVerified,
		},
	}
	if client.MemberSince != nil {
		since := domain.FormatMemberSince(*client.MemberSince)
		out.Client.MemberSince = &since
	}
	return out
}

type pickJobInput struct {
	Max        int             `json:"max"`
	ProfileMD  string          `json:"profile_md"`
	Candidates []candidateJSON `json:"candidates"`
}

type pickJSON struct {
	URL string `json:"url"`
	Fit string `json:"fit"`
}

type pickJobOutput struct {
	Picks []pickJSON `json:"picks"`
}

// PickJobs returns at most size picks, each a candidate and none twice, in the agent's order.
func (r *Runner) PickJobs(ctx context.Context, profile domain.Profile, candidates []domain.Candidate, size int) ([]domain.Pick, error) {
	input := pickJobInput{Max: size, ProfileMD: string(profile), Candidates: make([]candidateJSON, 0, len(candidates))}
	offered := make(map[domain.URL]bool, len(candidates))
	for _, c := range candidates {
		input.Candidates = append(input.Candidates, llmCandidate(c).toJSON())
		offered[c.Post.URL] = true
	}

	var picks []domain.Pick
	err := r.run(ctx, SkillPickJobs, input, func(answer []byte) error {
		var out pickJobOutput
		if err := decodeAnswer(answer, &out); err != nil {
			return err
		}
		picked := map[domain.URL]bool{}
		picks = make([]domain.Pick, 0, size)
		for _, p := range out.Picks {
			pickURL := domain.URL(p.URL)
			if !offered[pickURL] || picked[pickURL] || len(picks) == size {
				continue
			}
			picked[pickURL] = true
			picks = append(picks, domain.Pick{URL: pickURL, Fit: domain.PlainLine(p.Fit)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return picks, nil
}

type voteJSON struct {
	Vote  string `json:"vote"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Site  string `json:"site"`
	Fit   string `json:"fit"`
}

type llmVotedJob domain.VotedJob

func (v llmVotedJob) toJSON() voteJSON {
	vote := "down"
	if v.Vote == domain.VoteUp {
		vote = "up"
	}
	return voteJSON{Vote: vote, Title: v.Title, URL: string(v.URL), Site: v.SiteTitle, Fit: v.Fit}
}

type updateJobInput struct {
	ProfileMD string     `json:"profile_md"`
	Votes     []voteJSON `json:"votes"`
}

type updateJobOutput struct {
	ProfileMD string `json:"profile_md"`
}

// UpdateProfile returns the profile the agent rewrote from the votes; the caller keeps the owner's notes.
func (r *Runner) UpdateProfile(ctx context.Context, profile domain.Profile, votes []domain.VotedJob) (domain.Profile, error) {
	input := updateJobInput{ProfileMD: string(profile), Votes: make([]voteJSON, 0, len(votes))}
	for _, v := range votes {
		input.Votes = append(input.Votes, llmVotedJob(v).toJSON())
	}

	var next domain.Profile
	err := r.run(ctx, SkillUpdateProfile, input, func(answer []byte) error {
		var out updateJobOutput
		if err := decodeAnswer(answer, &out); err != nil {
			return err
		}
		if _, err := domain.Profile(out.ProfileMD).WithNotesFrom(profile); err != nil {
			return err
		}
		next = domain.Profile(out.ProfileMD)
		return nil
	})
	if err != nil {
		return "", err
	}
	return next, nil
}
