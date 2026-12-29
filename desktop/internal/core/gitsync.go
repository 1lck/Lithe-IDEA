package core

import (
	"context"
	"errors"
)

// GitFetchSubmodules is the per-fetch policy for submodules; GitFetchInherit keeps the
// user's Git configuration.
type GitFetchSubmodules string

const (
	GitFetchSubmodulesInherit  GitFetchSubmodules = "inherit"
	GitFetchSubmodulesNo       GitFetchSubmodules = "no"
	GitFetchSubmodulesOnDemand GitFetchSubmodules = "onDemand"
	GitFetchSubmodulesYes      GitFetchSubmodules = "yes"
)

// GitFetchTags is the per-fetch tag policy.
type GitFetchTags string

const (
	GitFetchTagsInherit GitFetchTags = "inherit"
	GitFetchTagsAll     GitFetchTags = "all"
	GitFetchTagsNone    GitFetchTags = "none"
	// GitFetchTagsPrune also removes local tags the remote no longer has.
	GitFetchTagsPrune GitFetchTags = "prune"
)

// GitFetchOptions are the choices of one fetch. They never change Git configuration.
type GitFetchOptions struct {
	// Remote is one configured remote name; nil fetches every remote.
	Remote     *string            `json:"remote"`
	Prune      bool               `json:"prune"`
	Submodules GitFetchSubmodules `json:"submodules"`
	Tags       GitFetchTags       `json:"tags"`
}

// DefaultGitFetchOptions fetch all remotes and prune, as Core's own default does.
func DefaultGitFetchOptions() GitFetchOptions {
	return GitFetchOptions{Prune: true, Submodules: GitFetchSubmodulesInherit, Tags: GitFetchTagsInherit}
}

// GitPullStrategy is how a pull combines a diverged history.
type GitPullStrategy string

const (
	GitPullFastForward GitPullStrategy = "ffOnly"
	GitPullMerge       GitPullStrategy = "merge"
	GitPullRebase      GitPullStrategy = "rebase"
)

// GitUpdateTarget identifies the fetch source, full refs and commits in one Core preflight.
// Round-trip the value unchanged when confirming and applying an Update.
type GitUpdateTarget struct {
	Branch            string `json:"branch"`
	Head              string `json:"head"`
	Upstream          string `json:"upstream"`
	UpstreamHead      string `json:"upstreamHead"`
	UpstreamRemote    string `json:"upstreamRemote"`
	UpstreamSourceRef string `json:"upstreamSourceRef"`
}

// GitPullPreflight is what a pull of the current branch would meet.
type GitPullPreflight struct {
	// UpdateTarget is zero when the checkout has no fetched upstream or Core predates reviewed updates.
	UpdateTarget GitUpdateTarget `json:"updateTarget,omitzero"`
	// Upstream is the tracked branch, empty when the branch tracks none.
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Diverged bool   `json:"diverged"`
	// HasLocalChanges says the working tree is not clean.
	HasLocalChanges bool `json:"hasLocalChanges"`
	// ConfiguredStrategy is the strategy pull.rebase or pull.ff selects, empty when none.
	ConfiguredStrategy GitPullStrategy `json:"configuredStrategy"`
}

// IsUpToDate says the branch has nothing to take from its upstream.
func (p GitPullPreflight) IsUpToDate() bool { return p.Upstream != "" && p.Behind == 0 }

// GitFetch fetches the remotes of the repository at root with options, nil meaning Core's
// defaults (all remotes). Authentication is Git's own: a refused sign-in fails with
// CodeProcessFailed.
//
// GitFetch starts git and may take long; call it from a background goroutine and cancel
// ctx to stop it.
func (c *Client) GitFetch(ctx context.Context, root string, options *GitFetchOptions) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "fetch", FetchOptions: options})
}

// GitPullPreflight reports how far the current branch is from its upstream, from the
// remote-tracking state as it is now: fetch first to see the remote as it is.
func (c *Client) GitPullPreflight(ctx context.Context, root string) (GitPullPreflight, error) {
	var out GitPullPreflight
	err := c.Execute(ctx, "git.pullPreflight", gitRootRequest{Root: root}, &out)
	return out, err
}

