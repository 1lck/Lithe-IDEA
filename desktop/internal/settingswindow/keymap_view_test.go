package settingswindow

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// unboundAction is the first action of the catalog without default keys, and a chord that no
// action holds by default, so a test can record one for the other. The defaults differ by
// platform (Control-Alt-Shift-J selects all occurrences outside macOS), so the chord is the
// first free Control-Alt-Shift letter of the running platform's catalog.
func unboundAction(t *testing.T) (shortcuts.Action, keymap.Chord) {
	t.Helper()
	chord, found := keymap.Chord{}, false
	for char := byte('a'); char <= 'z' && !found; char++ {
		chord = keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt | gfx.ModifierShift, Char: char}
		_, taken := shortcuts.Overrides(nil).Owner(chord, "")
		found = !taken && shortcuts.Bindable(chord)
	}
	if !found {
		t.Fatal("every Control-Alt-Shift letter is held by a default shortcut")
	}
	for _, action := range shortcuts.All() {
		if len(shortcuts.Overrides(nil).Effective(action)) == 0 {
			return action, chord
		}
	}
	t.Fatal("every action has default keys")
	return shortcuts.Action{}, chord
}

// rowControl is the control labeled label in the row of action on the Keymap page.
func (d *windowDriver) rowControl(action shortcuts.Action, label string) gfx.Hit {
	d.t.Helper()
	row := d.hit(action.Title(d.w.text)).Bounds
	for _, hit := range d.driver.Snapshot().Hits {
		mid := hit.Bounds.Y + hit.Bounds.Height/2
		if hit.Label == label && !hit.IsLabel && !hit.ID.IsZero() && mid >= row.Y && mid <= row.Y+row.Height {
			return hit
		}
	}
	d.t.Fatalf("no %q in the row of %s", label, action.ID)
	return gfx.Hit{}
}

// Clicking Add Shortcut on a row and pressing a chord with modifiers adds the chord to the
// action: the recorder takes the keys itself, so a chord reaches it instead of a text field's
// text system, and Escape ends recording without cancelling the window.
func TestKeymapAddRecordsTheChordPressedAfterIt(t *testing.T) {
	action, chord := unboundAction(t)
	var set []shortcuts.Overrides
	w := newWindow(NewController(Options{SetKeymap: func(value shortcuts.Overrides) { set = append(set, value) }}), Values{})
	w.sess.page = pageKeymap
	d := openWindow(t, w)
	d.pump()

	d.clickHit(d.rowControl(action, w.text.Keymap.Add))
	d.pump()
	if w.keymap.recording != action.ID {
		t.Fatalf("recording %q after Add, want %q", w.keymap.recording, action.ID)
	}
	if err := d.driver.Chord(chord.Modifiers, string(chord.Char)); err != nil {
		t.Fatal(err)
	}
	d.pump()
	if len(set) != 1 || !set[0].Changed(action.ID) {
		t.Fatalf("keymap writes %+v, want %s added to %s", set, chord.Label(), action.ID)
	}
	if got := set[0].Effective(action); len(got) != 1 || got[0] != chord {
		t.Fatalf("%s has %v, want [%s]", action.ID, got, chord.Label())
	}
	if w.keymap.recording != "" {
		t.Fatalf("still recording %q after a chord was taken", w.keymap.recording)
	}

	d.clickHit(d.rowControl(action, w.text.Keymap.Add))
	d.pump()
	d.key(gfx.KeyEscape)
	d.pump()
	if w.keymap.recording != "" || w.sess.finished.Load() {
		t.Fatalf("Escape left recording %q and closed the window %v; want recording ended, window open", w.keymap.recording, w.sess.finished.Load())
	}

	// The window's own Close chord is the recording's while it records.
	d.clickHit(d.rowControl(action, w.text.Keymap.Add))
	d.pump()
	if err := d.driver.Chord(ui.Primary, "w"); err != nil {
		t.Fatal(err)
	}
	d.pump()
	if w.sess.finished.Load() {
		t.Fatal("Primary+W closed the window while a shortcut was being recorded")
	}
}

