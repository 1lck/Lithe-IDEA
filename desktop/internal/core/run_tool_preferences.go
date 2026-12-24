package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// RunToolPreferencesUpdateRequest is the payload of
// runConfig.updateToolPreferences.
type RunToolPreferencesUpdateRequest struct {
	Root        string          `json:"root"`
	Preferences json.RawMessage `json:"preferences"`
}

// UpdateRunToolPreferences asks Rust Core to plan replacing only
// toolchain.preferences in the workspace's local Run layer
// (.lithe/run/local.yaml, migrating legacy local.json when present) without
// mutating unrelated metadata or legacy defaults. Core reads the local layer
// and writes nothing; the host applies the returned RunConfigChange entries
// transactionally against their optimistic base hashes.
func (c *Client) UpdateRunToolPreferences(ctx context.Context, root string, preferences json.RawMessage) ([]RunConfigChange, error) {
	const command = "runConfig.updateToolPreferences"
	prefs := preferences
	if len(bytes.TrimSpace(prefs)) == 0 {
		prefs = json.RawMessage("null")
	}
	var result struct {
		Changes []RunConfigChange `json:"changes"`
	}
	if err := c.Execute(ctx, command, RunToolPreferencesUpdateRequest{
		Root:        root,
		Preferences: prefs,
	}, &result); err != nil {
		return nil, err
	}
	if result.Changes == nil {
		return nil, newParseError(command, "runConfig.updateToolPreferences returned no changes array", "")
	}
	for i, change := range result.Changes {
		if change.Path == "" {
			return nil, newParseError(command, fmt.Sprintf("runConfig.updateToolPreferences returned an empty change path at index %d", i), "")
		}
	}
	return nonNil(result.Changes), nil
}
