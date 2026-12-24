package core

import (
	"context"
	"encoding/json"
	"fmt"
)

// KeymapImportShortcut is one portable key-press shortcut passed to or returned
// by keymap.planImportBindings. Modifiers are lowercase names ("control", "alt",
// "shift", "meta").
type KeymapImportShortcut struct {
	Key       string   `json:"key"`
	Modifiers []string `json:"modifiers"`
}

// KeymapImportCurrentBindings describes one action in the host's catalog and
// its effective key-press bindings. Non-key-press bindings stay in the host.
type KeymapImportCurrentBindings struct {
	CommandID  string                 `json:"commandID"`
	Customized bool                   `json:"customized"`
	Keys       []KeymapImportShortcut `json:"keys"`
}

// KeymapImportCommandBindings assigns key-press bindings to one catalog action.
type KeymapImportCommandBindings struct {
	CommandID string                 `json:"commandID"`
	Keys      []KeymapImportShortcut `json:"keys"`
}

// KeymapImportIncoming wraps the validated incoming bindings for an import plan.
type KeymapImportIncoming struct {
	Bindings []KeymapImportCommandBindings `json:"bindings"`
}

// KeymapImportPlanRequest is the payload of keymap.planImportBindings.
type KeymapImportPlanRequest struct {
	Current  []KeymapImportCurrentBindings `json:"current"`
	Incoming KeymapImportIncoming          `json:"incoming"`
}

// KeymapImportConflict reports a collision between an imported action and either
// another imported action or a user-customized owner.
type KeymapImportConflict struct {
	CommandID string               `json:"commandID"`
	OwnerID   string               `json:"ownerID"`
	Key       KeymapImportShortcut `json:"key"`
}

// KeymapImportPlan is the deterministic result of keymap.planImportBindings.
// When Conflicts is non-empty, Displaced is always empty to avoid partial plans.
type KeymapImportPlan struct {
	Displaced []KeymapImportCommandBindings `json:"displaced"`
	Conflicts []KeymapImportConflict        `json:"conflicts"`
}

func cloneImportShortcuts(keys []KeymapImportShortcut) []KeymapImportShortcut {
	out := make([]KeymapImportShortcut, len(keys))
	for i, key := range keys {
		mods := make([]string, len(key.Modifiers))
		copy(mods, key.Modifiers)
		out[i] = KeymapImportShortcut{Key: key.Key, Modifiers: mods}
	}
	return out
}

// PlanKeymapImportBindings delegates shortcut import conflict detection and
// default-key displacement to Rust Core's pure payload command
// keymap.planImportBindings.
func (c *Client) PlanKeymapImportBindings(ctx context.Context, request KeymapImportPlanRequest) (KeymapImportPlan, error) {
	const command = "keymap.planImportBindings"
	current := make([]KeymapImportCurrentBindings, len(request.Current))
	for i, entry := range request.Current {
		current[i] = KeymapImportCurrentBindings{
			CommandID:  entry.CommandID,
			Customized: entry.Customized,
			Keys:       cloneImportShortcuts(entry.Keys),
		}
	}
	incoming := make([]KeymapImportCommandBindings, len(request.Incoming.Bindings))
	for i, entry := range request.Incoming.Bindings {
		incoming[i] = KeymapImportCommandBindings{
			CommandID: entry.CommandID,
			Keys:      cloneImportShortcuts(entry.Keys),
		}
	}
	normalized := KeymapImportPlanRequest{
		Current:  current,
		Incoming: KeymapImportIncoming{Bindings: incoming},
	}
	var plan KeymapImportPlan
	if err := c.Execute(ctx, command, normalized, &plan); err != nil {
		return KeymapImportPlan{}, err
	}
	plan.Displaced = nonNil(plan.Displaced)
	plan.Conflicts = nonNil(plan.Conflicts)
	if len(plan.Conflicts) > 0 && len(plan.Displaced) > 0 {
		return KeymapImportPlan{}, newParseError(command, "keymap.planImportBindings returned both conflicts and displacements", "")
	}
	for i := range plan.Displaced {
		entry := &plan.Displaced[i]
		if entry.CommandID == "" || len(entry.Keys) == 0 {
			return KeymapImportPlan{}, newParseError(command, fmt.Sprintf("keymap.planImportBindings returned invalid displaced entry %d", i), "")
		}
		for j := range entry.Keys {
			if entry.Keys[j].Key == "" {
				return KeymapImportPlan{}, newParseError(command, fmt.Sprintf("keymap.planImportBindings returned empty displaced key for %q", entry.CommandID), "")
			}
			entry.Keys[j].Modifiers = nonNil(entry.Keys[j].Modifiers)
		}
	}
	for i := range plan.Conflicts {
		entry := &plan.Conflicts[i]
		if entry.CommandID == "" || entry.OwnerID == "" || entry.Key.Key == "" {
			return KeymapImportPlan{}, newParseError(command, fmt.Sprintf("keymap.planImportBindings returned invalid conflict entry %d", i), "")
		}
		entry.Key.Modifiers = nonNil(entry.Key.Modifiers)
	}
	return plan, nil
}

