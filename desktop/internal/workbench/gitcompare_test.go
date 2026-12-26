package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// newTopicRepository is newTestRepository with a branch topic one commit ahead of main, which
// adds topic.txt, and an untracked notes.txt beside the change of changed.txt.
func newTopicRepository(t *testing.T) string {
	t.Helper()
	dir := newTestRepository(t)
	write := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "checkout", "-b", "topic")
	write("topic.txt", "topic\n")
	gitRun(t, dir, "add", "topic.txt")
	gitRun(t, dir, "commit", "-m", "topic")
	gitRun(t, dir, "checkout", "main")
	write("notes.txt", "note\n")
	return dir
}

// comparisonTab is the Diff tab of path that the comparison of base with target shows, nil
// when none does; target "" stands for the working tree.
func comparisonTab(p *project, base, target, path string) *diffTab {
	return comparisonTabAt(p, p.git.repositoryRoot(p.root), base, target, path)
}

func comparisonTabAt(p *project, root, base, target, path string) *diffTab {
	c := &diffComparison{base: core.GitReference{FullName: base}}
	if target != "" {
		c.target = &core.GitReference{FullName: target}
	}
	return p.diffs.showing(root, c.key(), path)
}

// The reference pane's compare button compares the current branch with the selected one and
// opens a read-only Diff tab of the file that differs, its sides named after the branches.
func TestBranchStripeComparesTheSelectedBranchWithTheCurrentOne(t *testing.T) {
	dir := newTopicRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	g := h.app.text.Git

	p.log.refSelected = "refs/heads/topic"
	h.app.post(func(*App) {})
	h.settle()
	h.clickNamed(g.CompareWithCurrent)
	h.await("the comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	d := comparisonTab(p, "refs/heads/main", "refs/heads/topic", "topic.txt")
	if d == nil || !d.readOnly() || d.err != "" || len(d.files) != 1 {
		t.Fatalf("comparison Diff tab = %+v, want a read-only tab of topic.txt alone", d)
	}
	h.await("the file's diff", func() bool { return !d.loading })
	if d.file == nil || d.err != "" {
		t.Fatalf("comparison Diff tab read %+v (%q), want topic.txt's diff", d.file, d.err)
	}
	if left, right := h.app.diffSideLabels(d); left != "main" || right != "topic" {
		t.Fatalf("comparison Diff tab sides %q and %q, want main and topic", left, right)
	}
}

// The filter bar's compare button compares the current branch with the working tree, the
// untracked files among the files, and the tab steps to an untracked one and reads it.
func TestLogToolbarComparesTheCurrentBranchWithTheWorkingTree(t *testing.T) {
	dir := newTopicRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	g := h.app.text.Git

	h.clickNamed(g.CompareBranch)
	h.await("the comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	i := slices.IndexFunc(p.diffs.list, func(d *diffTab) bool { return d.compare != nil })
	if i < 0 {
		t.Fatal("comparing with the working tree opened no Diff tab")
	}
	d := p.diffs.list[i]
	paths := make([]string, len(d.files))
	for j, f := range d.files {
		paths[j] = f.Path
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"changed.txt", "notes.txt"}) {
		t.Fatalf("comparison files %v, want changed.txt and the untracked notes.txt", paths)
	}
	if left, right := h.app.diffSideLabels(d); left != "main" || right != i18n.Shared(h.app.language(), "git.saved.worktree") {
		t.Fatalf("comparison Diff tab sides %q and %q, want main and the working tree", left, right)
	}
	for d.change.Path != "notes.txt" {
		h.app.stepFile(p, d, 1)
	}
	h.await("the untracked file's diff", func() bool { return !d.loading })
	if !d.untracked() || d.file == nil || d.err != "" {
		t.Fatalf("untracked comparison file read %+v (%q), want notes.txt's diff", d.file, d.err)
	}
	if comparisonTab(p, "refs/heads/main", "", "notes.txt") != d {
		t.Fatal("the comparison's tab is not found by its key")
	}
}

// A comparison with nothing to show opens no tab and says so.
func TestComparisonWithoutDifferencesSaysSo(t *testing.T) {
	dir := newTestRepository(t)
	gitRun(t, dir, "commit", "-am", "second")
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)

	h.app.compareReferences(p, p.log.currentReference(), nil)
	h.await("the comparison", func() bool { return !p.log.comparing })
	h.settle()
	if len(p.diffs.list) != 0 || h.app.notice != i18n.Shared(h.app.language(), "git.diff.noDifferences") {
		t.Fatalf("tabs %d, notice %q; want no tab and the notice that nothing differs", len(p.diffs.list), h.app.notice)
	}
}

