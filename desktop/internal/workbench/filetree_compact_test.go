package workbench

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// treeRows is the rows the project tree laid out, each as its label and indent, the root as
// "/".
func treeRows(p *project) []string {
	rows := make([]string, 0, len(p.tree.rows))
	for _, n := range p.tree.rows {
		label := n.rowLabel()
		if n.path == "" {
			label = "/"
		}
		rows = append(rows, fmt.Sprintf("%s@%d", label, n.rowDepth()))
	}
	return rows
}

// awaitTreeRows waits until the project tree is idle and lays out want.
func awaitTreeRows(t *testing.T, h *harness, p *project, want []string) {
	t.Helper()
	h.await(fmt.Sprintf("tree rows %v", want), func() bool {
		return treeIdle(p) && !p.tree.rowsDirty && slices.Equal(treeRows(p), want)
	})
	h.settle()
}

// Compact folders: a folder that holds only a folder shares that folder's row, a/b/c, one
// level deeper than the folder above it, whose chevron opens and closes the whole chain. The
// view options of the Project tool window's header turn it off and on, and the choice is kept.
func TestProjectTreeCompactsMiddleFolders(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a/b/c/d.txt", "a/b/c/e.txt", "top.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	awaitTreeRows(t, h, p, []string{"/@0", "a@1", "top.txt@1"})

	// Opening a lists it, then b and c in turn, since each holds only a folder.
	h.click(center(h.treeChevronHit("a").Bounds))
	compact := []string{"/@0", "a/b/c@1", "d.txt@2", "e.txt@2", "top.txt@1"}
	awaitTreeRows(t, h, p, compact)
	h.treeRowHit("a/b/c")
	for _, dir := range []string{"a", "a/b", "a/b/c"} {
		if n := p.tree.find(dir); n == nil || !n.expanded || !n.listed {
			t.Fatalf("folder %s of the open chain is %+v", dir, n)
		}
	}

	h.click(center(h.treeAction(treeActionOptions).Bounds))
	h.popupClick(h.shared("desktop.files.compactFolders"))
	awaitTreeRows(t, h, p, []string{"/@0", "a@1", "b@2", "c@3", "d.txt@4", "e.txt@4", "top.txt@1"})
	var stored map[string]any
	if _, err := h.app.store.Load(settingsFile, &stored); err != nil || stored["disableCompactFolders"] != true {
		t.Fatalf("persisted compact folders off = %v, error = %v", stored["disableCompactFolders"], err)
	}

	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.treeAction(treeActionOptions).Bounds))
	h.popupClick(h.shared("desktop.files.compactFolders"))
	awaitTreeRows(t, h, p, compact)
	stored = nil
	if _, err := h.app.store.Load(settingsFile, &stored); err != nil || stored["disableCompactFolders"] != nil {
		t.Fatalf("persisted compact folders on = %v, error = %v", stored["disableCompactFolders"], err)
	}

	// The chevron of the row closes every folder of the chain, and opens them all again.
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.treeChevronHit("a/b/c").Bounds))
	awaitTreeRows(t, h, p, []string{"/@0", "a/b/c@1", "top.txt@1"})
	for _, dir := range []string{"a", "a/b", "a/b/c"} {
		if n := p.tree.find(dir); n == nil || n.expanded {
			t.Fatalf("folder %s of the closed chain is %+v", dir, n)
		}
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.treeChevronHit("a/b/c").Bounds))
	awaitTreeRows(t, h, p, compact)
}