// GitPull brings the current branch up to its upstream with strategy; GitPullFastForward
// refuses a diverged history instead of inventing a merge.
//
// GitPull starts git and may take long; call it from a background goroutine.
func (c *Client) GitPull(ctx context.Context, root string, strategy GitPullStrategy) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "pull", Mode: string(strategy)})
}

// GitPullReviewed integrates only the preflight's fetched commit. Core checks
// both refs and tips under the writer lease, without fetching again.
func (c *Client) GitPullReviewed(ctx context.Context, root string, strategy GitPullStrategy, target GitUpdateTarget) error {
	return c.gitWrite(ctx, gitWriteRequest{
		Root: root, Operation: "pullReviewed", Mode: string(strategy), ExpectedUpdate: &target,
	})
}

// GitPullBranch integrates the fetched upstream of expectedBranch (a complete local
// reference such as "refs/heads/main") into the checked-out branch at root using strategy,
// refusing under Core's writer lease if HEAD moved off expectedBranch.
//
// GitPullBranch starts git and may take long; call it from a background goroutine.
func (c *Client) GitPullBranch(ctx context.Context, root string, strategy GitPullStrategy, expectedBranch string) error {
	return c.gitWrite(ctx, gitWriteRequest{
		Root:           root,
		Operation:      "pull",
		Mode:           string(strategy),
		ExpectedBranch: expectedBranch,
	})
}

// GitUpdateBranch fast-forwards the local branch, which must not be the current one, from
// its upstream without touching HEAD.
func (c *Client) GitUpdateBranch(ctx context.Context, root string, branch GitReference) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "updateBranch", GitReference: branch.request()})
}

// IsAuthenticationFailure reports whether err is Git refusing to sign in to a remote, which
// Core reports with the git_authentication_failed code.
func IsAuthenticationFailure(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == CodeGitAuthenticationFailed
}

// GitFetchSettings is what a fetch of the repository would do without being told otherwise:
// the options Core resolves from the repository's own Git configuration (lithe.fetch.*) and
// the application defaults, and where each choice comes from.
type GitFetchSettings struct {
	// Options are the effective choices; they are Core's defaults when Invalid.
	Options GitFetchOptions
	// Sources says per choice ("prune", "submodules", "tags") where it is configured:
	// "local" for the repository's own configuration, "application" for Core's default.
	Sources map[string]string
	// TagBehavior is how Git will actually treat tags for this repository: reachable, all,
	// none, prune, custom, remoteDependent or unavailable. Empty when Core cannot resolve it.
	TagBehavior string
	// Invalid says the repository's fetch preferences cannot be resolved; Problem is Core's
	// own message about it, which may be empty.
	Invalid bool
	Problem string
}

// GitExecutionEntry is one allowlisted occurrence in Git's own precedence order.
// Effective is computed by Core; the bridge does not resolve configuration precedence.
type GitExecutionEntry struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Scope     string `json:"scope"`
	Origin    string `json:"origin"`
	Effective bool   `json:"effective"`
}

// GitExecutionField carries Core's editable choices and every raw occurrence in the selected
// file. The raw values are the optimistic baseline, even when Git normalizes effective values.
type GitExecutionField struct {
	Key              string   `json:"key"`
	Choices          []string `json:"choices"`
	ConfiguredValues []string `json:"configuredValues"`
}

// GitExecutionSource identifies the source Core reports for a resolved fetch choice.
type GitExecutionSource struct {
	Scope  string  `json:"scope"`
	Origin *string `json:"origin"`
}

// GitResolvedTagBehavior is Core's effective tag behavior, including remote-dependent results.
type GitResolvedTagBehavior struct {
	Value      string              `json:"value"`
	Source     *GitExecutionSource `json:"source"`
	Basis      string              `json:"basis"`
	ReasonCode *string             `json:"reasonCode"`
}

