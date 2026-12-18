package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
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
