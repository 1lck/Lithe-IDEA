package workbench

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestCommitFolderFoldIsScopedToSection(t *testing.T) {
	changes := []core.GitChange{{Path: "src/main.go"}, {Path: "README.md"}}
	groups := []core.GitChangedFolder{{Path: "", Files: []int{1}}, {Path: "src", Files: []int{0}}}
	for _, mode := range []string{"changelists", "repositories"} {
		t.Run(mode, func(t *testing.T) {
			p := &project{}
			p.git.status.Changes = changes
			if mode == "changelists" {
				p.lists.state.Lists = []core.ChangeList{{ID: changeListDefaultID}, {ID: "second"}}
				// Different files in the same directory can belong to different lists.
				p.git.status.Changes = []core.GitChange{changes[0], changes[1], {Path: "src/second.go"}, {Path: "LICENSE"}}
				p.lists.members = map[string]string{"src/second.go": "second", "LICENSE": "second"}
			} else {
				p.nested.repos = []nestedRepo{{id: "first", changes: changes}, {id: "second", changes: changes}}
				p.nested.groups.Groups = []core.WorkspaceChangeGroup{{ID: "first"}, {ID: "second"}}
			}
			f := &p.commit.files
			f.data = &commitFileData{sections: p.commitFileSections(), grouped: true}
			f.data.buildRows([][]core.GitChangedFolder{groups, groups})
			f.closed = map[commitFolderKey]bool{{f.data.sections[0].key, "src"}: true}
			f.collect(p)
			var files []string
			for _, i := range f.visible {
				if r := f.data.rows[i]; r.kind == commitFileLeaf {
					s := f.data.sections[r.section]
					files = append(files, s.changes[r.file].Path)
				}
			}
			want := []string{"README.md", "src/main.go", "README.md"}
			if mode == "changelists" {
				want = []string{"README.md", "src/second.go", "LICENSE"}
				if paths := p.selectableCommitPaths(); !slices.Equal(paths, want) {
					t.Fatalf("range selection order = %v, want %v", paths, want)
				}
			}
			if !slices.Equal(files, want) {
				t.Fatalf("files after folding the first src = %v, want %v", files, want)
			}
		})
	}
}

func TestCommitDirectoryView(t *testing.T) {
	root := newTestRepository(t)
	writeTreeFiles(t, root, "src/app/main.go", "tests/main.go")
	gitRun(t, root, "add", "src", "tests")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(root)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.groupByDirectory"))
	h.clickNamed(h.shared("git.previewFirstChange"))
	if len(p.diffs.list) != 1 || p.diffs.list[0].change.Path != "src/app/main.go" {
		t.Fatal("preview did not open the first file in the directory tree")
	}
	for _, want := range []string{"tests/main.go", "changed.txt"} {
		h.clickNamed(h.shared("git.diff.nextFile"))
		if got := p.diffs.list[0].change.Path; got != want {
			t.Fatalf("next diff = %q, want %q", got, want)
		}
	}
	gitRun(t, root, "restore", "changed.txt")
	h.clickNamed(h.app.text.Commit.Refresh)
	h.clickNamed(h.shared("git.diff.previousFile"))
	d := p.diffs.list[0]
	if d.change.Path != "tests/main.go" || len(d.files) != 2 || d.fileIndex() != 1 {
		t.Fatalf("navigation after restoring changed.txt = %q at %d of %d", d.change.Path, d.fileIndex(), len(d.files))
	}
	writeTreeFiles(t, root, "changed.txt")
	h.clickNamed(h.app.text.Commit.Refresh)
	if len(d.files) != 3 || d.files[2].Path != "changed.txt" {
		t.Fatalf("changed.txt did not regain its navigation position: %v", d.files)
	}
	h.clickNamed(h.shared("git.diff.previousFile"))
	// src holds only app, so compact folders, on by default, show them on one row src/app.
	fold := i18n.SharedFormat(h.app.language(), "git.log.collapse", map[string]string{"name": "src/app"})
	h.clickNamed(fold)
	if _, ok := h.findPageHit("src/app/main.go"); ok {
		t.Fatal("collapsed src/app still shows main.go")
	}
	h.pageHit("tests/main.go")
	h.clickNamed(i18n.SharedFormat(h.app.language(), "git.log.expand", map[string]string{"name": "src/app"}))
	h.clickNamed(h.app.text.Commit.UnstageFile("src/app/main.go"))
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "tests/main.go" {
		t.Fatalf("staged paths after clicking the src file = %q", got)
	}
	at := center(h.pageHit("tests/main.go").Bounds)
	if err := h.driver.DoubleClick(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if len(p.diffs.list) != 2 || p.diffs.list[1].change.Path != "tests/main.go" {
		t.Fatal("double-click did not open the diff of tests/main.go")
	}
	var stored map[string]any
	if _, err := h.app.store.Load(settingsFile, &stored); err != nil || stored["gitChangesFolderView"] != true {
		t.Fatalf("persisted directory view = %v, error = %v", stored["gitChangesFolderView"], err)
	}
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("desktop.files.compactFolders"))
	srcFold := i18n.SharedFormat(h.app.language(), "git.log.collapse", map[string]string{"name": "src"})
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit(srcFold); return ok })
	h.pageHit(fold)
	stored = nil
	if _, err := h.app.store.Load(settingsFile, &stored); err != nil || stored["disableCompactFolders"] != true {
		t.Fatalf("persisted compact folders off = %v, error = %v", stored["disableCompactFolders"], err)
	}
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("desktop.files.compactFolders"))
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit(srcFold); return !ok })
	h.pageHit(fold)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.flatList"))
	h.pageHit("tests/main.go")
	if _, ok := h.findPageHit(fold); ok {
		t.Fatal("flat list still has a directory fold")
	}
}

