package workbench

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// pickerFieldModifierKey preserves IME composition and restores modified Up/Down caret and
// selection movement for searchable pickers whose OnKey enables NavigationKeys. When stop is true,
// the caller must return result without running list navigation.
func (a *App) pickerFieldModifierKey(fieldID gfx.ID, event gfx.KeyEvent) (result gfx.EventResult, stop bool) {
	if event.Release {
		return gfx.EventResult{}, true
	}
	if !fieldID.IsZero() && a.root != nil {
		if input := a.root.TextInput(app.TextInputContext{ID: fieldID}); input != nil && input.Editor != nil {
			if input.Editor.CompositionActive() {
				return gfx.EventResult{}, true
			}
			// NavigationKeys bypasses native editing even for modified arrows.
			if event.Modifiers != 0 && (event.Key == gfx.KeyUp || event.Key == gfx.KeyDown) {
				base := event.Modifiers &^ gfx.ModifierShift
				primary := primaryModifier()
				if base != 0 && base != primary && !(primary == gfx.ModifierMeta && base == gfx.ModifierAlt) {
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
	}
	if event.Modifiers != 0 {
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{}, false
}
