package feed

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mmcdole/gofeed"
	"github.com/rs/zerolog/log"
	"golang.org/x/net/html"

	"github.com/sadensmol/jobseeker/internal/domain"
)

const (
	userAgent    = "jobseeker"
	maxRedirects = 5
	maxBodyBytes = 32 << 20
	maxTextRunes = 2000
)

var (
	globalUnicastV6 = netip.MustParsePrefix("2000::/3")
	// nonGlobalPrefixes are the special-purpose ranges of the IANA registries that are not globally reachable.
	nonGlobalPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("64:ff9b:1::/48"),
		netip.MustParsePrefix("100::/64"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
	feedMediaTypes = []string{"application/rss+xml", "application/atom+xml"}
	inlineTags     = []string{"a", "b", "i", "em", "strong", "span", "code", "u", "small", "sub", "sup"}
)

type Client struct {
	http   *http.Client
	parser *gofeed.Parser
}

type Info struct {
	FeedURL domain.URL
	Title   string
	Items   int
}

type Item struct {
	URL         domain.URL
	Title       string
	Text        string
	PublishedAt time.Time
}

// NewClient reads only public addresses; allowLoopback lets tests serve feeds on 127.0.0.1.
func NewClient(timeout time.Duration, allowLoopback bool) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{
		Timeout: timeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			return checkDialAddress(address, allowLoopback)
		},
	}).DialContext
	return &Client{
		http: &http.Client{
			Timeout:   timeout,
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return fmt.Errorf("cannot follow more than %d redirects", maxRedirects)
				}
				if domain.URL(req.URL.String()).IsUpwork() {
					return fmt.Errorf("cannot follow a redirect to %s: %w", req.URL.Host, domain.ErrUpwork)
				}
				return checkScheme(req.URL)
			},
		},
		parser: gofeed.NewParser(),
	}
}

func checkScheme(target *url.URL) error {
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("cannot use scheme %q: only http and https are allowed", target.Scheme)
	}
	return nil
}

// checkDialAddress lets through only globally routable unicast addresses, and loopback when allowed.
func checkDialAddress(address string, allowLoopback bool) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("cannot parse dial address %q: %w", address, err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("cannot parse dial ip %q: %w", host, err)
	}
	ip = ip.Unmap()
	if ip.IsLoopback() && allowLoopback {
		return nil
	}
	if !isPublic(ip) {
		return fmt.Errorf("cannot connect to %s: %w", ip, domain.ErrNotPublic)
	}
	return nil
}

func isPublic(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is6() && !globalUnicastV6.Contains(ip) {
		return false
	}
	return !slices.ContainsFunc(nonGlobalPrefixes, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// Resolve finds the feed at pageURL: the url itself, or the first feed the page links.
func (c *Client) Resolve(ctx context.Context, pageURL domain.URL) (Info, error) {
	body, err := c.get(ctx, pageURL)
	if err != nil {
		return Info{}, err
	}
	if parsed, err := c.parser.Parse(bytes.NewReader(body)); err == nil {
		return Info{FeedURL: pageURL, Title: strings.TrimSpace(parsed.Title), Items: len(parsed.Items)}, nil
	}
	linksUpwork := false
	for _, candidate := range alternateLinks(pageURL, body) {
		parsed, err := c.fetchFeed(ctx, candidate)
		if errors.Is(err, domain.ErrUpwork) {
			linksUpwork = true
			continue
		}
		if err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("feed candidate %s is not usable", candidate)
			continue
		}
		return Info{FeedURL: candidate, Title: strings.TrimSpace(parsed.Title), Items: len(parsed.Items)}, nil
	}
	page, err := readGigsPage(pageURL, body)
	if err != nil {
		log.Ctx(ctx).Debug().Err(err).Msgf("page %s has no usable gig list", pageURL)
	} else if len(page.items) > 0 {
		return Info{FeedURL: pageURL, Title: page.title, Items: len(page.items)}, nil
	}
	if linksUpwork {
		return Info{}, fmt.Errorf("%s links only an Upwork feed: %w", pageURL, domain.ErrUpwork)
	}
	return Info{}, fmt.Errorf("cannot find a feed for %s: %w", pageURL, domain.ErrNotFound)
}

// Fetch reads the items of the feed at feedURL, or the gigs of an EchoJobs gigs page.
func (c *Client) Fetch(ctx context.Context, feedURL domain.URL) ([]Item, error) {
	body, err := c.get(ctx, feedURL)
	if err != nil {
		return nil, err
	}
	parsed, parseErr := c.parser.Parse(bytes.NewReader(body))
	if parseErr != nil {
		page, err := readGigsPage(feedURL, body)
		if err != nil {
			return nil, fmt.Errorf("cannot read gigs of %s: %w", feedURL, err)
		}
		if len(page.items) == 0 {
			return nil, fmt.Errorf("cannot parse feed %s: %w", feedURL, parseErr)
		}
		return page.items, nil
	}
	items := make([]Item, 0, len(parsed.Items))
	for _, entry := range parsed.Items {
		itemURL, err := domain.ParseURL(resolveReference(feedURL, entry.Link))
		if err != nil {
			log.Ctx(ctx).Debug().Err(err).Msgf("skipping item %q of feed %s", entry.Title, feedURL)
			continue
		}
		description := entry.Description
		if description == "" {
			description = entry.Content
		}
		item := Item{URL: itemURL, Title: strings.TrimSpace(entry.Title), Text: plainText(description)}
		switch {
		case entry.PublishedParsed != nil:
			item.PublishedAt = entry.PublishedParsed.UTC()
		case entry.UpdatedParsed != nil:
			item.PublishedAt = entry.UpdatedParsed.UTC()
		}
		items = append(items, item)
	}
	return items, nil
}

func (c *Client) fetchFeed(ctx context.Context, feedURL domain.URL) (*gofeed.Feed, error) {
	body, err := c.get(ctx, feedURL)
	if err != nil {
		return nil, err
	}
	parsed, err := c.parser.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("cannot parse feed %s: %w", feedURL, err)
	}
	return parsed, nil
}