func TestCommitDirectoryTreeAlignmentFolderCheckboxAndRowToggle(t *testing.T) {
	root := newTestRepository(t)
	writeTreeFiles(t, root, "dao/IBaseDao.java", "dao/impl/BaseDaoImpl.java", "service/UserService.java")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	_ = h.openCommit(root)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.groupByDirectory"))
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit("dao/IBaseDao.java"); return ok })

	// 1. Sibling directory and file checkboxes must align on the same X column (top-level and nested).
	topDirBox := h.pageHit(h.app.text.Commit.StageFile("dao")).Bounds
	topFileBox := h.pageHit(h.app.text.Commit.StageFile("changed.txt")).Bounds
	if math.Abs(float64(topDirBox.X-topFileBox.X)) > 0.5 {
		t.Fatalf("top-level checkbox X mismatch: dir=%v, file=%v", topDirBox.X, topFileBox.X)
	}
	nestedDirBox := h.pageHit(h.app.text.Commit.StageFile("dao/impl")).Bounds
	nestedFileBox := h.pageHit(h.app.text.Commit.StageFile("dao/IBaseDao.java")).Bounds
	if math.Abs(float64(nestedDirBox.X-nestedFileBox.X)) > 0.5 {
		t.Fatalf("nested sibling checkbox X mismatch: dir=%v, file=%v", nestedDirBox.X, nestedFileBox.X)
	}

	// 2. Clicking the directory row label (not just the fold chevron) collapses and expands it.
	h.clickNamed("dao/impl")
	if _, ok := h.findPageHit("dao/impl/BaseDaoImpl.java"); ok {
		t.Fatal("clicking the directory row did not collapse dao/impl")
	}
	h.clickNamed("dao/impl")
	h.pageHit("dao/impl/BaseDaoImpl.java")

	// 3. Clicking the directory checkbox stages and unstages every file under that directory.
	h.clickNamed(h.app.text.Commit.StageFile("dao"))
	awaitDocumentState(t, h, func() bool {
		_, ok := h.findPageHit(h.app.text.Commit.UnstageFile("dao"))
		return ok
	})
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "dao/IBaseDao.java\ndao/impl/BaseDaoImpl.java" {
		t.Fatalf("staged paths after folder checkbox = %q", got)
	}
	h.clickNamed(h.app.text.Commit.UnstageFile("dao"))
	awaitDocumentState(t, h, func() bool {
		_, ok := h.findPageHit(h.app.text.Commit.StageFile("dao"))
		return ok
	})
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("staged paths after unstaging folder checkbox = %q", got)
	}

	// 4. Toolbar Collapse All and Expand All fold and reopen every directory in the Commit tree.
	h.clickNamed(h.shared("files.collapseAll"))
	if _, ok := h.findPageHit("dao/IBaseDao.java"); ok {
		t.Fatal("Collapse All left dao/IBaseDao.java visible")
	}
	if _, ok := h.findPageHit("service/UserService.java"); ok {
		t.Fatal("Collapse All left service/UserService.java visible")
	}
	h.clickNamed(h.shared("outline.expandAll"))
	h.pageHit("dao/IBaseDao.java")
	h.pageHit("dao/impl/BaseDaoImpl.java")
	h.pageHit("service/UserService.java")
}

