package settingswindow

import (
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// The terminal cursor shapes Values.TerminalCursorShape holds. The empty string is the block a
// terminal starts with.
const (
	CursorShapeBlock     = ""
	CursorShapeBar       = "bar"
	CursorShapeUnderline = "underline"
)

// The terminal cursor thicknesses Values.TerminalCursorThickness holds. The empty string is
// the normal thickness.
const (
	CursorThicknessThin   = "thin"
	CursorThicknessNormal = ""
	CursorThicknessThick  = "thick"
)

var (
	cursorShapeChoices     = []string{CursorShapeBlock, CursorShapeBar, CursorShapeUnderline}
	cursorThicknessChoices = []string{CursorThicknessThin, CursorThicknessNormal, CursorThicknessThick}
)

// cursorCard is the Terminal page's cursor setting: the shape the cursor takes until a
// program asks for its own, and how thick a bar or an underline draws. The thickness stays
// open with the block chosen, as it is also the thickness of a bar or an underline a program
// asks for. Open terminals take a change at their next paint.
func (w *window) cursorCard() {
	language := w.marketLanguage()
	prefs, ok := w.resolveWorkbenchPreferences(w.storedWorkbenchPreferences())
	if !ok {
		return
	}
	shape, thickness := prefs.TerminalCursorShape.Value, prefs.TerminalCursorThickness.Value
	shapeTitle := i18n.Shared(language, "desktop.settings.terminal.cursorShape")
	thicknessTitle := i18n.Shared(language, "desktop.settings.terminal.cursorThickness")
	w.card(i18n.Shared(language, "desktop.settings.terminal.cursor"), i18n.Shared(language, "desktop.settings.terminal.cursorHelp"), func() {
		w.settingsRow(shapeTitle, "", func() {
			ui.Part("cursor-shape")
			if ui.Select(&shape, cursorShapeChoices, func(choice string) string {
				switch choice {
				case CursorShapeBar:
					return i18n.Shared(language, "desktop.settings.terminal.cursorShapeBar")
				case CursorShapeUnderline:
					return i18n.Shared(language, "desktop.settings.terminal.cursorShapeUnderline")
				}
				return i18n.Shared(language, "desktop.settings.terminal.cursorShapeBlock")
			}).Width(selectWidth).Label(shapeTitle).Changed() {
				w.setTerminalCursor(shape, thickness, false)
			}
		})
		w.settingsRow(thicknessTitle, "", func() {
			ui.Part("cursor-thickness")
			if ui.Select(&thickness, cursorThicknessChoices, func(choice string) string {
				switch choice {
				case CursorThicknessThin:
					return i18n.Shared(language, "desktop.settings.terminal.cursorThin")
				case CursorThicknessThick:
					return i18n.Shared(language, "desktop.settings.terminal.cursorThick")
				}
				return i18n.Shared(language, "desktop.settings.terminal.cursorNormal")
			}).Width(selectWidth).Label(thicknessTitle).Changed() {
				w.setTerminalCursor(shape, thickness, false)
			}
		})
	})
}

// setTerminalCursor stores the cursor chosen and hands it to the settings owner.
// A forced reset clears unknown stored values that already display as the default.
func (w *window) setTerminalCursor(shape, thickness string, force bool) {
	if w.sess.finished.Load() {
		return
	}
	stored := w.storedWorkbenchPreferences()
	current, ok := w.resolveWorkbenchPreferences(stored)
	if !ok {
		return
	}
	stored.TerminalCursorShape, stored.TerminalCursorThickness = shape, thickness
	next, ok := w.resolveWorkbenchPreferences(stored)
	if !ok || (!force && current.TerminalCursorShape == next.TerminalCursorShape && current.TerminalCursorThickness == next.TerminalCursorThickness) {
		return
	}
	shape, thickness = next.TerminalCursorShape.Value, next.TerminalCursorThickness.Value
	w.sess.values.TerminalCursorShape, w.sess.values.TerminalCursorThickness = shape, thickness
	if w.ctrl.opts.SetTerminalCursor != nil {
		w.ctrl.opts.SetTerminalCursor(shape, thickness)
	}
}
