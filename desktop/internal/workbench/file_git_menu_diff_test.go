package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type unavailableFileMenuDiscovery struct{ gitKernel }

func (unavailableFileMenuDiscovery) DiscoverWorkspaceRepositories(context.Context, string) (core.WorkspaceRepositoriesResult, error) {
	return core.WorkspaceRepositoriesResult{}, errors.New("test repository discovery failure")
}

func fileMenuDiffRepository(t *testing.T, root string, paths ...string) {
	t.Helper()
	requireTestGit(t)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "init")
	for _, path := range paths {
		file := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("before "+path+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-m", "initial "+filepath.Base(root))
	for _, path := range paths {
		file := filepath.Join(root, filepath.FromSlash(path))
		if err := os.WriteFile(file, []byte("after "+path+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func fileMenuDiffTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func fileMenuDiffLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

func fileMenuDiffOptions(t *testing.T, kernel Kernel, theme themeChoice, language string) Options {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: theme, Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	return Options{Kernel: kernel, Store: prefs, Languages: []string{language}}
}

func fileMenuDiffClick(h *harness, bounds gfx.Rect) {
	h.t.Helper()
	h.rightClickAt(bounds)
	git := h.shared("desktop.files.gitSubmenu")
	if !slices.Contains(h.topMenuItems(), git) {
		h.t.Fatal("file menu has no Git submenu")
	}
	h.popupClick(git)
	show := h.shared("desktop.files.showDiff")
	if !slices.Contains(h.topMenuItems(), show) {
		h.t.Fatal("file menu has no Show Diff action")
	}
	h.popupClick(show)
}

func fileMenuDiffReady(h *harness, p *project, path string) *diffTab {
	h.t.Helper()
	h.settleUntil("loaded Diff for "+path, func() bool {
		d := p.selectedDiff(p.docs.group)
		return d != nil && d.change.Path == path && !d.loading
	})
	d := p.selectedDiff(p.docs.group)
	if d.file == nil || d.err != "" {
		h.t.Fatalf("Diff for %s failed: %s", path, d.err)
	}
	return d
}

// fileMenuDiffOpenFromCommit waits for the actual Commit row and its navigation
// snapshot so a double-click cannot land on the previous Diff or an ungrouped row.
func fileMenuDiffOpenFromCommit(h *harness, p *project, path string) *diffTab {
	h.t.Helper()
	if !h.app.chrome.isOpen(catalogIndex[itemCommit]) {
		h.click(center(h.button(itemCommit)))
	}
	if !h.app.settings.GitChangesFolderView {
		h.clickShared("git.viewOptions")
		h.clickShared("git.groupByDirectory")
	}
	// Publishing status queues repository discovery, which can invalidate the
	// Commit grouping again. Finish that refresh before taking the row's hit.
	h.settleChain()
	var row gfx.Hit
	h.await("the painted unstaged file row with Commit navigation", func() bool {
		change, ok := p.git.changeAt(path)
		if !ok || change.Staged || !change.Worktree || len(p.commitDiffFiles(change)) == 0 {
			return false
		}
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == path && hit.Role != gfx.RoleTab && !hit.IsLabel && !hit.ID.IsZero() && !h.treeRowOwned(hit.ID) {
				row = hit
				return true
			}
		}
		return false
	})
	at := center(row.Bounds)
	if err := h.driver.DoubleClick(at.X, at.Y); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
	return fileMenuDiffReady(h, p, path)
}

func TestFileGitMenuDiffRollbackReuse(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	checkFileMenuDiffRollbackReuse(t, h, func(string) {})
}

func checkFileMenuDiffRollbackReuse(t *testing.T, h *harness, capture func(string)) {
	root := fileMenuDiffTestRoot(t)
	const path = "src/f.txt"
	fileMenuDiffRepository(t, root, path, "z.txt")
	fileMenuDiffLink(t, "src", filepath.Join(root, "via"))
	p := h.openTree(t, root)
	h.openTreeFileTab(p, filepath.Join(root, "via", "f.txt"))
	d := fileMenuDiffOpenFromCommit(h, p, path)
	order := slices.Clone(d.treeOrder)
	files := slices.Clone(d.files)
	if len(order) < 2 || d.plan == nil || len(d.plan.Blocks) != 1 || d.root != root {
		t.Fatalf("Commit Diff root %q, order %v, plan %v", d.root, order, d.plan)
	}
	block := i18n.SharedFormat(h.app.language(), "desktop.gitReview.blockN", map[string]string{"n": "1"})
	rollback := block + " " + h.shared("git.diff.rollbackHunk")
	stage := block + " " + h.shared("git.diff.includeBlock")
	h.pageHit(rollback)
	capture("commit-diff")
	fileMenuDiffClick(h, h.tabHit("f.txt"))
	reopened := fileMenuDiffReady(h, p, path)
	capture("after-reopen")
	_, rollbackVisible := h.findPageHit(rollback)
	if reopened != d || len(p.diffs.list) != 1 || !rollbackVisible ||
		!slices.Equal(d.treeOrder, order) || !slices.EqualFunc(d.files, files, func(a, b core.GitChange) bool { return a.Path == b.Path }) {
		t.Fatalf("restricted reopen selected Diff %d (want %d), rollback visible %v, order %v (want %v)", reopened.id, d.id, rollbackVisible, d.treeOrder, order)
	}

	h.app.closeDiffTab(p, d.id)
	h.settle()
	fileMenuDiffClick(h, h.tabHit("f.txt"))
	restricted := fileMenuDiffReady(h, p, path)
	if restricted.id == d.id {
		t.Fatal("the closed Diff was reused")
	}
	fileMenuDiffClick(h, h.tabHit("f.txt"))
	if fileMenuDiffReady(h, p, path) != restricted {
		t.Fatal("reopening the restricted Diff created a second tab")
	}
	if _, shown := h.findPageHit(rollback); shown {
		t.Fatal("restricted Diff exposes rollback")
	}
	h.app.writeDiffBlock(p, restricted, restricted.plan.Blocks[0].ID, core.DiffBlockRollback)
	h.settle()
	expectTreeFileBytes(t, root, path, "after "+path+"\n")
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("rejected rollback changed the index: %q", got)
	}
	h.clickNamed(stage)
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != path {
		t.Fatalf("staging the restricted block staged %q, want %s", got, path)
	}
	gitRun(t, root, "reset", "HEAD", "--", path)
	h.app.reloadGit(p)
	h.settle()
	if restored := fileMenuDiffOpenFromCommit(h, p, path); restored != restricted || !slices.Equal(restored.treeOrder, order) {
		t.Fatalf("Commit did not reclaim the same Diff with its navigation: id %d, order %v", restored.id, restored.treeOrder)
	}
	h.clickNamed(rollback)
	h.clickShared("desktop.gitReview.cancel")
	expectTreeFileBytes(t, root, path, "after "+path+"\n")
	h.clickNamed(rollback)
	h.clickShared("git.rollback.confirm")
	expectTreeFileBytes(t, root, path, "before "+path+"\n")
}

func TestFileGitMenuDiffRepositoryNavigation(t *testing.T) {
	for _, surface := range []string{"tree", "tab"} {
		t.Run(surface, func(t *testing.T) {
			h := newHarness(t, unavailableFileMenuDiscovery{gitKernel{Client: core.NewClient()}})
			checkFileMenuDiffRepositoryNavigation(t, h, surface, func(string) {})
		})
	}
}

func checkFileMenuDiffRepositoryNavigation(t *testing.T, h *harness, surface string, capture func(string)) {
	root := fileMenuDiffTestRoot(t)
	fileMenuDiffRepository(t, root, "f.txt", "g.txt")
	link := filepath.Join(t.TempDir(), "project-link")
	fileMenuDiffLink(t, root, link)
	p := h.openTree(t, link)
	h.settleUntil("two changes under the project alias", func() bool { return len(p.git.status.Changes) == 2 })
	if p.git.repositoryRoot(p.root) != link || len(p.nested.discovered) != 0 || len(p.worktrees.list) != 0 {
		t.Fatalf("fixture has status root %q, %d discovered repositories, %d worktrees", p.git.repositoryRoot(p.root), len(p.nested.discovered), len(p.worktrees.list))
	}
	h.openTreeFileTab(p, filepath.Join(link, "f.txt"))
	bounds := h.treeRowHit("f.txt").Bounds
	if surface == "tab" {
		bounds = h.tabHit("f.txt")
	}
	fileMenuDiffClick(h, bounds)
	diff := fileMenuDiffReady(h, p, "f.txt")
	capture("first")
	if len(diff.files) != 2 || diff.fileIndex() != 0 {
		t.Fatalf("file menu navigation = %v at index %d, want f.txt then g.txt", diff.files, diff.fileIndex())
	}
	gitRoot, err := filepath.EvalSymlinks(diff.target().Root)
	if err != nil || gitRoot != root || diff.target().Path != "f.txt" {
		t.Errorf("initial Git target = %+v, want f.txt in %q", diff.target(), root)
	}
	t.Logf("Git root %q resolves to %q", diff.target().Root, root)
	// The menu initially saw g.txt as unstaged. Refresh only the repository status.
	gitRun(t, root, "add", "g.txt")
	h.app.reloadGit(p)
	h.settleUntil("g.txt staged in the repository status", func() bool {
		change, ok := p.git.changeAt("g.txt")
		return ok && change.Staged && !change.Worktree
	})
	h.clickShared("git.diff.nextFile")
	if next := fileMenuDiffReady(h, p, "g.txt"); next != diff || !next.staged || next.target().Root != diff.target().Root ||
		!strings.Contains(next.after.view.TextSnapshot().String(), "after g.txt") || next.fileIndex() != 1 {
		t.Fatalf("next Diff path %q, staged %v, root %q, index %d, text %q", next.change.Path, next.staged, next.root, next.fileIndex(), next.after.view.TextSnapshot().String())
	}
	capture("next")
	h.clickShared("git.diff.previousFile")
	if previous := fileMenuDiffReady(h, p, "f.txt"); previous != diff || previous.fileIndex() != 0 || previous.target().Root != diff.target().Root {
		t.Fatal("previous file did not return to f.txt in the original Diff")
	}
}

func TestFileGitMenuDiffReturnsToOwnDocument(t *testing.T) {
	for _, alias := range []bool{false, true} {
		name := "canonical"
		if alias {
			name = "directory-link"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarnessWithOptions(t, fileMenuDiffOptions(t, &gitKernel{Client: core.NewClient()}, "dark", "en-US"))
			checkFileMenuDiffReturnsToOwnDocument(t, h, alias, func(string) {})
		})
	}
}

func checkFileMenuDiffReturnsToOwnDocument(t *testing.T, h *harness, alias bool, capture func(string)) {
	root := fileMenuDiffTestRoot(t)
	fileMenuDiffRepository(t, root, "f.txt", "g.txt")
	workspace := root
	if alias {
		workspace = filepath.Join(t.TempDir(), "project-link")
		fileMenuDiffLink(t, root, workspace)
	}
	p := h.openTree(t, workspace)
	h.settleUntil("both working-copy changes", func() bool { return len(p.git.status.Changes) == 2 })
	anchor := h.openTreeFileTab(p, filepath.Join(workspace, "g.txt"))
	original := h.openTreeFileTab(p, filepath.Join(workspace, "f.txt"))
	h.rightClickAt(h.tabHit("f.txt"))
	h.clickShared("desktop.contextMenu.split")
	h.clickShared("desktop.contextMenu.splitMoveRight")
	group := p.terms.bench.GroupOf(documentMember(original.id)).ID
	h.click(center(h.tabHit("f.txt")))
	h.click(center(h.hit(original.hit)))
	original.view.GoToLine(1)
	h.typeText("unsaved editor\n")
	h.click(center(h.tabHit(anchor.name)))
	fileMenuDiffClick(h, h.treeRowHit("f.txt").Bounds)
	d := fileMenuDiffReady(h, p, "f.txt")
	if p.docs.group == group || d.plan == nil || d.after == nil || !d.after.view.ReadOnly() {
		t.Fatal("expected a read-only block Diff in the other split")
	}
	h.clickShared("git.openFile")
	h.settleUntil("an editor showing f.txt", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.name == "f.txt"
	})
	selected := p.selectedDocument(p.docs.group)
	capture("returned-editor")
	if selected != original || p.docs.group != group || len(p.docs.list) != 2 {
		t.Fatalf("returned to document %d in %s with %d documents, want original %d in %s with two", selected.id, p.docs.group, len(p.docs.list), original.id, group)
	}

	h.app.selectDiff(p, d.id)
	h.redraw()
	h.settle()
	h.clickShared("native.diffSettings")
	h.clickShared("git.diff.ignoreWhitespace")
	h.settleUntil("the writable Diff", func() bool {
		return !d.loading && d.after != nil && !d.after.view.ReadOnly()
	})
	initial := "unsaved editor\nafter f.txt\n"
	if got := d.after.view.TextSnapshot().String(); got != initial {
		t.Fatalf("editable side starts with %q, want %q", got, initial)
	}
	h.click(center(h.hit(d.after.hit)))
	d.after.view.GoToLine(1)
	h.typeText("from Diff\n")
	edited := "from Diff\n" + initial
	if got := original.view.TextSnapshot().String(); got != edited {
		t.Fatalf("original editor after typing in the Diff = %q, want %q", got, edited)
	}
	if alias && d.root == root {
		// The usual Worktrees route can reopen the same canonical Diff. The edit
		// still belongs to the existing editor after the navigation source changes.
		reopened := h.app.openDiffIn(p, root, d.change, surfaceContextMenu)
		h.settleUntil("the reopened writable Diff", func() bool { return !d.loading && d.after != nil })
		if reopened != d || d.after.view.ReadOnly() || d.after.view.TextSnapshot().String() != edited {
			t.Fatal("a normal reopen replaced the working-copy buffer with unsaved edits")
		}
		fileMenuDiffClick(h, h.treeRowHit("f.txt").Bounds)
		h.settleUntil("the file menu's writable Diff", func() bool { return !d.loading && d.after != nil })
		h.click(center(h.hit(d.after.hit)))
	}
	if err := h.driver.Chord(primaryModifier(), "z"); err != nil {
		t.Fatal(err)
	}
	if got := d.after.view.TextSnapshot().String(); got != initial {
		t.Fatalf("undo in Diff = %q, want %q", got, initial)
	}
	if err := h.driver.Chord(primaryModifier()|gfx.ModifierShift, "z"); err != nil {
		t.Fatal(err)
	}
	h.clickShared("git.openFile")
	if got := p.selectedDocument(p.docs.group); got != original || got.view.TextSnapshot().String() != edited {
		t.Fatal("redo and return did not preserve the edited document")
	}
	h.click(center(h.hit(original.hit)))
	if err := h.driver.Chord(primaryModifier(), "s"); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("saved original document", func() bool { return !original.dirty() })
	expectTreeFileBytes(t, root, "f.txt", edited)

	// Keep the same Diff on f.txt while its editor is closed and opened again.
	original.view.GoToLine(1)
	h.typeText("unsaved before close\n")
	edited = "unsaved before close\n" + edited
	h.app.closeDocument(p, original.id)
	h.await("the original editor closed", func() bool { return p.docs.find(original.id) == nil })
	expectTreeFileBytes(t, root, "f.txt", edited)
	reopened := h.openTreeFileTab(p, filepath.Join(workspace, "f.txt"))
	h.click(center(h.hit(reopened.hit)))
	reopened.view.GoToLine(1)
	h.typeText("unsaved after reopen\n")
	reopenedText := "unsaved after reopen\n" + edited
	h.app.selectDiff(p, d.id)
	h.redraw()
	h.await("the kept Diff's Open File control", func() bool {
		_, shown := h.findPageHit(h.shared("git.openFile"))
		return shown
	})
	h.clickShared("git.openFile")
	h.await("the selected editor for f.txt", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.name == "f.txt"
	})
	capture("returned-reopened-editor")
	// Count editor tabs. A background working-copy read can leave a clean tabless buffer.
	tabs := 0
	for _, doc := range p.docs.list {
		if !doc.tabless {
			tabs++
		} else if doc.dirty() {
			t.Fatalf("returning left unexpected unsaved text in a tabless buffer for %q", doc.path)
		} else {
			t.Logf("a background read left a clean tabless buffer for %q", doc.path)
		}
	}
	if got := p.selectedDocument(p.docs.group); got != reopened || tabs != 2 {
		t.Fatalf("returned to document %d with %d editor tabs, want reopened %d with two", got.id, tabs, reopened.id)
	}

	h.app.selectDiff(p, d.id)
	h.redraw()
	// The kept Diff reloads its working-copy side in the background; on a slow runner one settle
	// can end before that, so wait for this result itself.
	h.await("the existing Diff showing the reopened editor's unsaved contents", func() bool {
		return !d.loading && d.change.Path == "f.txt" && d.after != nil && !d.after.view.ReadOnly() && d.after.view.TextSnapshot().String() == reopenedText
	})
	h.click(center(h.hit(d.after.hit)))
	d.after.view.GoToLine(1)
	h.typeText("from kept Diff\n")
	edited = "from kept Diff\n" + reopenedText
	if got := reopened.view.TextSnapshot().String(); got != edited {
		t.Fatalf("reopened editor after typing in the Diff = %q, want %q", got, edited)
	}
	if err := h.driver.Chord(primaryModifier(), "z"); err != nil {
		t.Fatal(err)
	}
	if got := reopened.view.TextSnapshot().String(); got != reopenedText || d.after.view.TextSnapshot().String() != reopenedText {
		t.Fatalf("undo in kept Diff left editor at %q, want %q", got, reopenedText)
	}
	if err := h.driver.Chord(primaryModifier()|gfx.ModifierShift, "z"); err != nil {
		t.Fatal(err)
	}
	if got := reopened.view.TextSnapshot().String(); got != edited || d.after.view.TextSnapshot().String() != edited {
		t.Fatalf("redo in kept Diff left editor at %q, want %q", got, edited)
	}
	h.clickShared("git.openFile")
	h.redraw()
	if got := p.selectedDocument(p.docs.group); got != reopened {
		t.Fatal("the opened file no longer uses the reopened editor")
	}
	h.click(center(h.hit(reopened.hit)))
	if err := h.driver.Chord(primaryModifier(), "s"); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("saved the reopened editor", func() bool { return !reopened.dirty() && !d.loading })
	expectTreeFileBytes(t, root, "f.txt", edited)
	if got := d.after.view.TextSnapshot().String(); got != edited {
		t.Fatalf("Diff refresh after saving = %q, want %q", got, edited)
	}
	original = reopened

	h.app.selectDiff(p, d.id)
	h.settle()
	h.app.stepFile(p, d, 1)
	if d.change.Path != "g.txt" {
		t.Fatalf("stepping left path %q, with files %v and busy %v", d.change.Path, d.files, d.busy)
	}
	h.settleUntil("read the Diff for g.txt", func() bool { return !d.loading })
	if d.err != "" || d.file == nil {
		t.Fatalf("read the Diff for g.txt: %q, with %d open Diff tabs", d.err, len(p.diffs.list))
	}
	h.clickShared("git.openFile")
	h.settleUntil("the selected g.txt editor", func() bool {
		return p.selectedDocument(p.docs.group) != nil && p.selectedDocument(p.docs.group).name == "g.txt"
	})
	if got := p.selectedDocument(p.docs.group); got != anchor {
		t.Fatalf("switching to g.txt selected document %d, want the already-open document %d", got.id, anchor.id)
	}
	h.app.closeDocument(p, original.id)
	h.settle()
	h.app.selectDiff(p, d.id)
	h.settle()
	h.app.stepFile(p, d, -1)
	if d.change.Path != "f.txt" {
		t.Fatalf("stepping left path %q, with files %v and busy %v", d.change.Path, d.files, d.busy)
	}
	h.settleUntil("read the Diff for f.txt", func() bool { return !d.loading })
	if d.err != "" || d.file == nil {
		t.Fatalf("read the Diff for f.txt: %q, with %d open Diff tabs", d.err, len(p.diffs.list))
	}
	h.clickShared("git.openFile")
	h.settleUntil("a newly opened editor for f.txt", func() bool {
		selected := p.selectedDocument(p.docs.group)
		return selected != nil && selected.name == "f.txt" && selected.id != original.id
	})
	if got := p.selectedDocument(p.docs.group).view.TextSnapshot().String(); got != edited {
		t.Fatalf("reopened file = %q, want saved contents %q", got, edited)
	}
}

