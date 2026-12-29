package core

import (
	"context"
	"encoding/json"
)

// NativeExecutionMode is where a native library runs, or a user's wish for it.
type NativeExecutionMode string

const (
	NativeExecutionAuto      NativeExecutionMode = "auto" // only a wish, never an answer
	NativeExecutionInProcess NativeExecutionMode = "inProcess"
	NativeExecutionIsolated  NativeExecutionMode = "isolated"
	NativeExecutionPaused    NativeExecutionMode = "paused" // only an answer: it runs nowhere
)

// NativeSurface names one surface of a manifest that a native library draws.
type NativeSurface struct {
	Kind string `json:"kind"` // toolWindow, customEditor, terminalProvider or settingRegion
	ID   string `json:"id"`
}

// NativeExecutionPreferences are the user's choices; empty means none was made.
type NativeExecutionPreferences struct {
	Plugin  NativeExecutionMode `json:"plugin,omitempty"`
	Default NativeExecutionMode `json:"default,omitempty"`
}

// NativeCrash is a crash of the client in the native code of a plugin.
type NativeCrash struct {
	Version string `json:"version"` // of the plugin
	AtMS    int64  `json:"atMs"`    // Unix time in milliseconds
}

// NativeExecutionRequest holds host facts. Nothing in it comes from the plugin but its manifest.
type NativeExecutionRequest struct {
	Manifest json.RawMessage `json:"manifest"`
	Surface  NativeSurface   `json:"surface"`
	// Isolable lists the kinds of surfaces this build can run in a process of their own.
	Isolable []string `json:"isolable"`
	// Trial lists the kinds whose libraries run isolated unless the user chose otherwise.
	Trial       []string                   `json:"trial,omitempty"`
	Preferences NativeExecutionPreferences `json:"preferences"`
	// Crashes are the plugin's, in any order. Core decides whether they are too many.
	Crashes []NativeCrash `json:"crashes,omitempty"`
}

// NativeExecution is the mode that applies and what decided it. It is not a grant.
type NativeExecution struct {
	Mode   NativeExecutionMode `json:"mode"`
	Reason string              `json:"reason"`
}

// NativeExecutionOptions are the modes a user can choose for a whole plugin.
type NativeExecutionOptions struct {
	// Modes is empty for a plugin without native code. A single mode leaves nothing to choose.
	Modes []NativeExecutionMode `json:"modes"`
	// Automatic is what auto gives; empty when the plugin's libraries differ.
	Automatic NativeExecutionMode `json:"automatic,omitempty"`
	// CrashesRepeatedly keeps this version of the plugin out of the client's process.
	CrashesRepeatedly bool `json:"crashesRepeatedly,omitempty"`
}

// NativeExecutionOptionsRequest holds host facts, which mean the same as in a
// NativeExecutionRequest.
type NativeExecutionOptionsRequest struct {
	Manifest json.RawMessage     `json:"manifest"`
	Isolable []string            `json:"isolable"`
	Trial    []string            `json:"trial,omitempty"`
	Default  NativeExecutionMode `json:"default,omitempty"`
	Crashes  []NativeCrash       `json:"crashes,omitempty"`
}

// NativeExecutionOptions lists the modes that work for every native surface of the manifest.
func (c *Client) NativeExecutionOptions(ctx context.Context, request NativeExecutionOptionsRequest) (NativeExecutionOptions, error) {
	const command = "plugins.nativeExecution.options"
	if request.Isolable == nil {
		request.Isolable = []string{}
	}
	var result struct {
		Status  string                  `json:"status"`
		Options *NativeExecutionOptions `json:"options"`
		Error   *MarketplaceRejection   `json:"error"`
	}
	if err := c.Execute(ctx, command, request, &result); err != nil {
		return NativeExecutionOptions{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return NativeExecutionOptions{}, result.Error
	}
	if result.Status == "ok" && result.Options != nil && result.Error == nil {
		return *result.Options, nil
	}
	return NativeExecutionOptions{}, newParseError(command, "invalid native execution options", "")
}

// ResolveNativeExecution decides where the library behind a surface runs. The answer is the
// same for every surface that loads the library. A mode that this build cannot honour is an
// *MarketplaceRejection, never the other mode.
func (c *Client) ResolveNativeExecution(ctx context.Context, request NativeExecutionRequest) (NativeExecution, error) {
	const command = "plugins.nativeExecution.resolve"
	if request.Isolable == nil {
		request.Isolable = []string{}
	}
	var result struct {
		Status    string                `json:"status"`
		Execution *NativeExecution      `json:"execution"`
		Error     *MarketplaceRejection `json:"error"`
	}
	if err := c.Execute(ctx, command, request, &result); err != nil {
		return NativeExecution{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return NativeExecution{}, result.Error
	}
	if execution := result.Execution; result.Status == "ok" && execution != nil && result.Error == nil {
		switch execution.Mode {
		case NativeExecutionInProcess, NativeExecutionIsolated, NativeExecutionPaused:
			return *execution, nil
		}
	}
	return NativeExecution{}, newParseError(command, "invalid native execution", "")
}
