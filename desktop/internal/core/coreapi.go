package core

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// The types, codes and functions below live in package coreapi, which links no Rust; its
// documentation is theirs. A package that calls no command of Core uses coreapi instead.

type (
	ErrorCode          = coreapi.ErrorCode
	Error              = coreapi.Error
	Origin             = coreapi.Origin
	LogLevel           = coreapi.LogLevel
	LogError           = coreapi.LogError
	LogEmitter         = coreapi.LogEmitter
	LogSpan            = coreapi.LogSpan
	BufferedLogEmitter = coreapi.BufferedLogEmitter
	ThemeDiagnostic    = coreapi.ThemeDiagnostic
	ThemeStyle         = coreapi.ThemeStyle
	ThemeSlot          = coreapi.ThemeSlot
)

const (
	CodeRecentProjectTagsChanged    = coreapi.CodeRecentProjectTagsChanged
	CodeInvalidRequest              = coreapi.CodeInvalidRequest
	CodeWorkspaceNotFound           = coreapi.CodeWorkspaceNotFound
	CodePermissionDenied            = coreapi.CodePermissionDenied
	CodeNotSupported                = coreapi.CodeNotSupported
	CodeRuntimeMissing              = coreapi.CodeRuntimeMissing
	CodeProcessStartFailed          = coreapi.CodeProcessStartFailed
	CodeProcessFailed               = coreapi.CodeProcessFailed
	CodeGitBranchExists             = coreapi.CodeGitBranchExists
	CodeGitBranchNotMerged          = coreapi.CodeGitBranchNotMerged
	CodeGitBranchChanged            = coreapi.CodeGitBranchChanged
	CodeGitCheckoutChanged          = coreapi.CodeGitCheckoutChanged
	CodeGitAuthenticationFailed     = coreapi.CodeGitAuthenticationFailed
	CodeGitPushRejected             = coreapi.CodeGitPushRejected
	CodeGitBranchProtected          = coreapi.CodeGitBranchProtected
	CodeGitWorktreeNotRegistered    = coreapi.CodeGitWorktreeNotRegistered
	CodeGitWorktreePrimary          = coreapi.CodeGitWorktreePrimary
	CodeGitWorktreeCurrent          = coreapi.CodeGitWorktreeCurrent
	CodeGitWorktreeLocked           = coreapi.CodeGitWorktreeLocked
	CodeGitWorktreeHasChanges       = coreapi.CodeGitWorktreeHasChanges
	CodeGitCommitAuthorInvalid      = coreapi.CodeGitCommitAuthorInvalid
	CodeGitUntrustedWorkspace       = coreapi.CodeGitUntrustedWorkspace
	CodeParseFailed                 = coreapi.CodeParseFailed
	CodeCancelled                   = coreapi.CodeCancelled
	CodeTimedOut                    = coreapi.CodeTimedOut
	CodeConnectionClosed            = coreapi.CodeConnectionClosed
	CodeForwardTargetNotConfirmed   = coreapi.CodeForwardTargetNotConfirmed
	CodeForwardLimitReached         = coreapi.CodeForwardLimitReached
	CodeForwardHostPortInUse        = coreapi.CodeForwardHostPortInUse
	CodeForwardHostPortDenied       = coreapi.CodeForwardHostPortDenied
	CodeForwardHostUnsupported      = coreapi.CodeForwardHostUnsupported
	CodeReverseForwardDisabled      = coreapi.CodeReverseForwardDisabled
	CodeRemoteServerInvalid         = coreapi.CodeRemoteServerInvalid
	CodeDevcontainerUntrustedFolder = coreapi.CodeDevcontainerUntrustedFolder
	CodeRemoteProcessGone           = coreapi.CodeRemoteProcessGone
	CodeRemoteProcessAttached       = coreapi.CodeRemoteProcessAttached
	CodeEntryNotFound               = coreapi.CodeEntryNotFound
	CodeEntryExists                 = coreapi.CodeEntryExists
	CodeUnknown                     = coreapi.CodeUnknown
)

const (
	LevelDebug = coreapi.LevelDebug
	LevelInfo  = coreapi.LevelInfo
	LevelWarn  = coreapi.LevelWarn
	LevelError = coreapi.LevelError
)

const (
	EventRunProcessExecution = coreapi.EventRunProcessExecution
	RunOutcomeExited         = coreapi.RunOutcomeExited
	RunOutcomeNonZeroExit    = coreapi.RunOutcomeNonZeroExit
	RunOutcomeCancelled      = coreapi.RunOutcomeCancelled
	RunOutcomeStartFailed    = coreapi.RunOutcomeStartFailed
	RunOutcomeTimedOut       = coreapi.RunOutcomeTimedOut
	RunOutcomeFailed         = coreapi.RunOutcomeFailed
)

const (
	CommandInstallManaged     = coreapi.CommandInstallManaged
	CommandInstallToolDefault = coreapi.CommandInstallToolDefault
)

// LogLevels lists every severity, from most to least severe.
var LogLevels = coreapi.LogLevels

func IsGitUntrustedWorkspace(err error) bool { return coreapi.IsGitUntrustedWorkspace(err) }

func WithOrigin(ctx context.Context, origin Origin) context.Context {
	return coreapi.WithOrigin(ctx, origin)
}

func OriginOf(ctx context.Context) Origin { return coreapi.OriginOf(ctx) }

func NewOperation() string { return coreapi.NewOperation() }

func StartLogSpan(ctx context.Context, emitter LogEmitter, event string, finishedLevel, failedLevel LogLevel, fields map[string]any) *LogSpan {
	return coreapi.StartLogSpan(ctx, emitter, event, finishedLevel, failedLevel, fields)
}

func LogErrorFields(err error) map[string]any { return coreapi.LogErrorFields(err) }

func LogTokenField(value, fallback string) string { return coreapi.LogTokenField(value, fallback) }

func LogPathField(path string) string { return coreapi.LogPathField(path) }

func LogText(text string) string { return coreapi.LogText(text) }

func LogFirstLine(text string) string { return coreapi.LogFirstLine(text) }

func LogToken(text string) string { return coreapi.LogToken(text) }

func LogPanicStack(stack []byte) string { return coreapi.LogPanicStack(stack) }

func PathlessError(err error) error { return coreapi.PathlessError(err) }

// newParseError reports a response that violates the envelope contract.
func newParseError(command, message, details string) *Error {
	return &Error{Command: command, Code: CodeParseFailed, Message: message, Details: details}
}
