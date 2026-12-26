package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
)

// commitActionTimeout bounds one commit action. The user can cancel it sooner, so it only ends a
// function that never answers.
const commitActionTimeout = 15 * time.Minute

// CommitAction is one button a plugin declares under ui.commitActions (plan API-42). Pressing it
// calls a function of the plugin's backend, which may answer with a commit message.
type CommitAction struct {
	PluginID string
	// Package is the installed package directory, read only.
	Package  string
	ID       string
	Title    string
	Function string
	// NeedsStagedChanges disables the button while nothing is staged.
	NeedsStagedChanges bool
	// IconHost names a host icon; Icon instead names read-only package resources.
	IconHost string
	Icon     pluginicons.Declaration
}

// CommitActions lists the commit actions in the order Core's catalog sorted them.
func (snapshot InstalledSnapshot) CommitActions() []CommitAction {
	var actions []CommitAction
	for _, declared := range snapshot.catalog.CommitActions {
		action := CommitAction{
			PluginID: declared.PluginID, Package: snapshot.manifests[declared.PluginIndex].entry.Installed.Path,
			ID: declared.ID, Title: declared.Title, Function: declared.Function, NeedsStagedChanges: declared.NeedsStagedChanges,
		}
		if icon := declared.Icon; icon != nil {
			action.IconHost = icon.Host
			action.Icon = pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}
		}
		actions = append(actions, action)
	}
	return actions
}

// commitResultDecoder is the Core that checks what a commit action answered.
type commitResultDecoder interface {
	DecodePluginCommitResult(ctx context.Context, result json.RawMessage) (core.PluginCommitResult, error)
}

// RunCommitAction calls action for the workspace at workspacePath, starting the plugin's backend
// first, and returns its checked answer. message is what the commit message field holds and
// language the interface language. ctx cancels the call.
func (s *Service) RunCommitAction(ctx context.Context, action CommitAction, workspacePath, message, language string) (core.PluginCommitResult, error) {
	if s == nil || s.Host == nil {
		return core.PluginCommitResult{}, ErrBackendUnavailable
	}
	decoder, ok := s.kernel.(commitResultDecoder)
	if !ok {
		return core.PluginCommitResult{}, errors.New("commit actions need the Core that checks their answers")
	}
	workspace, ok := s.Contexts.ByPath(workspacePath)
	if !ok {
		return core.PluginCommitResult{}, ErrContextExpired
	}
	params := mustMarshal(map[string]string{"actionID": action.ID, "message": message, "language": language})
	answer, err := s.Host.Call(ctx, action.PluginID, action.Function, params, mustMarshal(workspace.ContextRef), commitActionTimeout)
	if err != nil {
		return core.PluginCommitResult{}, err
	}
	return decoder.DecodePluginCommitResult(ctx, answer)
}
