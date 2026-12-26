package termview

import (
	"runtime"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// zoomTrackpadUnit is how far a precise (trackpad) primary+wheel gesture must travel,
// in logical pixels, to change the terminal font size by one point (ported from motty
// c68a93b0).
const zoomTrackpadUnit = float32(60)

// clipboardPlatform is the platform whose clipboard chords are in force: runtime.GOOS,
// named here so the tests can read the keyboard of a platform the test is not running on.
var clipboardPlatform = runtime.GOOS

// clipboardAction is what a clipboard chord asks of the terminal.
type clipboardAction uint8

const (
	clipboardNone clipboardAction = iota
	clipboardCopy
	clipboardPaste
	// clipboardCopyIfSelected is Windows' plain Control+C: it copies when text is selected and
	// otherwise reaches the program, which may take it as an interrupt.
	clipboardCopyIfSelected
)

// clipboardChord says whether a key event is one of the terminal's clipboard chords. The
// chords differ by platform because the plain Control chords belong to the program: on
// macOS Command is free for the terminal, elsewhere Control+Shift is the convention.
// Shift+Insert and Control+Insert are the classic aliases every terminal honors on every
// platform. Both Text spellings of the letter are accepted, since a platform may report
// the shifted one for a chord that holds Shift.
func clipboardChord(event gfx.KeyEvent, options Options) clipboardAction {
	switch event.Key {
	case gfx.KeyInsert:
		switch event.Modifiers {
		case gfx.ModifierShift:
			return clipboardPaste
		case gfx.ModifierControl:
			return clipboardCopy
		}
		return clipboardNone
	case gfx.KeyUnknown:
		// A printable chord: Text holds its character without the modifiers.
	default:
		return clipboardNone
	}
	if clipboardPlatform == "windows" && event.Modifiers == gfx.ModifierControl && strings.EqualFold(event.Text, "c") {
		return clipboardCopyIfSelected
	}
	if clipboardPlatform != "darwin" && event.Modifiers == gfx.ModifierControl && strings.EqualFold(event.Text, "v") && !options.CtrlVSendsToProgram {
		return clipboardPaste
	}
	if event.Modifiers != ChordModifiers() {
		return clipboardNone
	}
	switch {
	case strings.EqualFold(event.Text, "c"):
		return clipboardCopy
	case strings.EqualFold(event.Text, "v"):
		return clipboardPaste
	}
	return clipboardNone
}

func ChordModifiers() gfx.Modifiers {
	if clipboardPlatform == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl | gfx.ModifierShift
}

// Shortcut handles only workbench commands. Unclaimed events go directly
// to the provider; never also register a second keyboard or IME encoder.
func (v *View) Shortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Release || !v.Owns(event.Target) {
		return gfx.EventResult{}, false
	}
	switch action := clipboardChord(event, v.options); action {
	case clipboardCopy, clipboardCopyIfSelected:
		text := v.SelectionText()
		if action == clipboardCopyIfSelected && text == "" {
			return gfx.EventResult{}, false
		}
		return gfx.EventResult{Handled: true, ClipboardText: text}, true
	case clipboardPaste:
		v.selectedSnapshot = ""
		v.PasteClipboard()
		return gfx.EventResult{Handled: true}, true
	default:
		v.selectedSnapshot = ""
	}
	return gfx.EventResult{}, false
}

// Key is for the host's ended-session affordance only.
func (v *View) Key(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if !event.Release && event.Target == v.cfg.HitID && event.Key == gfx.KeyEnter && v.Restart() {
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return v.Shortcut(event)
}

// Scroll handles only an unclaimed workbench zoom gesture. The provider's
// own control has priority, including mouse-reporting applications.
func (v *View) Scroll(event gfx.ScrollEvent) (gfx.EventResult, bool) {
	if v.cfg.Zoom != nil && !event.Target.IsZero() && (event.Target == v.cfg.HitID || event.Target == v.control) && event.Modifiers&keymap.Primary != 0 && event.Modifiers&gfx.ModifierShift == 0 {
		return v.zoomScroll(event), true
	}
	return gfx.EventResult{}, false
}

// zoomScroll turns a primary-modifier wheel or trackpad scroll into a font-size step,
// matching Motty c68a93b0: a classic wheel moves one point per notch, and a precise
// trackpad gesture accumulates until it reaches zoomTrackpadUnit so the size never races
// ahead of the fingers. Scrolling up (negative DeltaY) enlarges the text.
func (v *View) zoomScroll(event gfx.ScrollEvent) gfx.EventResult {
	steps := 0
	if event.Precise {
		v.zoomWheel += -event.DeltaY / zoomTrackpadUnit
		steps = int(v.zoomWheel)
		v.zoomWheel -= float32(steps)
	} else if event.DeltaY != 0 {
		steps = 1
		if event.DeltaY > 0 {
			steps = -1
		}
	}
	if steps == 0 {
		return gfx.EventResult{Handled: true}
	}
	v.cfg.Zoom(steps)
	return gfx.EventResult{Handled: true, Repaint: true}
}
