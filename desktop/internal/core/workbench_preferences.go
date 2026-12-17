package core

import "context"

// StoredWorkbenchPreferences carries the host's stored values without interpreting them.
type StoredWorkbenchPreferences struct {
	GitLogLimit             int    `json:"gitLogLimit"`
	GitLogMergedLimit       int    `json:"gitLogMergedLimit"`
	TerminalScrollback      int    `json:"terminalScrollback"`
	TerminalCursorShape     string `json:"terminalCursorShape"`
	TerminalCursorThickness string `json:"terminalCursorThickness"`
	AgentAlertsMode         string `json:"agentAlertsMode"`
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
	valid    bool
	stored   StoredWorkbenchPreferences
	resolved WorkbenchPreferences
}

// Resolve saves only successful answers. An error leaves the last known
// projection available for display; callers must not commit a failed edit.
func (c *WorkbenchPreferenceCache) Resolve(stored StoredWorkbenchPreferences) (WorkbenchPreferences, error) {
	if c.valid && stored == c.stored {
		return c.resolved, nil
	}
	resolved, err := NewClient().ResolveWorkbenchPreferences(context.Background(), stored)
	if err != nil {
		return c.resolved, err
	}
	c.valid, c.stored, c.resolved = true, stored, resolved
	return resolved, nil
}