func TestFileGitMenuDiffKeepsDirtyCanonicalBuffer(t *testing.T) {
	h := newHarnessWithOptions(t, fileMenuDiffOptions(t, &gitKernel{Client: core.NewClient()}, "dark", "en-US"))
	root := fileMenuDiffTestRoot(t)
	fileMenuDiffRepository(t, root, "f.txt")
	alias := filepath.Join(t.TempDir(), "project-link")
	fileMenuDiffLink(t, root, alias)
	p := h.openTree(t, alias)
	h.settleUntil("the own-repository change", func() bool { return len(p.git.status.Changes) == 1 })
	fileMenuDiffClick(h, h.treeRowHit("f.txt").Bounds)
	d := fileMenuDiffReady(h, p, "f.txt")
	h.clickShared("native.diffSettings")
	h.clickShared("git.diff.ignoreWhitespace")
	h.settleUntil("the Diff's writable buffer", func() bool { return !d.loading && d.after != nil && !d.after.view.ReadOnly() })
	canonical := p.docs.byPath(filepath.Join(d.root, "f.txt"))
	if canonical == nil || !canonical.tabless {
		t.Fatal("expected a tabless working-copy buffer under the canonical root")
	}
	h.click(center(h.hit(d.after.hit)))
	d.after.view.GoToLine(1)
	h.typeText("unsaved in canonical Diff\n")
	const edited = "unsaved in canonical Diff\nafter f.txt\n"
	opened := h.openTreeFileTab(p, filepath.Join(alias, "f.txt"))
	h.app.selectDiff(p, d.id)
	h.settle()
	if got := d.after.view.TextSnapshot().String(); got != edited || !canonical.dirty() {
		t.Fatalf("opening the alias displaced the dirty Diff buffer: %q, want %q", got, edited)
	}
	if got := opened.view.TextSnapshot().String(); got != "after f.txt\n" {
		t.Fatalf("the alias editor reads %q, want the unchanged disk contents", got)
	}
	h.clickShared("git.openFile")
	if got := p.selectedDocument(p.docs.group); got != canonical {
		t.Fatal("returning from the Diff did not select its dirty buffer")
	}
}

