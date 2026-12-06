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
	"github.com/vivaui/viva/gfx"
)

type unavailableFileMenuDiscovery struct{ gitKernel }

func (unavailableFileMenuDiscovery) DiscoverWorkspaceRepositories(context.Context, string) ([]core.WorkspaceRepository, error) {
	return nil, errors.New("test repository discovery failure")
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
	h.click(center(h.button(itemCommit)))
	h.clickShared("git.viewOptions")
	h.clickShared("git.groupByDirectory")
	commitOpen := func() *diffTab {
		t.Helper()
		if !h.app.chrome.isOpen(catalogIndex[itemCommit]) {
			h.click(center(h.button(itemCommit)))
		}
		var row gfx.Hit
		h.await("the unstaged file row in Commit", func() bool {
			change, ok := p.git.changeAt(path)
			if !ok || change.Staged || !change.Worktree {
				return false
			}
			var shown bool
			row, shown = h.findPageHit(path)
			return shown
		})
		at := center(row.Bounds)
		if err := h.driver.DoubleClick(at.X, at.Y); err != nil {
			t.Fatal(err)
		}
		return fileMenuDiffReady(h, p, path)
	}
	d := commitOpen()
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
	if restored := commitOpen(); restored != restricted || !slices.Equal(restored.treeOrder, order) {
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
	h.settle()
	if d.change.Path != "f.txt" || d.after == nil || d.after.view.ReadOnly() || d.after.view.TextSnapshot().String() != reopenedText {
		t.Fatal("the existing Diff did not show the reopened editor's unsaved contents")
	}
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
}
