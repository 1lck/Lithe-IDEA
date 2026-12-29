package settingswindow

import (
	"context"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// keymapState is the Keymap page's filter and the chord being recorded. Only the window
// thread reads or writes it.
type keymapState struct {
	query ui.Field
	// recording is the action a chord is being recorded for; empty when none is.
	recording string
	// input is how the recorder takes the keys pressed while it has the focus: Escape and
	// the named keys, alone or with modifiers. A chord of a printable key reaches the
	// window as a shortcut instead, and recordShortcut gives it to the recording.
	input ui.Handlers
	// focus asks the recorder to take the keyboard in the next paint.
	focus bool
	// message is why the last recorded chord was refused, under its action.
	message, messageFor string
	// analyzeConflicts overrides Core's keymap.analyzeConflicts call in tests.
	analyzeConflicts func(context.Context, core.KeymapAnalyzeConflictsRequest) (core.KeymapAnalyzeConflictsResponse, error)
}

// keymapPage is the Keymap page: every action of the shortcut catalog with its keys, a
// filter by name or key, and for each action buttons to add a chord, remove one and go
// back to its defaults. A recorded chord another action holds is refused and the owner
// named; nothing is taken from another action silently. A change reaches the settings
// owner at once and the workbench dispatches the new keys from its next paint.
func (w *window) keymapPage() {
	t := &w.text.Keymap
	k := &w.keymap
	w.pageScroll(pageKeymap, func() {
		w.keymapSchemeCard()
		keys := w.sess.values.Keymap
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Part("keymap-search")
			ui.TextField(&k.query, t.Search, t.SearchPlaceholder).Icon(icons.Search).Grow(1).MinWidth(0)
			ui.Part("keymap-reset-all")
			if ui.Button(t.ResetAll).Outline().Small().Disabled(len(w.scheme.changes) == 0).Clicked() {
				k.recording, k.message = "", ""
				w.setKeymap(nil)
			}
		})
		ui.Wrap(t.Help).FontSize(12).Color(w.pal.muted)
		query := strings.ToLower(strings.TrimSpace(k.query.Text()))
		shown := 0
		var group shortcuts.Group = -1
		var rows []shortcuts.Action
		flush := func() {
			if len(rows) == 0 {
				return
			}
			list := rows
			ui.KeyInt(int(group))
			w.card(group.Title(w.text), "", func() {
				for i, action := range list {
					if i > 0 {
						ui.Row().FillWidth().Height(1).Background(w.pal.line)
					}
					ui.Key(action.ID)
					w.keymapRow(action, keys)
				}
			})
			rows = nil
		}
		for _, action := range shortcuts.All() {
			if query != "" && !w.keymapMatches(action, keys, query) {
				continue
			}
			if action.Group != group {
				flush()
				group = action.Group
			}
			rows = append(rows, action)
			shown++
		}
		flush()
		if shown == 0 {
			ui.Text(t.NoMatch).FontSize(12).Color(w.pal.muted)
		}
	})
}

