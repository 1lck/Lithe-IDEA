package workbench

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func newManyBranchesRepository(t *testing.T, extraCount int) string {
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
	write("target.txt", "base\n")
	write("other.txt", "base\n")
	gitRun(t, dir, "add", "target.txt", "other.txt")
	gitRun(t, dir, "commit", "-m", "initial")

	for i := 1; i <= extraCount; i++ {
		name := fmt.Sprintf("branch-%02d", i)
		if i == extraCount {
			gitRun(t, dir, "checkout", "-b", name)
			write("target.txt", fmt.Sprintf("from %s\n", name))
			write("other.txt", fmt.Sprintf("from %s\n", name))
			gitRun(t, dir, "commit", "-am", "commit "+name)
			gitRun(t, dir, "checkout", "main")
		} else {
			gitRun(t, dir, "branch", name)
		}
	}
	return dir
}

func openCompareWithBranchSubmenuFromTreeFile(t *testing.T, h *harness, fileName string) {
	t.Helper()
	h.rightClickAt(h.treeRowHit(fileName).Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
}

func openCompareWithBranchSubmenuFromTreeFolder(t *testing.T, h *harness, folderName string) {
	t.Helper()
	h.rightClickAt(h.treeRowHit(folderName).Bounds)
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
}

func openCompareBranchPickerFromTreeFile(t *testing.T, h *harness, p *project, fileName string) {
	t.Helper()
	openCompareWithBranchSubmenuFromTreeFile(t, h, fileName)
	h.popupClick(h.shared("desktop.contextMenu.otherBranches"))
	h.await("compare branch picker opened", func() bool { return p.comparePicker.open })
}

func TestCompareBranchMenuOmitsOtherBranchesAtLimit(t *testing.T) {
	// main + 29 branches = 30 local branches total, matching gitMenuBranches.
	dir := newManyBranchesRepository(t, gitMenuBranches-1)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("all 30 local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == gitMenuBranches
	})

	otherLabel := h.shared("desktop.contextMenu.otherBranches")
	openCompareWithBranchSubmenuFromTreeFile(t, h, "target.txt")
	if items := h.topMenuItems(); slices.Contains(items, otherLabel) || !slices.Contains(items, "main") {
		t.Fatalf("tree file Compare with Branch at limit = %v, want main inline and no %q", items, otherLabel)
	}
	for range 3 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()

	openCompareWithBranchSubmenuFromTreeFolder(t, h, filepath.Base(p.root))
	if items := h.topMenuItems(); slices.Contains(items, otherLabel) || !slices.Contains(items, "main") {
		t.Fatalf("tree folder Compare with Branch at limit = %v, want main inline and no %q", items, otherLabel)
	}
}

