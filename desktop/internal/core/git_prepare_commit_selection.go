package core

import (
	"context"
	"errors"
)

// GitCommitSelectionStaleMessage is the stable invalid_request message Core
// returns when git.prepareCommitSelection refuses a stale or invalid selection.
const GitCommitSelectionStaleMessage = "GIT_COMMIT_SELECTION_STALE"

// GitCommitSelectionItem identifies one selected change by its repository-
// relative path, optional rename/copy source path, and two-character porcelain
// status code.
type GitCommitSelectionItem struct {
	Path         string `json:"path"`
	OriginalPath string `json:"originalPath,omitempty"`
	Status       string `json:"status"`
}

// GitCommitSelectionRepository describes one repository whose index Core should
// prepare. Pass every workspace repository whose index should be cleared when
// preparing changes in another repository, with an empty Selected slice.
type GitCommitSelectionRepository struct {
	Root     string                   `json:"root"`
	Selected []GitCommitSelectionItem `json:"selected"`
}

// IsGitCommitSelectionStale reports whether err is Core's stale or invalid
// commit-selection rejection (GIT_COMMIT_SELECTION_STALE).
func IsGitCommitSelectionStale(err error) bool {
	var coreErr *Error
	return errors.As(err, &coreErr) && coreErr.Code == CodeInvalidRequest && coreErr.Message == GitCommitSelectionStaleMessage
}

// GitPrepareCommitSelection asks Rust Core (git.prepareCommitSelection) to
// recheck every repository, preserve partial staged content of selected paths,
// unstage unrelated staged entries across all supplied repositories, stage
// unselected selected items, and verify the resulting indexes under each
// repository's write lease.
//
// This command runs real Git operations on each repository root and must not
// be registered in payloadOnlyCommands so remote workspace routing stays intact.
func (c *Client) GitPrepareCommitSelection(ctx context.Context, repositories []GitCommitSelectionRepository) error {
	const command = "git.prepareCommitSelection"
	repos := make([]GitCommitSelectionRepository, len(repositories))
	for i, repo := range repositories {
		selected := make([]GitCommitSelectionItem, len(repo.Selected))
		copy(selected, repo.Selected)
		repos[i] = GitCommitSelectionRepository{
			Root:     repo.Root,
			Selected: nonNil(selected),
		}
	}
	payload := struct {
		Repositories []GitCommitSelectionRepository `json:"repositories"`
	}{
		Repositories: repos,
	}
	var response struct {
		Prepared bool `json:"prepared"`
	}
	if err := c.Execute(ctx, command, payload, &response); err != nil {
		return err
	}
	if !response.Prepared {
		return newParseError(command, "git.prepareCommitSelection returned prepared=false", "")
	}
	return nil
}
