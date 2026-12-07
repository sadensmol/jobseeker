package upwork

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

var ErrLoggedOut = errors.New("the Upwork page is logged out")

const (
	upworkOrigin = "https://www.upwork.com"
	loginPath    = "/ab/account-security/login"
)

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

// ParseSearchPage reads the job tiles of an Upwork job search page. A page with a link to
// the login page is logged out, even when it shows tiles.
func ParseSearchPage(page string) ([]Job, error) {
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return nil, fmt.Errorf("cannot parse the Upwork search page: %w", err)
	}
	jobs := []Job{}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "a" && isLoginLink(attr(n, "href")) {
			return nil, ErrLoggedOut
		}
		if n.Data == "article" && hasDataTest(n, "JobTile") && attr(n, "data-ev-job-uid") != "" {
			jobs = append(jobs, readTile(n))
		}
	}
	return jobs, nil
}

// showsLoginLink reports whether the page links to the Upwork login page, which Upwork
// shows only to a visitor who is not logged in.
func showsLoginLink(page string) (bool, error) {
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return false, fmt.Errorf("cannot parse the Upwork page: %w", err)
	}
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && n.Data == "a" && isLoginLink(attr(n, "href")) {
			return true, nil
		}
	}
	return false, nil
}

func isLoginLink(href string) bool {
	u, err := url.Parse(href)
	if err != nil {
		return false
	}
	return u.Path == loginPath && (u.Host == "" || u.Host == "www.upwork.com")
}

func readTile(tile *html.Node) Job {
	job := Job{ID: attr(tile, "data-ev-job-uid"), Skills: []string{}}
	for n := range tile.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch {
		case hasDataTest(n, "job-tile-title-link"):
			job.Title = text(n)
			job.URL = jobURL(attr(n, "href"))
		case hasDataTest(n, "job-pubilshed-date"):
			job.Posted = text(n)
		case hasDataTest(n, "job-type-label"):
			job.JobType = text(n)
		case hasDataTest(n, "experience-level"):
			job.Level = text(n)
		case hasDataTest(n, "is-fixed-price"):
			job.Budget = budget(n)
		case hasDataTest(n, "JobDescription"):
			job.Description = text(n)
		case hasDataTest(n, "token"):
			job.Skills = append(job.Skills, text(n))
		}
	}
	return job
}

func jobURL(href string) string {
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	base, err := url.Parse(upworkOrigin)
	if err != nil {
		return ""
	}
	u := base.ResolveReference(ref)
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// budget is the amount only: the last <strong> follows the "Est. budget:" label.
func budget(n *html.Node) string {
	amount := ""
	for d := range n.Descendants() {
		if d.Type == html.ElementNode && d.Data == "strong" {
			amount = text(d)
		}
	}
	return amount
}

func hasDataTest(n *html.Node, token string) bool {
	return slices.Contains(strings.Fields(attr(n, "data-test")), token)
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func text(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
			b.WriteString(" ")
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
