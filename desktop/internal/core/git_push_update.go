package core

import (
	"context"
	"errors"
)

// GitPushRejectionReason is why the remote refused the pushed branch, as Core classifies Git's
// porcelain report of the refused ref.
type GitPushRejectionReason string

const (
	// GitPushRejectedFetchFirst means the remote branch has commits the local branch lacks.
	GitPushRejectedFetchFirst GitPushRejectionReason = "fetchFirst"
	// GitPushRejectedNonFastForward means the local branch is behind its remote-tracking branch.
	GitPushRejectedNonFastForward GitPushRejectionReason = "nonFastForward"
	// GitPushRejectedStaleInfo means a leased force push found the remote moved.
	GitPushRejectedStaleInfo GitPushRejectionReason = "staleInfo"
	// GitPushRejectedRemoteRejected means the server refused the ref, such as by a hook.
	GitPushRejectedRemoteRejected GitPushRejectionReason = "remoteRejected"
	// GitPushRejectedOther is any other refusal, including one of a tag pushed along.
	GitPushRejectedOther GitPushRejectionReason = "other"
)

// GitPushRejection is Core's classification of a refused push.
type GitPushRejection struct {
	Reason GitPushRejectionReason `json:"reason"`
	// Updatable says integrating the remote branch and pushing again can succeed.
	Updatable bool `json:"updatable"`
	// Detail is Git's own words for the refusal, such as a hook's message.
	Detail string `json:"detail,omitempty"`
}

// GitPushRejectedError is the error a push the remote refused fails with. It wraps the kernel's
// git_push_rejected *Error, so errors.As still finds that.
type GitPushRejectedError struct {
	Kernel    *Error
	Rejection GitPushRejection
}

// Error implements the error interface with the kernel's error.
func (e *GitPushRejectedError) Error() string { return e.Kernel.Error() }

// Unwrap returns the kernel error.
func (e *GitPushRejectedError) Unwrap() error { return e.Kernel }

// PushRejectionOf is the classification of err when it is a refused push.
func PushRejectionOf(err error) (GitPushRejection, bool) {
	var rejected *GitPushRejectedError
	if errors.As(err, &rejected) {
		return rejected.Rejection, true
	}
	return GitPushRejection{}, false
}

// GitPushUpdateRequest updates a branch whose push was rejected and pushes it again.
type GitPushUpdateRequest struct {
	// Branch is the checked-out local branch to update and push.
	Branch string
	// Strategy is GitPullMerge or GitPullRebase.
	Strategy GitPullStrategy
	// AutoStash has Git stash tracked local changes around the integration.
	AutoStash bool
	Tags      GitPushTags
	Target    PushTargetChoice
	// KeepLocalCommits is set when another repository's unpushed commit records the local
	// commits; Core then refuses a rebase.
	KeepLocalCommits bool
	// CheckSubmodules has Git refuse the push while a recorded submodule commit is on no remote.
	CheckSubmodules bool
	// NoVerify skips Git hooks (--no-verify) when pushing after the update.
	NoVerify bool
}

// GitPushUpdateResult is how an update before a push ended without failing. Neither flag set
// means the branch was pushed.
type GitPushUpdateResult struct {
	// Conflicts says the integration stopped on conflicts and nothing was pushed; Operation is
	// then the merge or rebase Git holds active.
	Conflicts bool
	// Unresolved says no operation is active but paths are still unmerged, so nothing was
	// pushed: Git integrated and then could not restore the autostash cleanly, or conflicts of an
	// earlier attempt are not resolved yet. Operation lists them.
	Unresolved bool
	// StashReference names the stash entry Git kept when this update's autostash conflicted.
	StashReference string
	Operation      GitOperation
}

// gitPushUpdateResponse is Core's pushUpdate result.
type gitPushUpdateResponse struct {
	Outcome   string        `json:"outcome"`
	Operation *GitOperation `json:"operation"`
}