func TestCommitEnterOpensSelectedDiffAndTogglesFolder(t *testing.T) {
	root := newTestRepository(t)
	writeTreeFiles(t, root, "src/a.txt", "src/b.txt")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(root)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.groupByDirectory"))
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit("src/a.txt"); return ok })

	// Single click selects the file without opening Diff.
	h.clickNamed("src/a.txt")
	if len(p.diffs.list) != 0 {
		t.Fatalf("single click opened %d diff tabs, want selection only", len(p.diffs.list))
	}

	// Pressing Enter on the selected file opens its Diff preview directly (always on, no toggle needed).
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if len(p.diffs.list) != 1 || p.diffs.list[0].change.Path != "src/a.txt" {
		t.Fatalf("Enter on selected file opened %+v, want src/a.txt", p.diffs.list)
	}

	// Arrow Down moves selection to the next file and Enter opens its Diff preview.
	h.clickNamed("src/a.txt")
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.lists.selected != "src/b.txt" {
		t.Fatalf("Down arrow selected %q, want src/b.txt", p.lists.selected)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if len(p.diffs.list) != 2 || p.diffs.list[1].change.Path != "src/b.txt" {
		t.Fatalf("Enter after Down arrow opened %+v, want src/b.txt", p.diffs.list)
	}

	// Clicking a folder row collapses it, and pressing Enter expands it back.
	h.clickNamed("src")
	if _, ok := h.findPageHit("src/a.txt"); ok {
		t.Fatal("clicking folder src did not collapse it")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.pageHit("src/a.txt")
}

// controlledCommitKernel gates GitChangedFolderTree and GitStage deterministically so
// tests can observe intermediate frames while background work is in flight.
type controlledCommitKernel struct {
	*gitKernel

	folderTreeCalls atomic.Int32

	mu            sync.Mutex
	folderStarted chan struct{}
	folderRelease chan struct{}

	stageCalls   [][]string
	stageStarted chan struct{}
	stageRelease chan struct{}
	stageErr     error
}

func (k *controlledCommitKernel) GitChangedFolderTree(ctx context.Context, paths []string, compact bool) ([]core.GitChangedFolder, error) {
	k.folderTreeCalls.Add(1)
	k.mu.Lock()
	started, release := k.folderStarted, k.folderRelease
	k.folderStarted, k.folderRelease = nil, nil
	k.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return k.gitKernel.GitChangedFolderTree(ctx, paths, compact)
}

func (k *controlledCommitKernel) GitStage(ctx context.Context, root string, paths []string) error {
	k.mu.Lock()
	k.stageCalls = append(k.stageCalls, slices.Clone(paths))
	started, release, forcedErr := k.stageStarted, k.stageRelease, k.stageErr
	k.stageStarted, k.stageRelease = nil, nil
	k.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if forcedErr != nil {
		return forcedErr
	}
	return k.gitKernel.GitStage(ctx, root, paths)
}

func TestCommitDirectoryRefreshKeepsTreeVisibleAndSkipsRedundantFolderRebuild(t *testing.T) {
	root := newTestRepository(t)
	writeTreeFiles(t, root, "src/a.txt", "src/b.txt")
	kernel := &controlledCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	_ = h.openCommit(root)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.groupByDirectory"))
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit("src/a.txt"); return ok })

	// 1. Refreshing when the changed file paths have not changed must not rebuild the
	// folder tree or trigger a second invalidation from single-repo nested discovery.
	before := kernel.folderTreeCalls.Load()
	h.clickNamed(h.app.text.Commit.Refresh)
	if after := kernel.folderTreeCalls.Load(); after != before {
		t.Fatalf("GitChangedFolderTree calls on unchanged refresh = %d -> %d, want no rebuild", before, after)
	}
	h.pageHit("src/a.txt")

	// 2. Refreshing after adding a new file must keep the previous tree visible while
	// GitChangedFolderTree is computing instead of flashing blank to "Loading...".
	writeTreeFiles(t, root, "src/c.txt")
	started := make(chan struct{})
	release := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	kernel.mu.Lock()
	kernel.folderStarted = started
	kernel.folderRelease = release
	kernel.mu.Unlock()

	h.sendClick(center(h.pageHit(h.app.text.Commit.Refresh).Bounds))
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	// Pump UI frames until the background GitStatus finishes and drawCommitFiles starts
	// GitChangedFolderTree.
	for {
		select {
		case <-started:
			goto folderRebuildStarted
		case <-deadline.C:
			t.Fatal("timed out waiting for GitChangedFolderTree to start")
		default:
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("Pump: %v", err)
			}
		}
	}

