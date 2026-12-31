package core

import (
	"context"
	"errors"
	"slices"
)

// BranchProtectionSource identifies where a branch protection rule originated.
type BranchProtectionSource string

const (
	// BranchProtectionSourceLocal is a rule configured locally in the IDE or workspace settings.
	BranchProtectionSourceLocal BranchProtectionSource = "local"
	// BranchProtectionSourceRemote is reserved for rules synced from remote hosting plugins.
	BranchProtectionSourceRemote BranchProtectionSource = "remote"
)

// BranchProtectionRule configures write protection for branches matching Pattern.
type BranchProtectionRule struct {
	Pattern         string                 `json:"pattern"`
	BlockForcePush  bool                   `json:"blockForcePush"`
	BlockDelete     bool                   `json:"blockDelete"`
	BlockDirectPush bool                   `json:"blockDirectPush"`
	Source          BranchProtectionSource `json:"source,omitempty"`
}

// BranchProtectionAction is a write operation evaluated against branch protection rules.
type BranchProtectionAction string

const (
	BranchProtectionActionForcePush    BranchProtectionAction = "forcePush"
	BranchProtectionActionDirectPush   BranchProtectionAction = "directPush"
	BranchProtectionActionDeleteLocal  BranchProtectionAction = "deleteLocal"
	BranchProtectionActionDeleteRemote BranchProtectionAction = "deleteRemote"
)

// BranchProtectionMatch is one rule that matched a branch during evaluation or enforcement.
type BranchProtectionMatch struct {
	Pattern         string                 `json:"pattern"`
	Source          BranchProtectionSource `json:"source"`
	BlockForcePush  bool                   `json:"blockForcePush"`
	BlockDelete     bool                   `json:"blockDelete"`
	BlockDirectPush bool                   `json:"blockDirectPush"`
}

// BranchProtectionEvaluation is Core's combined branch protection state for one branch.
type BranchProtectionEvaluation struct {
	Branch          string                  `json:"branch"`
	BlockForcePush  bool                    `json:"blockForcePush"`
	BlockDelete     bool                    `json:"blockDelete"`
	BlockDirectPush bool                    `json:"blockDirectPush"`
	MatchedRules    []BranchProtectionMatch `json:"matchedRules"`
}

// BranchProtectionViolation is Core's structured reason a git.write operation was blocked.
type BranchProtectionViolation struct {
	Branch       string                  `json:"branch"`
	Action       BranchProtectionAction  `json:"action"`
	MatchedRules []BranchProtectionMatch `json:"matchedRules"`
}

// BranchProtectionPatternIssue is Core's stable validation key for a candidate pattern.
type BranchProtectionPatternIssue string

const (
	BranchProtectionIssueEmpty      BranchProtectionPatternIssue = "empty"
	BranchProtectionIssueTooLong    BranchProtectionPatternIssue = "tooLong"
	BranchProtectionIssueWhitespace BranchProtectionPatternIssue = "whitespace"
	BranchProtectionIssueSlashes    BranchProtectionPatternIssue = "slashes"
	BranchProtectionIssueTooMany    BranchProtectionPatternIssue = "tooMany"
)

// BranchProtectionCheckRequest is the payload for git.branchProtectionCheck.
// Nil Rules requests Core's built-in defaults; a non-nil pointer to an empty slice disables
// global protection. Nil RepositoryRules inherits Rules/defaults; a non-nil pointer to an
// empty slice clears protection for that repository.
type BranchProtectionCheckRequest struct {
	Rules            *[]BranchProtectionRule `json:"rules,omitempty"`
	RepositoryRules  *[]BranchProtectionRule `json:"repositoryRules,omitempty"`
	CandidatePattern *string                 `json:"candidatePattern,omitempty"`
	Branches         []string                `json:"branches,omitempty"`
}

// BranchProtectionCheckResponse is Core's answer for git.branchProtectionCheck.
type BranchProtectionCheckResponse struct {
	EffectiveRules []BranchProtectionRule       `json:"effectiveRules"`
	InputIssue     BranchProtectionPatternIssue `json:"inputIssue,omitempty"`
	Evaluations    []BranchProtectionEvaluation `json:"evaluations"`
}

// GitBranchProtectedError is returned when a branch protection rule blocks a git.write
// operation. It wraps the kernel's git_branch_protected *Error.
type GitBranchProtectedError struct {
	Kernel    *Error
	Violation BranchProtectionViolation
}

// Error returns the kernel error message.
func (e *GitBranchProtectedError) Error() string { return e.Kernel.Error() }

// Unwrap returns the underlying kernel error.
func (e *GitBranchProtectedError) Unwrap() error { return e.Kernel }