// GitPushUpdate fetches the branch's remote branch, integrates it with request.Strategy and
// pushes the result. Conflicts are not an error: the result reports them, with the operation
// they stopped, and nothing is pushed until the user resolves them. A push refused again fails
// with *GitPushRejectedError.
//
// GitPushUpdate starts git and blocks; call it from a background goroutine and observe its
// progress with WithGitProgress.
func (c *Client) GitPushUpdate(ctx context.Context, root string, request GitPushUpdateRequest) (GitPushUpdateResult, error) {
	response, err := c.gitWriteAnswer(ctx, gitWriteRequest{
		Root: root, Operation: "pushUpdate", Mode: string(request.Strategy), AutoStash: request.AutoStash,
		PushTags: string(request.Tags), PushTarget: string(request.Target),
		KeepLocalCommits: request.KeepLocalCommits, CheckSubmodules: request.CheckSubmodules, NoVerify: request.NoVerify,
		GitReference: &gitReferenceRequest{FullName: "refs/heads/" + request.Branch, ShortName: request.Branch, Kind: "local"},
	})
	if err != nil {
		return GitPushUpdateResult{}, err
	}
	update := response.PushUpdate
	if update == nil || update.Operation == nil {
		return GitPushUpdateResult{}, nil
	}
	operation := *update.Operation
	operation.ConflictedPaths = nonNil(operation.ConflictedPaths)
	switch update.Outcome {
	case "conflicts":
		return GitPushUpdateResult{Conflicts: true, Operation: operation}, nil
	case "unresolvedConflicts":
		result := GitPushUpdateResult{Unresolved: true, Operation: operation}
		if response.StashRestore != nil {
			result.StashReference = response.StashRestore.StashReference
		}
		return result, nil
	}
	return GitPushUpdateResult{}, nil
}

// GitPushUpdatePlan is what Core decides after a push was rejected as updatable.
type GitPushUpdatePlan struct {
	// Blocked says the branch cannot be updated in place because it is not checked out.
	Blocked bool
	// Ask says the user must confirm first, choosing among Strategies with DefaultStrategy
	// preselected; AutoStash then says the local changes will be stashed around the update.
	// Without Ask the update runs at once with DefaultStrategy.
	Ask             bool
	Strategies      []GitPullStrategy
	DefaultStrategy GitPullStrategy
	AutoStash       bool
}

// planPreflight is preflight as git.updatePlan reads it: Core's null for an unset upstream and
// strategy, which the Go struct keeps as empty strings.
type planPreflight struct {
	UpdateTarget       GitUpdateTarget  `json:"updateTarget,omitzero"`
	Upstream           *string          `json:"upstream"`
	Ahead              int              `json:"ahead"`
	Behind             int              `json:"behind"`
	Diverged           bool             `json:"diverged"`
	HasLocalChanges    bool             `json:"hasLocalChanges"`
	ConfiguredStrategy *GitPullStrategy `json:"configuredStrategy"`
}

func planPreflightOf(p GitPullPreflight) planPreflight {
	wire := planPreflight{
		UpdateTarget: p.UpdateTarget, Ahead: p.Ahead, Behind: p.Behind,
		Diverged: p.Diverged, HasLocalChanges: p.HasLocalChanges,
	}
	if p.Upstream != "" {
		wire.Upstream = &p.Upstream
	}
	if p.ConfiguredStrategy != "" {
		wire.ConfiguredStrategy = &p.ConfiguredStrategy
	}
	return wire
}

// GitPushUpdatePlanOf asks Core how to update a branch whose push was rejected as updatable.
// preflight is git.pullPreflight of the checkout, checkedOut says the rejected branch is the
// checked-out one, keepLocalCommits that another repository records its local commits, and
// autoUpdate is the user's preference to update without being asked.
func (c *Client) GitPushUpdatePlanOf(ctx context.Context, preflight GitPullPreflight, checkedOut, keepLocalCommits, autoUpdate bool) (GitPushUpdatePlan, error) {
	var out struct {
		Step            string            `json:"step"`
		Strategies      []GitPullStrategy `json:"strategies"`
		DefaultStrategy GitPullStrategy   `json:"defaultStrategy"`
		Strategy        GitPullStrategy   `json:"strategy"`
		AutoStash       bool              `json:"autoStash"`
	}
	err := c.Execute(ctx, "git.updatePlan", struct {
		Stage            string        `json:"stage"`
		Preflight        planPreflight `json:"preflight"`
		BranchCheckedOut bool          `json:"branchCheckedOut"`
		KeepLocalCommits bool          `json:"keepLocalCommits"`
		AutoUpdate       bool          `json:"autoUpdate"`
	}{"pushRejected", planPreflightOf(preflight), checkedOut, keepLocalCommits, autoUpdate}, &out)
	if err != nil {
		return GitPushUpdatePlan{}, err
	}
	switch out.Step {
	case "confirmPushUpdate":
		return GitPushUpdatePlan{Ask: true, Strategies: out.Strategies, DefaultStrategy: out.DefaultStrategy, AutoStash: out.AutoStash}, nil
	case "pushUpdate":
		return GitPushUpdatePlan{DefaultStrategy: out.Strategy}, nil
	}
	return GitPushUpdatePlan{Blocked: true}, nil
}
