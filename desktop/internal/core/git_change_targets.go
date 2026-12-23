package core

import (
	"context"
	"fmt"
)

// GitChangeTarget is one selected Git change identity passed to
// git.normalizeChangeTargets. Root is the host-normalized repository root owning
// Path; UntrackedDirectory is true only for a Core summary of a wholly untracked
// directory whose Path ends with "/".
type GitChangeTarget struct {
	Root               string `json:"root"`
	Path               string `json:"path"`
	UntrackedDirectory bool   `json:"untrackedDirectory,omitempty"`
}

// IsUntrackedDirectorySummary reports whether change is a Core summary of a wholly
// untracked directory. Core sets UntrackedFileCount > 0 on directory summaries and
// leaves it 0 on files and untracked nested repositories ("nested/").
func (change GitChange) IsUntrackedDirectorySummary() bool {
	return change.Untracked && change.UntrackedFileCount > 0
}

// GitNormalizeChangeTargets asks Core (git.normalizeChangeTargets) which entries of
// targets remain operation targets after dropping entries strictly below a selected
// untracked directory summary of the same repository. Returned indices are strictly
// ascending positions into targets. The command computes strictly from its payload.
func (c *Client) GitNormalizeChangeTargets(ctx context.Context, targets []GitChangeTarget) ([]int, error) {
	const command = "git.normalizeChangeTargets"
	payload := struct {
		Targets []GitChangeTarget `json:"targets"`
	}{Targets: nonNil(targets)}
	var response struct {
		Indices []int `json:"indices"`
	}
	if err := c.Execute(ctx, command, payload, &response); err != nil {
		return nil, err
	}
	prev := -1
	for _, at := range response.Indices {
		if at < 0 || at >= len(targets) || at <= prev {
			return nil, newParseError(command, fmt.Sprintf("%s returned invalid index %d of %d targets", command, at, len(targets)), "")
		}
		prev = at
	}
	return nonNil(response.Indices), nil
}