// GitExecutionState is the read-only policy snapshot returned after inspection or an edit.
type GitExecutionState struct {
	Executable            *string                       `json:"executable"`
	Version               string                        `json:"version"`
	Scope                 GitIdentityScope              `json:"scope"`
	Entries               []GitExecutionEntry           `json:"entries"`
	Fields                []GitExecutionField           `json:"fields"`
	TemporaryConfig       [][2]string                   `json:"temporaryConfig"`
	FetchOptions          *GitFetchOptions              `json:"fetchOptions"`
	FetchError            *Error                        `json:"fetchError"`
	FetchSources          map[string]GitExecutionSource `json:"fetchSources"`
	ResolvedFetchBehavior *struct {
		Tags GitResolvedTagBehavior `json:"tags"`
	} `json:"resolvedFetchBehavior"`
	CredentialHelperEnabled   bool `json:"credentialHelperEnabled"`
	InteractiveAuthentication bool `json:"interactiveAuthentication"`
}

// GitExecutionConfigureRequest edits one allowlisted key. A nil Value removes overrides from
// the selected file; ExpectedValues includes every raw occurrence last inspected there.
type GitExecutionConfigureRequest struct {
	Root           string           `json:"root"`
	Scope          GitIdentityScope `json:"scope"`
	Key            string           `json:"key"`
	Value          *string          `json:"value"`
	ExpectedValues []string         `json:"expectedValues"`
}

// GitExecutionInspect reads Git's configuration and effective fetch policy without writing.
func (c *Client) GitExecutionInspect(ctx context.Context, root string, scope GitIdentityScope) (GitExecutionState, error) {
	var out GitExecutionState
	err := c.Execute(ctx, "git.executionInspect", struct {
		Root  string           `json:"root"`
		Scope GitIdentityScope `json:"scope"`
	}{Root: root, Scope: scope}, &out)
	return out, err
}

// GitExecutionConfigure saves or resets one key and returns Core's freshly inspected state.
func (c *Client) GitExecutionConfigure(ctx context.Context, req GitExecutionConfigureRequest) (GitExecutionState, error) {
	// JSON null disables Core's optional guard; an unset field's baseline is an empty array.
	if req.ExpectedValues == nil {
		req.ExpectedValues = []string{}
	}
	var out GitExecutionState
	err := c.Execute(ctx, "git.executionConfigure", req, &out)
	return out, err
}

// IsGitExecutionChanged recognizes the precise conflict diagnostic in the pinned Core
// contract. Other invalid requests, including unsupported values, remain ordinary failures.
func IsGitExecutionChanged(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == CodeInvalidRequest && e.Message == "Git configuration changed; reload before saving"
}

// GitFetchSettingsOf reads, without writing anything, the fetch behaviour Git configuration
// of the repository at root selects. It starts git and blocks; call it from a background
// goroutine.
func (c *Client) GitFetchSettingsOf(ctx context.Context, root string) (GitFetchSettings, error) {
	var out struct {
		FetchOptions *GitFetchOptions `json:"fetchOptions"`
		FetchError   *struct {
			Message string `json:"message"`
		} `json:"fetchError"`
		FetchSources map[string]struct {
			Scope string `json:"scope"`
		} `json:"fetchSources"`
		Resolved *struct {
			Tags struct {
				Value string `json:"value"`
			} `json:"tags"`
		} `json:"resolvedFetchBehavior"`
	}
	if err := c.Execute(ctx, "git.executionInspect", struct {
		Root string `json:"root"`
	}{root}, &out); err != nil {
		return GitFetchSettings{}, err
	}
	settings := GitFetchSettings{Options: DefaultGitFetchOptions(), Sources: map[string]string{}}
	if out.FetchOptions != nil {
		settings.Options = *out.FetchOptions
	}
	if out.FetchError != nil {
		settings.Invalid, settings.Problem = true, out.FetchError.Message
	}
	for name, source := range out.FetchSources {
		settings.Sources[name] = source.Scope
	}
	if out.Resolved != nil {
		settings.TagBehavior = out.Resolved.Tags.Value
	}
	return settings, nil
}

