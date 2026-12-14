package core

import "context"

// GitReflogEntry is one move of a reference, as its reflog records it.
type GitReflogEntry struct {
	// Selector names the entry to Git, such as HEAD@{3}.
	Selector string `json:"selector"`
	OID      string `json:"oid"`
	ShortOID string `json:"shortOid"`
	// Action is what moved the reference, as Git wrote it: commit, commit (amend), checkout,
	// reset, rebase (pick), merge feature…; Description is the rest of Git's message.
	Action      string `json:"action"`
	Description string `json:"description"`
	// Subject is the subject of the commit the entry points at.
	Subject string `json:"subject"`
	// Time is when the reference moved, in Unix seconds.
	Time int64 `json:"time"`
	// Referenced is false for a commit no branch, tag or remote-tracking branch reaches: one
	// only the reflog keeps, which a new branch can recover.
	Referenced bool `json:"referenced"`
}

// GitReflog is the reflog of one reference, newest first.
type GitReflog struct {
	Reference string           `json:"reference"`
	Entries   []GitReflogEntry `json:"entries"`
	// Truncated is set when the reflog has more entries than were asked for.
	Truncated bool `json:"truncated"`
}

type gitReflogRequest struct {
	Root  string `json:"root"`
	Limit int    `json:"limit,omitempty"`
}

// GitReflog reads the newest limit entries of the HEAD reflog of the repository at root.
//
// GitReflog starts git and blocks; call it from a background goroutine.
func (c *Client) GitReflog(ctx context.Context, root string, limit int) (GitReflog, error) {
	var reflog GitReflog
	err := c.Execute(ctx, "git.reflog", gitReflogRequest{Root: root, Limit: limit}, &reflog)
	return reflog, err
}
