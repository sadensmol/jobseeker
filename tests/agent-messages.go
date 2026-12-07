package tests

const (
	Keep      = "keep"
	Scam      = "scam"
	OffTarget = "off-target"

	Hourly      = "hourly"
	Fixed       = "fixed"
	Salary      = "salary"
	UnknownRate = "unknown"

	VoteUp   = "up"
	VoteDown = "down"
)

type Rate struct {
	Type     string   `json:"type"`
	Min      *float64 `json:"min"`
	Max      *float64 `json:"max"`
	Currency string   `json:"currency"`
}

type Client struct {
	Country         *string  `json:"country"`
	MemberSince     *string  `json:"member_since"`
	TotalSpent      *float64 `json:"total_spent"`
	HireRate        *float64 `json:"hire_rate"`
	AvgHourlyPaid   *float64 `json:"avg_hourly_paid"`
	PaymentVerified *bool    `json:"payment_verified"`
}

type Screened struct {
	URL     string `json:"url"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
	Rate    Rate   `json:"rate"`
	Client  Client `json:"client"`
}

type ScreenAnswer struct {
	Posts []Screened `json:"posts"`
}

type ScreenPost struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Site      string `json:"site"`
	Published string `json:"published"`
	Text      string `json:"text"`
}

type ScreenInput struct {
	ProfileMD string       `json:"profile_md"`
	Posts     []ScreenPost `json:"posts"`
}

type Pick struct {
	URL string `json:"url"`
	Fit string `json:"fit"`
}

type PickAnswer struct {
	Picks []Pick `json:"picks"`
}

type Candidate struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Site  string `json:"site"`
}

type PickInput struct {
	Max        int         `json:"max"`
	ProfileMD  string      `json:"profile_md"`
	Candidates []Candidate `json:"candidates"`
}

type ProfileAnswer struct {
	ProfileMD string `json:"profile_md"`
}

type Vote struct {
	Vote  string `json:"vote"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Site  string `json:"site"`
	Fit   string `json:"fit"`
}

type UpdateInput struct {
	ProfileMD string `json:"profile_md"`
	Votes     []Vote `json:"votes"`
}

func Ptr[T any](v T) *T {
	return &v
}

// Kept is a screen result that keeps the post with an unknown rate and unknown client facts.
func Kept(url string) Screened {
	return Screened{URL: url, Verdict: Keep, Reason: "fits", Rate: Rate{Type: UnknownRate, Currency: "USD"}}
}

func ScreenURLs(in ScreenInput) []string {
	urls := make([]string, 0, len(in.Posts))
	for _, p := range in.Posts {
		urls = append(urls, p.URL)
	}
	return urls
}

func CandidateURLs(in PickInput) []string {
	urls := make([]string, 0, len(in.Candidates))
	for _, c := range in.Candidates {
		urls = append(urls, c.URL)
	}
	return urls
}
