package termview

import (
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// wheelStepLimit caps how many wheel reports, or arrow keys standing in for them, one
// scroll event sends. A fast flick can carry dozens of lines, and a program that is busy
// would take them all as a burst of scrolling long after the wheel stopped.
const wheelStepLimit = 5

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

// Key encodes a key the text system left to the application, and sends it to the shell. The
// second result is false for a key of another target. A named key arrives here; a printable
// character arrives as text (see terminalText), except while a program has negotiated the
// kitty keyboard protocol or win32-input-mode, when Viva delivers the whole keyboard as
// presses and releases.
func (v *View) Key(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target != v.cfg.HitID {
		return gfx.EventResult{}, false
	}
	handled := gfx.EventResult{Handled: true}
	action := clipboardChord(event, v.options)
	if action == clipboardCopyIfSelected && !v.selection.selected {
		// Nothing to copy: the key is the program's, as it is on every other press.
		action = clipboardNone
	}
	if action != clipboardNone {
		// The window's shortcut hook normally takes the lettered chords first. The named
		// Insert keys never reach it, and a lettered chord it let through also ends here,
		// rather than reaching the program as a key it never asked for. The release of a
		// chord is swallowed with its press.
		if event.Release {
			return handled, true
		}
		if action == clipboardCopy || action == clipboardCopyIfSelected {
			return v.copySelection(), true
		}
		v.paste()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	modes := v.screen.Modes()
	flags := v.screen.KeyboardFlags()
	if v.preedit.Composing && event.Key == gfx.KeyEnter && event.Modifiers == 0 && !modes.AltScreen {
		// The input method used this Enter to commit its composition, which the text
		// system reports on its own; sent as well, it would end the line the composition
		// went into.
		return handled, true
	}
	if event.Modifiers&gfx.ModifierMeta != 0 && !event.Key.IsModifier() {
		if letter, ok := term.CommandLineEdit(event.Key, event.Modifiers); ok && runtime.GOOS == "darwin" && flags == 0 {
			// Command+Left, Command+Right and Command+Backspace are line edits before a
			// program negotiates a keyboard protocol. Shells read the Control letters
			// directly; full-screen programs (vim, less) have their own meaning for
			// Ctrl+A/E/U, so they get Home and End instead.
			switch {
			case !modes.AltScreen:
				event.Key, event.Modifiers, event.Text, event.Typed = gfx.KeyUnknown, gfx.ModifierControl, letter, ""
			case event.Key == gfx.KeyLeft:
				event.Key, event.Modifiers, event.Text, event.Typed = gfx.KeyHome, 0, "", ""
			case event.Key == gfx.KeyRight:
				event.Key, event.Modifiers, event.Text, event.Typed = gfx.KeyEnd, 0, "", ""
			default:
				return handled, true
			}
		} else if flags == 0 {
			// A Command chord the window did not claim is still not the program's: it
			// never asked for a Super key. Once it negotiated kitty keyboard reports it
			// did, and the chord is forwarded below.
			return handled, true
		}
	}
	if !v.live() {
		// Nothing is listening: Enter starts the session again. Every other key is
		// swallowed, and the ended session has already said why on the screen.
		if event.Key == gfx.KeyEnter && !event.Repeat && !event.Release && v.restart() {
			return gfx.EventResult{Handled: true, Repaint: true}, true
		}
		return handled, true
	}
	if event.Modifiers&gfx.ModifierShift != 0 && event.Modifiers&gfx.ModifierMeta == 0 && !modes.AltScreen {
		// Shift with the page keys pages through the history, as every terminal does. The
		// alternate screen has none, so its program gets the keys.
		_, rows := v.screen.Size()
		lines := 0
		switch event.Key {
		case gfx.KeyPageUp:
			lines = rows - 1
		case gfx.KeyPageDown:
			lines = -(rows - 1)
		}
		if lines != 0 {
			if event.Release {
				return handled, true
			}
			return v.scrollView(lines), true
		}
	}
	var encoded []byte
	if modes.Win32Input {
		encoded = term.EncodeWin32Key(event)
	} else if runtime.GOOS == "darwin" && flags == 0 && !modes.AltScreen &&
		event.Modifiers == gfx.ModifierAlt && !event.Release {
		// Match macOS Terminal's word movement when the shell owns the key. Alternate-screen
		// programs and negotiated keyboard modes keep their keys.
		//
		// This lives here on purpose: which bytes a Mac terminal sends for Option+arrow is
		// terminal behavior, layered on top of a shell that negotiated nothing, and not
		// something the key protocol defines. The modifiers must be exactly Alt, because
		// Shift+Option is macOS's "select a whole word", a different intent that the
		// default encoding serves.
		switch event.Key {
		case gfx.KeyRight:
			encoded = []byte("\x1bf")
		case gfx.KeyLeft:
			encoded = []byte("\x1bb")
		}
	}
	if len(encoded) == 0 {
		encoded = term.EncodeKeyEventWithModifyOtherKeys(event, flags, v.screen.ModifyOtherKeys(), modes.AppCursorKeys, term.DeleteByte)
	}
	if len(encoded) == 0 {
		return handled, true
	}
	if len(encoded) == 1 && (encoded[0] == '\r' || encoded[0] == 3) {
		v.screen.EndMultilineInput()
	}
	// Sending returns the view to the live screen and drops the selection; a frame is only
	// needed when there was something to change.
	moved := v.screen.ViewOffset() > 0 || v.selection.selected
	handled.Repaint = v.sendInput(encoded) && moved
	return handled, true
}

// Shortcut handles the chords the terminal owns, copy and paste, before the text system
// sees them. The second result is false for everything else, which then goes on as text or
// as a key.
func (v *View) Shortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target != v.cfg.HitID || event.Release {
		return gfx.EventResult{}, false
	}
	switch clipboardChord(event, v.options) {
	case clipboardCopy:
		return v.copySelection(), true
	case clipboardPaste:
		v.paste()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

// TextInput resolves the native text surface for the focused terminal: a preedit surface at
// the cursor cell, where input methods compose, and the receiver of typed text and pastes.
// It is nil for any other hit, so the text system leaves those alone. The returned value is
// reused, so resolving it each frame allocates nothing.
func (v *View) TextInput(ctx app.TextInputContext) *app.TextInput {
	if ctx.ID != v.cfg.HitID {
		return nil
	}
	cursor := v.screen.Cursor()
	cells := 1
	if v.preedit.Composing {
		cells += displayCells(v.preedit.Value)
	}
	// The composition is drawn in the glyph cell, which sits centered in the cursor's row, so
	// it lines up with the text the grid draws there whatever the line spacing.
	v.input.Bounds = gfx.Rect{
		X:     v.layout.left + float32(cursor.X)*v.cellW,
		Y:     v.layout.top + float32(cursor.Y)*v.rowH + v.glyphInset(),
		Width: float32(cells) * v.cellW, Height: v.glyphH,
	}
	v.input.FontSize = v.font.Size
	v.input.MonoFace = v.font.Face
	v.input.Color = v.pal.termFG
	v.input.State = v.preedit
	// Option is a composing key by default (it types accents and symbols on a Mac keyboard), so
	// the text system keeps it and the shell does not get Escape-prefixed Meta sequences. With
	// the Option-as-Meta switch on, Viva hands a printable Option chord over as a raw key, which
	// the encoder sends as Escape and the key. Option+arrow keeps the word moves Key gives it
	// either way.
	v.input.AltSendsEscape = v.options.OptionAsMeta
	// A program that asked for kitty keyboard enhancements needs presses, releases and raw
	// printable keys, which Viva only delivers when the terminal asks for key releases.
	// win32-input-mode is the same on Windows; xterm modifyOtherKeys also
	// wants raw key presses (and releases where they carry meaningful state).
	v.input.KeyReleases = v.screen.KeyboardFlags() != 0 || v.screen.ModifyOtherKeys() != 0 || v.screen.Modes().Win32Input
	if v.input.OnEvent == nil {
		v.input.OnEvent = func(event app.TextEvent) (app.TextState, error) {
			return v.terminalText(event), nil
		}
	}
	return &v.input
}

// terminalText applies a text-system event to the terminal: typed text and pastes go to the
// shell, and an input method's composition is kept for the grid to draw over the cursor. It
// returns the state the surface mirrors.
func (v *View) terminalText(event app.TextEvent) app.TextState {
	// Typing returns the view to the live screen and drops the selection, which is a change
	// to paint although the text system sees none.
	moved := v.screen.ViewOffset() > 0 || v.selection.selected
	redraw := false
	switch event.Kind {
	case app.TextInsert:
		v.preedit = app.TextState{}
		redraw = v.sendInput([]byte(event.Text)) && moved
	case app.TextPaste:
		redraw = v.sendPaste(event.Text) && moved
	case app.TextPasteNoText:
		if v.pasteImage() {
			break
		}
		// A clipboard with no words in it is not an empty one: a program that reads
		// pictures from the clipboard itself waits for a paste with no content to do so, as
		// it gets from other terminals. Without bracketed paste an empty paste is no event
		// at all, and nothing is sent.
		redraw = v.sendPaste("") && moved
	case app.TextSetMarked:
		runes := utf8.RuneCountInString(event.Text)
		v.preedit = app.TextState{
			Value: event.Text, Selection: event.MarkedSelection,
			Composition: app.TextRange{End: runes}, Composing: runes > 0,
		}
	case app.TextUnmark:
		v.preedit = app.TextState{}
	}
	result := v.preedit
	result.Redraw = redraw
	return result
}

// copySelection hands the selected text to the clipboard. It is handled either way, so a
// copy chord with nothing selected is not sent on to the program.
func (v *View) copySelection() gfx.EventResult {
	if !v.selection.selected {
		return gfx.EventResult{Handled: true}
	}
	return gfx.EventResult{Handled: true, ClipboardText: v.selection.text(v.screen)}
}

// paste sends the system clipboard to a live shell as a paste. A clipboard that cannot be
// read is skipped without a word: there is nothing to paste, and the keyboard shortcut is
// no place for a dialog.
func (v *View) paste() {
	if !v.live() {
		return
	}
	value, err := v.cfg.Clipboard()
	// Some systems answer a text request on a clipboard holding only a picture with an
	// error rather than with nothing, so the picture is looked for either way.
	if (err != nil || value == "") && v.pasteImage() {
		return
	}
	if err != nil {
		return
	}
	// An empty clipboard sends an empty paste under bracketed paste and nothing otherwise,
	// for the reason given at TextPasteNoText.
	v.sendPaste(value)
}

// pasteImage offers a paste that found no text to Config.PasteImage and reports whether
// it was taken. A view without a live shell has nowhere to type a path, so it offers
// nothing.
func (v *View) pasteImage() bool {
	return v.live() && v.cfg.PasteImage != nil && v.cfg.PasteImage()
}

// scrollView moves the view by lines, positive going back into history. It is handled even
// when the view does not move, so the key or press that asked is not taken for something
// else.
func (v *View) scrollView(lines int) gfx.EventResult {
	if lines == 0 {
		return gfx.EventResult{Handled: true}
	}
	return gfx.EventResult{Handled: true, Repaint: v.screen.Scroll(lines)}
}

// Scroll turns the wheel into a program's mouse reports, into arrow keys on the alternate
// screen, where a pager or editor owns the display and has no history, and otherwise into
// scrolling of the history. The second result is false for an event of another target.
func (v *View) Scroll(event gfx.ScrollEvent) (gfx.EventResult, bool) {
	if event.Target != v.cfg.HitID && event.Target != v.cfg.BarID && event.Target != v.cfg.HBarID {
		return gfx.EventResult{}, false
	}
	if v.cellW <= 0 || v.rowH <= 0 {
		return gfx.EventResult{}, false
	}
	handled := gfx.EventResult{Handled: true}
	modes := v.screen.Modes()
	// Shift hands the wheel back to the terminal. With no shell there is no program to
	// report to, and its modes may still be armed, so the wheel keeps working on the history.
	if modes.Mouse != term.MouseOff && v.shell != nil && event.Target == v.cfg.HitID &&
		event.Modifiers&gfx.ModifierShift == 0 {
		return v.mouseScroll(event), true
	}
	// When nothing is reporting the mouse, the primary modifier plus the wheel resizes the
	// terminal's font (Command on macOS, Control on Windows and Linux). Shift keeps the
	// wheel scrolling the terminal, and the other modifier stays with the platform.
	if v.cfg.Zoom != nil && event.Target == v.cfg.HitID &&
		event.Modifiers&keymap.Primary != 0 && event.Modifiers&gfx.ModifierShift == 0 {
		return v.zoomScroll(event), true
	}
	if modes.AltScreen && (modes.Mouse != term.MouseOff || !modes.AlternateScroll) {
		return handled, true
	}
	if v.unwrapActive() && v.unwrapped.limit > 0 && v.cellW > 0 {
		dx := event.StepX(v.cellW)
		if dx == 0 && event.Modifiers&gfx.ModifierShift != 0 {
			dx = event.StepY(v.cellW)
		}
		if dx != 0 {
			v.wheelX += dx / v.cellW
			steps := int(v.wheelX)
			v.wheelX -= float32(steps)
			if steps != 0 {
				v.unwrapped.offset = max(0, min(v.unwrapped.limit, v.unwrapped.offset+steps))
				return gfx.EventResult{Handled: true, Repaint: true}, true
			}
			return handled, true
		}
	}
	// A small wheel step is not worth a line, so the distance is kept until it adds up to one.
	v.wheelY += event.StepY(v.rowH) / v.rowH
	lines := int(v.wheelY)
	if lines == 0 {
		return handled, true
	}
	v.wheelY -= float32(lines)
	// Positive deltas reveal content below, that is, newer output.
	if modes.AltScreen {
		key := gfx.KeyDown
		if lines < 0 {
			key, lines = gfx.KeyUp, -lines
		}
		for range min(lines, wheelStepLimit) {
			v.sendInput(term.EncodeKey(key, 0, "", modes.AppCursorKeys, term.DeleteByte))
		}
		return handled, true
	}
	return v.scrollView(-lines), true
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

// mouseScroll reports the wheel to a program that asked for the mouse, as wheel presses at
// the cell under the pointer. The distance is kept in whole cells, as it is for the history,
// and the horizontal wheel is reported the same way.
func (v *View) mouseScroll(event gfx.ScrollEvent) gfx.EventResult {
	position := v.positionAt(event.X, event.Y)
	modifiers := terminalMouseModifiers(event.Modifiers)
	repaint := false
	report := func(button term.MouseEventButton, count int) {
		for range min(count, wheelStepLimit) {
			repaint = v.sendMouse(term.MouseEvent{
				Kind: term.MouseWheel, Button: button, Modifiers: modifiers,
				Column: position.Column, Row: position.Row,
			}) || repaint
		}
	}

	v.wheelY += event.StepY(v.rowH) / v.rowH
	vertical := int(v.wheelY)
	v.wheelY -= float32(vertical)
	button := term.MouseWheelDown
	if vertical < 0 {
		button, vertical = term.MouseWheelUp, -vertical
	}
	report(button, vertical)

	v.wheelX += event.StepX(v.cellW) / v.cellW
	horizontal := int(v.wheelX)
	v.wheelX -= float32(horizontal)
	button = term.MouseWheelRight
	if horizontal < 0 {
		button, horizontal = term.MouseWheelLeft, -horizontal
	}
	report(button, horizontal)
	return gfx.EventResult{Handled: true, Repaint: repaint}
}