// get reads the whole body of target; a body over maxBodyBytes is an error, since a cut feed does not parse.
// It never sends a request to Upwork.
func (c *Client) get(ctx context.Context, target domain.URL) ([]byte, error) {
	if target.IsUpwork() {
		return nil, fmt.Errorf("cannot get %s: %w", target, domain.ErrUpwork)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, string(target), nil)
	if err != nil {
		return nil, fmt.Errorf("cannot build request for %s: %w", target, err)
	}
	if err := checkScheme(req.URL); err != nil {
		return nil, fmt.Errorf("cannot get %s: %w", target, err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot get %s: %w", target, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests && strings.EqualFold(resp.Header.Get("X-Vercel-Mitigated"), "challenge") {
		return nil, fmt.Errorf("cannot get %s: %w", target, domain.ErrBlocked)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cannot get %s: status %d", target, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", target, err)
	}
	if len(body) > maxBodyBytes {
		return nil, fmt.Errorf("cannot read %s: body is larger than %d MiB", target, maxBodyBytes>>20)
	}
	return body, nil
}

func plainText(markup string) string {
	var text strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(markup))
	for {
		tokenType := tokens.Next()
		if tokenType == html.ErrorToken {
			break
		}
		switch tokenType {
		case html.TextToken:
			text.Write(tokens.Text())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := tokens.TagName()
			if !slices.Contains(inlineTags, string(name)) {
				text.WriteByte(' ')
			}
		}
	}
	return cutText(text.String())
}

func cutText(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > maxTextRunes {
		runes = runes[:maxTextRunes]
	}
	return string(runes)
}

func alternateLinks(pageURL domain.URL, body []byte) []domain.URL {
	var links []domain.URL
	tokens := html.NewTokenizer(bytes.NewReader(body))
	for {
		tokenType := tokens.Next()
		if tokenType == html.ErrorToken {
			return links
		}
		if tokenType != html.StartTagToken && tokenType != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := tokens.TagName()
		if string(name) != "link" || !hasAttr {
			continue
		}
		attrs := map[string]string{}
		for hasAttr {
			var key, value []byte
			key, value, hasAttr = tokens.TagAttr()
			attrs[string(key)] = string(value)
		}
		if !strings.EqualFold(attrs["rel"], "alternate") || !slices.Contains(feedMediaTypes, strings.ToLower(strings.TrimSpace(attrs["type"]))) {
			continue
		}
		link, err := domain.ParseURL(resolveReference(pageURL, attrs["href"]))
		if err != nil {
			continue
		}
		links = append(links, link)
	}
}

func resolveReference(base domain.URL, ref string) string {
	baseURL, err := url.Parse(string(base))
	if err != nil {
		return ref
	}
	refURL, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ref
	}
	return baseURL.ResolveReference(refURL).String()
}
