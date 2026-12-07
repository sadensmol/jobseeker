package domain

import "time"

type PostID int64

type Post struct {
	ID          PostID
	SiteID      SiteID
	SiteTitle   string
	URL         URL
	Title       string
	Text        string
	PublishedAt time.Time // zero when the feed gives no date
	FirstSeenAt time.Time
}

// Candidate is a post the screen kept, with the facts the screen found.
type Candidate struct {
	Post      Post
	Screening Screening
}
