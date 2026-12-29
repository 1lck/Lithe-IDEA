//go:build cgo

package nativeplugin

import (
	"errors"
	"os"
	"testing"
)

// Every way to load a library follows the decision; one that was not decided or that a view
// cannot follow maps nothing into this process.
func TestLibraryLoadsOnlyWhereItWasDecided(t *testing.T) {
	o := terminalFixture(t, "terminal")
	settings := terminalSettingsFixture(t, "terminal")
	view := Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256, PluginID: o.PluginID, Surface: "toolWindow:test"}
	executable, err := os.Executable()
	checkTerminal(t, err)
	before := Stats()
	for _, tc := range []struct {
		name      string
		execution Execution
		want      error
	}{
		{"undecided", Execution{Executable: executable}, errUndecided},
		{"unknown", Execution{Mode: Isolated + 1, Executable: executable}, errUndecided},
		{"isolated", Execution{Mode: Isolated, Executable: executable}, ErrIsolated},
	} {
		view, o := view, o // a managed terminal, which has no process of its own
		view.Execution, o.Execution = tc.execution, tc.execution
		if s, err := Open(t.Context(), view); s != nil || !errors.Is(err, tc.want) {
			t.Errorf("%s tool window: %v", tc.name, err)
		}
		if s, err := openTerminal(t.Context(), o); s != nil || !errors.Is(err, tc.want) {
			t.Errorf("%s managed terminal: %v", tc.name, err)
		}
	}
	settings.Execution = Execution{Executable: executable}
	if s, err := OpenTerminalSettings(t.Context(), settings); s != nil || !errors.Is(err, errUndecided) {
		t.Errorf("undecided settings: %v", err)
	}
	incomplete := o
	incomplete.Selection.Session, incomplete.Stream = "stream", &TerminalStream{}
	incomplete.Execution = Execution{Isolated, executable}
	if s, err := openTerminal(t.Context(), incomplete); s != nil || err == nil {
		t.Errorf("incomplete isolated terminal: %v, %v", s, err)
	}
	o.Selection.Session, o.Stream = "stream", &TerminalStream{
		Read:   func([]byte) (int, TerminalStatus) { return 0, TerminalLater },
		Write:  func(b []byte) (int, TerminalStatus) { return len(b), TerminalOK },
		Resize: func(uint32, uint32, uint32, uint32) TerminalStatus { return TerminalOK },
	}
	o.Execution, settings.Execution = Execution{Isolated, executable}, Execution{Isolated, executable}
	terminal, err := openTerminal(t.Context(), o)
	checkTerminal(t, err)
	page, err := OpenTerminalSettings(t.Context(), settings)
	checkTerminal(t, err)
	checkTerminal(t, terminal.Close())
	checkTerminal(t, page.Close())
	if after := Stats(); after != before {
		t.Fatalf("an isolated or undecided library reached this process: %+v, was %+v", after, before)
	}
	o.Execution, settings.Execution = Execution{Mode: InProcess}, Execution{Mode: InProcess}
	terminal, err = openTerminal(t.Context(), o)
	checkTerminal(t, err)
	page, err = OpenTerminalSettings(t.Context(), settings)
	checkTerminal(t, err)
	checkTerminal(t, terminal.Close())
	checkTerminal(t, page.Close())
	if after := Stats(); after.Checks != before.Checks+2 {
		t.Fatalf("the same library did not load here: %+v, was %+v", after, before)
	}
}
