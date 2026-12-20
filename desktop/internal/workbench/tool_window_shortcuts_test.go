package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/keymap"
)

// The Project shortcut opens the Project tool window and pressing it again closes the window.
func TestToolWindowShortcutTogglesProject(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.app.reduceChrome(core.SetChromeOpen(itemProject, false))
	h.redraw()
	if h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatal("the Project tool window is still open before the shortcut")
	}
	action, ok := shortcuts.Find("tool.project")
	if !ok {
		t.Fatal("tool.project is not in the shortcut catalog")
	}
	chords := h.app.settings.Keymap.Effective(action)
	if len(chords) != 1 || chords[0].Char == 0 {
		t.Fatalf("tool.project effective chords = %v, want the default numbered chord", chords)
	}
	press := func() {
		t.Helper()
		if _, err := h.driver.ShortcutChord(chords[0].Modifiers, rune(chords[0].Char)); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	press()
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatalf("%s did not open the Project tool window", shortcuts.Text(h.app.text, chords[0]))
	}
	press()
	if h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatalf("pressing %s again did not close the Project tool window", shortcuts.Text(h.app.text, chords[0]))
	}
}

// The Find Action command toggles a built-in tool window too, so the command palette and
// the shortcut agree while the window is open.
func TestToolWindowCommandTogglesWhileOpen(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	find := func() command {
		t.Helper()
		for _, c := range h.app.commands() {
			if c.id == toolCommandPrefix+itemProject {
				return c
			}
		}
		t.Fatal("tool.project is missing from the command catalog")
		return command{}
	}
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatal("the Project tool window did not start open")
	}
	cmd := find()
	if !cmd.runnable() {
		t.Fatal("the Project tool window command is disabled while its window is open")
	}
	h.app.startCommand(cmd, surfacePalette)
	h.settle()
	if h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatal("running the Project tool window command did not close the window")
	}
	cmd = find()
	if !cmd.runnable() {
		t.Fatal("the Project tool window command is disabled after closing its window")
	}
	h.app.startCommand(cmd, surfacePalette)
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatal("running the Project tool window command again did not reopen the window")
	}
}

// The Terminal shortcut opens the Terminal tool window and pressing it again closes it.
func TestToolWindowShortcutTogglesTerminal(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	path := filepath.Join(root, "main.txt")
	if err := os.WriteFile(path, []byte("text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settle()
	d := p.selectedDocument(p.docs.group)
	if d == nil {
		t.Fatal("the file did not open")
	}
	chord := toolWindowChord(t, h, "tool.terminal")
	if chord.Key == 0 {
		t.Fatalf("tool.terminal chord = %+v, want a named key", chord)
	}
	if h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		t.Fatal("the Terminal tool window started open")
	}
	press := func() {
		t.Helper()
		h.app.focusDocument(d.id)
		h.settle()
		if err := h.driver.Key(chord.Key, chord.Modifiers); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	press()
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		t.Fatal("the terminal shortcut did not open the Terminal tool window")
	}
	press()
	if h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		t.Fatal("the terminal shortcut did not close the Terminal tool window")
	}
}

// Tool window keys do nothing on the welcome screen and are not consumed there.
func TestToolWindowShortcutOnWelcomeScreenIsNotConsumed(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	if h.app.project != nil {
		t.Fatal("the welcome harness opened a project")
	}
	chord := toolWindowChord(t, h, "tool.project")
	handled, err := h.driver.ShortcutChord(chord.Modifiers, rune(chord.Char))
	if err != nil {
		t.Fatal(err)
	}
	if handled {
		t.Fatal("the Project shortcut was consumed on the welcome screen")
	}
	h.settle()
	if h.app.project != nil {
		t.Fatal("the Project shortcut opened a project")
	}
}