// With HEAD detached the compare button compares HEAD with the working tree, and with another
// reference selected it is unavailable: Core compares a revision only with the working tree.
func TestPrimaryComparisonOfADetachedHead(t *testing.T) {
	topic := core.GitReference{FullName: "refs/heads/topic", ShortName: "topic", Kind: "local"}
	l := &gitLogState{}
	l.sections[0].refs = []core.GitReference{topic}
	if base, target, ok := l.primaryComparison(); !ok || target != nil || base.FullName != "HEAD" {
		t.Fatalf("detached without a selection: %+v %+v %v, want HEAD with the working tree", base, target, ok)
	}
	l.refSelected = topic.FullName
	if _, _, ok := l.primaryComparison(); ok {
		t.Fatal("detached with a branch selected: the comparison is offered")
	}
}

// The reference pane's settings menu opens the fetch options dialog.
func TestBranchSettingsMenuOpensTheFetchOptions(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	g := h.app.text.Git

	h.clickNamed(g.BranchSettings)
	if p.log.popover != logPopoverBranchSettings {
		t.Fatalf("popover %v after clicking the settings button, want its menu", p.log.popover)
	}
	h.clickNamed(g.FetchOptions)
	h.settle()
	if p.log.sync.dialog != syncDialogFetch || p.log.popover != logPopoverNone {
		t.Fatalf("sync dialog %v popover %v, want the fetch options and the menu closed", p.log.sync.dialog, p.log.popover)
	}
}

// newFileBranchComparisonRepository is a repository whose compare-single branch changes both
// a-first.txt and z-target.txt relative to main.
func newFileBranchComparisonRepository(t *testing.T) string {
	t.Helper()
	requireTestGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	write := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a-first.txt", "before\n")
	write("z-target.txt", "before\n")
	gitRun(t, dir, "add", "a-first.txt", "z-target.txt")
	gitRun(t, dir, "commit", "-m", "initial")
	gitRun(t, dir, "checkout", "-b", "compare-single")
	write("a-first.txt", "after\n")
	write("z-target.txt", "after\n")
	gitRun(t, dir, "commit", "-am", "compare")
	gitRun(t, dir, "checkout", "main")
	return dir
}

// A file's Compare with Branch compares that file alone and opens it first.
func TestFileCompareWithBranchLimitsComparisonToThatFile(t *testing.T) {
	dir := newFileBranchComparisonRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)

	h.rightClickNamed("z-target.txt")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	h.popupClick("compare-single")
	h.await("the comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := comparisonTabAt(p, root, "refs/heads/compare-single", "", "z-target.txt")
	if d == nil || len(d.files) != 1 || d.change.Path != "z-target.txt" || d.file == nil || d.err != "" {
		t.Fatalf("comparison Diff tab = %+v, want z-target.txt alone in %q", d, root)
	}
}