// The context menu of an action's row on the Keymap page restores its default keys and starts
// recording a new chord, as the earlier client's keymap did.
func TestKeymapRowMenuRestoresTheDefaultAndAddsAShortcut(t *testing.T) {
	action := shortcuts.All()[0]
	var set []shortcuts.Overrides
	w := newWindow(NewController(Options{SetKeymap: func(value shortcuts.Overrides) { set = append(set, value) }}),
		Values{Keymap: shortcuts.Overrides(nil).With(action.ID, nil)})
	w.sess.page = pageKeymap
	d := openWindow(t, w)
	d.pump()
	rightClick := func() {
		t.Helper()
		bounds := d.hit(action.Title(w.text)).Bounds
		if err := d.driver.ClickButton(bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
			t.Fatal(err)
		}
		d.pump()
	}

	rightClick()
	d.click(w.text.Keymap.RestoreDefault)
	d.pump()
	if len(set) != 1 || set[0].Changed(action.ID) {
		t.Fatalf("keymap writes %+v, want the action's default restored", set)
	}
	rightClick()
	if d.has(w.text.Keymap.RestoreDefault) {
		t.Fatal("Restore Default is offered for an action that has its default keys")
	}
	d.click(w.text.Keymap.Add)
	d.pump()
	if w.keymap.recording != action.ID {
		t.Fatalf("recording %q, want %q", w.keymap.recording, action.ID)
	}
}

func TestKeymapRestoreReportsOccupiedDefault(t *testing.T) {
	stop, _ := shortcuts.Find(shortcuts.Stop)
	settings, _ := shortcuts.Find("settings.open")
	chord := stop.Defaults[0]
	keys := shortcuts.Overrides(nil).With(stop.ID, nil).With(settings.ID, []keymap.Chord{chord})
	w := newWindow(NewController(Options{}), Values{Keymap: keys})
	w.sess.page = pageKeymap
	openWindow(t, w).pump()
	w.restoreKeymapAction(stop)
	want := w.text.Keymap.Conflict(shortcuts.Keycaps(chord), settings.Title(w.text))
	if w.keymap.messageFor != stop.ID || w.keymap.message != want || !w.sess.values.Keymap.Changed(stop.ID) {
		t.Fatalf("conflict on restore: message %q, bindings %+v", w.keymap.message, w.sess.values.Keymap)
	}
	w.sess.values.Keymap = keys.Without(settings.ID)
	w.restoreKeymapAction(stop)
	if w.keymap.message != "" || w.sess.values.Keymap.Changed(stop.ID) {
		t.Fatalf("free default was not restored: %q, %+v", w.keymap.message, w.sess.values.Keymap)
	}
}

// Search Everywhere's row on the Keymap page shows the Double Shift gesture beside its
// chords, and the filter finds the action by the gesture.
func TestKeymapShowsTheDoubleShiftGestureOfSearchEverywhere(t *testing.T) {
	w := newWindow(NewController(Options{}), Values{})
	action, ok := shortcuts.Find("search.everywhere")
	gesture := action.GestureText(w.text)
	if !ok || gesture != shortcuts.DoubleShiftLabel() {
		t.Fatalf("search.everywhere has gesture %q, want %q", gesture, shortcuts.DoubleShiftLabel())
	}
	w.sess.page = pageKeymap
	// Filtering by the gesture brings the row into view.
	w.keymap.query.SetText(gesture)
	d := openWindow(t, w)
	d.pump()
	row := d.hit(action.Title(w.text)).Bounds
	found := false
	for _, label := range d.driver.Snapshot().Labels {
		mid := label.Bounds.Y + label.Bounds.Height/2
		if label.Value == gesture && mid >= row.Y && mid <= row.Y+row.Height {
			found = true
		}
	}
	if !found {
		t.Fatalf("no %q in the row of %s", gesture, action.ID)
	}
}

// pressOn presses and releases button in the middle of hit, holding modifier when it is not zero.
func (d *windowDriver) pressOn(hit gfx.Hit, button gfx.PointerButton, modifier gfx.Key) {
	d.t.Helper()
	x, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2
	if modifier != 0 {
		if err := d.driver.KeyDown(modifier, ""); err != nil {
			d.t.Fatal(err)
		}
	}
	if err := d.driver.Press(x, y, button); err != nil {
		d.t.Fatal(err)
	}
	if err := d.driver.Release(x, y, button); err != nil {
		d.t.Fatal(err)
	}
	if modifier != 0 {
		if err := d.driver.KeyUp(modifier, ""); err != nil {
			d.t.Fatal(err)
		}
	}
	d.pump()
}