// KeymapImportRecognitionProbe is one metadata-only probe returned by
// keymap.planImportSources.
type KeymapImportRecognitionProbe struct {
	Kind       string   `json:"kind"`
	Path       string   `json:"path,omitempty"`
	Base       string   `json:"base,omitempty"`
	Components []string `json:"components,omitempty"`
}

// KeymapImportInputSelector is one relative file or directory selector returned
// by keymap.planImportSources.
type KeymapImportInputSelector struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Extension string `json:"extension,omitempty"`
}

// KeymapImportSourceLimits bounds the native I/O performed for a shortcut
// import provider snapshot.
type KeymapImportSourceLimits struct {
	Selectors        int `json:"selectors"`
	Probes           int `json:"probes"`
	Files            int `json:"files"`
	FileBytes        int `json:"fileBytes"`
	TotalBytes       int `json:"totalBytes"`
	ChunkBytes       int `json:"chunkBytes"`
	DirectoryEntries int `json:"directoryEntries"`
	DirectoryMatches int `json:"directoryMatches"`
}

// KeymapImportSourcePlan is the validated source plan returned by
// keymap.planImportSources for one declared provider.
type KeymapImportSourcePlan struct {
	Inputs      []KeymapImportInputSelector    `json:"inputs"`
	Recognition []KeymapImportRecognitionProbe `json:"recognition"`
	Limits      KeymapImportSourceLimits       `json:"limits"`
}

// PlanKeymapImportSources validates manifest and returns the declared inputs,
// recognition probes, and I/O limits for providerID via Core's pure payload
// command keymap.planImportSources.
func (c *Client) PlanKeymapImportSources(ctx context.Context, manifest json.RawMessage, providerID string) (KeymapImportSourcePlan, error) {
	const command = "keymap.planImportSources"
	rawManifest := manifest
	if len(rawManifest) == 0 {
		rawManifest = json.RawMessage("null")
	}
	var plan KeymapImportSourcePlan
	if err := c.Execute(ctx, command, struct {
		Manifest   json.RawMessage `json:"manifest"`
		ProviderID string          `json:"providerID"`
	}{Manifest: rawManifest, ProviderID: providerID}, &plan); err != nil {
		return KeymapImportSourcePlan{}, err
	}
	plan.Inputs = nonNil(plan.Inputs)
	plan.Recognition = nonNil(plan.Recognition)
	if len(plan.Inputs) == 0 || len(plan.Recognition) == 0 {
		return KeymapImportSourcePlan{}, newParseError(command, "keymap.planImportSources returned empty inputs or recognition probes", "")
	}
	for i := range plan.Recognition {
		if plan.Recognition[i].Kind == "root" {
			plan.Recognition[i].Components = nonNil(plan.Recognition[i].Components)
		}
	}
	limits := plan.Limits
	if limits.Selectors <= 0 || limits.Probes <= 0 || limits.Files <= 0 ||
		limits.FileBytes <= 0 || limits.TotalBytes <= 0 || limits.ChunkBytes <= 0 ||
		limits.DirectoryEntries <= 0 || limits.DirectoryMatches <= 0 {
		return KeymapImportSourcePlan{}, newParseError(command, "keymap.planImportSources returned non-positive limits", "")
	}
	return plan, nil
}

// DecodeKeymapImport validates an untrusted shortcut import provider reply
// against the host's catalog command IDs via Core's pure payload command
// keymap.decodeImport.
func (c *Client) DecodeKeymapImport(ctx context.Context, commandIDs []string, reply json.RawMessage) (KeymapImportIncoming, error) {
	const command = "keymap.decodeImport"
	rawReply := reply
	if len(rawReply) == 0 {
		rawReply = json.RawMessage("null")
	}
	var out KeymapImportIncoming
	if err := c.Execute(ctx, command, struct {
		CommandIDs []string        `json:"commandIDs"`
		Reply      json.RawMessage `json:"reply"`
	}{CommandIDs: nonNil(commandIDs), Reply: rawReply}, &out); err != nil {
		return KeymapImportIncoming{}, err
	}
	out.Bindings = nonNil(out.Bindings)
	for i := range out.Bindings {
		entry := &out.Bindings[i]
		if entry.CommandID == "" {
			return KeymapImportIncoming{}, newParseError(command, fmt.Sprintf("keymap.decodeImport returned invalid binding entry %d", i), "")
		}
		entry.Keys = nonNil(entry.Keys)
		for j := range entry.Keys {
			if entry.Keys[j].Key == "" {
				return KeymapImportIncoming{}, newParseError(command, fmt.Sprintf("keymap.decodeImport returned empty key for %q", entry.CommandID), "")
			}
			entry.Keys[j].Modifiers = nonNil(entry.Keys[j].Modifiers)
		}
	}
	return out, nil
}