folderRebuildStarted:
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	if _, ok := h.findPageHit("src/a.txt"); !ok {
		t.Fatal("tree flashed blank while GitChangedFolderTree was rebuilding")
	}
	close(release)
	released = true
	h.settleChain()
	h.pageHit("src/c.txt")
}

func TestCommitCheckboxOptimisticToggleAndSerialStagingQueue(t *testing.T) {
	root := newTestRepository(t)
	writeTreeFiles(t, root, "src/a.txt", "src/b.txt", "src/c.txt")
	kernel := &controlledCommitKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	p := h.openCommit(root)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.groupByDirectory"))
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit("src/a.txt"); return ok })

	// Set a commit message so canCommit() only depends on staging readiness.
	p.commit.editor.Insert("feat: test")

	started := make(chan struct{})
	release := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	kernel.mu.Lock()
	kernel.stageStarted = started
	kernel.stageRelease = release
	kernel.mu.Unlock()

	// Click src/a.txt checkbox; it must flip optimistically while GitStage is still blocked.
	h.sendClick(center(h.pageHit(h.app.text.Commit.StageFile("src/a.txt")).Bounds))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first GitStage to start")
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	if _, ok := h.findPageHit(h.app.text.Commit.UnstageFile("src/a.txt")); !ok {
		t.Fatal("src/a.txt checkbox did not flip optimistically while GitStage was in flight")
	}
	if p.canCommit() {
		t.Fatal("canCommit() was true while a staging write was still in flight")
	}

	// While the first GitStage is still blocked, clicking src/b.txt and src/c.txt must
	// remain interactive, flip immediately, and coalesce into one queued GitStage write.
	h.sendClick(center(h.pageHit(h.app.text.Commit.StageFile("src/b.txt")).Bounds))
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	h.sendClick(center(h.pageHit(h.app.text.Commit.StageFile("src/c.txt")).Bounds))
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("Pump: %v", err)
	}
	if _, ok := h.findPageHit(h.app.text.Commit.UnstageFile("src/b.txt")); !ok {
		t.Fatal("src/b.txt checkbox did not flip optimistically while first GitStage was in flight")
	}
	if _, ok := h.findPageHit(h.app.text.Commit.UnstageFile("src/c.txt")); !ok {
		t.Fatal("src/c.txt checkbox did not flip optimistically while first GitStage was in flight")
	}

	close(release)
	released = true
	h.settleChain()

	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "src/a.txt\nsrc/b.txt\nsrc/c.txt" {
		t.Fatalf("staged paths after queued clicks = %q, want all three files", got)
	}
	kernel.mu.Lock()
	calls := slices.Clone(kernel.stageCalls)
	kernel.mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("GitStage calls = %v (count %d), want 2 coalesced serial calls", calls, len(calls))
	}
	if !p.canCommit() {
		t.Fatal("canCommit() stayed false after staging queue drained")
	}
}

func TestCommitCheckboxOptimisticRevertsOnStageFailure(t *testing.T) {
	root := newTestRepository(t)
	writeTreeFiles(t, root, "src/a.txt")
	kernel := &controlledCommitKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		stageErr:  errors.New("index locked"),
	}
	h := newHarness(t, kernel)
	_ = h.openCommit(root)
	h.clickNamed(h.shared("git.viewOptions"))
	h.clickNamed(h.shared("git.groupByDirectory"))
	awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit("src/a.txt"); return ok })

	h.clickNamed(h.app.text.Commit.StageFile("src/a.txt"))
	if _, ok := h.findPageHit(h.app.text.Commit.StageFile("src/a.txt")); !ok {
		t.Fatal("src/a.txt checkbox did not revert to unstaged after GitStage failed")
	}
	if got := gitRun(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("unexpected staged paths after failed GitStage = %q", got)
	}
}