// GitPullFrom brings the current branch up to source, a remote-tracking branch (kind "remote"),
// with strategy. Core splits the remote from the branch and chooses the Git arguments; the
// caller only names the reference it picked.
//
// GitPullFrom starts git and may take long; call it from a background goroutine.
func (c *Client) GitPullFrom(ctx context.Context, root string, source GitReference, strategy GitPullStrategy) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "pull", GitReference: source.request(), Mode: string(strategy)})
}

// GitRemote is one fetch remote of a repository.
type GitRemote struct {
	Name string `json:"name"`
	// URL is where fetches go, after Git's insteadOf rewriting.
	URL string `json:"url"`
	// URLs and PushURLs are the remote's configured fetch and push URLs, in order and as
	// written; no push URL means pushes go to URLs.
	URLs     []string `json:"urls"`
	PushURLs []string `json:"pushUrls"`
	// Editable reports whether GitSetRemoteURLs can replace them: every URL is in the
	// repository's own configuration file.
	Editable bool `json:"editable"`
}

// GitRemotes lists the fetch remotes of the repository at root, as Git configures them.
func (c *Client) GitRemotes(ctx context.Context, root string) ([]GitRemote, error) {
	var out struct {
		Remotes []GitRemote `json:"remotes"`
	}
	err := c.Execute(ctx, "git.remotes", gitRootRequest{Root: root}, &out)
	return out.Remotes, err
}

// GitDefaultPullStrategy is the strategy a Pull dialog preselects for preflight, which Core
// derives from the Git configuration and whether a fast-forward is possible.
func (c *Client) GitDefaultPullStrategy(ctx context.Context, preflight GitPullPreflight, fastForwardPossible bool) (GitPullStrategy, error) {
	var out struct {
		Strategy GitPullStrategy `json:"strategy"`
	}
	err := c.Execute(ctx, "git.updatePlan", struct {
		Stage               string        `json:"stage"`
		Preflight           planPreflight `json:"preflight"`
		FastForwardPossible bool          `json:"fastForwardPossible"`
	}{"defaultStrategy", planPreflightOf(preflight), fastForwardPossible}, &out)
	return out.Strategy, err
}

// GitUpdatePlanStep is the action Core's git.updatePlan directs the host to run next.
type GitUpdatePlanStep string

const (
	GitUpdatePlanStepBlocked              GitUpdatePlanStep = "blocked"
	GitUpdatePlanStepFastForwardReference GitUpdatePlanStep = "fastForwardReference"
	GitUpdatePlanStepInspect              GitUpdatePlanStep = "inspect"
	GitUpdatePlanStepChooseStrategy       GitUpdatePlanStep = "chooseStrategy"
	GitUpdatePlanStepPull                 GitUpdatePlanStep = "pull"
)

// GitUpdatePlanBlocker is the stable reason git.updatePlan blocks a branch update or pull.
type GitUpdatePlanBlocker string

const (
	GitUpdatePlanBlockerNoUpstream     GitUpdatePlanBlocker = "noUpstream"
	GitUpdatePlanBlockerLocalChanges   GitUpdatePlanBlocker = "localChanges"
	GitUpdatePlanBlockerUpToDate       GitUpdatePlanBlocker = "upToDate"
	GitUpdatePlanBlockerNotFastForward GitUpdatePlanBlocker = "notFastForward"
	GitUpdatePlanBlockerStateChanged   GitUpdatePlanBlocker = "stateChanged"
)

// GitUpdatePlan is Core's decision for a git.updatePlan route or inspect step.
type GitUpdatePlan struct {
	Step           GitUpdatePlanStep    `json:"step"`
	Blocker        GitUpdatePlanBlocker `json:"blocker"`
	Checkout       string               `json:"checkout"`
	ExpectedBranch string               `json:"expectedBranch"`
	Upstream       string               `json:"upstream"`
	Interactive    bool                 `json:"interactive"`
	Strategy       GitPullStrategy      `json:"strategy"`
}

