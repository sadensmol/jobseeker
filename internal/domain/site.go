package domain

import (
	"fmt"
	"strconv"
)

type SiteID int64

type SiteStatus string

const (
	SiteActive SiteStatus = "active"
	SitePaused SiteStatus = "paused"
)

type Site struct {
	ID      SiteID
	URL     URL // what the owner added: the feed itself or a page that links it
	FeedURL URL
	Title   string
	Status  SiteStatus
}

// SiteRef names a site by id or by url; exactly one is set.
type SiteRef struct {
	ID  SiteID
	URL URL
}

func (r SiteRef) String() string {
	if r.ID != 0 {
		return fmt.Sprintf("%d", r.ID)
	}
	return string(r.URL)
}

// ParseSiteRef reads a site id (a whole number above 0) or a site url.
func ParseSiteRef(s string) (SiteRef, error) {
	if id, err := strconv.ParseInt(s, 10, 64); err == nil {
		if id <= 0 {
			return SiteRef{}, fmt.Errorf("site id %d: %w", id, ErrNotFound)
		}
		return SiteRef{ID: SiteID(id)}, nil
	}
	u, err := ParseURL(s)
	if err != nil {
		return SiteRef{}, fmt.Errorf("cannot read site %q: %w", s, ErrNotFound)
	}
	return SiteRef{URL: u}, nil
}
