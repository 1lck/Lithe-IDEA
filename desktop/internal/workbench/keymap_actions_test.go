package workbench

import (
	"fmt"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

func importWorkbenchKeys(t *testing.T, h *harness, content string) {
	t.Helper()
	var catalog []keymapimport.Action
	for _, action := range shortcuts.All() {
		var keys []string
		for _, chord := range h.app.settings.Keymap.Effective(action) {
			keys = append(keys, shortcuts.Encode(chord))
		}
		catalog = append(catalog, keymapimport.Action{ID: action.ID, Keys: keys, Customized: h.app.settings.Keymap.Changed(action.ID)})
	}
	preview, err := keymapimport.Parse("idea", content, catalog)
	if err != nil || len(preview.Conflicts) != 0 || len(preview.Skipped) != 0 {
		t.Fatalf("IDEA import=%+v error=%v", preview, err)
	}
	h.app.settings.Keymap = preview.Proposal
	h.app.invalidator.Invalidate()
	h.settle()
}

// Named and modified keys both pass through the same effective bindings.
func TestSemanticUserShortcutsReleaseDefaults(t *testing.T) {
	for _, test := range []struct {
		id, source, operation string
		old                   gfx.Key
		mod                   gfx.Modifiers
	}{
		{shortcuts.Declaration, "GotoDeclaration", pluginSemanticDefinition, gfx.KeyF12, 0},
		{shortcuts.Implementation, "GotoImplementation", pluginSemanticImplementation, gfx.KeyUnknown, keymap.Primary | gfx.ModifierAlt},
		{shortcuts.References, "FindUsages", pluginSemanticReferences, gfx.KeyF12, gfx.ModifierShift},
		{shortcuts.QuickDocumentation, "QuickJavaDoc", pluginSemanticHover, gfx.KeyF1, 0},
		{shortcuts.Rename, "RenameElement", "", gfx.KeyF2, 0},
	} {
		t.Run(test.id, func(t *testing.T) {
			f := newSemanticFixture(t)
			f.server.features = map[string]bool{featureImplementation: true}
			f.d.view.GoToNavigation(0, 1, false)
			key, mods, char := "ctrl alt J", gfx.ModifierControl|gfx.ModifierAlt, 'j'
			if test.id == shortcuts.References {
				// This chord normally opens Parameter Info in a source editor.
				f.server.features[featureSignatureHelp] = true
				mods, char = keymap.Primary, 'p'
				key = strings.ReplaceAll(shortcuts.Encode(keymap.Chord{Modifiers: mods, Char: 'p'}), "+", " ")
			}
			if test.id == shortcuts.Implementation {
				key, mods, char = shortcuts.Encode(keymap.Chord{Modifiers: keymap.Primary, Char: 't'}), keymap.Primary, 't'
				key = strings.ReplaceAll(key, "+", " ")
			}
			importWorkbenchKeys(t, f.h, fmt.Sprintf(`<keymap><action id="%s"><keyboard-shortcut first-keystroke="%s"/></action></keymap>`, test.source, key))
			old := gfx.KeyEvent{Key: test.old, Modifiers: test.mod, Text: "b", Target: f.d.hit}
			if result, handled := f.h.app.pluginSemanticsTrigger(old, f.p, f.d); result.Handled || handled {
				t.Fatal("old semantic shortcut still handled after import")
			}
			if _, err := f.h.driver.ShortcutChord(mods, char); err != nil {
				t.Fatal(err)
			}
			f.h.settle()
			if test.id == shortcuts.Rename {
				if !f.h.app.semantics.rename.open {
					t.Fatal("imported rename key did not open Rename")
				}
				return
			}
			f.waitForRequests(t, 1)
			if got := f.kernel.request(0).Operation; got != test.operation {
				t.Fatalf("shortcut requested %s, want %s", got, test.operation)
			}
		})
	}
}

func TestReadOnlyEditorDisablesRename(t *testing.T) {
	f := newSemanticFixture(t)
	f.d.view.SetReadOnly(true)
	for _, action := range f.h.app.commands() {
		if action.id == shortcuts.Rename {
			if action.runnable() {
				t.Fatal("Find Action offered Rename in a read-only editor")
			}
			f.h.app.openPluginRename(f.p, f.d)
			if f.h.app.semantics.rename.open {
				t.Fatal("shortcut opened Rename in a read-only editor")
			}
			return
		}
	}
	t.Fatal("missing Rename command")
}

// Use the synthetic adapter and real key delivery to check Eclipse's F5-F8 controls.
func TestImportedDebugShortcutsExecuteAndRespectSessionState(t *testing.T) {
	h, p := pausedDebugSession(t)
	importWorkbenchKeys(t, h, `<keymap name="Eclipse"><action id="StepInto"><keyboard-shortcut first-keystroke="F5"/></action><action id="StepOver"><keyboard-shortcut first-keystroke="F6"/></action><action id="StepOut"><keyboard-shortcut first-keystroke="F7"/></action><action id="Resume"><keyboard-shortcut first-keystroke="F8"/></action><action id="Pause"><keyboard-shortcut first-keystroke="F9"/></action><action id="Stop"><keyboard-shortcut first-keystroke="F10"/></action></keymap>`)
	assertEnabled := func(id string, want bool) {
		t.Helper()
		for _, command := range h.app.commands() {
			if command.id == id {
				if command.runnable() != want {
					t.Fatalf("%s runnable=%v in %s, want %v", id, command.runnable(), p.debug.state, want)
				}
				return
			}
		}
		t.Fatalf("missing command %s", id)
	}
	assertEnabled(shortcuts.Pause, false)
	_, d := openSyncDocument(t, h, p.root, "source.txt")
	h.app.focusDocument(d.id)
	h.settle()
	if h.app.focusedDocument(h.driver.Snapshot().Focused) != d.view {
		t.Fatal("debug shortcuts require focus in the source editor for this test")
	}
	for index, key := range []gfx.Key{gfx.KeyF5, gfx.KeyF6, gfx.KeyF7} {
		if err := h.driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
		want := "stepped statement: " + []string{"stepIn", "next", "stepOut"}[index]
		awaitDocumentState(t, h, func() bool {
			return strings.Contains(debugConsoleText(p), want) && p.debug.state == "paused"
		})
	}
	if err := h.driver.Key(gfx.KeyF8, 0); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.debug.state == "running" })
	assertEnabled(shortcuts.StepOver, false)
	assertEnabled(shortcuts.Continue, false)
	assertEnabled(shortcuts.Pause, true)
	if err := h.driver.Key(gfx.KeyF6, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.debug.state != "running" || p.debug.failure != "" {
		t.Fatal("step key affected the running session")
	}
	if err := h.driver.Key(gfx.KeyF9, 0); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.debug.state == "paused" })
	assertEnabled(shortcuts.StepOver, true)
	if err := h.driver.Key(gfx.KeyF10, 0); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.debug.activeSession() == nil })
	for _, id := range []string{shortcuts.StepOver, shortcuts.StepInto, shortcuts.StepOut, shortcuts.Continue, shortcuts.Pause, shortcuts.Stop} {
		assertEnabled(id, false)
	}
}

func TestVSCodeF5ResumesPausedDebugSession(t *testing.T) {
	h, p := pausedDebugSession(t)
	result, err := core.NewClient().ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{Operation: "select", ID: "builtin:vscode"})
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Bindings[shortcuts.StartOrContinue]; len(got) != 1 || got[0] != "f5" {
		t.Fatalf("start/continue binding: %v", result.Bindings)
	}
	h.app.settings.Keymap = result.Bindings
	h.app.invalidator.Invalidate()
	h.settle()
	if err := h.driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.debug.state == "running" })
}
