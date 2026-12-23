package core

import (
	"context"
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
