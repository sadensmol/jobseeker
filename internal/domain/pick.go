package domain

type PickID int64

// Pick is a job the agent chose, with one line on why it fits the owner.
type Pick struct {
	URL URL
	Fit string
}

// PostedPick is a pick posted to Slack, found again by its message.
type PostedPick struct {
	ID     PickID
	PostID PostID
}
