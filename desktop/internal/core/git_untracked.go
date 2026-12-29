package core

import (
	"context"
	"fmt"
	"slices"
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

// GitRollbackStep is one Git write of a rollback: operation is the git.write operation,
// Paths are the literal paths it acts on, and RenameSources names the staged rename source
// paths (a nonempty subset of Paths) that Core rechecks for untracked or ignored disk
// replacements under the repository write lease.
type GitRollbackStep struct {
	Operation     string   `json:"operation"`
	Paths         []string `json:"paths"`
	RenameSources []string `json:"renameSources,omitempty"`
}

func normalizeGitRollbackSteps(command string, raw []GitRollbackStep) ([]GitRollbackStep, error) {
	steps := nonNil(raw)
	for i := range steps {
		if steps[i].Operation == "" {
			return nil, newParseError(command, fmt.Sprintf("%s returned step %d with empty operation", command, i), "")
		}
		if len(steps[i].Paths) == 0 {
			return nil, newParseError(command, fmt.Sprintf("%s returned step %d with empty paths", command, i), "")
		}
		steps[i].Paths = nonNil(steps[i].Paths)
		if len(steps[i].RenameSources) == 0 {
			steps[i].RenameSources = nil
		} else {
			steps[i].RenameSources = slices.Clone(steps[i].RenameSources)
		}
	}
	return steps, nil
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

func buildRollbackPayload(root string, changes []GitChange, deleteAdded bool) rollbackPayload {
	payload := rollbackPayload{Root: root, DeleteAddedFiles: deleteAdded}
	for _, change := range changes {
		payload.Changes = append(payload.Changes, rollbackChange{Path: change.Path, OriginalPath: change.OriginalPath, Status: change.Status})
	}
	payload.Changes = nonNil(payload.Changes)
	return payload
}

// GitRollbackPlan asks Core for the deterministic rollback steps of changes without reading or
// changing a repository (git.rollbackPlan). It rejects unsafe, overlapping, or ambiguous
// identities before confirmation, and returns an empty slice when deleteAdded is false and
// only untracked paths are selected.
func (c *Client) GitRollbackPlan(ctx context.Context, changes []GitChange, deleteAdded bool) ([]GitRollbackStep, error) {
	const command = "git.rollbackPlan"
	payload := buildRollbackPayload("", changes, deleteAdded)
	var response struct {
		Steps []GitRollbackStep `json:"steps"`
	}
	if err := c.Execute(ctx, command, payload, &response); err != nil {
		return nil, err
	}
	return normalizeGitRollbackSteps(command, response.Steps)
}

// GitRollbackPrepare asks Core for the ordered Git writes that restore changes to HEAD. It
// rechecks each selected identity against the repository and fails with
// GIT_ROLLBACK_STALE_SELECTION when one changed. deleteAdded also deletes added files from disk.
// Run the steps in order with GitRunRollbackStep, stop at the first failure, and read the status
// again whatever the outcome.
//
// GitRollbackPrepare starts git and blocks; call it from a background goroutine.
func (c *Client) GitRollbackPrepare(ctx context.Context, root string, changes []GitChange, deleteAdded bool) ([]GitRollbackStep, error) {
	const command = "git.rollbackPrepare"
	payload := buildRollbackPayload(root, changes, deleteAdded)
	var response struct {
		Steps []GitRollbackStep `json:"steps"`
	}
	if err := c.Execute(ctx, command, payload, &response); err != nil {
		return nil, err
	}
	return normalizeGitRollbackSteps(command, response.Steps)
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
	request := gitWriteRequest{Root: root, Operation: step.Operation, Paths: nonNil(step.Paths)}
	// Only send renameSources when nonempty: Core rejects Some([]) as invalid_request.
	if len(step.RenameSources) > 0 {
		request.RenameSources = slices.Clone(step.RenameSources)
	}
	return c.gitWrite(ctx, request)
}