// When the compared branch has a directory where the working tree has the selected file, the
// comparison still shows that file alone, not the directory's contents.
func TestFileCompareWithBranchDoesNotIncludeDirectoryContents(t *testing.T) {
	dir := newFileBranchComparisonRepository(t)
	gitRun(t, dir, "checkout", "compare-single")
	if err := os.Remove(filepath.Join(dir, "z-target.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "z-target.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "z-target.txt", "nested.txt"), []byte("nested\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "z-target.txt")
	gitRun(t, dir, "commit", "-m", "replace file with directory")
	gitRun(t, dir, "checkout", "main")

	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	h.rightClickNamed("z-target.txt")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	h.popupClick("compare-single")
	h.await("the comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := comparisonTabAt(p, root, "refs/heads/compare-single", "", "z-target.txt")
	if d == nil || len(d.files) != 1 || d.change.Path != "z-target.txt" || d.file == nil || d.err != "" {
		t.Fatalf("comparison Diff tab = %+v, want z-target.txt alone in %q", d, root)
	}
}

// newNestedRepositoryComparisonWorkspace is a project repository A with a nested repository B.
// Each repository has a branch only it owns, and that branch changes one file.
func newNestedRepositoryComparisonWorkspace(t *testing.T) string {
	t.Helper()
	requireTestGit(t)
	root := t.TempDir()
	gitRun(t, root, "init")
	gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main-a")
	writeA := func(name, value string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeA("a-first-A.txt", "before\n")
	gitRun(t, root, "add", "a-first-A.txt")
	gitRun(t, root, "commit", "-m", "initial A")
	gitRun(t, root, "checkout", "-b", "only-a")
	writeA("a-first-A.txt", "after\n")
	gitRun(t, root, "commit", "-am", "compare A")
	gitRun(t, root, "checkout", "main-a")

	nested := filepath.Join(root, "B")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nested, "init")
	gitRun(t, nested, "symbolic-ref", "HEAD", "refs/heads/main-b")
	target := filepath.Join(nested, "z-target-B.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nested, "add", "z-target-B.txt")
	gitRun(t, nested, "commit", "-m", "initial B")
	gitRun(t, nested, "checkout", "-b", "only-b")
	if err := os.WriteFile(target, []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nested, "commit", "-am", "compare B")
	gitRun(t, nested, "checkout", "main-b")
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// In a workspace whose project repository contains a nested repository, a file of the nested
// repository lists and compares the nested repository's branches, not the log repository's.
func TestNestedRepositoryFileCompareWithBranchUsesItsOwnRepository(t *testing.T) {
	root := newNestedRepositoryComparisonWorkspace(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, root)
	h.settleUntil("discovering the nested repository", func() bool {
		return len(p.nested.repos) == 1 && p.nested.grouped
	})
	repo := p.nested.repos[0]
	h.settleUntil("reading the nested repository's references", func() bool {
		refs, ok := p.nested.references[repo.id]
		return ok && refs.err == nil && len(refs.sections[0].refs) > 0
	})

	folder := p.tree.find("B")
	if folder == nil {
		t.Fatal("the project tree does not list B")
	}
	h.app.toggleFolder(p, folder)
	h.settleUntil("listing B", func() bool { return p.tree.find("B/z-target-B.txt") != nil })
	h.rightClickNamed("z-target-B.txt")
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	popupLayer := -1
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "only-b" && !hit.IsLabel && int(hit.Layer) > popupLayer {
			popupLayer = int(hit.Layer)
		}
	}
	foreign := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "only-a" && !hit.IsLabel && int(hit.Layer) >= popupLayer {
			foreign = true
		}
	}
	if popupLayer < 0 || foreign {
		t.Fatal("the branch menu does not list the nested repository's own branches")
	}
	h.popupClick("only-b")
	h.await("the comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	var d *diffTab
	for _, tab := range p.diffs.list {
		if tab.compare != nil {
			d = tab
			break
		}
	}
	wantRoot := repo.root
	if d == nil || d.root != wantRoot || len(d.files) != 1 || d.change.Path != "z-target-B.txt" {
		t.Fatalf("comparison Diff tab = %+v, want z-target-B.txt alone in %q", d, wantRoot)
	}
}

func TestFileAndFolderCompareWithBranchLogsContextMenuSurface(t *testing.T) {
	dir := newFileBranchComparisonRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	p := h.openTree(t, dir)
	h.settleUntil("local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) > 0
	})

	assertCompareSurface := func(step string) {
		t.Helper()
		actions := recordedPerformedActions(logger)
		if !slices.Contains(actions, [2]string{"git.compare", string(surfaceContextMenu)}) {
			t.Fatalf("%s: performed actions = %v, want git.compare with context_menu surface", step, actions)
		}
		for _, act := range actions {
			if act[0] == "git.compare" && act[1] != string(surfaceContextMenu) {
				t.Fatalf("%s: git.compare recorded unexpected surface %q (actions=%v)", step, act[1], actions)
			}
		}
		resetRecordedLog(logger)
	}

	// 1. Single-file context menu Compare with Branch (rel != "").
	h.rightClickAt(h.treeRowHit("z-target.txt").Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	h.popupClick("compare-single")
	h.await("file branch comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	assertCompareSurface("file compareBranch")

	// 2. Folder context menu Compare with Branch (rel == "").
	h.rightClickAt(h.treeRowHit(filepath.Base(p.root)).Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	h.popupClick("compare-single")
	h.await("folder branch comparison", func() bool { return !p.log.comparing })
	h.settleChain()
	assertCompareSurface("folder compareBranch")
}
