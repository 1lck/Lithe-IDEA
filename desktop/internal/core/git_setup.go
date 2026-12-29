package core

import (
	"context"
	"errors"
	"strings"
)

// GitIdentityScope selects whether Git commit identity and signing settings are read from or
// written to the repository-local config or the user-global Git config.
type GitIdentityScope string

const (
	GitIdentityLocal  GitIdentityScope = "local"
	GitIdentityGlobal GitIdentityScope = "global"
)

// GitIdentityKey names one editable Git commit identity or signing field.
type GitIdentityKey string

const (
	GitIdentityName       GitIdentityKey = "name"
	GitIdentityEmail      GitIdentityKey = "email"
	GitIdentityGpgSign    GitIdentityKey = "gpgSign"
	GitIdentityGpgFormat  GitIdentityKey = "gpgFormat"
	GitIdentitySigningKey GitIdentityKey = "signingKey"
)

// CodeGitIdentityChanged is the Core error code returned when a guarded identity or signing
// write sees that the target Git config entry changed externally after Settings loaded it.
const CodeGitIdentityChanged = "git_identity_changed"

// IsGitIdentityChanged reports whether err is a Core GitIdentityChanged conflict error.
func IsGitIdentityChanged(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == CodeGitIdentityChanged
}

// GitConfigOrigin describes the scope and file Git reported for an effective config value.
type GitConfigOrigin struct {
	Scope string  `json:"scope"`
	File  *string `json:"file,omitempty"`
}

// GitSigningKeyCandidate is a read-only GPG or SSH signing key discovered on the local host.
type GitSigningKeyCandidate struct {
	Format string `json:"format"`
	KeyID  string `json:"keyId"`
	Label  string `json:"label"`
}

// GitSetupState is Core's git.repositorySetup / git.configureIdentity response.
type GitSetupState struct {
	IsRepository              bool                     `json:"isRepository"`
	HasCommits                bool                     `json:"hasCommits"`
	Branch                    *string                  `json:"branch"`
	Scope                     GitIdentityScope         `json:"scope"`
	ConfiguredName            *string                  `json:"configuredName"`
	ConfiguredEmail           *string                  `json:"configuredEmail"`
	EffectiveName             *string                  `json:"effectiveName"`
	EffectiveEmail            *string                  `json:"effectiveEmail"`
	EffectiveNameOrigin       *GitConfigOrigin         `json:"effectiveNameOrigin,omitempty"`
	EffectiveEmailOrigin      *GitConfigOrigin         `json:"effectiveEmailOrigin,omitempty"`
	ConfiguredGpgSign         *string                  `json:"configuredGpgSign,omitempty"`
	EffectiveGpgSign          *string                  `json:"effectiveGpgSign,omitempty"`
	EffectiveGpgSignOrigin    *GitConfigOrigin         `json:"effectiveGpgSignOrigin,omitempty"`
	ConfiguredGpgFormat       *string                  `json:"configuredGpgFormat,omitempty"`
	EffectiveGpgFormat        *string                  `json:"effectiveGpgFormat,omitempty"`
	EffectiveGpgFormatOrigin  *GitConfigOrigin         `json:"effectiveGpgFormatOrigin,omitempty"`
	ConfiguredSigningKey      *string                  `json:"configuredSigningKey,omitempty"`
	EffectiveSigningKey       *string                  `json:"effectiveSigningKey,omitempty"`
	EffectiveSigningKeyOrigin *GitConfigOrigin         `json:"effectiveSigningKeyOrigin,omitempty"`
	AvailableSigningKeys      []GitSigningKeyCandidate `json:"availableSigningKeys,omitempty"`
	TargetFile                *string                  `json:"targetFile,omitempty"`
}

// GitExpectedIdentityValue carries the baseline value observed when Settings loaded the field.
type GitExpectedIdentityValue struct {
	Value *string `json:"value"`
}

// GitConfigureIdentityRequest is the payload for Core's git.configureIdentity command.
type GitConfigureIdentityRequest struct {
	Root               string                    `json:"root"`
	Scope              GitIdentityScope          `json:"scope"`
	Key                GitIdentityKey            `json:"key"`
	Value              *string                   `json:"value"`
	Expected           *GitExpectedIdentityValue `json:"expected,omitempty"`
	IncludeSigningKeys bool                      `json:"includeSigningKeys,omitempty"`
}

// GitExecutableInfo is Core's git.executable probe result.
type GitExecutableInfo struct {
	Executable *string `json:"executable"`
	Version    *string `json:"version"`
}

// GitExecutable resolves and probes the Git binary for candidate (empty uses PATH auto-detect).
func (c *Client) GitExecutable(ctx context.Context, candidate string) (GitExecutableInfo, error) {
	trimmed := strings.TrimSpace(candidate)
	probeCtx := WithGitExecutable(ctx, func() string { return trimmed })
	var out GitExecutableInfo
	err := c.Execute(probeCtx, "git.executable", nil, &out)
	return out, err
}

// GitRepositorySetup inspects repository status, commit identity, and commit signing in scope.
func (c *Client) GitRepositorySetup(ctx context.Context, root string, scope GitIdentityScope, includeSigningKeys bool) (GitSetupState, error) {
	if scope == "" {
		scope = GitIdentityLocal
	}
	var out GitSetupState
	err := c.Execute(ctx, "git.repositorySetup", struct {
		Root               string           `json:"root"`
		Scope              GitIdentityScope `json:"scope"`
		IncludeSigningKeys bool             `json:"includeSigningKeys,omitempty"`
	}{Root: root, Scope: scope, IncludeSigningKeys: includeSigningKeys}, &out)
	return out, err
}

// GitConfigureIdentity atomically sets or unsets one Git commit identity or signing key in scope.
func (c *Client) GitConfigureIdentity(ctx context.Context, req GitConfigureIdentityRequest) (GitSetupState, error) {
	var out GitSetupState
	err := c.Execute(ctx, "git.configureIdentity", req, &out)
	return out, err
}
