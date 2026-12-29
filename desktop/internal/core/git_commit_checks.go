package core

import "context"

// GitCommitMessageRules are the limits git.commitChecks measures a message against; a limit of
// 0 turns its rule off.
type GitCommitMessageRules struct {
	SubjectLimit int  `json:"subjectLimit"`
	BodyLimit    int  `json:"bodyLimit"`
	BlankLine    bool `json:"blankLine"`
}

// GitCommitChecksRequest asks git.commitChecks for the checks of a commit in Root: the message
// rules when Message is set, and the TODO comments the staged changes add when TODO is set,
// held to Paths when there are any.
type GitCommitChecksRequest struct {
	Root    string                 `json:"root"`
	Message *string                `json:"message,omitempty"`
	Rules   *GitCommitMessageRules `json:"rules,omitempty"`
	TODO    bool                   `json:"todo,omitempty"`
	Paths   []string               `json:"paths,omitempty"`
}

// The kinds of finding git.commitChecks returns.
const (
	CommitFindingSubjectTooLong  = "subjectTooLong"
	CommitFindingMissingBlank    = "missingBlankLine"
	CommitFindingBodyLineTooLong = "bodyLineTooLong"
	CommitFindingTODO            = "todo"
)

// GitCommitFinding is one thing a commit check found. Line counts from 1: a line of the message,
// or, for a TODO, a line of the staged file Path; Text is that line.
type GitCommitFinding struct {
	Kind   string `json:"kind"`
	Line   int    `json:"line,omitempty"`
	Length int    `json:"length,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Path   string `json:"path,omitempty"`
	Text   string `json:"text,omitempty"`
}

// GitCommitChecksResult is what git.commitChecks found; Truncated says more TODO comments were
// found than are listed.
type GitCommitChecksResult struct {
	Findings  []GitCommitFinding `json:"findings"`
	Truncated bool               `json:"truncated"`
}

// GitCommitChecks runs the checks of request.
func (c *Client) GitCommitChecks(ctx context.Context, request GitCommitChecksRequest) (GitCommitChecksResult, error) {
	var result GitCommitChecksResult
	err := c.Execute(ctx, "git.commitChecks", request, &result)
	return result, err
}

// GitCommitMessageSources is what a commit message can start from: the configured
// commit.template without its comment lines, empty when there is none, and the messages of the
// user's recent commits, newest first.
type GitCommitMessageSources struct {
	Template string   `json:"template"`
	Recent   []string `json:"recent"`
}

// GitCommitMessageSources reads the commit template and the latest limit messages of the user's
// commits in root; a limit of 0 is Core's default of 20.
func (c *Client) GitCommitMessageSources(ctx context.Context, root string, limit int) (GitCommitMessageSources, error) {
	request := struct {
		Root  string `json:"root"`
		Limit int    `json:"limit,omitempty"`
	}{Root: root, Limit: limit}
	var result GitCommitMessageSources
	err := c.Execute(ctx, "git.commitMessageSources", request, &result)
	return result, err
}