func TestCompareBranchMenuShowsOtherBranchesWhenOverLimit(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	p := h.openTree(t, dir)
	h.settleUntil("all 36 local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	otherLabel := h.shared("desktop.contextMenu.otherBranches")

	// 1. Project tree file menu.
	openCompareWithBranchSubmenuFromTreeFile(t, h, "target.txt")
	if items := h.topMenuItems(); len(items) == 0 || items[0] != otherLabel {
		t.Fatalf("tree file Compare with Branch = %v, want %q first", items, otherLabel)
	}
	for range 3 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()

	// 2. Project tree folder menu.
	openCompareWithBranchSubmenuFromTreeFolder(t, h, filepath.Base(p.root))
	if items := h.topMenuItems(); len(items) == 0 || items[0] != otherLabel {
		t.Fatalf("tree folder Compare with Branch = %v, want %q first", items, otherLabel)
	}
	for range 3 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()

	// 3. Open file in editor: both editor tab menu and editor body menu expose Other Branches….
	targetPath := filepath.Join(dir, "target.txt")
	h.app.openFile(p, targetPath)
	h.settleUntil("target.txt opened", func() bool { return p.docs.byPath(targetPath) != nil })
	doc := p.docs.byPath(targetPath)

	h.rightClickAt(h.tabHit("target.txt"))
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	if items := h.topMenuItems(); len(items) == 0 || items[0] != otherLabel {
		t.Fatalf("editor tab Compare with Branch = %v, want %q first", items, otherLabel)
	}
	for range 3 {
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
	}
	h.settle()

	h.rightClickAt(h.topHit(doc.hit))
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	h.popupClick(h.shared("desktop.files.compareBranch"))
	if items := h.topMenuItems(); len(items) == 0 || items[0] != otherLabel {
		t.Fatalf("editor body Compare with Branch = %v, want %q first", items, otherLabel)
	}

	h.popupClick(otherLabel)
	h.await("compare branch picker opened from editor menu", func() bool { return p.comparePicker.open })
	if len(p.comparePicker.branches) != 36 || p.comparePicker.rel != "target.txt" {
		t.Fatalf("picker state = (%d branches, rel=%q), want 36 branches and target.txt", len(p.comparePicker.branches), p.comparePicker.rel)
	}

	logger.mu.Lock()
	foundAction := slices.ContainsFunc(logger.events, func(ev core.LogEvent) bool {
		return ev.Event == "app.action.performed" &&
			ev.Fields["action"] == "git.contextMenu.compareOtherBranches" &&
			ev.Fields["surface"] == string(surfaceContextMenu)
	})
	logger.mu.Unlock()
	if !foundAction {
		t.Fatal("expected app.action.performed event for git.contextMenu.compareOtherBranches")
	}
}

func TestCompareBranchPickerSearchNavigateAndCompareFile(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")

	h.typeText("branch-35")
	h.await("branch-35 search result", func() bool {
		return !p.comparePicker.loading && len(p.comparePicker.indices) == 1
	})
	if got := p.comparePicker.branches[p.comparePicker.indices[0]].ShortName; got != "branch-35" {
		t.Fatalf("filtered branch = %q, want branch-35", got)
	}

	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.comparePicker.open {
		t.Fatal("compare branch picker stayed open after Enter")
	}
	h.await("exact file comparison completed", func() bool { return !p.log.comparing })
	h.settleChain()

	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := comparisonTabAt(p, root, "refs/heads/branch-35", "", "target.txt")
	if d == nil || len(d.files) != 1 || d.change.Path != "target.txt" || d.file == nil || d.err != "" {
		t.Fatalf("comparison Diff tab = %+v, want target.txt alone against branch-35", d)
	}
}

func TestCompareBranchPickerKeyboardUpDownClearEmptyAndCancel(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	if p.comparePicker.selected != 0 {
		t.Fatalf("initial selected = %d, want 0", p.comparePicker.selected)
	}

	if err := h.driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.comparePicker.selected != 35 {
		t.Fatalf("selected after KeyUp wrap = %d, want 35", p.comparePicker.selected)
	}

	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.comparePicker.selected != 0 {
		t.Fatalf("selected after KeyDown wrap = %d, want 0", p.comparePicker.selected)
	}

	h.typeText("no-such-branch-xyz")
	h.await("empty search result", func() bool {
		return !p.comparePicker.loading && p.comparePicker.searched == "no-such-branch-xyz"
	})
	h.settle()
	if len(p.comparePicker.indices) != 0 {
		t.Fatalf("indices = %v, want empty", p.comparePicker.indices)
	}
	if _, ok := h.findPageHit(h.shared("git.noMatchingBranches")); !ok && !h.shows(h.shared("git.noMatchingBranches")) {
		t.Fatalf("expected empty message %q", h.shared("git.noMatchingBranches"))
	}
	compareBtn, ok := h.findPageHit(h.shared("desktop.contextMenu.compareBranchAction"))
	if !ok || !compareBtn.Disabled {
		t.Fatalf("compare button = %+v (found=%v), want disabled when empty", compareBtn, ok)
	}

	// Clearing search restores all 36 branches.
	h.clickNamed(h.shared("native.clearSearch"))
	h.settle()
	if len(p.comparePicker.indices) != 36 || p.comparePicker.selected != 0 {
		t.Fatalf("after clear search: %d indices, selected=%d, want 36 and 0", len(p.comparePicker.indices), p.comparePicker.selected)
	}

	// Cancel closes the modal without opening any comparison Diff tab.
	h.clickShared("desktop.gitReview.cancel")
	h.settle()
	if p.comparePicker.open || len(p.diffs.list) != 0 {
		t.Fatalf("after Cancel: open=%v diffs=%d, want closed and 0 diffs", p.comparePicker.open, len(p.diffs.list))
	}

	// Reopen and verify Escape closes without comparing.
	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.comparePicker.open || len(p.diffs.list) != 0 {
		t.Fatalf("after Escape: open=%v diffs=%d, want closed and 0 diffs", p.comparePicker.open, len(p.diffs.list))
	}
}

func TestCompareBranchPickerDoubleClickAndButtonConfirm(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Click row + click Compare button.
	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	h.typeText("branch-35")
	h.await("branch-35 filtered", func() bool {
		return !p.comparePicker.loading && len(p.comparePicker.indices) == 1
	})
	h.clickNamed("branch-35")
	h.settle()
	h.clickShared("desktop.contextMenu.compareBranchAction")
	h.await("button comparison completed", func() bool { return !p.log.comparing })
	h.settleChain()
	if d := comparisonTabAt(p, root, "refs/heads/branch-35", "", "target.txt"); d == nil {
		t.Fatal("clicking Compare button did not open comparison Diff tab")
	}

	// Close comparison tab and test double-click confirmation.
	p.closeDiffs()
	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	h.typeText("branch-35")
	h.await("branch-35 filtered for double-click", func() bool {
		return !p.comparePicker.loading && len(p.comparePicker.indices) == 1
	})
	h.settle()
	h.doubleClickNamed("branch-35")
	h.settle()
	if p.comparePicker.open {
		t.Fatal("picker stayed open after double-clicking branch row")
	}
	h.await("double-click comparison completed", func() bool { return !p.log.comparing })
	h.settleChain()
	if d := comparisonTabAt(p, root, "refs/heads/branch-35", "", "target.txt"); d == nil {
		t.Fatal("double-clicking branch row did not open comparison Diff tab")
	}
}

func TestCompareBranchPickerFolderWholeRepositoryComparison(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareWithBranchSubmenuFromTreeFolder(t, h, filepath.Base(p.root))
	h.popupClick(h.shared("desktop.contextMenu.otherBranches"))
	h.await("folder compare picker opened", func() bool { return p.comparePicker.open })
	if p.comparePicker.rel != "" {
		t.Fatalf("folder picker rel = %q, want empty", p.comparePicker.rel)
	}
	h.typeText("branch-35")
	h.await("branch-35 filtered for folder compare", func() bool {
		return !p.comparePicker.loading && len(p.comparePicker.indices) == 1
	})
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.comparePicker.open {
		t.Fatal("folder compare picker stayed open after Enter")
	}
	h.await("folder comparison completed", func() bool { return !p.log.comparing })
	h.settleChain()

	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := comparisonTab(p, "refs/heads/branch-35", "", "other.txt")
	if d == nil || len(d.files) != 2 {
		t.Fatalf("folder comparison Diff tab = %+v (diffs=%+v, logRoot=%q, evalRoot=%q), want both other.txt and target.txt", d, p.diffs.list, p.logRepositoryRoot(), root)
	}
}

func TestCompareBranchPickerNestedRepositoryIsolation(t *testing.T) {
	requireTestGit(t)
	workspace := newWorkspaceFolder(t, "A", "B")
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	repoA := filepath.Join(root, "A")
	gitRun(t, repoA, "branch", "only-a")

	repoB := filepath.Join(root, "B")
	writeB := func(name, value string) {
		if err := os.WriteFile(filepath.Join(repoB, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeB("z-target-B.txt", "before\n")
	writeB("b-extra.txt", "before\n")
	gitRun(t, repoB, "add", "z-target-B.txt", "b-extra.txt")
	gitRun(t, repoB, "commit", "-m", "initial B")
	for i := 1; i <= 35; i++ {
		name := fmt.Sprintf("nested-%02d", i)
		if i == 35 {
			gitRun(t, repoB, "checkout", "-b", name)
			writeB("z-target-B.txt", "after\n")
			writeB("b-extra.txt", "after\n")
			gitRun(t, repoB, "commit", "-am", "commit "+name)
			gitRun(t, repoB, "checkout", "main")
		} else {
			gitRun(t, repoB, "branch", name)
		}
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(workspace)
	h.settleUntil("nested repos discovered", func() bool {
		return p.nested.grouped && len(p.nested.repos) == 2
	})
	idA := repositoryID(t, p, "A")
	idB := repositoryID(t, p, "B")
	h.app.setLogRepo(p, idA, "", "")
	h.settleUntil("A log and B nested refs loaded", func() bool {
		cached, ok := p.nested.references[idB]
		return p.logRepoID() == idA && !p.log.loading && ok && cached.err == nil && len(cached.sections[0].refs) >= 36
	})

	h.app.toggleFolder(p, p.tree.find("B"))
	h.settleUntil("z-target-B.txt listed", func() bool { return p.tree.find("B/z-target-B.txt") != nil })

	openCompareBranchPickerFromTreeFile(t, h, p, "z-target-B.txt")
	if len(p.comparePicker.branches) != 36 {
		t.Fatalf("nested B picker branches = %d, want 36", len(p.comparePicker.branches))
	}
	if slices.ContainsFunc(p.comparePicker.branches, func(r core.GitReference) bool { return r.ShortName == "only-a" }) {
		t.Fatal("nested B picker leaked branch only-a from repo A")
	}
	if got := h.app.compareBranchPickerDescription(p); got != "B · z-target-B.txt" {
		t.Fatalf("nested picker description = %q, want %q", got, "B · z-target-B.txt")
	}

	h.typeText("nested-35")
	h.await("nested-35 filtered", func() bool {
		return !p.comparePicker.loading && len(p.comparePicker.indices) == 1
	})
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.await("nested comparison completed", func() bool { return !p.log.comparing })
	h.settleChain()

	d := comparisonTabAt(p, repoB, "refs/heads/nested-35", "", "z-target-B.txt")
	if d == nil || d.root != repoB || len(d.files) != 1 || d.change.Path != "z-target-B.txt" {
		t.Fatalf("nested comparison Diff tab = %+v, want z-target-B.txt alone in %q", d, repoB)
	}
}

type failingCompareRankKernel struct {
	*gitKernel
	err error
}

func (k *failingCompareRankKernel) RankNames(context.Context, string, []core.RankCandidate) ([]int, error) {
	return nil, k.err
}

func TestCompareBranchPickerSearchErrorLogsAndShowsFailure(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	kernel := &failingCompareRankKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("rank exploded"),
	}
	h := newHarness(t, kernel)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	h.typeText("branch")
	h.await("search failure surfaced", func() bool {
		return !p.comparePicker.loading && p.comparePicker.failure != ""
	})
	h.settle()

	if !strings.Contains(p.comparePicker.failure, "rank exploded") {
		t.Fatalf("picker failure = %q, want rank exploded", p.comparePicker.failure)
	}
	compareBtn, ok := h.findPageHit(h.shared("desktop.contextMenu.compareBranchAction"))
	if !ok || !compareBtn.Disabled {
		t.Fatalf("compare button = %+v (found=%v), want disabled on error", compareBtn, ok)
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	if !slices.ContainsFunc(logger.events, func(ev core.LogEvent) bool {
		return ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "git_compare_branch_search"
	}) {
		t.Fatalf("expected %s event for git_compare_branch_search, got %+v", backgroundFailedEvent, logger.events)
	}
}

type blockingCompareRankKernel struct {
	*gitKernel
	mu       sync.Mutex
	started  map[string]chan struct{}
	canceled map[string]chan struct{}
	release  map[string]chan struct{}
}

func newBlockingCompareRankKernel() *blockingCompareRankKernel {
	return &blockingCompareRankKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		started:   make(map[string]chan struct{}),
		canceled:  make(map[string]chan struct{}),
		release:   make(map[string]chan struct{}),
	}
}

func (k *blockingCompareRankKernel) arm(query string) (started, canceled, release chan struct{}) {
	k.mu.Lock()
	defer k.mu.Unlock()
	started = make(chan struct{})
	canceled = make(chan struct{})
	release = make(chan struct{})
	k.started[query] = started
	k.canceled[query] = canceled
	k.release[query] = release
	return started, canceled, release
}

func (k *blockingCompareRankKernel) RankNames(ctx context.Context, query string, candidates []core.RankCandidate) ([]int, error) {
	k.mu.Lock()
	started := k.started[query]
	canceled := k.canceled[query]
	release := k.release[query]
	k.mu.Unlock()

	if started != nil {
		close(started)
	}
	if release != nil {
		select {
		case <-ctx.Done():
			if canceled != nil {
				close(canceled)
			}
			// Return synthetic stale indices to prove the UI ignores cancelled/stale results.
			return []int{0}, ctx.Err()
		case <-release:
		}
	}
	return k.gitKernel.RankNames(ctx, query, candidates)
}

func awaitCompareSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestCompareBranchPickerCancelsStaleSearchAndProjectClose(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	kernel := newBlockingCompareRankKernel()
	h := newHarness(t, kernel)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")

	q1Started, q1Canceled, _ := kernel.arm("branch-1")
	h.typeText("branch-1")
	awaitCompareSignal(t, q1Started, "q1 started")

	// Typing a second query cancels the first search and discards any stale result.
	h.clickNamed(h.shared("native.clearSearch"))
	h.settle()
	q2Started, q2Canceled, q2Release := kernel.arm("branch-35")
	h.typeText("branch-35")
	awaitCompareSignal(t, q1Canceled, "q1 cancelled by q2")
	awaitCompareSignal(t, q2Started, "q2 started")
	close(q2Release)

	h.await("q2 completed", func() bool {
		return !p.comparePicker.loading && p.comparePicker.searched == "branch-35" && len(p.comparePicker.indices) == 1
	})
	if got := p.comparePicker.branches[p.comparePicker.indices[0]].ShortName; got != "branch-35" {
		t.Fatalf("after stale cancellation got %q, want branch-35", got)
	}
	_ = q2Canceled

	// Start a third blocked query, then close the project: context must cancel cleanly without backgroundFailed.
	h.clickNamed(h.shared("native.clearSearch"))
	h.settle()
	q3Started, q3Canceled, _ := kernel.arm("branch-2")
	h.typeText("branch-2")
	awaitCompareSignal(t, q3Started, "q3 started")

	h.app.closeProject()
	awaitCompareSignal(t, q3Canceled, "q3 cancelled on closeProject")
	h.settle()

	logger.mu.Lock()
	defer logger.mu.Unlock()
	if slices.ContainsFunc(logger.events, func(ev core.LogEvent) bool {
		return ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "git_compare_branch_search"
	}) {
		t.Fatalf("cancelled search unexpectedly logged %s: %+v", backgroundFailedEvent, logger.events)
	}
}

func TestCompareBranchPickerTrustRevocationClosesPicker(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")

	h.app.post(func(a *App) {
		a.applyProjectTrust(p, false)
	})
	h.settle()
	h.await("picker closed on trust revocation", func() bool { return !p.comparePicker.open })

	if len(p.diffs.list) != 0 {
		t.Fatalf("unexpected diff tabs opened after trust revocation: %d", len(p.diffs.list))
	}

	// Re-trust, reopen picker, then simulate trust dropping right before confirmation.
	h.app.post(func(a *App) {
		a.applyProjectTrust(p, true)
	})
	h.settleUntil("branches reloaded after re-trust", func() bool {
		return !p.safeMode() && p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})
	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	p.trust.codeAllowed.Store(false)
	h.app.confirmCompareBranchPicker(p)
	if p.comparePicker.open || len(p.diffs.list) != 0 {
		t.Fatalf("confirmCompareBranchPicker ran after trust dropped: open=%v diffs=%d", p.comparePicker.open, len(p.diffs.list))
	}
}

func assertRowBackgroundColor(t *testing.T, snapshot app.Snapshot, bounds gfx.Rect, want, forbid gfx.Color) {
	t.Helper()
	approx := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.5 }
	var seen []gfx.Color
	for _, prim := range snapshot.Primitives {
		if prim.Kind != app.RectanglePrimitive {
			continue
		}
		if approx(prim.Bounds.X, bounds.X) && approx(prim.Bounds.Y, bounds.Y) &&
			approx(prim.Bounds.Width, bounds.Width) && approx(prim.Bounds.Height, bounds.Height) {
			seen = append(seen, prim.Color)
		}
	}
	if slices.Contains(seen, forbid) {
		t.Fatalf("row at %v painted forbidden background %v (seen=%v, want=%v)", bounds, forbid, seen, want)
	}
	if !slices.Contains(seen, want) {
		t.Fatalf("row at %v missing expected background %v (seen=%v)", bounds, want, seen)
	}
}

func TestCompareBranchPickerQueryModifiedArrowsAndComposition(t *testing.T) {
	dir := newManyBranchesRepository(t, 35)
	kernel := newBlockingCompareRankKernel()
	h := newHarness(t, kernel)
	p := h.openTree(t, dir)
	h.settleUntil("all local branches loaded", func() bool {
		return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
	})

	openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
	cp := &p.comparePicker

	h.typeText("branch")
	h.await("branch search results", func() bool {
		return !cp.loading && len(cp.indices) > 2
	})
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if cp.selected != 1 {
		t.Fatalf("selected after KeyDown = %d, want 1", cp.selected)
	}

	input := h.app.root.TextInput(app.TextInputContext{ID: cp.fieldID})
	if input == nil || input.Editor == nil {
		t.Fatal("missing TextInput editor for compareBranchPicker fieldID")
	}
	editor := input.Editor
	end := editor.RuneCount()
	primary := primaryModifier()
	moves := []gfx.Modifiers{primary, gfx.ModifierShift, primary | gfx.ModifierShift}
	if primary == gfx.ModifierMeta {
		moves = append(moves, gfx.ModifierAlt, gfx.ModifierAlt|gfx.ModifierShift)
	}
	for _, mods := range moves {
		for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
			editor.MoveTo(2, false)
			if err := h.driver.Key(key, mods); err != nil {
				t.Fatal(err)
			}
			caret := 0
			if key == gfx.KeyDown {
				caret = end
			}
			anchor := caret
			if mods&gfx.ModifierShift != 0 {
				anchor = 2
			}
			if got := editor.Selection(); got.Start != min(anchor, caret) || got.End != max(anchor, caret) || editor.Caret() != caret {
				t.Fatalf("mods %v key %v: selection %v caret %d, want anchor %d caret %d", mods, key, got, editor.Caret(), anchor, caret)
			}
			if cp.selected != 1 || h.driver.Snapshot().Focused != cp.fieldID || cp.query != "branch" {
				t.Fatalf("modified arrow changed selection (%d), focus (%v), or query (%q)", cp.selected, h.driver.Snapshot().Focused, cp.query)
			}
		}
	}

	unsupported := gfx.ModifierControl
	if primary != gfx.ModifierMeta {
		unsupported = gfx.ModifierAlt
	}
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
		editor.MoveTo(2, false)
		if err := h.driver.Key(key, unsupported); err != nil {
			t.Fatal(err)
		}
		if got := editor.Selection(); got.Start != 2 || got.End != 2 || editor.Caret() != 2 {
			t.Fatalf("unsupported mods %v key %v moved caret: selection %v caret %d", unsupported, key, got, editor.Caret())
		}
		if cp.selected != 1 {
			t.Fatalf("unsupported mods %v key %v changed selected to %d", unsupported, key, cp.selected)
		}
	}

	// Modified arrows remain usable when search produces no matching branches.
	h.clickNamed(h.shared("native.clearSearch"))
	h.settle()
	h.typeText("no-such-branch-xyz")
	h.await("empty search result", func() bool {
		return !cp.loading && cp.searched == "no-such-branch-xyz" && len(cp.indices) == 0
	})
	emptyEnd := editor.RuneCount()
	editor.MoveTo(3, false)
	if err := h.driver.Key(gfx.KeyUp, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := editor.Selection(); got.Start != 0 || got.End != 3 || editor.Caret() != 0 {
		t.Fatalf("empty results Shift+Up: selection %v caret %d, want [0,3] caret 0", got, editor.Caret())
	}
	if err := h.driver.Key(gfx.KeyDown, primary); err != nil {
		t.Fatal(err)
	}
	if got := editor.Selection(); got.Start != emptyEnd || got.End != emptyEnd || editor.Caret() != emptyEnd {
		t.Fatalf("empty results Primary+Down: selection %v caret %d, want [%d,%d]", got, editor.Caret(), emptyEnd, emptyEnd)
	}

	// Modified arrows remain usable while a search is still loading.
	h.clickNamed(h.shared("native.clearSearch"))
	h.settle()
	loadingStarted, _, loadingRelease := kernel.arm("branch-1")
	defer close(loadingRelease)
	h.typeText("branch-1")
	awaitCompareSignal(t, loadingStarted, "loading search started")
	if !cp.loading {
		t.Fatal("expected cp.loading to be true while RankNames is blocked")
	}
	loadingEnd := editor.RuneCount()
	editor.MoveTo(2, false)
	if err := h.driver.Key(gfx.KeyUp, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := editor.Selection(); got.Start != 0 || got.End != 2 || editor.Caret() != 0 {
		t.Fatalf("loading Shift+Up: selection %v caret %d, want [0,2] caret 0", got, editor.Caret())
	}
	if err := h.driver.Key(gfx.KeyDown, primary); err != nil {
		t.Fatal(err)
	}
	if got := editor.Selection(); got.Start != loadingEnd || got.End != loadingEnd || editor.Caret() != loadingEnd {
		t.Fatalf("loading Primary+Down: selection %v caret %d, want [%d,%d]", got, editor.Caret(), loadingEnd, loadingEnd)
	}
	// Release blocked search and confirm IME composition keys are not intercepted even with matches present.
	h.clickNamed(h.shared("native.clearSearch"))
	h.settle()
	if err := h.driver.Compose("branch"); err != nil {
		t.Fatal(err)
	}
	h.await("composing query matched branches", func() bool {
		return !cp.loading && len(cp.indices) > 1
	})
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if !editor.CompositionActive() || cp.selected != 0 {
		t.Fatalf("composition Down broke composition=%v or moved selected=%d", editor.CompositionActive(), cp.selected)
	}
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown, gfx.KeyEnter} {
		result := h.app.compareBranchPickerKey(p, gfx.KeyEvent{Target: cp.fieldID, Key: key})
		if result.Handled || !cp.open || cp.selected != 0 {
			t.Fatalf("composition key %v intercepted: result=%+v open=%v selected=%d", key, result, cp.open, cp.selected)
		}
	}
	modResult := h.app.compareBranchPickerKey(p, gfx.KeyEvent{Target: cp.fieldID, Key: gfx.KeyUp, Modifiers: gfx.ModifierShift})
	if modResult.Handled || !editor.CompositionActive() {
		t.Fatalf("composition Shift+Up intercepted: %+v active=%v", modResult, editor.CompositionActive())
	}
	if editor.CompositionActive() {
		editor.CancelComposition()
	}
}

func TestCompareBranchPickerHoverPreservesSelectedRowHighlight(t *testing.T) {
	for _, look := range []struct {
		name  string
		theme themeChoice
	}{
		{"dark", themeDark},
		{"light", themeLight},
	} {
		t.Run(look.name, func(t *testing.T) {
			dir := newManyBranchesRepository(t, 35)
			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			h.app.setTheme(look.theme)
			p := h.openTree(t, dir)
			h.settleUntil("all local branches loaded", func() bool {
				return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
			})

			openCompareBranchPickerFromTreeFile(t, h, p, "target.txt")
			if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()

			var unselectedHit, selectedHit gfx.Hit
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role != gfx.RoleOption {
					continue
				}
				if hit.Selected {
					selectedHit = hit
				} else if hit.PosInSet == 3 {
					// Pick the row below the selected row so neither lies in the panel's top Radius(6) corner clip.
					unselectedHit = hit
				}
			}
			if unselectedHit.ID.IsZero() || selectedHit.ID.IsZero() {
				t.Fatalf("missing branch hits: unselected=%+v selected=%+v", unselectedHit, selectedHit)
			}

			// Hovering the selected row must keep Selection rather than overwriting it with Hover.
			selCenter := center(selectedHit.Bounds)
			if err := h.driver.Move(selCenter.X, selCenter.Y); err != nil {
				t.Fatal(err)
			}
			h.settle()
			snap := h.driver.Snapshot()
			if snap.Hovered != selectedHit.ID {
				t.Fatalf("hovered = %v, want selected hit %v", snap.Hovered, selectedHit.ID)
			}
			assertRowBackgroundColor(t, snap, selectedHit.Bounds, h.app.colors.Selection, h.app.colors.Hover)

			// Hovering an unselected row shows Hover while the selected row keeps Selection.
			unselCenter := center(unselectedHit.Bounds)
			if err := h.driver.Move(unselCenter.X, unselCenter.Y); err != nil {
				t.Fatal(err)
			}
			h.settle()
			snap = h.driver.Snapshot()
			if snap.Hovered != unselectedHit.ID {
				t.Fatalf("hovered = %v, want unselected hit %v", snap.Hovered, unselectedHit.ID)
			}
			assertRowBackgroundColor(t, snap, unselectedHit.Bounds, h.app.colors.Hover, h.app.colors.Selection)
			assertRowBackgroundColor(t, snap, selectedHit.Bounds, h.app.colors.Selection, h.app.colors.Hover)
		})
	}
}