// The recorder takes a middle or side mouse button pressed on it with a modifier, and shows
// the chord in the window's language. The button alone stays with the built-in gestures, so
// it is refused with the reason, and the primary button records nothing.
func TestKeymapRecordsAMouseButtonWithAModifier(t *testing.T) {
	action, _ := unboundAction(t)
	var set []shortcuts.Overrides
	w := newWindow(NewController(Options{SetKeymap: func(value shortcuts.Overrides) { set = append(set, value) }}), Values{})
	w.sess.page = pageKeymap
	d := openWindow(t, w)
	d.pump()

	d.clickHit(d.rowControl(action, w.text.Keymap.Add))
	d.pump()
	recorder := d.rowControl(action, w.text.Keymap.Recording)

	d.pressOn(recorder, gfx.PointerButtonPrimary, 0)
	if len(set) != 0 || w.keymap.recording != action.ID {
		t.Fatalf("a primary click recorded %+v, recording %q", set, w.keymap.recording)
	}

	d.pressOn(recorder, gfx.PointerButtonBack, 0)
	if len(set) != 0 || w.keymap.recording != action.ID || w.keymap.message != w.text.Keymap.MouseNeedsModifier {
		t.Fatalf("plain back button: writes %+v, recording %q, message %q", set, w.keymap.recording, w.keymap.message)
	}

	d.pressOn(recorder, gfx.PointerButtonBack, gfx.KeyControlLeft)
	want := keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonBack}
	if len(set) != 1 || !slices.Equal(set[0].Effective(action), []keymap.Chord{want}) {
		t.Fatalf("Control+back: writes %+v, want %s bound to %s", set, shortcuts.Encode(want), action.ID)
	}
	if w.keymap.recording != "" {
		t.Fatalf("still recording %q after a mouse chord was taken", w.keymap.recording)
	}
	d.pump()
	text := shortcuts.Text(w.text, want)
	row := d.hit(action.Title(w.text)).Bounds
	found := false
	for _, label := range d.driver.Snapshot().Labels {
		mid := label.Bounds.Y + label.Bounds.Height/2
		if label.Value == text && mid >= row.Y && mid <= row.Y+row.Height {
			found = true
		}
	}
	if !found {
		t.Fatalf("no %q in the row of %s", text, action.ID)
	}
}

// Close Tab, Back and Forward show their built-in mouse gestures as fixed chips.
func TestKeymapShowsTheBuiltInMouseGestures(t *testing.T) {
	first := newWindow(NewController(Options{}), Values{})
	openWindow(t, first).pump()
	for _, id := range []string{shortcuts.CloseTab, shortcuts.NavigateBack, shortcuts.NavigateForward} {
		action, _ := shortcuts.Find(id)
		gesture := action.GestureText(first.text)
		// Filtering by the gesture brings the row into view.
		w := newWindow(NewController(Options{}), Values{})
		w.sess.page = pageKeymap
		w.keymap.query.SetText(gesture)
		d := openWindow(t, w)
		d.pump()
		row := d.hit(action.Title(w.text)).Bounds
		found := false
		for _, label := range d.driver.Snapshot().Labels {
			mid := label.Bounds.Y + label.Bounds.Height/2
			if label.Value == gesture && mid >= row.Y && mid <= row.Y+row.Height {
				found = true
			}
		}
		if !found {
			t.Fatalf("no %q in the row of %s", gesture, id)
		}
	}
}

