package workbench

import (
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// terminalZoomSaveDelay is how long the terminal font size holds still after the last
// primary+wheel step before it is written to settingsFile, so a burst of wheeling saves
// once (ported from motty c68a93b0).
const terminalZoomSaveDelay = 400 * time.Millisecond

// terminalZoomState holds the debounced save timer for primary+wheel terminal font zoom.
// All methods run on the window thread; after is replaced in tests for deterministic
// firing without real-time sleeps.
type terminalZoomState struct {
	timer   *time.Timer
	after   func(time.Duration, func()) *time.Timer
	pending bool
	gen     uint64
}

// terminalStoredFont returns the normalized font entry currently governing
// fontprefs.Terminal, preserving unset/automatic fields (empty Family, zero LineSpacing)
// instead of freezing resolved defaults.
func terminalStoredFont(fonts []fontprefs.Font) fontprefs.Font {
	for _, font := range fontprefs.Normalize(fonts) {
		if slices.Contains(font.Scopes, fontprefs.Terminal) {
			return font
		}
	}
	return fontprefs.Font{Size: fontprefs.DefaultSize, Scopes: []fontprefs.Scope{fontprefs.Terminal}}
}

// terminalFontSize returns the font size, in points, currently configured for the
// terminal scope.
func (a *App) terminalFontSize() float32 {
	return terminalStoredFont(a.settings.Fonts).Size
}

// applyTerminalFontSize steps the terminal font size by delta points, or resets it to
// fontprefs.DefaultSize when reset is true, keeping the terminal's family, line spacing
// and ligatures intact and leaving editor and output fonts untouched. It applies the
// change in memory at once and reports whether the stored font list changed; callers
// choose whether to save immediately or debounce.
func (a *App) applyTerminalFontSize(delta int, reset bool) bool {
	current := terminalStoredFont(a.settings.Fonts)
	target := current.Size + float32(delta)
	if reset {
		target = fontprefs.DefaultSize
	}
	// Guard below-zero targets before ClampSize, which treats <= 0 as DefaultSize.
	if target < fontprefs.MinSize {
		target = fontprefs.MinSize
	}
	next := current
	next.Size = fontprefs.ClampSize(target)
	updated := fontprefs.Assign(a.settings.Fonts, []fontprefs.Scope{fontprefs.Terminal}, next)
	if fontprefs.Equal(updated, a.settings.Fonts) {
		return false
	}
	if fontprefs.Equal(updated, fontprefs.Default()) {
		updated = nil
	}
	a.settings.Fonts = updated
	a.applyFonts()
	return true
}

// zoomTerminal changes the terminal font size from a keyboard shortcut, context menu
// item or command and persists the change immediately.
func (a *App) zoomTerminal(delta int, reset bool) {
	a.stopTerminalZoomSave()
	if a.applyTerminalFontSize(delta, reset) {
		a.saveSettings()
	}
}

// zoomTerminalWheel changes the terminal font size from a primary+wheel gesture: the new
// size takes effect on the next paint and its disk write waits until the gesture settles.
func (a *App) zoomTerminalWheel(delta int) {
	if a.applyTerminalFontSize(delta, false) {
		a.scheduleTerminalZoomSave()
	}
}

// scheduleTerminalZoomSave writes the wheel's font-size change once the gesture settles.
// Each step re-arms one timer so a burst saves once.
func (a *App) scheduleTerminalZoomSave() {
	if a.termZoom.timer != nil {
		a.termZoom.timer.Stop()
	}
	a.termZoom.pending = true
	a.termZoom.gen++
	gen := a.termZoom.gen
	after := a.termZoom.after
	if after == nil {
		after = time.AfterFunc
	}
	a.termZoom.timer = after(terminalZoomSaveDelay, func() {
		a.post(func(a *App) {
			if a.termZoom.gen != gen || !a.termZoom.pending {
				return
			}
			a.termZoom.timer = nil
			a.termZoom.pending = false
			a.saveSettings()
		})
	})
}

// flushTerminalZoomSave cancels a pending wheel timer and saves immediately if a wheel
// zoom had not yet been written to disk, so closing a project or window keeps the size.
func (a *App) flushTerminalZoomSave() {
	pending := a.termZoom.pending
	a.stopTerminalZoomSave()
	if pending {
		a.saveSettings()
	}
}

// stopTerminalZoomSave cancels any pending wheel save timer without writing.
func (a *App) stopTerminalZoomSave() {
	if a.termZoom.timer != nil {
		a.termZoom.timer.Stop()
		a.termZoom.timer = nil
	}
	a.termZoom.pending = false
	a.termZoom.gen++
}

// terminalZoomShortcuts declares the focused terminal's font-size chords on box, taking
// precedence over window-level editor folding chords (Primary+= / Primary+- /
// Primary+Shift+=) while the terminal has keyboard focus. All chords are declared
// unconditionally on every paint so Viva keeps each binding registered.
func (a *App) terminalZoomShortcuts(c ui.C, box ui.Box) {
	primary := primaryModifier()
	zoomIn := box.Shortcut(primary, "=")
	zoomIn = box.Shortcut(primary, "+") || zoomIn
	zoomIn = box.Shortcut(primary|gfx.ModifierShift, "+") || zoomIn
	zoomIn = box.Shortcut(primary|gfx.ModifierShift, "=") || zoomIn
	zoomOut := box.Shortcut(primary, "-")
	zoomReset := box.Shortcut(primary, "0")
	switch {
	case zoomIn:
		c.After(func() {
			a.performed("terminal.zoomIn", surfaceShortcut)
			a.zoomTerminal(1, false)
		})
	case zoomOut:
		c.After(func() {
			a.performed("terminal.zoomOut", surfaceShortcut)
			a.zoomTerminal(-1, false)
		})
	case zoomReset:
		c.After(func() {
			a.performed("terminal.zoomReset", surfaceShortcut)
			a.zoomTerminal(0, true)
		})
	}
}
