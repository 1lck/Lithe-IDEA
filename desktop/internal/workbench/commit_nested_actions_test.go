package workbench

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestCommitNestedFileActions(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	checkCommitNestedFileActions(t, h, func(string) {})
}

func checkCommitNestedFileActions(t *testing.T, h *harness, capture func(string)) {
	root := fileMenuDiffTestRoot(t)
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	fileMenuDiffRepository(t, a, "same.txt", "a.txt")
	fileMenuDiffRepository(t, b, "same.txt", "z.txt")
	p := h.openWorkspaceFolder(root)
	h.click(center(h.button(itemCommit)))
	// Both files have the same Git path. Pick the row under the requested
	// repository, even when a Diff tab has the same label.
	row := func(repo string) gfx.Rect {
		t.Helper()
		var result gfx.Rect
		h.await("Commit row for "+repo+"/same.txt", func() bool {
			header, ok := h.findPageHit(repo)
			if !ok {
				return false
			}
			result = gfx.Rect{}
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Label == "same.txt" && !hit.IsLabel && !hit.Offscreen && hit.Role != gfx.RoleTab &&
					hit.Bounds.Y > header.Bounds.Y && (result.Width == 0 || hit.Bounds.Y < result.Y) {
					result = hit.Bounds
				}
			}
			return result.Width > 0
		})
		return result
	}
	h.click(center(row("B")))
	if len(p.diffs.list) != 0 || len(p.selectedPaths()) != 0 {
		t.Fatal("nested click opened a Diff or selected a path in the parent repository")
	}
	capture("selection")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if len(p.diffs.list) != 1 {
		t.Fatalf("Enter on B/same.txt opened %d Diff tabs, want 1", len(p.diffs.list))
	}
	d := fileMenuDiffReady(h, p, "same.txt")
	if d.root != b || len(d.files) != 2 || d.files[1].Path != "z.txt" || !d.hideRollback {
		t.Fatalf("B Diff root=%q files=%v hideRollback=%v", d.root, d.files, d.hideRollback)
	}
	at := center(row("A"))
	if err := h.driver.DoubleClick(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if got := fileMenuDiffReady(h, p, "same.txt"); got.root != a || got == d {
		t.Fatalf("double click on A reused B or opened %q", got.root)
	}
	h.rightClickAt(row("B"))
	capture("menu")
	if items := h.topMenuItems(); !slices.Contains(items, h.shared("git.showDiff")) || slices.Contains(items, h.shared("git.rollback")) {
		t.Fatalf("unexpected nested menu: %v", items)
	}
	h.popupClick(h.shared("git.showDiff"))
	if got := fileMenuDiffReady(h, p, "same.txt"); got != d {
		t.Fatalf("B menu selected Diff in %q, want original B tab", got.root)
	}
	h.rightClickAt(row("B"))
	h.popupClick(h.shared("desktop.files.open"))
	h.settleUntil("opening B/same.txt", func() bool {
		doc := p.docs.byPath(filepath.Join(b, "same.txt"))
		return doc != nil && p.selectedDocument(p.docs.group) == doc
	})
	h.rightClickAt(row("B"))
	h.popupClick(h.shared("desktop.files.stage"))
	h.settleUntil("nested staging finished", func() bool { return !p.commit.stagingActive() })
	if got := gitRun(t, b, "diff", "--cached", "--name-only"); got != "same.txt" {
		t.Fatalf("staged in B: %q", got)
	}
	if got := gitRun(t, a, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("also staged in A: %q", got)
	}
	h.rightClickAt(row("B"))
	h.popupClick(h.shared("desktop.files.unstage"))
	h.settleUntil("nested unstaging finished", func() bool { return !p.commit.stagingActive() })
	if got := gitRun(t, b, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("still staged in B: %q", got)
	}
}

func TestCommitNestedSelectionSurvivesRefresh(t *testing.T) {
	root := newWorkspaceFolder(t, "alpha", "beta")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(root)
	h.click(center(h.button(itemCommit)))
	h.clickNamed("beta.txt")
	writeTreeFiles(t, filepath.Join(root, "alpha"), "extra.txt")
	h.clickNamed(h.app.text.Commit.Refresh)
	h.await("inserted row before the selected file", func() bool {
		_, ok := h.findPageHit("extra.txt")
		return ok
	})
	f := &p.commit.files
	if f.list.Selected() != len(f.visible)-1 || f.nestedSelection.path != "beta.txt" {
		t.Fatalf("after refresh: selection=%+v cursor=%d, want beta.txt at %d", f.nestedSelection, f.list.Selected(), len(f.visible)-1)
	}
}