// A folder whose row shows something of its own, a build module root or a marked folder, keeps
// that row, as IntelliJ IDEA keeps them out of compact chains, and the chain comes back when
// the mark goes.
func TestProjectTreeKeepsMarkedFoldersOnTheirOwnRows(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a/b/c/d.txt", "top.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.click(center(h.treeChevronHit("a").Bounds))
	compact := []string{"/@0", "a/b/c@1", "d.txt@2", "top.txt@1"}
	awaitTreeRows(t, h, p, compact)

	// A module root shares its row with no folder above or inside it.
	module := []core.BuildProject{{ID: "b", Name: "b", Path: "a/b"}}
	h.app.post(func(*App) { p.tree.changeModuleRoots(module, 1) })
	awaitTreeRows(t, h, p, []string{"/@0", "a@1", "b@2", "c@3", "d.txt@4", "top.txt@1"})
	h.app.post(func(*App) { p.tree.changeModuleRoots(module, -1) })
	awaitTreeRows(t, h, p, compact)

	// A folder marked as sources ends the chain above it; the folders inside a marked folder,
	// which only take its tint, still share a row.
	h.await("the project's directory rules", func() bool { return p.indexing.loaded })
	mark := func(path string, want []string) {
		t.Helper()
		rules := core.EmptyDirectoryRules()
		if path != "" {
			ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
			defer cancel()
			var err error
			if _, rules, err = core.NewClient().SetDirectoryRole(ctx, path, "sources", false, rules); err != nil {
				t.Fatal(err)
			}
		}
		h.app.post(func(a *App) {
			p.indexing.rules = rules
			a.refreshDirectoryPresentation(p)
		})
		awaitTreeRows(t, h, p, want)
	}
	mark("a/b/c", []string{"/@0", "a/b@1", "c@2", "d.txt@3", "top.txt@1"})
	mark("a", []string{"/@0", "a@1", "b/c@2", "d.txt@3", "top.txt@1"})
	mark("", compact)
}

// commitFolderRows is the folder and file rows of the Commit window's tree for the changed
// paths, each as its label and depth, as Core nests them with compact on or off.
func commitFolderRows(t *testing.T, paths []string, compact bool) ([]string, *commitFileData) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	folders, err := core.NewClient().GitChangedFolderTree(ctx, paths, compact)
	if err != nil {
		t.Fatal(err)
	}
	changes := make([]core.GitChange, len(paths))
	for i, name := range paths {
		changes[i] = core.GitChange{Path: name}
	}
	d := &commitFileData{sections: []commitFileSection{{changes: changes}}, grouped: true}
	d.buildRows([][]core.GitChangedFolder{folders})
	var rows []string
	for _, r := range d.rows {
		switch r.kind {
		case commitFolder:
			rows = append(rows, fmt.Sprintf("%s/@%d", r.label, r.depth))
		case commitFileLeaf:
			rows = append(rows, fmt.Sprintf("%s@%d", changes[r.file].Path, r.depth))
		}
	}
	return rows, d
}

// The Commit window's directory tree shows every folder above a changed file; with compact
// folders, a folder that holds only a folder shares its row, and a folder's row ends after
// everything inside it, so folding it hides them.
func TestCommitTreeCompactsMiddleFolders(t *testing.T) {
	paths := []string{"src/main/java/com/A.java", "src/main/java/com/B.java", "src/test/T.java", "README.md", "docs/x.md"}
	rows, d := commitFolderRows(t, paths, true)
	want := []string{
		"docs/@0", "docs/x.md@1",
		"src/@0", "main/java/com/@1", "src/main/java/com/A.java@2", "src/main/java/com/B.java@2",
		"test/@1", "src/test/T.java@2",
		"README.md@0",
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("compact rows = %v, want %v", rows, want)
	}
	for i, r := range d.rows {
		if r.kind == commitFolder && r.dir == "src" {
			if got := d.rows[r.end-1]; got.kind != commitFileLeaf || d.sections[0].changes[got.file].Path != "src/test/T.java" || i+1 >= r.end {
				t.Fatalf("the src row ends at %d, after %+v", r.end, got)
			}
		}
	}

	rows, _ = commitFolderRows(t, paths, false)
	want = []string{
		"docs/@0", "docs/x.md@1",
		"src/@0", "main/@1", "java/@2", "com/@3", "src/main/java/com/A.java@4", "src/main/java/com/B.java@4",
		"test/@1", "src/test/T.java@2",
		"README.md@0",
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("rows without compact = %v, want %v", rows, want)
	}
}
