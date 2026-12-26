package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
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
	preview, err := keymapimport.Parse(t.Context(), "idea", content, catalog)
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
	h := debugHarness(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "tests", "debug_source.go")
	if err := os.WriteFile(source, []byte("package tests\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	result, err := core.NewClient().ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{Operation: "select", ID: "builtin:vscode"})
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Bindings[shortcuts.StartOrContinue]; len(got) != 1 || got[0] != "f5" {
		t.Fatalf("start/continue binding: %v", result.Bindings)
	}
	h.app.settings.KeymapSchemes = result.State
	h.app.settings.Keymap = result.Bindings
	h.app.invalidator.Invalidate()
	h.settle()

	// Focused terminal keeps F5 instead of starting a debug session.
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
		h.settle()
	}
	awaitDocumentState(t, h, func() bool { return len(p.terms.list) > 0 })
	term := p.terms.list[0]
	h.app.focusTerminal(term.id)
	h.settle()
	awaitDocumentState(t, h, func() bool { return term.view.Owns(h.driver.Snapshot().Focused) })
	if err := h.driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.debug.activeSession() != nil || p.debug.preparing {
		t.Fatalf("F5 in focused terminal started debug: active=%v preparing=%v", p.debug.activeSession() != nil, p.debug.preparing)
	}

	// Focused editor starts debug on F5 when no session is active.
	// Keep the adapter's three-line source intact so its first stop can reveal line 3.
	h.app.openFileAtPosition(p, source, 0, 0)
	h.await("debug source open", func() bool { return p.docs.byPath(source) != nil })
	d := p.docs.byPath(source)
	focusEditor := func() {
		t.Helper()
		h.app.focusDocument(d.id)
		h.settleUntil("keyboard focus in the debug source", func() bool {
			return h.app.focusedDocument(h.driver.Snapshot().Focused) == d.view
		})
	}
	focusEditor()
	if err := h.driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	// The stopped event precedes the stack reply. Revealing its source requests
	// editor focus, so switching to the terminal before that reply races the reveal.
	awaitStateWithin(t, h, 30*time.Second, "F5 pauses and reveals the stopped frame", func() bool {
		if p.debug.failure != "" {
			t.Fatalf("debug start failed: %s", p.debug.failure)
		}
		line, _ := d.view.CaretUTF16()
		return p.debug.state == "paused" && p.debug.activeSession() != nil &&
			p.debug.pausedThread != nil && len(p.debug.frames) > 0 &&
			line == 2 && d.debugGutter.execution == 2
	})

	// Focused terminal also blocks F5 from resuming a paused session.
	h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
	h.settle()
	h.app.focusTerminal(term.id)
	h.settleUntil("terminal focus after the breakpoint", func() bool {
		return term.view.Owns(h.driver.Snapshot().Focused)
	})
	if err := h.driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.debug.state != "paused" {
		t.Fatalf("F5 in focused terminal resumed debug: state=%s", p.debug.state)
	}

	// Focused editor resumes on F5 when paused, and ignores F5 while running.
	focusEditor()
	if err := h.driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	awaitStateWithinDiag(t, h, 8*time.Second, "editor F5 resumes the paused session", func() bool {
		return p.debug.state == "running" && len(p.debug.frames) == 0
	}, func() string {
		return fmt.Sprintf("state=%s frames=%d editorFocused=%v", p.debug.state, len(p.debug.frames),
			h.app.focusedDocument(h.driver.Snapshot().Focused) == d.view)
	})
	if err := h.driver.Key(gfx.KeyF5, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.debug.state != "running" || p.debug.failure != "" {
		t.Fatalf("F5 while running affected session: state=%s failure=%q", p.debug.state, p.debug.failure)
	}
}

func TestVSCodeAndIDEAF1Dispatch(t *testing.T) {
	f := newSemanticFixture(t)
	f.d.view.GoToNavigation(0, 1, false)
	f.h.app.focusDocument(f.d.id)
	f.h.settle()

	vscode, err := core.NewClient().ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{Operation: "select", ID: "builtin:vscode"})
	if err != nil {
		t.Fatal(err)
	}
	f.h.app.settings.KeymapSchemes = vscode.State
	f.h.app.settings.Keymap = vscode.Bindings
	f.h.app.invalidator.Invalidate()
	f.h.settle()

	if err := f.h.driver.Key(gfx.KeyF1, 0); err != nil {
		t.Fatal(err)
	}
	f.h.settle()
	if !f.h.app.everywhereView.open || f.h.app.everywhereView.scope != everywhereScopeActions {
		t.Fatalf("VS Code F1 did not open Find Action: open=%v scope=%v", f.h.app.everywhereView.open, f.h.app.everywhereView.scope)
	}
	if got := f.kernel.requestCount(); got != 0 {
		t.Fatalf("VS Code F1 requested %d semantic ops, want 0", got)
	}
	if err := f.h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	f.h.settle()

	idea, err := core.NewClient().ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{Operation: "select", ID: "builtin:idea"})
	if err != nil {
		t.Fatal(err)
	}
	f.h.app.settings.KeymapSchemes = idea.State
	f.h.app.settings.Keymap = idea.Bindings
	f.h.app.invalidator.Invalidate()
	f.h.settle()
	f.h.app.focusDocument(f.d.id)
	f.h.settle()

	if runtime.GOOS == "darwin" {
		if err := f.h.driver.Key(gfx.KeyF1, 0); err != nil {
			t.Fatal(err)
		}
	} else {
		if _, err := f.h.driver.ShortcutChord(gfx.ModifierControl, 'q'); err != nil {
			t.Fatal(err)
		}
	}
	f.h.settle()
	if f.h.app.everywhereView.open {
		t.Fatal("IDEA Quick Documentation chord opened Find Action")
	}
	f.waitForRequests(t, 1)
	if got := f.kernel.request(0).Operation; got != pluginSemanticHover {
		t.Fatalf("IDEA Quick Documentation requested %s, want %s", got, pluginSemanticHover)
	}
}

