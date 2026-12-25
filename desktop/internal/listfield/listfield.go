// Package listfield handles the keys of a search field above a list: Up and Down move through
// the list, and the rest of what the keyboard does stays with the field.
package listfield

import (
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Key takes a key before the list does. input is the field's native input, nil while it has
// none. Keys of an input method stay with it, and modified Up and Down move the caret or extend
// the selection to the field's start and end, which NavigationKeys would keep from the field.
// When stop is true event is answered with result; otherwise it is the list's.
func Key(input *app.TextInput, event gfx.KeyEvent) (result gfx.EventResult, stop bool) {
	if event.Release {
		return gfx.EventResult{}, true
	}
	if input != nil && input.Editor != nil {
		if input.Editor.CompositionActive() {
			return gfx.EventResult{}, true
		}
		if event.Modifiers != 0 && (event.Key == gfx.KeyUp || event.Key == gfx.KeyDown) {
			if !movesCaret(event.Modifiers &^ gfx.ModifierShift) {
				return gfx.EventResult{}, true
			}
			target := 0
			if event.Key == gfx.KeyDown {
				target = input.Editor.RuneCount()
			}
			input.Editor.MoveTo(target, event.Modifiers&gfx.ModifierShift != 0)
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
	}
	return gfx.EventResult{}, event.Modifiers != 0
}

// movesCaret reports whether an arrow with modifiers, Shift aside, moves the caret of a
// single-line field to its start or end on this system.
func movesCaret(modifiers gfx.Modifiers) bool {
	if runtime.GOOS == "darwin" {
		return modifiers == 0 || modifiers == gfx.ModifierMeta || modifiers == gfx.ModifierAlt
	}
	return modifiers == 0 || modifiers == gfx.ModifierControl
}
