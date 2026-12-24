package core

import (
	"context"
	"errors"
)

// StoredWorkbenchPreferences carries the host's stored values without interpreting them.
type StoredWorkbenchPreferences struct {
	GitLogLimit             int    `json:"gitLogLimit"`
	GitLogMergedLimit       int    `json:"gitLogMergedLimit"`
	TerminalScrollback      int    `json:"terminalScrollback"`
	TerminalCursorShape     string `json:"terminalCursorShape"`
	TerminalCursorThickness string `json:"terminalCursorThickness"`
	AgentAlertsMode         string `json:"agentAlertsMode"`
	AgentIdleMinutes        string `json:"agentIdleMinutes"`
}

// PreferenceLimit is an effective limit, its reset value and inclusive bounds.
type PreferenceLimit struct {
	Value   int `json:"value"`
	Default int `json:"default"`
	Min     int `json:"min"`
	Max     int `json:"max"`
}

// PreferenceChoice is an effective choice and its reset value.
type PreferenceChoice struct {
	Value   string `json:"value"`
	Default string `json:"default"`
}

// WorkbenchPreferences is one projection for the settings window and runtime.
type WorkbenchPreferences struct {
	GitLogLimit             PreferenceLimit  `json:"gitLogLimit"`
	GitLogMergedLimit       PreferenceLimit  `json:"gitLogMergedLimit"`
	TerminalScrollback      PreferenceLimit  `json:"terminalScrollback"`
	TerminalCursorShape     PreferenceChoice `json:"terminalCursorShape"`
	TerminalCursorThickness PreferenceChoice `json:"terminalCursorThickness"`
	AgentAlertsMode         PreferenceChoice `json:"agentAlertsMode"`
	AgentIdleMinutes        PreferenceChoice `json:"agentIdleMinutes"`
}

// ResolveWorkbenchPreferences asks Core for effective settings and defaults.
func (c *Client) ResolveWorkbenchPreferences(ctx context.Context, stored StoredWorkbenchPreferences) (WorkbenchPreferences, error) {
	var result WorkbenchPreferences
	err := c.Execute(ctx, "workbench.preferences.resolve", stored, &result)
	return result, err
}

// WorkbenchPreferenceCache belongs to one window thread. Cursor painting and
// Agent indicators read the same projection until a setting actually changes.
type WorkbenchPreferenceCache struct {
	unsupported bool
	valid       bool
	stored      StoredWorkbenchPreferences
	resolved    WorkbenchPreferences
}

// Resolve reports a failed lookup and leaves the last projection available for display.
// A false result must not be used to commit an edit. The linked Core cannot acquire an
// unsupported command mid-session, so don't query or log it again on every frame.
func (c *WorkbenchPreferenceCache) Resolve(stored StoredWorkbenchPreferences, report func(error)) (WorkbenchPreferences, bool) {
	return c.resolve(stored, NewClient().ResolveWorkbenchPreferences, report)
}

func (c *WorkbenchPreferenceCache) resolve(stored StoredWorkbenchPreferences, lookup func(context.Context, StoredWorkbenchPreferences) (WorkbenchPreferences, error), report func(error)) (WorkbenchPreferences, bool) {
	if c.unsupported {
		return c.resolved, false
	}
	if c.valid && stored == c.stored {
		return c.resolved, true
	}
	resolved, err := lookup(context.Background(), stored)
	if err != nil {
		var failure *Error
		c.unsupported = errors.As(err, &failure) && failure.Code == CodeNotSupported
		if report != nil {
			report(err)
		}
		return c.resolved, false
	}
	c.valid, c.stored, c.resolved = true, stored, resolved
	return resolved, true
}
