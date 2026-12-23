package core

import (
	"context"
	"runtime"
)

// KeymapBindingPlatform returns the platform token accepted by keymap.analyzeConflicts.
// Core's BindingPlatform enum accepts only "macos" and "windows" to control cmd/command/mod
// alias folding to meta vs ctrl; explicit "ctrl", "alt", "shift", and "meta" modifiers map
// identically on macOS, Windows, and Linux.
func KeymapBindingPlatform() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return "windows"
}

// KeymapBindingEntry is one shortcut binding contributed by a layer.
// When Enabled is false, the entry is ignored during conflict analysis.
type KeymapBindingEntry struct {
	Command string  `json:"command"`
	Key     string  `json:"key"`
	When    *string `json:"when,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

// KeymapBindingLayer is one layer of bindings. Within a layer, a command's entries replace
// entries from lower layers, and DisabledCommands unbinds those commands entirely.
type KeymapBindingLayer struct {
	Entries          []KeymapBindingEntry `json:"entries,omitempty"`
	DisabledCommands []string             `json:"disabledCommands,omitempty"`
}

// KeymapAnalyzeConflictsRequest carries layered bindings ordered from lowest priority
// (defaults) to highest (user overrides or candidate changes).
type KeymapAnalyzeConflictsRequest struct {
	Platform string               `json:"platform"`
	Layers   []KeymapBindingLayer `json:"layers"`
}

// KeymapBindingConflict reports two or more active commands sharing the same canonical key
// sequence and normalized when clause.
type KeymapBindingConflict struct {
	Key      string   `json:"key"`
	When     *string  `json:"when"`
	Commands []string `json:"commands"`
}

// KeymapInvalidBinding reports an active binding that Core could not parse; it does not
// participate in conflict detection.
type KeymapInvalidBinding struct {
	Command string `json:"command"`
	Key     string `json:"key"`
	Code    string `json:"code"`
}

// KeymapAnalyzeConflictsResponse holds all conflicts and invalid active bindings reported
// by keymap.analyzeConflicts in deterministic order.
type KeymapAnalyzeConflictsResponse struct {
	Conflicts []KeymapBindingConflict `json:"conflicts"`
	Invalid   []KeymapInvalidBinding  `json:"invalid"`
}

// AnalyzeKeymapConflicts delegates layered shortcut conflict detection to Rust Core's
// pure payload command keymap.analyzeConflicts.
func (c *Client) AnalyzeKeymapConflicts(ctx context.Context, request KeymapAnalyzeConflictsRequest) (KeymapAnalyzeConflictsResponse, error) {
	if request.Layers == nil {
		request.Layers = []KeymapBindingLayer{}
	}
	var response KeymapAnalyzeConflictsResponse
	if err := c.Execute(ctx, "keymap.analyzeConflicts", request, &response); err != nil {
		return KeymapAnalyzeConflictsResponse{}, err
	}
	return response, nil
}
