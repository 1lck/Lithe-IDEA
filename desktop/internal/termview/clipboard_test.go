package termview

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// The clipboard chords differ by platform: Control+V pastes on Windows and Linux
// unless the setting sends it to the program, Control+Shift+V pastes there either
// way, and macOS pastes with Command. Each platform's keyboard is read here by
// naming the platform, so the chords are covered wherever the test runs.
func TestClipboardChordByPlatform(t *testing.T) {
	letter := func(modifiers gfx.Modifiers, text string) gfx.KeyEvent {
		return gfx.KeyEvent{Key: gfx.KeyUnknown, Modifiers: modifiers, Text: text}
	}
	ctrlV, ctrlShiftV, ctrlC := letter(gfx.ModifierControl, "v"), letter(gfx.ModifierControl|gfx.ModifierShift, "V"), letter(gfx.ModifierControl, "c")
	cmdV, cmdC := letter(gfx.ModifierMeta, "v"), letter(gfx.ModifierMeta, "c")
	shiftInsert := gfx.KeyEvent{Key: gfx.KeyInsert, Modifiers: gfx.ModifierShift}
	ctrlInsert := gfx.KeyEvent{Key: gfx.KeyInsert, Modifiers: gfx.ModifierControl}
	for _, check := range []struct {
		name    string
		os      string
		event   gfx.KeyEvent
		options Options
		want    clipboardAction
	}{
		{"linux control-v pastes", "linux", ctrlV, Options{}, clipboardPaste},
		{"linux control-v reaches the program with the switch off", "linux", ctrlV, Options{CtrlVSendsToProgram: true}, clipboardNone},
		{"linux control-shift-v pastes with the switch off", "linux", ctrlShiftV, Options{CtrlVSendsToProgram: true}, clipboardPaste},
		{"windows control-v pastes", "windows", ctrlV, Options{}, clipboardPaste},
		{"windows control-v reaches the program with the switch off", "windows", ctrlV, Options{CtrlVSendsToProgram: true}, clipboardNone},
		{"windows control-shift-v pastes with the switch off", "windows", ctrlShiftV, Options{CtrlVSendsToProgram: true}, clipboardPaste},
		{"windows control-c copies when something is selected", "windows", ctrlC, Options{}, clipboardCopyIfSelected},
		{"macOS leaves control-v to the program", "darwin", ctrlV, Options{}, clipboardNone},
		{"macOS command-v pastes", "darwin", cmdV, Options{CtrlVSendsToProgram: true}, clipboardPaste},
		{"macOS command-c copies", "darwin", cmdC, Options{}, clipboardCopy},
		{"shift-insert pastes everywhere", "linux", shiftInsert, Options{}, clipboardPaste},
		{"control-insert copies everywhere", "windows", ctrlInsert, Options{}, clipboardCopy},
	} {
		platform := clipboardPlatform
		clipboardPlatform = check.os
		got := clipboardChord(check.event, check.options)
		clipboardPlatform = platform
		if got != check.want {
			t.Fatalf("%s: chord = %v, want %v", check.name, got, check.want)
		}
	}
	// The platform's chord modifiers follow the same platform the chords do.
	platform := clipboardPlatform
	t.Cleanup(func() { clipboardPlatform = platform })
	clipboardPlatform = "darwin"
	if got := ChordModifiers(); got != gfx.ModifierMeta {
		t.Fatalf("macOS chord modifiers = %v, want Command", got)
	}
	clipboardPlatform = "linux"
	if got, want := ChordModifiers(), gfx.ModifierControl|gfx.ModifierShift; got != want {
		t.Fatalf("linux chord modifiers = %v, want %v", got, want)
	}
}
