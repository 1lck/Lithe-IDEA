package settingswindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// TestProcessTerminationPageAppliesAndRestores walks the Process Termination page: the
// stored values are shown, each choice reaches the settings owner at once with only the
// changed fields set, and Restore Defaults clears them back to Core's defaults.
func TestProcessTerminationPageAppliesAndRestores(t *testing.T) {
	var changes []ProcessTermination
	w := newWindow(NewController(Options{
		SetProcessTermination: func(value ProcessTermination) { changes = append(changes, value) },
	}), Values{ProcessTermination: ProcessTermination{TerminalOnQuit: TerminalsTerminate}})
	w.sess.page = pageProcessTermination
	d := openWindow(t, w)
	text := func(id string) string { return i18n.Shared(i18n.English, id) }

	if !d.text(text("desktop.settings.processTermination.endWithoutAsking")) || !d.text(text("desktop.settings.processTermination.askBeforeStopping")) {
		t.Fatal("the page does not show the stored choices")
	}
	tab := text("desktop.settings.processTermination.confirmTabClose")
	if hit := d.hit(tab); hit.Role != gfx.RoleSwitch || !hit.Checked {
		t.Fatalf("closing a busy tab asks by default: %+v", hit)
	}

	d.click(text("desktop.settings.processTermination.runServices"))
	d.click(text("desktop.settings.processTermination.stopWithoutAsking"))
	if len(changes) != 1 || changes[0].RunServicesOnExit != RunServicesTerminate || changes[0].TerminalOnQuit != TerminalsTerminate {
		t.Fatalf("run services change = %+v", changes)
	}
	d.click(tab)
	if last := changes[len(changes)-1]; last.ConfirmTerminalTabClose == nil || *last.ConfirmTerminalTabClose {
		t.Fatalf("turning the tab question off = %+v", last)
	}
	if hit := d.hit(tab); hit.Checked {
		t.Fatalf("the switch kept its on state: %+v", hit)
	}

	d.click("Restore Defaults")
	if last := changes[len(changes)-1]; last != (ProcessTermination{}) {
		t.Fatalf("restore = %+v, want Core's defaults", last)
	}
}

// TestProcessTerminationStopTimeKeepsTypedDigits types into the stop time field: the
// text must survive the repaint each key causes, and Enter must store the number.
func TestProcessTerminationStopTimeKeepsTypedDigits(t *testing.T) {
	var changes []ProcessTermination
	w := newWindow(NewController(Options{
		SetProcessTermination: func(value ProcessTermination) { changes = append(changes, value) },
		StopTime:              func() (StopTime, bool) { return StopTime{Default: 5, Min: 1, Max: 30}, true },
	}), Values{})
	w.sess.page = pageProcessTermination
	d := openWindow(t, w)
	label := i18n.Shared(i18n.English, "native.timeToExit")

	d.clickHit(d.hit(label))
	d.key(gfx.KeyBackspace)
	d.typeText("12")
	if got := w.stopTimeField.Text(); got != "12" {
		t.Fatalf("typed text was overwritten by a repaint: field = %q, want %q", got, "12")
	}
	if !w.stopTimeEditing {
		t.Fatal("typing did not start editing")
	}
	d.key(gfx.KeyEnter)
	if len(changes) != 1 || changes[0].GracefulStopSeconds == nil || *changes[0].GracefulStopSeconds != 12 {
		t.Fatalf("Enter stored %+v, want 12 seconds", changes)
	}
	if w.stopTimeEditing {
		t.Fatal("Enter left the field editing")
	}
}

// TestProcessTerminationStopTimeEnterShowsStoredValue checks that Enter, which keeps the
// keyboard in the field, still replaces an out-of-range or non-numeric draft with the
// stored time instead of leaving it editing.
func TestProcessTerminationStopTimeEnterShowsStoredValue(t *testing.T) {
	w := newWindow(NewController(Options{
		SetProcessTermination: func(ProcessTermination) {},
		StopTime:              func() (StopTime, bool) { return StopTime{Default: 5, Min: 1, Max: 30}, true },
	}), Values{})
	w.sess.page = pageProcessTermination
	d := openWindow(t, w)
	d.clickHit(d.hit(i18n.Shared(i18n.English, "native.timeToExit")))

	for _, c := range []struct{ typed, want string }{{"99", "30"}, {"ab", "30"}} {
		d.key(gfx.KeyBackspace)
		d.key(gfx.KeyBackspace)
		d.typeText(c.typed)
		d.key(gfx.KeyEnter)
		d.pump()
		if got := w.stopTimeField.Text(); got != c.want || w.stopTimeEditing {
			t.Fatalf("after %q + Enter: field = %q editing = %v, want %q and not editing", c.typed, got, w.stopTimeEditing, c.want)
		}
	}
}

func TestProcessTerminationStopTimeFollowsPublicationWhileFocused(t *testing.T) {
	var changes []ProcessTermination
	ctrl := NewController(Options{
		SetProcessTermination: func(value ProcessTermination) { changes = append(changes, value) },
		StopTime:              func() (StopTime, bool) { return StopTime{Default: 5, Min: 1, Max: 30}, true },
	})
	w := newWindow(ctrl, Values{})
	ctrl.current = w
	w.sess.page = pageProcessTermination
	d := openWindow(t, w)
	label := i18n.Shared(i18n.English, "native.timeToExit")
	d.clickHit(d.hit(label))
	if d.driver.Snapshot().Focused != stopTimeFieldID || w.stopTimeField.Text() != "5" {
		t.Fatal("expected the untouched default field to have focus")
	}
	ctrl.ValuesChanged(Values{ProcessTermination: ProcessTermination{GracefulStopSeconds: new(uint32(9))}})
	d.pump()
	if d.driver.Snapshot().Focused != stopTimeFieldID || w.stopTimeEditing || w.stopTimeField.Text() != "9" {
		t.Errorf("published time while focused: field = %q editing = %v", w.stopTimeField.Text(), w.stopTimeEditing)
	}
	d.key(gfx.KeyTab)
	d.pump()
	if d.driver.Snapshot().Focused == stopTimeFieldID {
		t.Fatal("field did not lose focus")
	}
	if got := w.sess.values.ProcessTermination.GracefulStopSeconds; got == nil || *got != 9 || len(changes) != 0 {
		t.Fatalf("blur overwrote the published time: seconds = %v, local writes = %v", got, changes)
	}
}
