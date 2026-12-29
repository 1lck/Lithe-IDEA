package workbench

import (
	"maps"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
)

// Keep only the current window's presentation. Large imported keymaps still
// work: the limits bound what we retain, never what the user can invoke.
const (
	maxShortcutHints = 64
	maxWindowKeys    = 512
)

type shortcutPresentation struct {
	text       *i18n.Messages
	language   i18n.Language
	revision   uint64
	overrides  shortcuts.Overrides
	hints      map[string]*shortcutHint
	keys       []windowKey
	declaring  bool
	uncached   bool
	streamKeys bool
}

type shortcutHint struct {
	keys, withGesture string
	label, tooltip    string
}

// Only store the static registration. Focus, Vim ownership and the active
// debug session are evaluated at the original point in every declaration.
type windowKey struct {
	id, name  string
	modifiers gfx.Modifiers
}

// Compare the overrides once per declaration, not once per button. A change
// to another command can take away a default; an explicit empty entry also
// differs from a missing one. Snapshot the slices to detect in-place edits.
func (a *App) prepareShortcutUI() {
	c := &a.shortcutUI
	o := a.settings.Keymap
	revision, language := shortcuts.CatalogRevision(), a.language()
	if !c.uncached && c.revision == revision && c.text == a.text && c.language == language && maps.EqualFunc(c.overrides, o, slices.Equal[[]string]) {
		return
	}
	*c = shortcutPresentation{revision: revision, text: a.text, language: language}
	if len(o) > maxWindowKeys {
		c.uncached = true
		return
	}
	if len(o) != 0 {
		count := 0
		for _, keys := range o {
			count += len(keys)
		}
		if count > maxWindowKeys {
			c.uncached = true
			return
		}
		c.overrides = make(shortcuts.Overrides, len(o))
		for id, keys := range o {
			c.overrides[id] = slices.Clone(keys)
		}
	}
}

// Cache one caption per command, not every spelling it has ever had. Reading
// the bare keys for a menu must not evict the tooltip of the same button.
func (a *App) shortcutHint(id string) *shortcutHint {
	c := &a.shortcutUI
	if !c.declaring {
		a.prepareShortcutUI()
	}
	if hint := c.hints[id]; hint != nil {
		return hint
	}
	keys := a.settings.Keymap.Label(a.text, id)
	hint := &shortcutHint{keys: keys, withGesture: keys}
	if action, ok := shortcuts.Find(id); ok {
		if gesture := action.GestureText(a.text); gesture != "" {
			hint.withGesture = gesture + "  " + keys
		}
	}
	if !c.uncached {
		if c.hints == nil {
			c.hints = make(map[string]*shortcutHint)
		} else if len(c.hints) == maxShortcutHints {
			clear(c.hints)
		}
		c.hints[id] = hint
	}
	return hint
}

// Yield in catalog order, including every binding on the first paint. When
// the cache fills, continue streaming the remaining bindings without saving.
func (a *App) windowKeys(yield func(windowKey) bool) {
	c := &a.shortcutUI
	if c.keys != nil {
		for _, k := range c.keys {
			if !yield(k) {
				return
			}
		}
		return
	}
	var keys []windowKey
	keep := !c.uncached && !c.streamKeys
	if keep {
		keys = make([]windowKey, 0, 48)
	}
	for action := range shortcuts.Actions {
		if action.ID == shortcuts.OpenSelected {
			continue // The project tree and search results bind this on their elements.
		}
		mouseOnly := shortcuts.IsEditorAction(action.ID) || action.ID == shortcuts.NavigateBack || action.ID == shortcuts.NavigateForward
		for _, chord := range a.settings.Keymap.Effective(action) {
			if mouseOnly && !chord.IsMouse() {
				continue
			}
			k := windowKey{id: action.ID, name: chord.Name(), modifiers: chord.Modifiers}
			if !yield(k) {
				return
			}
			if keep && len(keys) == maxWindowKeys {
				keep = false
				c.streamKeys = true
			}
			if keep {
				keys = append(keys, k)
			}
		}
	}
	if keep {
		c.keys = keys
	}
}
