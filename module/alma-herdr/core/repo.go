package core

// Landed says whether the work in a conversation's folder is in the default
// branch of the remote.
type Landed struct {
	State   string `json:"state"`
	Branch  string `json:"branch,omitempty"`
	Base    string `json:"base,omitempty"` // such as "origin/main"
	Ahead   int    `json:"ahead,omitempty"`
	Changes int    `json:"changes,omitempty"`
}

// The states of Landed.
const (
	LandedDirty = "dirty"  // changes are not committed
	LandedAhead = "ahead"  // commits are missing in the default branch
	LandedIn    = "landed" // nothing is left to do
)

// PullRequest is the one a conversation's branch is on.
type PullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title,omitempty"`
	State  string `json:"state"`
	Draft  bool   `json:"draft,omitempty"`
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	Checks string `json:"checks,omitempty"`
}

const (
	PROpen   = "OPEN"
	PRMerged = "MERGED"
	PRClosed = "CLOSED"

	ChecksPassed  = "success"
	ChecksFailed  = "failure"
	ChecksPending = "pending"
)