// BranchProtectionOf returns the violation when err wraps *GitBranchProtectedError.
func BranchProtectionOf(err error) (BranchProtectionViolation, bool) {
	var protected *GitBranchProtectedError
	if errors.As(err, &protected) {
		return protected.Violation, true
	}
	return BranchProtectionViolation{}, false
}

func cloneBranchProtectionRules(rules []BranchProtectionRule) []BranchProtectionRule {
	if rules == nil {
		return []BranchProtectionRule{}
	}
	cloned := slices.Clone(rules)
	for i := range cloned {
		if cloned[i].Source == "" {
			cloned[i].Source = BranchProtectionSourceLocal
		}
	}
	return cloned
}

// cloneBranchProtectionRulePtr returns nil when rules is nil, or a pointer to a freshly cloned
// non-nil normalized slice so non-nil pointers never serialize as JSON null.
func cloneBranchProtectionRulePtr(rules *[]BranchProtectionRule) *[]BranchProtectionRule {
	if rules == nil {
		return nil
	}
	cloned := cloneBranchProtectionRules(*rules)
	return &cloned
}

func cloneWorkspaceBranchProtectionOverrides(perRepo map[string][]BranchProtectionRule) map[string][]BranchProtectionRule {
	if len(perRepo) == 0 {
		return nil
	}
	cloned := make(map[string][]BranchProtectionRule, len(perRepo))
	for id, rules := range perRepo {
		cloned[id] = cloneBranchProtectionRules(rules)
	}
	return cloned
}

type branchProtectionContextKey struct{}

type workspaceBranchProtectionContextKey struct{}

type branchProtectionContextValue struct {
	rules []BranchProtectionRule
}

type workspaceBranchProtectionContextValue struct {
	global  []BranchProtectionRule
	perRepo map[string][]BranchProtectionRule
}

// WithBranchProtectionRules attaches resolved rules to ctx for Git push, push preview, push
// update, publish branch, and branch deletion commands. Callers that omit it (such as workspace
// rollback) do not trigger branch protection enforcement.
func WithBranchProtectionRules(ctx context.Context, rules []BranchProtectionRule) context.Context {
	return context.WithValue(ctx, branchProtectionContextKey{}, branchProtectionContextValue{
		rules: cloneBranchProtectionRules(rules),
	})
}

func branchProtectionRulesOf(ctx context.Context) ([]BranchProtectionRule, bool) {
	if ctx == nil {
		return nil, false
	}
	v, ok := ctx.Value(branchProtectionContextKey{}).(branchProtectionContextValue)
	if !ok {
		return nil, false
	}
	return cloneBranchProtectionRules(v.rules), true
}

// WithWorkspaceBranchProtectionRules attaches resolved global rules and optional per-repository
// rule overrides (keyed by repository binding ID) to ctx for WorkspacePushPreview. An explicit
// empty slice in perRepo overrides and clears global rules for that repository.
func WithWorkspaceBranchProtectionRules(ctx context.Context, global []BranchProtectionRule, perRepo map[string][]BranchProtectionRule) context.Context {
	return context.WithValue(ctx, workspaceBranchProtectionContextKey{}, workspaceBranchProtectionContextValue{
		global:  cloneBranchProtectionRules(global),
		perRepo: cloneWorkspaceBranchProtectionOverrides(perRepo),
	})
}

func workspaceBranchProtectionRulesOf(ctx context.Context) (global []BranchProtectionRule, perRepo map[string][]BranchProtectionRule, ok bool) {
	if ctx == nil {
		return nil, nil, false
	}
	v, ok := ctx.Value(workspaceBranchProtectionContextKey{}).(workspaceBranchProtectionContextValue)
	if !ok {
		return nil, nil, false
	}
	return cloneBranchProtectionRules(v.global), cloneWorkspaceBranchProtectionOverrides(v.perRepo), true
}

// GitBranchProtectionCheck resolves effective branch protection rules, optionally validates a
// candidate pattern, and evaluates candidate branch names in order.
func (c *Client) GitBranchProtectionCheck(ctx context.Context, req BranchProtectionCheckRequest) (BranchProtectionCheckResponse, error) {
	payload := BranchProtectionCheckRequest{
		Rules:            cloneBranchProtectionRulePtr(req.Rules),
		RepositoryRules:  cloneBranchProtectionRulePtr(req.RepositoryRules),
		CandidatePattern: cloneStringPtr(req.CandidatePattern),
		Branches:         slices.Clone(req.Branches),
	}
	var response BranchProtectionCheckResponse
	if err := c.Execute(ctx, "git.branchProtectionCheck", payload, &response); err != nil {
		return BranchProtectionCheckResponse{}, err
	}
	response.EffectiveRules = nonNil(response.EffectiveRules)
	response.Evaluations = nonNil(response.Evaluations)
	for i := range response.Evaluations {
		response.Evaluations[i].MatchedRules = nonNil(response.Evaluations[i].MatchedRules)
	}
	return response, nil
}
