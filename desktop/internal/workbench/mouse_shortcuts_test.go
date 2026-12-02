package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// mouseFixture is a project with two files, b opened by a jump from a so Back has somewhere
// to go.
type mouseFixture struct {
	h          *harness
	p          *project
	a, b       string
	docA, docB *document
}

func newMouseFixture(t *testing.T) mouseFixture {
	t.Helper()
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	a, b := filepath.Join(root, "a.txt"), filepath.Join(root, "b.txt")
	for path, text := range map[string]string{a: "one\ntwo\nthree", b: "x\ny\nz"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, a)
	h.settle()
	h.app.openFileAtPosition(p, b, 2, 0)
	h.settle()
	return mouseFixture{h: h, p: p, a: a, b: b, docA: p.docs.byPath(a), docB: p.docs.byPath(b)}
}

// selectedPath is the file the editor group shows.
func (f mouseFixture) selectedPath() string {
	if d := f.p.selectedDocument(f.p.docs.group); d != nil {
		return d.path
	}
	return ""
}

// pressMouse presses and releases button at the middle of r, holding modifier when it is not
// zero, and paints what the press did.
func (h *harness) pressMouse(r gfx.Rect, button gfx.PointerButton, modifier gfx.Key) {
	h.t.Helper()
	at := center(r)
	if modifier != 0 {
		if err := h.driver.KeyDown(modifier, ""); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := h.driver.Press(at.X, at.Y, button); err != nil {
		h.t.Fatal(err)
	}
	if err := h.driver.Release(at.X, at.Y, button); err != nil {
		h.t.Fatal(err)
	}
	if modifier != 0 {
		if err := h.driver.KeyUp(modifier, ""); err != nil {
			h.t.Fatal(err)
		}
	}
	h.settle()
	h.frames()
}

// A middle click on a tab closes that tab, not the selected one, and a primary click on it
// only selects it.
func TestMiddleClickOnATabClosesIt(t *testing.T) {
	f := newMouseFixture(t)
	h := f.h
	tabA := h.tabHit(f.docA.name)
	h.pressMouse(tabA, gfx.PointerButtonPrimary, 0)
	if f.selectedPath() != f.a || f.p.docs.byPath(f.a) == nil {
		t.Fatalf("a primary click on a's tab: selected %q, a open %v", f.selectedPath(), f.p.docs.byPath(f.a) != nil)
	}
	tabB := h.tabHit(f.docB.name)
	h.pressMouse(tabB, gfx.PointerButtonMiddle, 0)
	awaitDocumentState(t, h, func() bool { return f.p.docs.byPath(f.b) == nil })
	if f.p.docs.byPath(f.a) == nil {
		t.Fatal("a middle click on b's tab closed a")
	}
}

// The mouse's side buttons go back and forward through the places the caret jumped from,
// wherever they are pressed, as Back and Forward do; the keymap does not bind them alone.
func TestSideButtonsGoBackAndForward(t *testing.T) {
	f := newMouseFixture(t)
	h := f.h
	editor := h.hit(f.docB.hit)
	h.pressMouse(editor, gfx.PointerButtonBack, 0)
	if f.selectedPath() != f.a {
		t.Fatalf("after the back button: %q", f.selectedPath())
	}
	h.pressMouse(h.hit(f.docA.hit), gfx.PointerButtonForward, 0)
	if f.selectedPath() != f.b {
		t.Fatalf("after the forward button: %q", f.selectedPath())
	}
}

// A modifier with the middle or a side button runs the action the user bound it to: Close Tab
// on Control and the middle button closes the selected tab wherever it is pressed, and Back,
// whose keys belong to the editor, takes its mouse chord from the window.
func TestUserMouseChordsRunTheirActions(t *testing.T) {
	f := newMouseFixture(t)
	h := f.h
	a := h.app
	closeChord := keymap.Chord{Modifiers: gfx.ModifierControl, Button: gfx.PointerButtonMiddle}
	backChord := keymap.Chord{Modifiers: gfx.ModifierShift, Button: gfx.PointerButtonForward}
	a.settings.Keymap = a.settings.Keymap.
		With(shortcuts.CloseTab, []keymap.Chord{closeChord}).
		With(shortcuts.NavigateBack, []keymap.Chord{backChord})
	a.invalidator.Invalidate()
	h.settle()

	h.pressMouse(h.hit(f.docB.hit), gfx.PointerButtonForward, gfx.KeyShiftLeft)
	if f.selectedPath() != f.a {
		t.Fatalf("Shift and the forward button, bound to Back: %q", f.selectedPath())
	}
	h.pressMouse(h.hit(f.docA.hit), gfx.PointerButtonMiddle, gfx.KeyControlLeft)
	awaitDocumentState(t, h, func() bool { return f.p.docs.byPath(f.a) == nil })
	if f.p.docs.byPath(f.b) == nil {
		t.Fatal("Control and the middle button closed b as well")
	}
}
