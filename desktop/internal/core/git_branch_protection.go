package core

import (
	"context"
	"errors"
	"slices"
)

const (
	// MaxBranchProtectionRules is the maximum number of rules Core accepts in one request.
	MaxBranchProtectionRules = 256
	// MaxBranchProtectionPatternChars is the maximum number of Unicode scalar values in one pattern.
	MaxBranchProtectionPatternChars = 256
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

// DefaultBranchProtectionRules returns the built-in default protection rules for main and master.
func DefaultBranchProtectionRules() []BranchProtectionRule {
	return []BranchProtectionRule{
		{
			Pattern:         "main",
			BlockForcePush:  true,
			BlockDelete:     true,
			BlockDirectPush: false,
			Source:          BranchProtectionSourceLocal,
		},
		{
			Pattern:         "master",
			BlockForcePush:  true,
			BlockDelete:     true,
			BlockDirectPush: false,
			Source:          BranchProtectionSourceLocal,
		},
	}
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

// WithBranchProtectionRules attaches rules to ctx for Git push, push preview, push update,
// publish branch, and branch deletion commands. Callers that omit it (such as workspace rollback)
// do not trigger branch protection enforcement.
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
	return v.rules, true
}

// WithWorkspaceBranchProtectionRules attaches global rules and optional per-repository rule
// overrides (keyed by repository binding ID) to ctx for WorkspacePushPreview. An explicit empty
// slice in perRepo overrides and clears global rules for that repository.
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
	return v.global, cloneWorkspaceBranchProtectionOverrides(v.perRepo), true
}

// GitBranchProtectionCheck validates rules and evaluates them against branches in order.
func (c *Client) GitBranchProtectionCheck(ctx context.Context, rules []BranchProtectionRule, branches []string) ([]BranchProtectionEvaluation, error) {
	payload := struct {
		Rules    []BranchProtectionRule `json:"rules"`
		Branches []string               `json:"branches"`
	}{
		Rules:    cloneBranchProtectionRules(rules),
		Branches: nonNil(branches),
	}
	var response struct {
		Evaluations []BranchProtectionEvaluation `json:"evaluations"`
	}
	if err := c.Execute(ctx, "git.branchProtectionCheck", payload, &response); err != nil {
		return nil, err
	}
	for i := range response.Evaluations {
		response.Evaluations[i].MatchedRules = nonNil(response.Evaluations[i].MatchedRules)
	}
	return nonNil(response.Evaluations), nil
}
