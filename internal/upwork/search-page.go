package upwork

import "errors"

var ErrLoggedOut = errors.New("the Upwork page is logged out")

type Job struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Posted      string   `json:"posted"`
	JobType     string   `json:"job_type"`
	Level       string   `json:"level"`
	Budget      string   `json:"budget,omitempty"`
	Skills      []string `json:"skills"`
	Description string   `json:"description"`
}

// ParseSearchPage reads the job tiles of an Upwork job search page.
func ParseSearchPage(page string) ([]Job, error) {
	return []Job{}, nil
}