func TestPersistedBuiltinVSCodeRestoresOnReload(t *testing.T) {
	h, _, _ := essentialsDocument(t, "hello\n")
	client := core.NewClient()
	selected, err := client.ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{
		State:     h.app.settings.KeymapSchemes,
		Current:   h.app.settings.Keymap,
		Operation: "select",
		ID:        "builtin:vscode",
	})
	if err != nil {
		t.Fatal(err)
	}
	h.app.settings.KeymapSchemes = selected.State
	h.app.settings.Keymap = shortcuts.Normalize(shortcuts.Overrides(selected.Bindings))
	h.app.saveSettings()
	h.await("saved builtin:vscode scheme", func() bool {
		var saved settings
		found, err := h.store.Load(settingsFile, &saved)
		return err == nil && found && saved.KeymapSchemes.Active == "builtin:vscode"
	})

	reloaded := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: client}, Store: h.store, Languages: []string{"en-US"}})
	if got := reloaded.app.settings.KeymapSchemes.Active; got != "builtin:vscode" {
		t.Fatalf("reloaded active scheme = %q, want builtin:vscode", got)
	}
	if !reflect.DeepEqual(reloaded.app.settings.Keymap[shortcuts.StartOrContinue], []string{"f5"}) {
		t.Fatalf("reloaded StartOrContinue = %v, want [f5]", reloaded.app.settings.Keymap[shortcuts.StartOrContinue])
	}
	if !reflect.DeepEqual(reloaded.app.settings.Keymap[shortcuts.Rename], []string{"f2"}) {
		t.Fatalf("reloaded Rename = %v, want [f2]", reloaded.app.settings.Keymap[shortcuts.Rename])
	}
}

func TestStandaloneAndDiffFunctionKeyRouting(t *testing.T) {
	vscode, err := core.NewClient().ReduceKeymapSchemes(t.Context(), core.KeymapSchemeRequest{Operation: "select", ID: "builtin:vscode"})
	if err != nil {
		t.Fatal(err)
	}

	// Standalone editor does not swallow VS Code F5 (Run group).
	root := t.TempDir()
	path := filepath.Join(root, "alone.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	opts := DesktopOptions(core.NewClient(), prefs, "test")
	opts.Languages = []string{"en-US"}
	opts.OpenFile = path
	opts.PluginRoot = filepath.Join(root, "unread-plugins")
	h := newHarnessWithOptions(t, opts)
	h.app.openStandaloneFile(path)
	h.await("standalone file", func() bool { return h.app.project != nil && h.app.project.docs.byPath(path) != nil })
	h.settle()
	h.app.settings.KeymapSchemes = vscode.State
	h.app.settings.Keymap = vscode.Bindings
	d := h.app.project.docs.byPath(path)
	if res, handled := h.app.pluginSemanticsTrigger(gfx.KeyEvent{Key: gfx.KeyF5, Target: d.hit}, h.app.project, d); res.Handled || handled {
		t.Fatalf("standalone editor swallowed F5: res=%+v handled=%v", res, handled)
	}

	// Diff editor routes VS Code F1 to Find Action.
	h2, p2, d2 := essentialsDocument(t, "line\n")
	h2.app.settings.KeymapSchemes = vscode.State
	h2.app.settings.Keymap = vscode.Bindings
	diffEd := &diffEditor{view: d2.view}
	tab := &diffTab{after: diffEd}
	if res, handled := h2.app.diffNavigationShortcut(p2, tab, diffEd, false, gfx.KeyEvent{Key: gfx.KeyF1}); !res.Handled || !handled {
		t.Fatalf("diff editor did not handle VS Code F1: res=%+v handled=%v", res, handled)
	}
	if !h2.app.everywhereView.open || h2.app.everywhereView.scope != everywhereScopeActions {
		t.Fatalf("diff editor F1 did not open Find Action: open=%v scope=%v", h2.app.everywhereView.open, h2.app.everywhereView.scope)
	}
}
