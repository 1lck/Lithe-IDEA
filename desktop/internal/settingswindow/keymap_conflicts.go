package settingswindow

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/keymap"
)

// keymapConflictEncode encodes chord in the format accepted by Core's keymap.analyzeConflicts.
// Viva's Chord.Name emits a literal space (" ") for Space, which Core's whitespace splitter
// would reject as an empty key, so Space is written as "space".
func keymapConflictEncode(c keymap.Chord) string {
	encoded := shortcuts.Encode(c)
	if c.Char == ' ' {
		return strings.TrimSuffix(encoded, " ") + "space"
	}
	return encoded
}

// keymapConflictKey matches Core's canonical key string produced by parse_step for chord.
func keymapConflictKey(c keymap.Chord) string {
	return strings.ToLower(keymapConflictEncode(c))
}

// keymapConflictLayers builds the two-layer request for Core keymap.analyzeConflicts:
// layer 0 holds all currently effective catalog bindings; layer 1 replaces actionID with
// the candidate chords being recorded or restored.
func keymapConflictLayers(actionID string, keys shortcuts.Overrides, candidates []keymap.Chord) []core.KeymapBindingLayer {
	catalog := shortcuts.All()
	base := make([]core.KeymapBindingEntry, 0, len(catalog))
	for _, action := range catalog {
		for _, chord := range keys.Effective(action) {
			base = append(base, core.KeymapBindingEntry{
				Command: action.ID,
				Key:     keymapConflictEncode(chord),
			})
		}
	}
	override := core.KeymapBindingLayer{}
	if len(candidates) == 0 {
		override.DisabledCommands = []string{actionID}
	} else {
		override.Entries = make([]core.KeymapBindingEntry, 0, len(candidates))
		for _, chord := range candidates {
			override.Entries = append(override.Entries, core.KeymapBindingEntry{
				Command: actionID,
				Key:     keymapConflictEncode(chord),
			})
		}
	}
	return []core.KeymapBindingLayer{{Entries: base}, override}
}

func firstConflictingOwner(commands []string, actionID string) (string, bool) {
	fallback := ""
	for _, id := range commands {
		if id == actionID {
			continue
		}
		if _, ok := shortcuts.Find(id); ok {
			return id, true
		}
		if fallback == "" {
			fallback = id
		}
	}
	return fallback, fallback != ""
}

// checkKeymapConflict delegates conflict checking for candidate chords of action to Rust Core
// (keymap.analyzeConflicts). On analyzer failure or invalid candidate binding, it fails closed,
// reports "keymap_conflicts" via Options.SettingsError, and returns a localized message.
func (w *window) checkKeymapConflict(action shortcuts.Action, keys shortcuts.Overrides, candidates []keymap.Chord) (string, bool) {
	if len(candidates) == 0 {
		return "", false
	}
	analyze := w.keymap.analyzeConflicts
	if analyze == nil {
		analyze = core.NewClient().AnalyzeKeymapConflicts
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := analyze(ctx, core.KeymapAnalyzeConflictsRequest{
		Platform: core.KeymapBindingPlatform(),
		Layers:   keymapConflictLayers(action.ID, keys, candidates),
	})
	if err != nil {
		w.reportEssentialsFailure("keymap_conflicts", err)
		return i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.failed"), true
	}
	for _, inv := range response.Invalid {
		if inv.Command == action.ID {
			w.reportEssentialsFailure("keymap_conflicts", fmt.Errorf("invalid keymap binding %q (%s)", inv.Key, inv.Code))
			return i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.failed"), true
		}
	}
	ownersByKey := make(map[string]string)
	firstAnyOwner := ""
	for _, conflict := range response.Conflicts {
		if conflict.When != nil || !slices.Contains(conflict.Commands, action.ID) {
			continue
		}
		ownerID, ok := firstConflictingOwner(conflict.Commands, action.ID)
		if !ok {
			continue
		}
		if _, exists := ownersByKey[conflict.Key]; !exists {
			ownersByKey[conflict.Key] = ownerID
		}
		if firstAnyOwner == "" {
			firstAnyOwner = ownerID
		}
	}
	if len(ownersByKey) == 0 {
		return "", false
	}
	ownerTitle := func(id string) string {
		if owner, ok := shortcuts.Find(id); ok {
			return owner.Title(w.text)
		}
		return id
	}
	for _, chord := range candidates {
		if ownerID, ok := ownersByKey[keymapConflictKey(chord)]; ok {
			return w.text.Keymap.Conflict(shortcuts.Text(w.text, chord), ownerTitle(ownerID)), true
		}
	}
	// Fail closed if Core reported a conflict for action.ID under a canonical key spelling
	// that did not match any candidate string above.
	return w.text.Keymap.Conflict(shortcuts.Text(w.text, candidates[0]), ownerTitle(firstAnyOwner)), true
}