func TestKeymapConflictCheckUsesCoreForChordsSpacePlusAndMouse(t *testing.T) {
	action, free := unboundAction(t)
	owner, _ := shortcuts.Find("settings.open")
	cases := []struct {
		name  string
		chord keymap.Chord
	}{
		{"enter", keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Key: gfx.KeyEnter}},
		{"plus", keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: '+'}},
		{"mouse_back", keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonBack}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var writes []shortcuts.Overrides
			var reported []string
			keys := shortcuts.Overrides(nil).With(owner.ID, []keymap.Chord{tc.chord})
			w := newWindow(NewController(Options{
				SetKeymap:     func(value shortcuts.Overrides) { writes = append(writes, value) },
				SettingsError: func(operation string, err error) { reported = append(reported, operation) },
			}), Values{Keymap: keys})
			w.sess.page = pageKeymap
			openWindow(t, w).pump()

			w.recordChord(action, nil, tc.chord)
			want := w.text.Keymap.Conflict(shortcuts.Text(w.text, tc.chord), owner.Title(w.text))
			if w.keymap.message != want || w.keymap.messageFor != action.ID {
				t.Fatalf("conflict message = %q (for %q), want %q (for %q)", w.keymap.message, w.keymap.messageFor, want, action.ID)
			}
			if len(writes) != 0 || len(reported) != 0 {
				t.Fatalf("unexpected writes=%v or errors=%v", writes, reported)
			}

			w.recordChord(action, nil, free)
			if w.keymap.message != "" || len(writes) != 1 || !slices.Equal(writes[0].Effective(action), []keymap.Chord{free}) {
				t.Fatalf("free chord after conflict: msg=%q writes=%v", w.keymap.message, writes)
			}
		})
	}

	t.Run("space", func(t *testing.T) {
		spaceChord := keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt, Char: ' '}
		secondSpace := keymap.Chord{Modifiers: gfx.ModifierControl | gfx.ModifierAlt | gfx.ModifierShift, Char: ' '}
		var writes []shortcuts.Overrides
		var reported []string
		keys := shortcuts.Overrides(nil).With(owner.ID, []keymap.Chord{spaceChord})
		w := newWindow(NewController(Options{
			SetKeymap:     func(value shortcuts.Overrides) { writes = append(writes, value) },
			SettingsError: func(operation string, err error) { reported = append(reported, operation) },
		}), Values{Keymap: keys})
		w.sess.page = pageKeymap
		openWindow(t, w).pump()

		if w.scheme.failure != "" || len(reported) != 0 {
			t.Fatalf("initial load with space binding failed: scheme=%q errors=%v", w.scheme.failure, reported)
		}
		w.recordChord(action, nil, spaceChord)
		want := w.text.Keymap.Conflict(shortcuts.Text(w.text, spaceChord), owner.Title(w.text))
		if w.keymap.message != want || w.keymap.messageFor != action.ID {
			t.Fatalf("conflict message = %q (for %q), want %q (for %q)", w.keymap.message, w.keymap.messageFor, want, action.ID)
		}
		if len(writes) != 0 || len(reported) != 0 {
			t.Fatalf("unexpected writes=%v or errors=%v", writes, reported)
		}

		w.recordChord(action, nil, secondSpace)
		if w.keymap.message != "" || w.scheme.failure != "" || len(reported) != 0 {
			t.Fatalf("saving space chord failed: msg=%q scheme=%q errors=%v", w.keymap.message, w.scheme.failure, reported)
		}
		if len(writes) != 1 || !slices.Equal(writes[0].Effective(action), []keymap.Chord{secondSpace}) {
			t.Fatalf("saved space writes = %v, want [%v]", writes, secondSpace)
		}
		if got := w.sess.values.Keymap[action.ID]; !slices.Equal(got, []string{"ctrl+alt+shift+space"}) {
			t.Fatalf("stored space chord = %v, want [ctrl+alt+shift+space]", got)
		}
		if !w.reduceScheme(core.KeymapSchemeRequest{}) || w.scheme.failure != "" || len(reported) != 0 {
			t.Fatalf("reload after saving space failed: scheme=%q errors=%v", w.scheme.failure, reported)
		}
	})
}

func TestKeymapUnrelatedExistingConflictDoesNotBlockRecordingOrRestore(t *testing.T) {
	first, _ := shortcuts.Find(shortcuts.Stop)
	second, _ := shortcuts.Find("settings.open")
	third, free := unboundAction(t)
	shared := first.Defaults[0]
	keys := shortcuts.Overrides(nil).
		With(second.ID, []keymap.Chord{shared}).
		With(third.ID, nil)
	var writes []shortcuts.Overrides
	w := newWindow(NewController(Options{SetKeymap: func(v shortcuts.Overrides) { writes = append(writes, v) }}), Values{Keymap: keys})
	w.sess.page = pageKeymap
	openWindow(t, w).pump()

	w.recordChord(third, nil, free)
	if w.keymap.message != "" || len(writes) != 1 {
		t.Fatalf("unrelated conflict blocked recording: msg=%q writes=%v", w.keymap.message, writes)
	}
	w.restoreKeymapAction(third)
	if w.keymap.message != "" || w.sess.values.Keymap.Changed(third.ID) {
		t.Fatalf("unrelated conflict blocked restore: msg=%q changed=%v", w.keymap.message, w.sess.values.Keymap.Changed(third.ID))
	}
}

