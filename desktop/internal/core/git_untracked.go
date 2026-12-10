package core

import (
	"context"
	"fmt"
)

type untrackedDirectoryPayload struct {
	Root           string   `json:"root"`
	Directory      string   `json:"directory"`
	RepositoryRoot []string `json:"repositoryRoots,omitempty"`
}

// GitUntrackedDirectory lists one level of a summarized untracked directory: its untracked
// files, and each subdirectory as one more summary whose Path ends with "/". directory is the
// summary's own path, which ends with "/".
//
// GitUntrackedDirectory starts git and blocks; call it from a background goroutine.
func (c *Client) GitUntrackedDirectory(ctx context.Context, root, directory string) ([]GitChange, error) {
	var response struct {
		Changes []GitChange `json:"changes"`
	}
	if err := c.Execute(ctx, "git.untrackedDirectory", untrackedDirectoryPayload{Root: root, Directory: directory}, &response); err != nil {
		return nil, err
	}
	return nonNil(response.Changes), nil
}

// GitRollbackStep is one Git write of a rollback: operation is the git.write operation and
// Paths are the literal paths it acts on.
type GitRollbackStep struct {
	Operation string   `json:"operation"`
	Paths     []string `json:"paths"`
}

type rollbackChange struct {
	Path         string `json:"path"`
	OriginalPath string `json:"originalPath,omitempty"`
	Status       string `json:"status"`
}

type rollbackPayload struct {
	Root             string           `json:"root,omitempty"`
	Changes          []rollbackChange `json:"changes"`
	DeleteAddedFiles bool             `json:"deleteAddedFiles,omitempty"`
}

// GitRollbackPrepare asks Core for the ordered Git writes that restore changes to HEAD. It
// rechecks each selected identity against the repository and fails with
// GIT_ROLLBACK_STALE_SELECTION when one changed. deleteAdded also deletes added files from disk.
// Run the steps in order with GitRunRollbackStep, stop at the first failure, and read the status
// again whatever the outcome.
//
// GitRollbackPrepare starts git and blocks; call it from a background goroutine.
func (c *Client) GitRollbackPrepare(ctx context.Context, root string, changes []GitChange, deleteAdded bool) ([]GitRollbackStep, error) {
	payload := rollbackPayload{Root: root, DeleteAddedFiles: deleteAdded}
	for _, change := range changes {
		payload.Changes = append(payload.Changes, rollbackChange{Path: change.Path, OriginalPath: change.OriginalPath, Status: change.Status})
	}
	payload.Changes = nonNil(payload.Changes)
	var response struct {
		Steps []GitRollbackStep `json:"steps"`
	}
	if err := c.Execute(ctx, "git.rollbackPrepare", payload, &response); err != nil {
		return nil, err
	}
	return nonNil(response.Steps), nil
}

type rollbackTarget struct {
	Path   string `json:"path"`
	Staged bool   `json:"staged,omitempty"`
}

// GitRollbackTargets asks Core which of changes, the active change list's changes in the order
// they show, a toolbar rollback asks about given the list's row selection
// (git.rollbackTargets): the staged changes, else the changes the selection covers, else all of
// them. The result keeps the order of changes and is empty only when changes is. The call only
// computes over its arguments.
func (c *Client) GitRollbackTargets(ctx context.Context, changes []GitChange, selection RowSelection) ([]GitChange, error) {
	payload := struct {
		Changes   []rollbackTarget `json:"changes"`
		Selection RowSelection     `json:"selection"`
	}{Changes: make([]rollbackTarget, len(changes)), Selection: selection}
	for i, change := range changes {
		payload.Changes[i] = rollbackTarget{Path: change.Path, Staged: change.Staged}
	}
	var response struct {
		Indices []int `json:"indices"`
	}
	if err := c.Execute(ctx, "git.rollbackTargets", payload, &response); err != nil {
		return nil, err
	}
	targets := make([]GitChange, 0, len(response.Indices))
	for _, at := range response.Indices {
		if at < 0 || at >= len(changes) {
			return nil, fmt.Errorf("core: git.rollbackTargets returned index %d of %d changes", at, len(changes))
		}
		targets = append(targets, changes[at])
	}
	return targets, nil
}

// GitRunRollbackStep executes one step Core planned.
func (c *Client) GitRunRollbackStep(ctx context.Context, root string, step GitRollbackStep) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: step.Operation, Paths: nonNil(step.Paths)})
}