// An editor-only window runs only the file session's allowed commands, so its other tool
// window keys must reach the window as unhandled instead of being consumed.
func TestDocumentOnlyToolWindowShortcutsOnlyActOnAllowedCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(t.TempDir()), OpenFile: path})
	h.app.startupFile = ""
	h.app.openStandaloneFile(path)
	h.await("standalone document", func() bool {
		return h.app.documentOnly && h.app.project != nil && h.app.project.docs.byPath(path) != nil
	})
	if !h.app.documentCommands[toolCommandPrefix+itemTerminal] {
		t.Fatal("the file session policy did not allow the terminal command")
	}
	if h.app.documentCommands[toolCommandPrefix+itemProject] {
		t.Fatal("the file session policy allowed the Project tool window command")
	}
	projectChord := toolWindowChord(t, h, "tool.project")
	if _, err := h.driver.ShortcutChord(projectChord.Modifiers, rune(projectChord.Char)); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.chrome.isOpen(catalogIndex[itemProject]) {
		t.Fatal("the Project tool window opened in an editor-only window")
	}
	p := h.app.project
	d := p.selectedDocument(p.docs.group)
	if d == nil {
		t.Fatal("the standalone file did not open")
	}
	terminal := toolWindowChord(t, h, "tool.terminal")
	press := func() {
		t.Helper()
		h.app.focusDocument(d.id)
		h.settle()
		if err := h.driver.Key(terminal.Key, terminal.Modifiers); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	press()
	if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		t.Fatal("the terminal shortcut did not open the standalone terminal")
	}
	press()
	if h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
		t.Fatal("the terminal shortcut did not close the standalone terminal")
	}
	if got, _ := d.view.Text(); string(got) != "notes\n" {
		t.Fatalf("the document changed after tool window shortcuts: %q", got)
	}
}

// The Find command and its shortcut both open the Find tool window with the query focused.
func TestToolWindowFindCommandAndShortcutFocusTheQuery(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.app.reduceChrome(core.SetChromeOpen(itemFind, false))
	h.settle()
	if h.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("the Find tool window started open")
	}
	cmd := findCommand(t, h, toolCommandPrefix+itemFind)
	if !cmd.runnable() {
		t.Fatal("the Find tool window command is disabled")
	}
	h.app.startCommand(cmd, surfacePalette)
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("the Find command did not open the window")
	}
	if got := h.driver.Snapshot().Focused; got != searchQueryID {
		t.Fatalf("focus after the Find command = %v, want the query field", got)
	}
	cmd = findCommand(t, h, toolCommandPrefix+itemFind)
	if !cmd.runnable() {
		t.Fatal("the Find tool window command is disabled while its window is open")
	}
	h.app.startCommand(cmd, surfacePalette)
	h.settle()
	if h.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("the Find command did not close the window")
	}
	chord := toolWindowChord(t, h, "tool.find")
	handled, err := h.driver.ShortcutChord(chord.Modifiers, rune(chord.Char))
	if err != nil {
		t.Fatal(err)
	}
	if !handled {
		t.Fatal("the Find shortcut was not handled")
	}
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("the Find shortcut did not open the window")
	}
	if got := h.driver.Snapshot().Focused; got != searchQueryID {
		t.Fatalf("focus after the Find shortcut = %v, want the query field", got)
	}
}

// The catalog-generated command of a plugin tool window toggles the window like a built-in one.
func TestToolWindowCommandTogglesPluginWindow(t *testing.T) {
	h, _ := webPanelHarness(t)
	index, ok := h.app.chrome.index[webPanelWindow]
	if !ok {
		t.Fatal("the plugin tool window is not in the workbench catalog")
	}
	if h.app.chrome.isOpen(index) {
		t.Fatal("the plugin tool window started open")
	}
	id := toolCommandPrefix + webPanelWindow
	run := func() {
		t.Helper()
		cmd := findCommand(t, h, id)
		if !cmd.runnable() {
			t.Fatalf("%s is disabled", id)
		}
		h.app.startCommand(cmd, surfacePalette)
		h.settle()
	}
	run()
	if !h.app.chrome.isOpen(index) {
		t.Fatalf("%s did not open the plugin tool window", id)
	}
	run()
	if h.app.chrome.isOpen(index) {
		t.Fatalf("%s did not close the plugin tool window", id)
	}
}

// toolWindowChord is the single effective chord of a tool window action.
func toolWindowChord(t *testing.T, h *harness, id string) keymap.Chord {
	t.Helper()
	action, ok := shortcuts.Find(id)
	if !ok {
		t.Fatalf("%s is not in the shortcut catalog", id)
	}
	chords := h.app.settings.Keymap.Effective(action)
	if len(chords) != 1 {
		t.Fatalf("%s effective chords = %v, want one chord", id, chords)
	}
	return chords[0]
}

// findCommand returns the command with id from the window's command catalog.
func findCommand(t *testing.T, h *harness, id string) command {
	t.Helper()
	for _, c := range h.app.commands() {
		if c.id == id {
			return c
		}
	}
	t.Fatalf("%s is missing from the command catalog", id)
	return command{}
}