func TestKeymapRestoreChecksSecondaryDefaultInSingleCoreCall(t *testing.T) {
	var target shortcuts.Action
	found := false
	for _, action := range shortcuts.All() {
		if len(action.Defaults) >= 2 {
			target = action
			found = true
			break
		}
	}
	if !found {
		t.Skip("no action has multiple defaults on this platform")
	}
	owner, _ := shortcuts.Find("settings.open")
	secondary := target.Defaults[1]
	keys := shortcuts.Overrides(nil).
		With(target.ID, nil).
		With(owner.ID, []keymap.Chord{secondary})
	w := newWindow(NewController(Options{}), Values{Keymap: keys})
	calls := 0
	w.keymap.analyzeConflicts = func(ctx context.Context, req core.KeymapAnalyzeConflictsRequest) (core.KeymapAnalyzeConflictsResponse, error) {
		calls++
		return core.NewClient().AnalyzeKeymapConflicts(ctx, req)
	}
	w.sess.page = pageKeymap
	openWindow(t, w).pump()

	w.restoreKeymapAction(target)
	want := w.text.Keymap.Conflict(shortcuts.Text(w.text, secondary), owner.Title(w.text))
	if calls != 1 || w.keymap.message != want || !w.sess.values.Keymap.Changed(target.ID) {
		t.Fatalf("calls=%d msg=%q want=%q changed=%v", calls, w.keymap.message, want, w.sess.values.Keymap.Changed(target.ID))
	}
}

func TestKeymapConflictAnalyzerFailureAndInvalidBindingFailClosed(t *testing.T) {
	stop, _ := shortcuts.Find(shortcuts.Stop)
	action, free := unboundAction(t)
	keys := shortcuts.Overrides(nil).With(stop.ID, nil)

	t.Run("analyzer_error", func(t *testing.T) {
		var reported []string
		var writes []shortcuts.Overrides
		w := newWindow(NewController(Options{
			SetKeymap:     func(v shortcuts.Overrides) { writes = append(writes, v) },
			SettingsError: func(op string, err error) { reported = append(reported, op) },
		}), Values{Keymap: keys})
		w.keymap.analyzeConflicts = func(context.Context, core.KeymapAnalyzeConflictsRequest) (core.KeymapAnalyzeConflictsResponse, error) {
			return core.KeymapAnalyzeConflictsResponse{}, errors.New("core unavailable")
		}
		w.sess.page = pageKeymap
		openWindow(t, w).pump()
		wantMsg := i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.failed")

		w.recordChord(action, nil, free)
		if w.keymap.message != wantMsg || w.keymap.messageFor != action.ID || len(writes) != 0 {
			t.Fatalf("record on error: msg=%q for=%q writes=%v", w.keymap.message, w.keymap.messageFor, writes)
		}
		w.restoreKeymapAction(stop)
		if w.keymap.message != wantMsg || w.keymap.messageFor != stop.ID || !w.sess.values.Keymap.Changed(stop.ID) {
			t.Fatalf("restore on error: msg=%q for=%q changed=%v", w.keymap.message, w.keymap.messageFor, w.sess.values.Keymap.Changed(stop.ID))
		}
		if !slices.Equal(reported, []string{"keymap_conflicts", "keymap_conflicts"}) {
			t.Fatalf("reported = %v, want [keymap_conflicts keymap_conflicts]", reported)
		}
	})

	t.Run("invalid_binding", func(t *testing.T) {
		var reported []string
		var writes []shortcuts.Overrides
		w := newWindow(NewController(Options{
			SetKeymap:     func(v shortcuts.Overrides) { writes = append(writes, v) },
			SettingsError: func(op string, err error) { reported = append(reported, op) },
		}), Values{Keymap: keys})
		w.keymap.analyzeConflicts = func(context.Context, core.KeymapAnalyzeConflictsRequest) (core.KeymapAnalyzeConflictsResponse, error) {
			return core.KeymapAnalyzeConflictsResponse{
				Invalid: []core.KeymapInvalidBinding{{Command: action.ID, Key: "bad", Code: "empty_key"}},
			}, nil
		}
		w.sess.page = pageKeymap
		openWindow(t, w).pump()
		wantMsg := i18n.Shared(w.marketLanguage(), "desktop.keymapSchemes.failed")

		w.recordChord(action, nil, free)
		if w.keymap.message != wantMsg || w.keymap.messageFor != action.ID || len(writes) != 0 {
			t.Fatalf("record on invalid binding: msg=%q for=%q writes=%v", w.keymap.message, w.keymap.messageFor, writes)
		}
		if !slices.Equal(reported, []string{"keymap_conflicts"}) {
			t.Fatalf("reported = %v, want [keymap_conflicts]", reported)
		}
	})
}
