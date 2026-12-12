package workbench

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"

	"github.com/vivaui/viva/gfx"
)

// primaryKey is the key held for the platform's primary modifier: Command on macOS, Control
// elsewhere.
func primaryKey() gfx.Key {
	if primaryModifier() == gfx.ModifierMeta {
		return gfx.KeyMetaLeft
	}
	return gfx.KeyControlLeft
}

// worktreeRow is where the Worktrees tab lays out the row of the worktree whose folder is name,
// in the rows the search leaves.
func (h *harness) worktreeRow(name string) gfx.Rect {
	h.t.Helper()
	shown := h.app.shownWorktrees(h.app.project)
	for i := range shown {
		if filepath.Base(shown[i].Path) == name {
			return h.topHit(h.app.worktreeView.list.RowID(i))
		}
	}
	h.t.Fatalf("no worktree row shows %q in %+v", name, shown)
	return gfx.Rect{}
}

// clickWorktreeRowsWith clicks the rows of the worktrees whose folders are names with key held,
// as a person adds rows with Cmd or Ctrl or extends a range with Shift.
func (h *harness) clickWorktreeRowsWith(key gfx.Key, names ...string) {
	h.t.Helper()
	if err := h.driver.KeyDown(key, ""); err != nil {
		h.t.Fatal(err)
	}
	for _, name := range names {
		h.sendClick(center(h.worktreeRow(name)))
		h.settle()
	}
	if err := h.driver.KeyUp(key, ""); err != nil {
		h.t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
	h.settleChain()
}

func TestWorktreeMultiSelect(t *testing.T) {
	dir, parent := newTestRepository(t), t.TempDir()
	for _, name := range []string{"feature-a", "feature-b", "hotfix"} {
		gitRun(t, dir, "worktree", "add", "-b", name, filepath.Join(parent, name))
	}
	h := newHarness(t, gitKernel{core.NewClient()})
	w := h.openWorktrees(t, dir)
	v := &h.app.worktreeView
	check := func(want int) {
		t.Helper()
		n := 0
		for i := range h.app.shownWorktrees(h.app.project) {
			if v.list.Chosen(i) {
				n++
			}
		}
		if n != want {
			t.Fatalf("selected %d rows, want %d", n, want)
		}
	}
	h.clickWorktreeRowsWith(primaryKey(), "hotfix")
	check(2)
	h.clickWorktreeRowsWith(primaryKey(), "hotfix")
	check(1)
	h.sendClick(center(h.worktreeRow("feature-a")))
	h.settleChain()
	h.clickWorktreeRowsWith(gfx.KeyShiftLeft, "hotfix")
	check(3)
	h.rightClickAt(h.worktreeRow("feature-b"))
	check(3)
	h.click(center(h.popupHit(v.choice.copyLabel(h.app))))
	if got, want := h.driver.Clipboard(), w.list[1].Path+"\n"+w.list[2].Path+"\n"+w.list[3].Path; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
	h.settleChain()
	h.app.loadWorktrees(h.app.project)
	h.await("refreshed worktrees", func() bool { return !w.loading && w.countsKnown })
	check(3)
	v.search.SetText("feature")
	h.app.invalidator.Invalidate()
	h.settleChain()
	check(2)
	v.search.SetText("")
	h.app.invalidator.Invalidate()
	h.settleChain()
	check(2)
	h.sendClick(center(h.worktreeRow("feature-b")))
	h.settleChain()
	check(1)
	if filepath.Base(w.selected) != "feature-b" {
		t.Fatalf("single details: %q", w.selected)
	}
	if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	check(4)
}
