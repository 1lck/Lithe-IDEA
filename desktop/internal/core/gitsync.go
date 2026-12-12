package core

import (
	"context"
	"errors"
	"strings"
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

// GitPullPreflight is what a pull of the current branch would meet.
type GitPullPreflight struct {
	// Upstream is the tracked remote branch, empty when the branch tracks none.
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Diverged bool   `json:"diverged"`
	// HasLocalChanges says the working tree is not clean.
	HasLocalChanges bool `json:"hasLocalChanges"`
	// ConfiguredStrategy is the strategy pull.rebase or pull.ff selects, empty when none.
	ConfiguredStrategy GitPullStrategy `json:"configuredStrategy"`
}

// GitUpdateStep is what Core's git.updatePlan inspect stage instructs the host to do next.
type GitUpdateStep string

const (
	GitUpdateStepBlocked        GitUpdateStep = "blocked"
	GitUpdateStepChooseStrategy GitUpdateStep = "chooseStrategy"
	GitUpdateStepPull           GitUpdateStep = "pull"
)

// GitUpdateBlocker is Core's stable reason a branch update or pull stops.
type GitUpdateBlocker string

const (
	GitUpdateBlockerNoUpstream     GitUpdateBlocker = "noUpstream"
	GitUpdateBlockerLocalChanges   GitUpdateBlocker = "localChanges"
	GitUpdateBlockerUpToDate       GitUpdateBlocker = "upToDate"
	GitUpdateBlockerNotFastForward GitUpdateBlocker = "notFastForward"
	GitUpdateBlockerStateChanged   GitUpdateBlocker = "stateChanged"
)

// GitUpdateConfirmation is the user's answer to a chooseStrategy step along with the preflight
// inspection they reviewed when choosing.
type GitUpdateConfirmation struct {
	Strategy  GitPullStrategy
	Preflight GitPullPreflight
}

// GitUpdateInspectRequest asks Core's git.updatePlan inspect stage to gate and resolve the
// next step for a pull in one checkout after Fetch and git.pullPreflight.
type GitUpdateInspectRequest struct {
	Preflight      GitPullPreflight
	Interactive    bool
	ExplicitSource bool
	Strategy       GitPullStrategy
	Confirmation   *GitUpdateConfirmation
}

// GitUpdatePlan is Core's decision for a git.updatePlan inspect call.
type GitUpdatePlan struct {
	Step     GitUpdateStep    `json:"step"`
	Blocker  GitUpdateBlocker `json:"blocker,omitempty"`
	Strategy GitPullStrategy  `json:"strategy,omitempty"`
}

// updatePlanPreflight matches Rust Core's git.updatePlan Preflight schema where empty upstream
// and unset configuredStrategy must serialize as null/omitted rather than "".
type updatePlanPreflight struct {
	Upstream           *string          `json:"upstream"`
	Ahead              int              `json:"ahead"`
	Behind             int              `json:"behind"`
	Diverged           bool             `json:"diverged"`
	HasLocalChanges    bool             `json:"hasLocalChanges"`
	ConfiguredStrategy *GitPullStrategy `json:"configuredStrategy,omitempty"`
}

func updatePlanPreflightOf(p GitPullPreflight) updatePlanPreflight {
	out := updatePlanPreflight{
		Ahead:           p.Ahead,
		Behind:          p.Behind,
		Diverged:        p.Diverged,
		HasLocalChanges: p.HasLocalChanges,
	}
	if p.Upstream != "" {
		upstream := p.Upstream
		out.Upstream = &upstream
	}
	if p.ConfiguredStrategy != "" {
		strategy := p.ConfiguredStrategy
		out.ConfiguredStrategy = &strategy
	}
	return out
}

// GitUpdatePlanInspect asks Core's pure git.updatePlan planner to decide the next step of a
// branch update or pull from the facts collected by git.pullPreflight.
func (c *Client) GitUpdatePlanInspect(ctx context.Context, req GitUpdateInspectRequest) (GitUpdatePlan, error) {
	type wireConfirmation struct {
		Strategy  GitPullStrategy     `json:"strategy"`
		Preflight updatePlanPreflight `json:"preflight"`
	}
	payload := struct {
		Stage          string              `json:"stage"`
		Preflight      updatePlanPreflight `json:"preflight"`
		Interactive    bool                `json:"interactive"`
		ExplicitSource bool                `json:"explicitSource,omitempty"`
		Strategy       *GitPullStrategy    `json:"strategy,omitempty"`
		Confirmation   *wireConfirmation   `json:"confirmation,omitempty"`
	}{
		Stage:          "inspect",
		Preflight:      updatePlanPreflightOf(req.Preflight),
		Interactive:    req.Interactive,
		ExplicitSource: req.ExplicitSource,
	}
	if req.Strategy != "" {
		strategy := req.Strategy
		payload.Strategy = &strategy
	}
	if req.Confirmation != nil {
		payload.Confirmation = &wireConfirmation{
			Strategy:  req.Confirmation.Strategy,
			Preflight: updatePlanPreflightOf(req.Confirmation.Preflight),
		}
	}
	var out GitUpdatePlan
	err := c.Execute(ctx, "git.updatePlan", payload, &out)
	return out, err
}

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

// GitPullBranch brings branch up to its fetched upstream commit with strategy under Core's
// writer lease. Core checks HEAD == refs/heads/<branch> and integrates the frozen upstream commit
// without fetching again, failing with CodeInvalidRequest if HEAD switched away from branch.
// branch may be short ("main") or a complete local ref ("refs/heads/main").
//
// GitPullBranch starts git and may take long; call it from a background goroutine.
func (c *Client) GitPullBranch(ctx context.Context, root, branch string, strategy GitPullStrategy) error {
	return c.gitWrite(ctx, gitWriteRequest{
		Root:           root,
		Operation:      "pull",
		Mode:           string(strategy),
		ExpectedBranch: localBranchRef(branch),
	})
}

func localBranchRef(branch string) string {
	// Keep empty/non-local names non-empty so Core rejects them as invalid_request instead of
	// falling back to an unguarded pull.
	if strings.HasPrefix(branch, "refs/") {
		return branch
	}
	return "refs/heads/" + branch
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
	URL  string `json:"url"`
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
		Stage               string              `json:"stage"`
		Preflight           updatePlanPreflight `json:"preflight"`
		FastForwardPossible bool                `json:"fastForwardPossible"`
	}{"defaultStrategy", updatePlanPreflightOf(preflight), fastForwardPossible}, &out)
	return out.Strategy, err
}