// keymapMatches reports whether the filter finds action by its title, group or keys.
func (w *window) keymapMatches(action shortcuts.Action, keys shortcuts.Overrides, query string) bool {
	text := strings.ToLower(action.Title(w.text) + " " + action.Group.Title(w.text) + " " + keys.Label(w.text, action.ID) + " " + action.GestureText(w.text) + " " + action.ID)
	for _, word := range strings.Fields(query) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// keymapRow is one action: its title, a chip for its fixed gesture if it has one, a chip for
// each chord with a remove button, and the add and reset buttons; while recording, the box
// that takes the next chord.
func (w *window) keymapRow(action shortcuts.Action, keys shortcuts.Overrides) {
	t := &w.text.Keymap
	k := &w.keymap
	p := &w.pal
	list := keys.Effective(action)
	ui.Column().FillWidth().PadY(4).Gap(4).Children(func() {
		// The row takes the right-click: its menu adds a shortcut and restores the default, as the
		// earlier client's keymap did.
		ui.Part("row")
		row := ui.Row().FillWidth().MinHeight(28).Items(ui.Center).Gap(6).HitWith(ui.ID(), action.Title(w.text), gfx.HitOptions{SkipFocus: true})
		row.Children(func() {
			ui.Text(action.Title(w.text)).FontSize(13).Color(p.text).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
			if w.scheme.changes.Changed(action.ID) {
				ui.Text(t.Modified).FontSize(11).Color(p.muted).Shrink(0)
			}
			gesture := action.GestureText(w.text)
			if len(list) == 0 && gesture == "" && k.recording != action.ID {
				ui.Text(t.None).FontSize(12).Color(p.muted).Shrink(0)
			}
			// The gesture is a chip like a chord's, without the remove button: the keymap does not
			// bind it, so it cannot be removed or reset.
			if gesture != "" {
				ui.Part("gesture")
				ui.Row().Shrink(0).Height(22).PadX(6).Items(ui.Center).Radius(4).Background(p.sidebar).Stroke(1, p.line).Children(func() {
					ui.Text(gesture).FontSize(12).Color(p.text)
				})
			}
			for i, chord := range list {
				ui.KeyInt(i)
				ui.Row().Shrink(0).Height(22).PadX(6).Gap(2).Items(ui.Center).Radius(4).Background(p.sidebar).Stroke(1, p.line).Children(func() {
					ui.Text(shortcuts.Text(w.text, chord)).FontSize(12).Color(p.text)
					ui.Part("remove")
					if ui.Button(t.Remove).Icon(icons.X).IconOnly().Ghost().Size(16, 16).Clicked() {
						rest := slices.Clone(list)
						rest = slices.Delete(rest, i, i+1)
						ui.After(func() { w.setKeymap(w.scheme.changes.WithDefaults(action.ID, rest, w.scheme.defaults)) })
					}
				})
			}
			ui.Part("add")
			if k.recording == action.ID {
				w.keymapRecorder()
			} else if ui.Button(t.Add).Icon(icons.Plus).IconOnly().Ghost().Small().Clicked() {
				w.beginRecording(action)
			}
			// Reset is a filled button while the action's keys differ from its defaults, and a
			// gray outline that cannot be pressed while they do not.
			ui.Part("reset")
			reset := ui.Button(t.Reset).Small()
			if !w.scheme.changes.Changed(action.ID) {
				reset = reset.Outline().Disabled(true)
			} else {
				reset = reset.Primary()
			}
			if reset.Clicked() {
				ui.After(func() { w.restoreKeymapAction(action) })
			}
		})
		w.keymapRowMenu(row, action)
		if k.messageFor == action.ID && k.message != "" {
			ui.Wrap(k.message).FontSize(12).Color(p.danger)
		}
	})
}

// keymapRowMenu is the context menu of an action's row: Add Shortcut records a new chord for
// it, Restore Default drops the user's changes to its keys.
func (w *window) keymapRowMenu(row ui.Box, action shortcuts.Action) {
	ui.ContextMenu(row, func(menu *ui.MenuItems) {
		t := &w.text.Keymap
		menu.WidthRange(160, 240)
		if menu.Item(t.Add).Clicked() {
			ui.After(func() { w.beginRecording(action) })
		}
		if w.scheme.changes.Changed(action.ID) && menu.Item(t.RestoreDefault).Clicked() {
			ui.After(func() { w.restoreKeymapAction(action) })
		}
	})
}

// Restoring must pass the same ownership check as recording a new shortcut.
func (w *window) restoreKeymapAction(action shortcuts.Action) {
	keys := w.sess.values.Keymap
	w.keymap.recording, w.keymap.message = "", ""
	defaults := w.scheme.defaults.Effective(action)
	if message, blocked := w.checkKeymapConflict(action, keys, defaults); blocked {
		w.keymap.messageFor = action.ID
		w.keymap.message = message
		return
	}
	w.setKeymap(w.scheme.changes.Without(action.ID))
}

// beginRecording shows the recorder that takes the next chord for action.
func (w *window) beginRecording(action shortcuts.Action) {
	k := &w.keymap
	k.recording, k.focus, k.message = action.ID, true, ""
}

// keymapRecorder is the box that takes the next chord for the action being recorded. It
// is a control of its own, not a text field: the platform's text system keeps the
// editing chords (Cmd+C, Cmd+Z) of a field, and gives a field none of the others.
func (w *window) keymapRecorder() {
	t := &w.text.Keymap
	k := &w.keymap
	p := &w.pal
	if k.input.Key == nil {
		k.input.Key = w.recorderKey
		k.input.Pointer = w.recorderPointer
	}
	ui.Part("record")
	ui.Stack().Width(180).Height(24).Shrink(0).Radius(5).Background(p.card).Stroke(1, p.accent).Children(func() {
		ui.Row().Fill().PadX(8).Items(ui.Center).Children(func() {
			ui.Text(t.RecordingHint).FontSize(12).Color(p.muted).Ellipsis()
		})
		recorder := ui.Control(t.Recording, &k.input).Fill()
		if k.focus {
			k.focus = false
			recorder.AutoFocus()
		}
	})
	ui.Part("cancel")
	if ui.Button(t.Cancel).Ghost().Small().Clicked() {
		k.recording, k.message = "", ""
	}
}

// recorderKey is a key pressed while the recorder has the focus: Escape alone stops
// recording, a modifier alone waits for the key it goes with, and any other key is the
// chord recorded.
func (w *window) recorderKey(event gfx.KeyEvent) gfx.EventResult {
	k := &w.keymap
	if k.recording == "" || event.Release {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		k.recording, k.message = "", ""
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return w.recordEvent(event)
}

// recorderPointer is a mouse button pressed on the recorder: the middle and side buttons are
// recorded with the modifiers held, so a binding such as Control and the back button is set
// the way it is used. The primary button only keeps the focus; the secondary does nothing.
func (w *window) recorderPointer(event gfx.PointerEvent) gfx.EventResult {
	if w.keymap.recording == "" || event.Kind != gfx.PointerDown {
		return gfx.EventResult{}
	}
	chord, ok := keymap.FromPointer(event)
	if !ok {
		return gfx.EventResult{}
	}
	w.recordPressed(chord)
	return gfx.EventResult{Handled: true, Repaint: true}
}

// recordShortcut is the window's shortcut handler: while the Keymap page records, the
// chord pressed is the one recorded, whatever has the focus.
func (w *window) recordShortcut(event gfx.KeyEvent) gfx.EventResult {
	if w.keymap.recording == "" || event.Release {
		return gfx.EventResult{}
	}
	return w.recordEvent(event)
}

// recordEvent records the chord event presses for the action being recorded.
func (w *window) recordEvent(event gfx.KeyEvent) gfx.EventResult {
	chord, ok := keymap.FromEvent(event)
	if !ok {
		// A modifier on its own: wait for the key it goes with.
		return gfx.EventResult{Handled: true}
	}
	w.recordPressed(chord)
	return gfx.EventResult{Handled: true, Repaint: true}
}

// recordPressed records chord for the action being recorded.
func (w *window) recordPressed(chord keymap.Chord) {
	for _, action := range shortcuts.All() {
		if action.ID == w.keymap.recording {
			w.recordChord(action, w.sess.values.Keymap.Effective(action), chord)
			return
		}
	}
}

// recordChord adds chord to action's keys, or says why it cannot.
func (w *window) recordChord(action shortcuts.Action, list []keymap.Chord, chord keymap.Chord) {
	t := &w.text.Keymap
	k := &w.keymap
	k.messageFor = action.ID
	if shortcuts.ReservedMouse(chord) {
		k.message = t.MouseNeedsModifier
		return
	}
	if !shortcuts.Bindable(chord) {
		k.message = t.Unbindable
		return
	}
	keys := w.sess.values.Keymap
	if message, blocked := w.checkKeymapConflict(action, keys, []keymap.Chord{chord}); blocked {
		k.message = message
		return
	}
	k.recording, k.message = "", ""
	if slices.Contains(list, chord) {
		return
	}
	w.setKeymap(w.scheme.changes.WithDefaults(action.ID, append(slices.Clone(list), chord), w.scheme.defaults))
}

// setKeymap stores the user's key changes and hands them to the settings owner.
func (w *window) setKeymap(value shortcuts.Overrides) {
	if w.sess.finished.Load() {
		return
	}
	if !w.updateKeymapScheme(value) {
		return
	}
	value = w.sess.values.Keymap
	if len(value) == 0 {
		value = nil
	}
	if w.ctrl.opts.SetKeymapSchemes == nil && w.ctrl.opts.SetKeymap != nil {
		w.ctrl.opts.SetKeymap(value)
	}
}
