package workbench

import (
	"errors"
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
	// A session can change while a menu is already on screen.
	h.rightClickAt(row("B"))
	p.nested.discoveredSession = "previous-session"
	h.app.invalidator.Invalidate()
	h.settle()
	capture("unavailable")
	assertCommitUnavailableMenu(t, h, "session changed while open")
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

// The last painted file can still receive a right click while its repository
// or session is becoming unavailable. Never expose actions for that stale row.
func TestCommitNestedUnavailableMenu(t *testing.T) {
	root := newWorkspaceFolder(t, "alpha", "beta")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(root)
	h.click(center(h.button(itemCommit)))
	id := repositoryID(t, p, "beta")
	repo, ok := p.nested.repo(id)
	if !ok {
		t.Fatal("missing beta repository")
	}
	check := func(reason string) {
		t.Helper()
		h.rightClickAt(h.pageHit("beta.txt").Bounds)
		assertCommitUnavailableMenu(t, h, reason)
		h.key(gfx.KeyEscape)
	}
	repo.err = errors.New("status unavailable")
	check("repository error")
	repo.err = nil
	session := p.nested.discoveredSession
	p.nested.discoveredSession = "previous-session"
	check("session changed")
	p.nested.discoveredSession = session
	p.trust.codeAllowed.Store(false)
	check("trust revoked")
	p.trust.codeAllowed.Store(true)
	repos := p.nested.repos
	p.nested.repos = slices.DeleteFunc(slices.Clone(repos), func(r nestedRepo) bool { return r.id == id })
	check("repository removed")
	p.nested.repos = repos
	h.rightClickAt(h.pageHit("beta.txt").Bounds)
	if !slices.Contains(h.topMenuItems(), h.shared("git.showDiff")) {
		t.Fatal("the restored repository did not regain its actions")
	}
}

func assertCommitUnavailableMenu(t *testing.T, h *harness, reason string) {
	t.Helper()
	label := h.shared("native.unavailable")
	if items := h.topMenuItems(); !slices.Equal(items, []string{label}) || !popupMenuItemHit(t, h, label).Disabled {
		t.Fatalf("%s: got menu %v, want only disabled %q", reason, items, label)
	}
}

func TestCommitNestedSelectionClearsWhenHidden(t *testing.T) {
	root := newWorkspaceFolder(t, "alpha", "beta")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(root)
	h.click(center(h.button(itemCommit)))
	f := &p.commit.files
	selectBeta := func() {
		t.Helper()
		h.clickNamed("beta.txt")
		if f.nestedSelection.path != "beta.txt" {
			t.Fatalf("selection before hiding row = %+v", f.nestedSelection)
		}
	}
	assertCleared := func(when string) {
		t.Helper()
		if f.nestedSelection != (nestedCommitFile{}) || f.list.Selected() != -1 {
			t.Fatalf("%s: stale selection %+v at %d", when, f.nestedSelection, f.list.Selected())
		}
	}
	selectBeta()
	// Find the fold button on beta's header, independent of repository order.
	header := center(h.pageHit("beta").Bounds)
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == h.shared("desktop.nested.collapse") && !hit.IsLabel && hit.Bounds.Y <= header.Y && header.Y < hit.Bounds.Y+hit.Bounds.Height {
			h.click(center(hit.Bounds))
			break
		}
	}
	if _, visible := h.findPageHit("beta.txt"); visible {
		t.Fatal("beta file still visible after folding its repository")
	}
	assertCleared("folded")
	h.clickNamed(h.shared("desktop.nested.expand"))
	h.pageHit("beta.txt")
	assertCleared("expanded")
	selectBeta()
	gitRun(t, filepath.Join(root, "beta"), "restore", "beta.txt")
	h.clickNamed(h.app.text.Commit.Refresh)
	h.await("clean beta file to leave the list", func() bool {
		_, visible := h.findPageHit("beta.txt")
		return !visible
	})
	h.pageHit("alpha.txt")
	assertCleared("removed by refresh")
}

func TestCommitNestedKeyboardAndRollback(t *testing.T) {
	root := newTestRepository(t)
	initNestedTestRepo(t, filepath.Join(root, "child"), "nested.txt", "initial child")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(root)
	h.await("parent and child changes", func() bool {
		_, ok := h.findPageHit("nested.txt")
		return ok && p.nested.grouped
	})
	rollback := h.shared("git.rollback.title")
	h.clickNamed("changed.txt")
	assertParent := func() {
		t.Helper()
		if p.lists.selected != "changed.txt" || p.commit.files.nestedSelection != (nestedCommitFile{}) || h.pageHit(rollback).Disabled {
			t.Fatalf("parent selection=%q nested=%+v rollback disabled=%v", p.lists.selected, p.commit.files.nestedSelection, h.pageHit(rollback).Disabled)
		}
	}
	assertParent()
	// The parent may also report the child directory itself as untracked.
	// Walk past any intervening rows, including the repository heading.
	for range len(p.commit.files.visible) {
		h.key(gfx.KeyDown)
		if p.commit.files.nestedSelection.path == "nested.txt" {
			break
		}
	}
	h.settle()
	want := nestedCommitFile{repositoryID(t, p, "child"), "nested.txt"}
	if p.commit.files.nestedSelection != want || len(p.selectedPaths()) != 0 || !h.pageHit(rollback).Disabled {
		t.Fatalf("nested selection=%+v parent paths=%v rollback disabled=%v", p.commit.files.nestedSelection, p.selectedPaths(), h.pageHit(rollback).Disabled)
	}
	for range len(p.commit.files.visible) {
		h.key(gfx.KeyUp)
		if p.lists.selected == "changed.txt" {
			break
		}
	}
	h.settle()
	assertParent()
	if len(p.diffs.list) != 0 {
		t.Fatal("arrow navigation opened a Diff")
	}
}

// The own checkout still uses one path-keyed row, including when a file
// has both staged and unstaged changes.
func TestCommitOwnRowIdentityAcrossStaging(t *testing.T) {
	root := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(root)
	const name = "changed.txt"
	id := h.pageHit(name).ID
	check := func(staged, worktree bool) {
		t.Helper()
		h.await("updated staging flags for "+name, func() bool {
			change, ok := p.git.changeAt(name)
			return ok && !p.commit.stagingActive() && change.Staged == staged && change.Worktree == worktree
		})
		if got := h.pageHit(name).ID; got != id {
			t.Fatalf("row ID changed from %v to %v (staged=%v worktree=%v)", id, got, staged, worktree)
		}
	}
	check(false, true)
	h.clickNamed(h.app.text.Commit.StageFile(name))
	check(true, false)
	writeTreeFiles(t, root, name)
	h.clickNamed(h.app.text.Commit.Refresh)
	check(true, true)
	h.clickNamed(h.app.text.Commit.StageFile(name))
	check(true, false)
	h.clickNamed(h.app.text.Commit.UnstageFile(name))
	check(false, true)
}
