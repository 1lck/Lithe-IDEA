package core

import (
	"context"
	"encoding/json"
)

// GitStagedRepository is one repository git.stagedChanges looks at.
type GitStagedRepository struct {
	Root string `json:"root"`
	// Paths are the repository-relative paths to look at, both names of a rename. Nil means every
	// staged change and an empty list none.
	Paths []string `json:"paths"`
}

type stagedChangesRequest struct {
	Action            string                `json:"action"`
	Repositories      []GitStagedRepository `json:"repositories"`
	MaximumCharacters int                   `json:"maximumCharacters,omitempty"`
	Token             string                `json:"token,omitempty"`
}

// GitStagedChanges reads what the next commit of repositories contains (git.stagedChanges): Core's
// {repositories, token}, with bounded diffs and files that may hold credentials listed without
// theirs. The host hands it to a plugin as it is. Zero maximumCharacters is Core's default. It runs
// Git and changes nothing.
func (c *Client) GitStagedChanges(ctx context.Context, repositories []GitStagedRepository, maximumCharacters int) (json.RawMessage, error) {
	var snapshot json.RawMessage
	err := c.Execute(ctx, "git.stagedChanges", stagedChangesRequest{Action: "capture", Repositories: repositories, MaximumCharacters: maximumCharacters}, &snapshot)
	return snapshot, err
}

// GitStagedChangesCurrent reports whether token, which GitStagedChanges returned for the same
// repositories, still stands for what is staged.
func (c *Client) GitStagedChangesCurrent(ctx context.Context, repositories []GitStagedRepository, token string) (bool, error) {
	var answer struct {
		IsCurrent bool `json:"isCurrent"`
	}
	err := c.Execute(ctx, "git.stagedChanges", stagedChangesRequest{Action: "check", Repositories: repositories, Token: token}, &answer)
	return answer.IsCurrent, err
}

// PluginCommitResult is what a commit action's function answered (plan API-42).
type PluginCommitResult struct {
	// Message is the new commit message; empty leaves the field as it is.
	Message string `json:"message"`
	// Token names the staged changes Message was written for; empty when it depends on none.
	Token string `json:"token"`
}

// DecodePluginCommitResult has Core check the answer of a commit action's function
// (plugins.commitActions.decode). A refused answer is a *MarketplaceRejection carrying
// plugin.ui.invalidCommitResult.
func (c *Client) DecodePluginCommitResult(ctx context.Context, result json.RawMessage) (PluginCommitResult, error) {
	const command = "plugins.commitActions.decode"
	if len(result) == 0 {
		result = json.RawMessage("null")
	}
	var answer struct {
		Status string                `json:"status"`
		Result *PluginCommitResult   `json:"result"`
		Error  *MarketplaceRejection `json:"error"`
	}
	if err := c.Execute(ctx, command, map[string]json.RawMessage{"result": result}, &answer); err != nil {
		return PluginCommitResult{}, err
	}
	if answer.Status == "rejected" && answer.Error != nil {
		return PluginCommitResult{}, answer.Error
	}
	if answer.Status != "ok" || answer.Result == nil {
		return PluginCommitResult{}, newParseError(command, "commit action result check returned an invalid outcome", "")
	}
	return *answer.Result, nil
}
