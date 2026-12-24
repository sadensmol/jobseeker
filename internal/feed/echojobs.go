package feed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/sadensmol/jobseeker/internal/domain"
)

const (
	flightPushPrefix = "self.__next_f.push("
	flightGigsKey    = `"gigs":`
	gigSeparator     = " · "
)

var gigPathPrefixes = []string{"/go/j/", "/go/gig/"}

type gigsPage struct {
	title string
	items []Item
}

// flightGig is one entry of the "gigs" list in the Next.js flight data of the EchoJobs gigs page.
type flightGig struct {
	Href    string `json:"href"`
	Title   string `json:"title"`
	Partner string `json:"partner"`
	Fn      string `json:"fn"`
	Pay     string `json:"pay"`
}

// readGigsPage reads the gigs of an EchoJobs gigs page: its hand-picked market cards first, then the
// full "gigs" list of its flight data. The visible rows of the page are a part of that list.
func readGigsPage(pageURL domain.URL, body []byte) (gigsPage, error) {
	root, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return gigsPage{}, fmt.Errorf("cannot parse page %s: %w", pageURL, err)
	}
	page := gigsPage{}
	var flight strings.Builder
	var cards []*html.Node
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch {
		case n.Data == "title" && page.title == "":
			page.title = textOf(n)
		case n.Data == "script":
			part, err := flightPart(rawText(n))
			if err != nil {
				return gigsPage{}, fmt.Errorf("cannot read flight data of %s: %w", pageURL, err)
			}
			flight.WriteString(part)
		case n.Data == "a" && hasClass(n, "market-card"):
			cards = append(cards, n)
		}
	}
	gigs, err := flightGigs(flight.String())
	if err != nil {
		return gigsPage{}, fmt.Errorf("cannot read the gig list of %s: %w", pageURL, err)
	}

	seen := map[domain.URL]bool{}
	add := func(href, title string, details ...string) {
		link, ok := gigLink(pageURL, href)
		title = cutText(title)
		if !ok || title == "" || seen[link] {
			return
		}
		seen[link] = true
		parts := make([]string, 0, len(details))
		for _, d := range details {
			if d = cutText(d); d != "" {
				parts = append(parts, d)
			}
		}
		page.items = append(page.items, Item{URL: link, Title: title, Text: cutText(strings.Join(parts, gigSeparator))})
	}
	for _, card := range cards {
		meta := firstDescendant(card, func(n *html.Node) bool { return n.Data == "div" && hasClass(n, "market-meta") })
		add(attr(card, "href"),
			textOf(firstDescendant(card, func(n *html.Node) bool { return n.Data == "h3" })),
			textOf(firstDescendant(meta, func(n *html.Node) bool { return n.Data == "span" })),
			textOf(firstDescendant(card, func(n *html.Node) bool { return n.Data == "span" && hasClass(n, "pay") })),
			textOf(firstDescendant(card, func(n *html.Node) bool { return n.Data == "p" })))
	}
	for _, g := range gigs {
		add(unescapeFlight(g.Href), unescapeFlight(g.Title), unescapeFlight(g.Partner), unescapeFlight(g.Fn), unescapeFlight(g.Pay))
	}
	return page, nil
}

// flightPart is the string that a `self.__next_f.push([1, "…"])` script adds to the flight data; other scripts add nothing.
func flightPart(script string) (string, error) {
	script = strings.TrimSuffix(strings.TrimSpace(script), ";")
	if !strings.HasPrefix(script, flightPushPrefix) || !strings.HasSuffix(script, ")") {
		return "", nil
	}
	var chunk []json.RawMessage
	if err := json.Unmarshal([]byte(script[len(flightPushPrefix):len(script)-1]), &chunk); err != nil {
		return "", fmt.Errorf("cannot decode a flight chunk: %w", err)
	}
	if len(chunk) != 2 || string(chunk[0]) != "1" {
		return "", nil
	}
	var part string
	if err := json.Unmarshal(chunk[1], &part); err != nil {
		return "", fmt.Errorf("cannot decode a flight string: %w", err)
	}
	return part, nil
}

func flightGigs(flight string) ([]flightGig, error) {
	at := strings.Index(flight, flightGigsKey)
	if at < 0 {
		return nil, nil
	}
	var gigs []flightGig
	if err := json.NewDecoder(strings.NewReader(flight[at+len(flightGigsKey):])).Decode(&gigs); err != nil {
		return nil, fmt.Errorf("cannot decode the gigs list: %w", err)
	}
	return gigs, nil
}

// unescapeFlight undoes the flight format's escape of a leading "$" as "$$".
func unescapeFlight(s string) string {
	if strings.HasPrefix(s, "$$") {
		return s[1:]
	}
	return s
}

// gigLink is href on the page; only an EchoJobs gig link on the page's own host counts.
func gigLink(pageURL domain.URL, href string) (domain.URL, bool) {
	link, err := domain.ParseURL(resolveReference(pageURL, href))
	if err != nil {
		return "", false
	}
	page, err := url.Parse(string(pageURL))
	if err != nil {
		return "", false
	}
	target, err := url.Parse(string(link))
	if err != nil {
		return "", false
	}
	isGig := slices.ContainsFunc(gigPathPrefixes, func(prefix string) bool { return strings.HasPrefix(target.Path, prefix) })
	return link, isGig && target.Host == page.Host
}

// firstDescendant is the first element under n that matches; nil when n is nil or none matches.
func firstDescendant(n *html.Node, matches func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	for d := range n.Descendants() {
		if d.Type == html.ElementNode && matches(d) {
			return d
		}
	}
	return nil
}

// textOf is the text under n with its white space collapsed and cut to maxTextRunes; empty for nil.
func textOf(n *html.Node) string {
	if n == nil {
		return ""
	}
	return cutText(rawText(n))
}

func rawText(n *html.Node) string {
	var text strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			text.WriteString(d.Data)
		}
	}
	return text.String()
}

func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), class)
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