func TestFileGitMenuDiffIsolatesRepositories(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	checkFileMenuDiffIsolatesRepositories(t, h, func(string) {})
}

func checkFileMenuDiffIsolatesRepositories(t *testing.T, h *harness, capture func(string)) {
	root := fileMenuDiffTestRoot(t)
	a, b := filepath.Join(root, "A"), filepath.Join(root, "B")
	fileMenuDiffRepository(t, a, "same.txt", "a.txt")
	fileMenuDiffRepository(t, b, "same.txt", "z.txt")
	for _, repo := range []string{a, b} {
		name := filepath.Base(repo)
		gitRun(t, repo, "branch", "only-"+name)
		if err := os.WriteFile(filepath.Join(repo, "same.txt"), []byte("before same.txt\nonly "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := h.openTree(t, root)
	h.settleUntil("both repositories", func() bool { return p.nested.grouped && len(p.nested.repos) == 2 })
	aID := repositoryID(t, p, "A")
	h.app.setLogRepo(p, aID, "", "")
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.app.toggleFolder(p, p.tree.find("B"))
	h.settleUntil("B's file in the project tree", func() bool { return p.tree.find("B/same.txt") != nil })
	h.openTreeFileTab(p, filepath.Join(b, "same.txt"))
	wantCommit := gitRun(t, b, "rev-parse", "HEAD")
	for _, bounds := range []func() gfx.Rect{
		func() gfx.Rect { return h.treeRowHit("same.txt").Bounds },
		func() gfx.Rect { return h.tabHit("same.txt") },
	} {
		h.rightClickAt(bounds())
		h.popupClick(h.shared("desktop.files.gitSubmenu"))
		h.popupClick(h.shared("git.blame.annotate"))
		h.settleUntil("B's file annotations", func() bool { return p.review.blame.open && !p.review.blame.loading })
		blame := p.review.blame
		if blame.err != "" || !slices.Equal(blame.text, []string{"before same.txt", "only B"}) ||
			len(blame.lines) == 0 || blame.lines[0].Hash != wantCommit {
			t.Fatalf("B blame returned text %q, lines %v, error %q", blame.text, blame.lines, blame.err)
		}
		h.clickShared("desktop.gitReview.close")
		fileMenuDiffClick(h, bounds())
		d := fileMenuDiffReady(h, p, "same.txt")
		if d.root != b || len(d.files) != 2 || d.files[0].Path != "same.txt" || d.files[1].Path != "z.txt" ||
			!strings.Contains(d.after.view.TextSnapshot().String(), "only B") || p.logRepoID() != aID {
			t.Fatalf("file menu Diff root %q, files %v, Git Log %q", d.root, d.files, p.logRepoID())
		}
	}

	// Show the two checkouts together in the evidence and keep the Diff open while the
	// Git Log selection changes.
	h.relayLogBar()
	choose := h.app.text.Git.Repositories.Choose
	h.click(center(h.hitLabeled(choose)))
	label := i18n.SharedFormat(h.app.language(), "desktop.nested.rootToggle", map[string]string{"name": "B"})
	h.click(center(h.hitLabeled(label)))
	h.settleUntil("both repositories in Git Log", func() bool {
		return p.walksSeveral() && !p.log.loading && len(p.log.graph.Rows) == 2
	})
	h.click(center(h.hitLabeled(choose)))
	h.relayLogBar()
	p.log.rootNames = true
	h.settle()
	if !h.shows("initial A") || !h.shows("initial B") {
		t.Fatal("Git Log did not render commits from both repositories")
	}
	capture("repositories")
	bDiff := p.selectedDiff(p.docs.group)
	h.app.toggleFolder(p, p.tree.find("B"))
	h.app.toggleFolder(p, p.tree.find("A"))
	h.settleUntil("A's same-named file in the project tree", func() bool { return p.tree.find("A/same.txt") != nil })
	fileMenuDiffClick(h, h.treeRowHit("same.txt").Bounds)
	aDiff := fileMenuDiffReady(h, p, "same.txt")
	if aDiff == bDiff || len(p.diffs.list) != 2 || aDiff.root != a ||
		!strings.Contains(aDiff.after.view.TextSnapshot().String(), "only A") ||
		!strings.Contains(bDiff.after.view.TextSnapshot().String(), "only B") {
		t.Fatal("the same-named files did not keep separate Diff tabs and contents")
	}
	capture("same-file-two-repositories")
	aGen := aDiff.gen
	h.app.selectDiff(p, bDiff.id)
	h.redraw()
	h.settle()
	h.clickShared("git.diff.nextFile")
	d := fileMenuDiffReady(h, p, "z.txt")
	if d.root != b || d.plan == nil || len(d.plan.Blocks) != 1 {
		t.Fatalf("navigation left B: root %q, plan %v", d.root, d.plan)
	}
	number := i18n.SharedFormat(h.app.language(), "desktop.gitReview.blockN", map[string]string{"n": "1"})
	h.clickNamed(number + " " + h.shared("git.diff.includeBlock"))
	if staged := gitRun(t, b, "diff", "--cached", "--name-only"); staged != "z.txt" {
		t.Fatalf("B's staged files = %q, want z.txt", staged)
	}
	if staged := gitRun(t, a, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("staging the Diff changed A's index: %q", staged)
	}
	if p.diffs.find(aDiff.id) != aDiff || aDiff.gen != aGen {
		t.Fatal("staging in B reloaded or replaced the same-named Diff in A")
	}
}

func TestFileGitMenuDiffRenameDetachesMovedEditor(t *testing.T) {
	h := newHarnessWithOptions(t, fileMenuDiffOptions(t, &gitKernel{Client: core.NewClient()}, "dark", "en-US"))
	checkFileMenuDiffRenameDetachesMovedEditor(t, h, func(string) {})
}

func checkFileMenuDiffRenameDetachesMovedEditor(t *testing.T, h *harness, capture func(string)) {
	const oldName, newName = "f.txt", "renamed.txt"
	const disk = "after f.txt\n"
	const draft = "NEW-ONLY\n" + disk
	root := fileMenuDiffTestRoot(t)
	fileMenuDiffRepository(t, root, oldName)
	alias := filepath.Join(fileMenuDiffTestRoot(t), "project-link")
	fileMenuDiffLink(t, root, alias)
	p := h.openTree(t, alias)
	oldPath, newPath := filepath.Join(alias, oldName), filepath.Join(alias, newName)
	doc := h.openTreeFileTab(p, oldPath)
	fileMenuDiffClick(h, h.treeRowHit(oldName).Bounds)
	d := fileMenuDiffReady(h, p, oldName)
	h.clickShared("native.diffSettings")
	h.clickShared("git.diff.ignoreWhitespace")
	h.settleUntil("writable old Diff", func() bool {
		return !d.loading && d.after != nil && !d.after.view.ReadOnly()
	})
	if d.root != root || d.root == alias || d.plan != nil || !d.ignoreSpace ||
		d.fileMenuDocument.id != doc.id || d.documentPath(p) != oldPath {
		t.Fatalf("expected a writable Diff via the repository-root link: Git target %+v, editor %q (binding %d, want %d)",
			d.target(), d.documentPath(p), d.fileMenuDocument.id, doc.id)
	}
	h.click(center(h.hit(d.after.hit)))
	capture("writable-before-rename")

	h.rightClickAt(h.treeRowHit(oldName).Bounds)
	h.popupClick(h.shared("desktop.files.rename"))
	h.clickShared("desktop.files.name")
	if err := h.driver.SelectText(0, len(oldName)); err != nil {
		t.Fatal(err)
	}
	h.typeText(newName)
	h.clickShared("desktop.files.renameAction")
	h.settleUntil("renamed tree row and same editor at its new path", func() bool {
		return p.tree.find(newName) != nil && p.docs.byPath(newPath) == doc && !d.loading
	})
	expectTreeFileBytes(t, root, newName, disk)
	h.frames()
	h.click(center(h.tabHit(newName)))
	h.click(center(h.hit(doc.hit)))
	doc.view.GoToLine(1)
	h.typeText("NEW-ONLY\n")
	if got := doc.view.TextSnapshot().String(); got != draft || !doc.dirty() {
		t.Fatalf("renamed editor = %q, dirty %v, want the unsaved draft", got, doc.dirty())
	}
	capture("renamed-editor-unsaved")

	h.click(center(h.tabHit(oldName)))
	h.settle()
	if p.selectedDiff(p.docs.group) != d || d.name() != oldName || d.target().Path != oldName {
		t.Fatal("rename did not leave the original Diff on the old file")
	}
	capture("old-diff-after-rename")
	var shown string
	var writable bool
	if d.after != nil {
		shown = d.after.view.TextSnapshot().String()
		writable = !d.after.view.ReadOnly()
	}
	t.Logf("old Diff %d title %q, Git path %q, editor path %q, writable %t, displayed text %q",
		d.id, d.name(), d.target().Path, d.documentPath(p), writable, shown)
	if writable || strings.Contains(shown, "NEW-ONLY") || d.documentPath(p) == newPath {
		t.Error("old Diff shows or targets the renamed editor")
	}
	focusedSide := false
	if d.after != nil {
		// A no-differences view can omit the pane entirely.
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.ID == d.after.hit && !hit.IsLabel {
				h.click(center(hit.Bounds))
				focusedSide = true
				d.after.view.GoToLine(1)
				if err := h.driver.Type("FROM-OLD-DIFF\n"); err != nil && (writable || !errors.Is(err, app.ErrNoTextInput)) {
					t.Fatal(err)
				}
				break
			}
		}
	}
	if got := doc.view.TextSnapshot().String(); got != draft {
		t.Errorf("input in old Diff changed renamed editor to %q", got)
	}
	if focusedSide {
		if err := h.driver.Chord(primaryModifier(), "s"); err != nil {
			t.Fatal(err)
		}
	} else if _, err := h.driver.ShortcutChord(primaryModifier(), 's'); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	renamedBytes, err := os.ReadFile(filepath.Join(root, newName))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("after the window Save chord: renamed editor dirty %t, disk %q", doc.dirty(), renamedBytes)
	if focusedSide {
		// Also exercise the editor's Save handler even on drivers that leave
		// this chord to the window. It must not choose the moved document.
		_, handled := d.after.view.Shortcut(gfx.KeyEvent{Target: d.after.hit, Text: "s", Modifiers: primaryModifier()})
		if !handled {
			t.Error("the painted Diff editor did not handle its Save chord")
		}
		h.settleChain()
		renamedBytes, err = os.ReadFile(filepath.Join(root, newName))
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("after the old Diff editor Save handler: renamed editor %q, dirty %t, disk %q",
		doc.view.TextSnapshot().String(), doc.dirty(), renamedBytes)
	if !doc.dirty() || string(renamedBytes) != disk {
		t.Error("saving from old Diff saved the renamed editor")
	}
	if _, err := os.Stat(filepath.Join(root, oldName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old path after rename and Diff save: %v, want absent", err)
	}

	h.clickShared("git.openFile")
	if p.selectedDocument(p.docs.group) == doc {
		t.Error("old Diff's Open File selected the renamed editor")
	}
	h.frames()
	h.click(center(h.tabHit(newName)))
	capture("renamed-editor-after-diff-save")
	if t.Failed() {
		return
	}
	h.click(center(h.hit(doc.hit)))
	if err := h.driver.Chord(primaryModifier(), "z"); err != nil {
		t.Fatal(err)
	}
	if got := doc.view.TextSnapshot().String(); got != disk {
		t.Fatalf("undo in renamed editor = %q, want %q", got, disk)
	}
	if err := h.driver.Chord(primaryModifier()|gfx.ModifierShift, "z"); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Chord(primaryModifier(), "s"); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("explicit save in the renamed editor", func() bool { return !doc.dirty() })
	expectTreeFileBytes(t, root, newName, draft)
	if _, err := os.Stat(filepath.Join(root, oldName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old path after the renamed editor's explicit save: %v, want absent", err)
	}
}

func TestFileGitMenuDiffRootAliasReuseAndReload(t *testing.T) {
	testFileMenuDiffRootAliasReuseAndReload(t, "commit-first")
}

func TestFileGitMenuDiffRootAliasReuseAndReloadMenuFirst(t *testing.T) {
	testFileMenuDiffRootAliasReuseAndReload(t, "menu-first")
}

func TestFileGitMenuDiffRootAliasReuseAndReloadMenuOnly(t *testing.T) {
	testFileMenuDiffRootAliasReuseAndReload(t, "menu-only")
}

func testFileMenuDiffRootAliasReuseAndReload(t *testing.T, order string) {
	t.Helper()
	kernel := unavailableFileMenuDiscovery{gitKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, fileMenuDiffOptions(t, kernel, "dark", "en-US"))
	checkFileMenuDiffRootAliasReuseAndReload(t, h, order, func(string) {})
}

func checkFileMenuDiffRootAliasReuseAndReload(t *testing.T, h *harness, order string, capture func(string)) {
	const file, other = "f.txt", "other.txt"
	parent := fileMenuDiffTestRoot(t)
	root, alias := filepath.Join(parent, "real"), filepath.Join(parent, "project-link")
	fileMenuDiffRepository(t, root, file, other)
	fileMenuDiffLink(t, root, alias)
	p := h.openTree(t, alias)
	h.settleUntil("both working-copy changes under the repository-root link", func() bool { return len(p.git.status.Changes) == 2 })
	if statusRoot := p.git.repositoryRoot(p.root); statusRoot != alias || root == alias ||
		len(p.nested.discovered) != 0 || len(p.worktrees.list) != 0 {
		t.Fatalf("expected the status root link and no discovery/worktree facts: root %q, discovered %v, worktrees %v",
			statusRoot, p.nested.discovered, p.worktrees.list)
	}
	showTree := func() {
		t.Helper()
		if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
			h.click(center(h.button(itemProject)))
		}
	}
	menuOpen := func() *diffTab {
		t.Helper()
		showTree()
		fileMenuDiffClick(h, h.treeRowHit(file).Bounds)
		d := fileMenuDiffReady(h, p, file)
		if d.target().Root != root || d.target().Path != file {
			t.Fatalf("file menu target %+v, want %s in resolved root %q", d.target(), file, root)
		}
		return d
	}

	var first, d *diffTab
	switch order {
	case "commit-first":
		first = fileMenuDiffOpenFromCommit(h, p, file)
		if first.target().Root != alias || !slices.Equal(first.treeOrder, []string{file, other}) {
			t.Fatalf("Commit fixture target %+v, order %v", first.target(), first.treeOrder)
		}
		d = menuOpen()
	case "menu-first":
		first = menuOpen()
		d = fileMenuDiffOpenFromCommit(h, p, file)
		if !slices.Equal(d.treeOrder, []string{file, other}) {
			t.Errorf("Commit did not restore its order: %v", d.treeOrder)
		}
	case "menu-only":
		first = menuOpen()
		d = first
	}
	t.Logf("status root %q, confirmed root %q, Diff IDs %d then %d, %d tabs", alias, root, first.id, d.id, len(p.diffs.list))
	capture("opened-diff")
	if first != d || len(p.diffs.list) != 1 {
		t.Error("the two entry points did not select one working-tree Diff")
	}
	h.clickShared("git.diff.nextFile")
	if next := fileMenuDiffReady(h, p, other); next != d {
		t.Fatal("Next File left the existing Diff tab")
	}
	h.clickShared("git.diff.previousFile")
	if previous := fileMenuDiffReady(h, p, file); previous != d {
		t.Fatal("Previous File left the existing Diff tab")
	}
	if d.differences() == 0 {
		t.Fatal("the target file has no visible changes before rollback")
	}

	// Preserve an unrelated staged change while rolling back this working-copy file.
	gitRun(t, root, "add", "--", other)
	h.app.reloadGit(p)
	h.await("the staged other file in status", func() bool {
		change, ok := p.git.changeAt(other)
		return ok && change.Staged && !change.Worktree
	})
	openRollback := func() {
		t.Helper()
		showTree()
		h.rightClickAt(h.treeRowHit(file).Bounds)
		h.popupClick(h.shared("desktop.files.gitSubmenu"))
		h.popupClick(h.shared("git.rollback"))
		r := p.review.rollback
		if !r.open || r.root != alias || len(r.changes) != 1 || r.changes[0].Path != file {
			t.Fatalf("rollback confirmation %+v, want just %s at the status root", r, file)
		}
	}
	gen := d.gen
	openRollback()
	capture("rollback-confirmation")
	h.clickShared("desktop.gitReview.cancel")
	expectTreeFileBytes(t, root, file, "after "+file+"\n")
	if p.selectedDiff(p.docs.group) != d || d.gen != gen || d.differences() == 0 {
		t.Fatal("cancelling rollback changed the selected Diff")
	}
	openRollback()
	h.clickShared("git.rollback.confirm")
	h.settleUntil("the original file restored by rollback", func() bool {
		_, changed := p.git.changeAt(file)
		return !p.review.rollback.open && !changed && !d.loading
	})
	h.settle()
	expectTreeFileBytes(t, root, file, gitRun(t, root, "show", "HEAD:"+file)+"\n")
	expectTreeFileBytes(t, root, other, "after "+other+"\n")
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != other {
		t.Errorf("rollback changed the staged paths: %q, want %q", got, other)
	}
	if got := gitRun(t, root, "show", ":"+other); got != "after "+other {
		t.Errorf("rollback changed the staged contents: %q", got)
	}
	t.Logf("after whole-file rollback: Diff %d, read generation %d -> %d, visible differences %d, error %q",
		d.id, gen, d.gen, d.differences(), d.err)
	if p.selectedDiff(p.docs.group) != d || d.gen <= gen || d.differences() != 0 || d.err != "" {
		t.Error("whole-file rollback did not refresh the original Diff to the restored contents")
	}
	capture("after-rollback")
	if h.shows("Git diff metadata is incomplete") {
		t.Error("the restored file showed a block-plan failure in the Git console")
	}
}

func TestFileGitMenuDiffRootAliasKeepsDraft(t *testing.T) {
	for _, firstMenu := range []bool{false, true} {
		name := "commit-first"
		if firstMenu {
			name = "menu-first"
		}
		t.Run(name, func(t *testing.T) {
			const file, draft = "f.txt", "unsaved in the Diff\nafter f.txt\n"
			parent := fileMenuDiffTestRoot(t)
			root, alias := filepath.Join(parent, "real"), filepath.Join(parent, "project-link")
			fileMenuDiffRepository(t, root, file)
			fileMenuDiffLink(t, root, alias)
			h := newHarnessWithOptions(t, fileMenuDiffOptions(t, unavailableFileMenuDiscovery{gitKernel{Client: core.NewClient()}}, "dark", "en-US"))
			p := h.openTree(t, alias)
			fromCommit := func() {
				t.Helper()
				h.app.openChange(p, changeNamed(t, p, file), surfaceButton)
			}
			fromMenu := func() {
				t.Helper()
				fileMenuDiffClick(h, h.treeRowHit(file).Bounds)
			}
			first, second := fromCommit, fromMenu
			if firstMenu {
				first, second = fromMenu, fromCommit
			}
			first()
			d := fileMenuDiffReady(h, p, file)
			h.clickShared("native.diffSettings")
			h.clickShared("git.diff.ignoreWhitespace")
			h.settleUntil("writable Diff backed by a tabless editor", func() bool {
				return !d.loading && d.after != nil && !d.after.view.ReadOnly()
			})
			originalPath := d.documentPath(p)
			doc := p.docs.byPath(originalPath)
			if doc == nil || !doc.tabless {
				t.Fatal("expected the first entry point to create a tabless editor")
			}
			h.click(center(h.hit(d.after.hit)))
			d.after.view.GoToLine(1)
			h.typeText("unsaved in the Diff\n")
			second()
			reopened := fileMenuDiffReady(h, p, file)
			if reopened != d || d.documentPath(p) != originalPath || !doc.dirty() ||
				d.after == nil || d.after.view.ReadOnly() || d.after.view.TextSnapshot().String() != draft {
				t.Fatalf("reopened Diff %d (want %d) did not keep the writable draft at %q", reopened.id, d.id, originalPath)
			}
			h.clickShared("git.openFile")
			if got := p.selectedDocument(p.docs.group); got != doc {
				t.Fatal("Open File did not select the document with the draft")
			}
			h.click(center(h.hit(doc.hit)))
			if err := h.driver.Chord(primaryModifier(), "s"); err != nil {
				t.Fatal(err)
			}
			h.settleUntil("the original document was saved", func() bool { return !doc.dirty() && !d.loading })
			expectTreeFileBytes(t, root, file, draft)
		})
	}
}

func TestFileGitMenuDiffRootAliasSession(t *testing.T) {
	alias := filepath.Join(string(filepath.Separator), "project-link")
	resolved := filepath.Join(string(filepath.Separator), "real")
	binding := core.NewRemoteWorkspace(alias, "/project-link", nil)
	binding.Attach("first")
	p := &project{
		root: alias, ctx: core.WithRemoteWorkspace(context.Background(), binding),
		remote: &remoteProject{binding: binding, session: "first"},
		git:    gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "."}},
	}
	p.trust.codeAllowed.Store(true)
	source := &fileMenuDiffSource{repoID: p.ownID(), session: "first", statusRoot: alias, root: resolved}
	if !source.aliases(p, alias, resolved) || !source.aliases(p, resolved, alias) {
		t.Fatal("the current trusted session did not accept the confirmed checkout")
	}
	p.trust.codeAllowed.Store(false)
	if source.aliases(p, alias, resolved) {
		t.Error("checkout confirmation survived revoked trust")
	}
	p.trust.codeAllowed.Store(true)
	binding.Detach()
	if source.aliases(p, alias, resolved) {
		t.Error("checkout confirmation survived a disconnected workspace")
	}
	p.remote.session = "second"
	binding.Attach("second")
	if source.aliases(p, alias, resolved) {
		t.Error("a replacement session reused the old checkout confirmation")
	}
	source.session = "second"
	if !source.aliases(p, alias, resolved) {
		t.Fatal("the replacement session did not accept its own checkout confirmation")
	}
	p.nested.discoveredSession = "second"
	p.nested.discovered = []core.WorkspaceRepository{{
		ID: p.ownID(), Role: core.RepositoryWorkspace, Path: filepath.ToSlash(resolved + "-different"),
	}}
	if source.aliases(p, alias, resolved) {
		t.Error("checkout confirmation overrode the current discovery of a different root")
	}
}

func TestFileGitMenuDiffRootAliasKeepsLinkedCheckoutSeparate(t *testing.T) {
	const file, indexFile = "f.txt", "index.txt"
	parent := fileMenuDiffTestRoot(t)
	root, alias, linked := filepath.Join(parent, "real"), filepath.Join(parent, "project-link"), filepath.Join(parent, "linked")
	fileMenuDiffRepository(t, root, file, indexFile)
	fileMenuDiffLink(t, root, alias)
	gitRun(t, root, "worktree", "add", "--detach", linked)
	if err := os.WriteFile(filepath.Join(linked, file), []byte("only linked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "--", indexFile)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, alias)
	fileMenuDiffClick(h, h.treeRowHit(file).Bounds)
	own := fileMenuDiffReady(h, p, file)
	if _, discovered := p.nested.own(); !discovered || own.target().Root != root {
		t.Fatal("expected the discovered own checkout at its resolved root")
	}
	h.app.openChange(p, changeNamed(t, p, file), surfaceButton)
	if fileMenuDiffReady(h, p, file) != own || own.target().Root != alias {
		t.Fatal("Commit did not reuse the discovered checkout's file-menu Diff")
	}
	h.app.layout.gitTab = gitTabWorktrees
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	h.redraw()
	h.await("the actual linked worktree", func() bool { return p.worktrees.loaded && p.worktrees.countsKnown })
	h.selectWorktreeAt(t, linked)
	h.clickNamed(h.app.text.Worktrees.Changes)
	changes := h.awaitWorktreeChanges("the linked checkout's own change", linked, func(c []core.GitChange) bool { return len(c) == 1 })
	change := changeAt(t, changes, file)
	h.app.openDiffIn(p, linked, change, surfaceButton)
	other := fileMenuDiffReady(h, p, file)
	if own == other || len(p.diffs.list) != 2 || own.target().Root != alias || other.target().Root != linked ||
		!strings.Contains(own.after.view.TextSnapshot().String(), "after f.txt") ||
		!strings.Contains(other.after.view.TextSnapshot().String(), "only linked") {
		t.Fatal("the two worktrees did not keep independent Diff tabs and text")
	}
	gen := own.gen
	h.app.openRollbackIn(p, linked, []core.GitChange{change})
	h.redraw()
	h.clickShared("git.rollback.confirm")
	h.awaitWorktreeChanges("the linked checkout rolled back", linked, func(c []core.GitChange) bool { return len(c) == 0 })
	expectTreeFileBytes(t, linked, file, "before "+file+"\n")
	expectTreeFileBytes(t, root, file, "after "+file+"\n")
	if p.diffs.find(own.id) != own || own.gen != gen || !strings.Contains(own.after.view.TextSnapshot().String(), "after f.txt") {
		t.Fatal("the linked checkout rollback reloaded or replaced the own checkout's Diff")
	}
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != indexFile {
		t.Errorf("own checkout index %q, want %s", got, indexFile)
	}
	if got := gitRun(t, linked, "diff", "--cached", "--name-only"); got != "" {
		t.Errorf("linked checkout index %q, want empty", got)
	}
}

func TestOpenFileWhileTablessReadInFlightOpensTab(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "f.txt")
	if err := os.WriteFile(path, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project

	h.app.openTablessDocument(p, path)
	if !p.docs.opening[path] {
		t.Fatal("expected tabless read to mark path as opening")
	}
	h.app.openFile(p, path)
	if !p.docs.openingWantsTab[path] {
		t.Fatal("expected openFile during in-flight tabless read to record openingWantsTab")
	}

	h.await("promoted tab for "+path, func() bool {
		d := p.selectedDocument(p.docs.group)
		return d != nil && d.path == path && !d.tabless && !d.checking && !d.checkPending
	})
	d := p.selectedDocument(p.docs.group)
	if got := d.view.TextSnapshot().String(); got != "hello\n" {
		t.Fatalf("document text = %q, want %q", got, "hello\n")
	}
	if p.docs.opening[path] || p.docs.openingWantsTab[path] {
		t.Fatalf("stale opening flags left behind: opening=%v wantsTab=%v", p.docs.opening[path], p.docs.openingWantsTab[path])
	}
}

func TestFileGitMenuDiffStepPreservesFilesOnRepoError(t *testing.T) {
	root := fileMenuDiffTestRoot(t)
	a := filepath.Join(root, "A")
	fileMenuDiffRepository(t, a, "a.txt", "b.txt")

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.settleUntil("nested repository A ready", func() bool {
		return p.nested.grouped && len(p.nested.repos) == 1
	})
	aID := repositoryID(t, p, "A")
	h.app.toggleFolder(p, p.tree.find("A"))
	h.settleUntil("A/a.txt in project tree", func() bool { return p.tree.find("A/a.txt") != nil })

	fileMenuDiffClick(h, h.treeRowHit("a.txt").Bounds)
	d := fileMenuDiffReady(h, p, "a.txt")
	if d.fileMenu == nil || len(d.files) != 2 || d.files[0].Path != "a.txt" || d.files[1].Path != "b.txt" {
		t.Fatalf("initial file-menu diff files = %v, fileMenu = %+v; want [a.txt b.txt]", d.files, d.fileMenu)
	}

	repo, ok := p.nested.repo(aID)
	if !ok {
		t.Fatalf("missing nested repository %q", aID)
	}
	savedChanges := slices.Clone(repo.changes)
	repo.err = errors.New("transient status failure")
	h.app.stepFile(p, d, 1)
	if d.change.Path != "a.txt" {
		t.Fatalf("stepFile while repo.err != nil moved to %q, want a.txt", d.change.Path)
	}
	if len(d.files) != 2 || d.files[0].Path != "a.txt" || d.files[1].Path != "b.txt" {
		t.Fatalf("stepFile while repo.err != nil cleared d.files to %v, want [a.txt b.txt]", d.files)
	}

	repo.err = nil
	h.app.stepFile(p, d, 1)
	if d.change.Path != "b.txt" {
		t.Fatalf("stepFile after recovery left path %q with files %v", d.change.Path, d.files)
	}
	h.settleUntil("Diff for b.txt after recovery", func() bool { return !d.loading })
	if d.err != "" || d.file == nil {
		t.Fatalf("Diff for b.txt after recovery failed: err=%q file=%v", d.err, d.file)
	}

	// When the repository is current and a file drops out of its changes, stepping still refuses
	// and updates d.files to match the confirmed list.
	repo.changes = slices.Clone(savedChanges[1:]) // only b.txt remains
	h.app.stepFile(p, d, -1)
	if d.change.Path != "b.txt" {
		t.Fatalf("stepFile to cleaned a.txt moved to %q, want b.txt", d.change.Path)
	}
	if len(d.files) != 1 || d.files[0].Path != "b.txt" {
		t.Fatalf("d.files after confirmed removal = %v, want [b.txt]", d.files)
	}
}