// GitUpdatePlanConfirmation carries the user's strategy choice and the preflight snapshot
// they reviewed when confirming a diverged branch update.
type GitUpdatePlanConfirmation struct {
	Strategy  GitPullStrategy
	Preflight GitPullPreflight
}

// GitUpdatePlanInspectRequest asks Core git.updatePlan to gate and select a strategy for a
// pull inside one checkout after Fetch and git.pullPreflight.
type GitUpdatePlanInspectRequest struct {
	Preflight      GitPullPreflight
	Interactive    bool
	ExplicitSource bool
	Strategy       GitPullStrategy
	Confirmation   *GitUpdatePlanConfirmation
}

type updatePlanBranch struct {
	FullName  string  `json:"fullName"`
	Upstream  *string `json:"upstream"`
	IsCurrent bool    `json:"isCurrent"`
}

type updatePlanWorktree struct {
	Path      string  `json:"path"`
	Branch    *string `json:"branch"`
	IsCurrent bool    `json:"isCurrent"`
}

type updatePlanConfirmation struct {
	Strategy  GitPullStrategy `json:"strategy"`
	Preflight planPreflight   `json:"preflight"`
}

// GitUpdatePlanRoute asks Core git.updatePlan where and how to update branch across worktrees.
func (c *Client) GitUpdatePlanRoute(ctx context.Context, branch GitReference, worktrees []GitWorktree) (GitUpdatePlan, error) {
	reqBranch := updatePlanBranch{FullName: branch.FullName, IsCurrent: branch.IsCurrent}
	if branch.UpstreamShortName != "" {
		upstream := branch.UpstreamShortName
		reqBranch.Upstream = &upstream
	}
	reqWorktrees := make([]updatePlanWorktree, 0, len(worktrees))
	for _, w := range worktrees {
		row := updatePlanWorktree{Path: w.Path, IsCurrent: w.IsCurrent}
		if w.Branch != "" {
			checkedOut := w.Branch
			row.Branch = &checkedOut
		}
		reqWorktrees = append(reqWorktrees, row)
	}
	var out GitUpdatePlan
	err := c.Execute(ctx, "git.updatePlan", struct {
		Stage     string               `json:"stage"`
		Branch    updatePlanBranch     `json:"branch"`
		Worktrees []updatePlanWorktree `json:"worktrees"`
	}{Stage: "route", Branch: reqBranch, Worktrees: reqWorktrees}, &out)
	return out, err
}

// GitUpdatePlanInspect asks Core git.updatePlan to validate preflight conditions and resolve
// the pull step for a checkout.
func (c *Client) GitUpdatePlanInspect(ctx context.Context, request GitUpdatePlanInspectRequest) (GitUpdatePlan, error) {
	var strategy *GitPullStrategy
	if request.Strategy != "" {
		chosen := request.Strategy
		strategy = &chosen
	}
	var confirmation *updatePlanConfirmation
	if request.Confirmation != nil {
		confirmation = &updatePlanConfirmation{
			Strategy:  request.Confirmation.Strategy,
			Preflight: planPreflightOf(request.Confirmation.Preflight),
		}
	}
	var out GitUpdatePlan
	err := c.Execute(ctx, "git.updatePlan", struct {
		Stage          string                  `json:"stage"`
		Preflight      planPreflight           `json:"preflight"`
		Interactive    bool                    `json:"interactive"`
		ExplicitSource bool                    `json:"explicitSource,omitempty"`
		Strategy       *GitPullStrategy        `json:"strategy,omitempty"`
		Confirmation   *updatePlanConfirmation `json:"confirmation,omitempty"`
	}{
		Stage:          "inspect",
		Preflight:      planPreflightOf(request.Preflight),
		Interactive:    request.Interactive,
		ExplicitSource: request.ExplicitSource,
		Strategy:       strategy,
		Confirmation:   confirmation,
	}, &out)
	return out, err
}
