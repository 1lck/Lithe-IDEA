package workbench

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

type recordingChangeTargetsKernel struct {
	*gitKernel
	mu               sync.Mutex
	staged           [][]string
	unstaged         [][]string
	normalizeCalls   int
	normalizeIndices []int
	normalizeErr     error
	overrideIndices  bool
}

func (k *recordingChangeTargetsKernel) GitStage(ctx context.Context, root string, paths []string) error {
	k.mu.Lock()
	k.staged = append(k.staged, slices.Clone(paths))
	k.mu.Unlock()
	return k.gitKernel.GitStage(ctx, root, paths)
}

func (k *recordingChangeTargetsKernel) GitUnstage(ctx context.Context, root string, paths []string) error {
	k.mu.Lock()
	k.unstaged = append(k.unstaged, slices.Clone(paths))
	k.mu.Unlock()
	return k.gitKernel.GitUnstage(ctx, root, paths)
}

func (k *recordingChangeTargetsKernel) GitNormalizeChangeTargets(ctx context.Context, targets []core.GitChangeTarget) ([]int, error) {
	k.mu.Lock()
	k.normalizeCalls++
	err := k.normalizeErr
	override := k.overrideIndices
	indices := slices.Clone(k.normalizeIndices)
	k.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if override {
		return indices, nil
	}
	return k.gitKernel.GitNormalizeChangeTargets(ctx, targets)
}

func (k *recordingChangeTargetsKernel) stagedBatches() [][]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([][]string, len(k.staged))
	for i, batch := range k.staged {
		out[i] = slices.Clone(batch)
	}
	return out
}

func (k *recordingChangeTargetsKernel) unstagedBatches() [][]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([][]string, len(k.unstaged))
	for i, batch := range k.unstaged {
		out[i] = slices.Clone(batch)
	}
	return out
}

func (k *recordingChangeTargetsKernel) calls() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.normalizeCalls
}

func errorNotificationCount(a *App) int {
	total := 0
	for _, n := range a.notifications.list {
		if n.kind == ui.ToastError {
			total += n.count
		}
	}
	return total
}

func failedOpCount(logger *treeRecordingLog, operation string) int {
	total := 0
	for _, ev := range loggedEvents(logger, operationFailedEvent) {
		if ev.Fields["operation"] == operation {
			total++
		}
	}
	return total
}

func newBulkUntrackedRepository(t *testing.T) string {
	t.Helper()
	dir := newTestRepository(t)
	bulk := filepath.Join(dir, "bulk")
	if err := os.MkdirAll(filepath.Join(bulk, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 101 {
		name := filepath.Join(bulk, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt")
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bulk, "nested", "deep.txt"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func bulkSummaryAndChildren(t *testing.T, kernel *gitKernel, p *project, dir string) (summary, childFile, nestedSummary core.GitChange) {
	t.Helper()
	summary = changeOf(t, p, "bulk/")
	if !summary.Untracked || summary.UntrackedFileCount <= 100 {
		t.Fatalf("summary = %+v, want summarized untracked directory with >100 files", summary)
	}
	children, err := kernel.GitUntrackedDirectory(t.Context(), dir, "bulk/")
	if err != nil {
		t.Fatal(err)
	}
	var foundFile, foundNested bool
	for _, ch := range children {
		if ch.Path == "bulk/nested/" && ch.Untracked && ch.UntrackedFileCount > 0 {
			nestedSummary, foundNested = ch, true
		} else if !foundFile && ch.Untracked && ch.UntrackedFileCount == 0 {
			childFile, foundFile = ch, true
		}
	}
	if !foundFile || !foundNested {
		t.Fatalf("unexpected children of bulk/: %+v", children)
	}
	return summary, childFile, nestedSummary
}

func TestGitNormalizeChangeTargetsRollbackCollapsesDescendantsBelowSummary(t *testing.T) {
	dir := newBulkUntrackedRepository(t)
	kernel := &gitKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	p := h.openCommit(dir)

	summary, childFile, nestedSummary := bulkSummaryAndChildren(t, kernel, p, dir)

	h.app.openRollback(p, []core.GitChange{summary, childFile, nestedSummary})
	if !p.review.rollback.open {
		t.Fatal("rollback confirmation dialog did not open")
	}
	if got := p.review.rollback.changes; len(got) != 1 || got[0].Path != "bulk/" {
		t.Fatalf("rollback changes = %+v, want [bulk/] only", got)
	}

	p.review.rollback.deleteAdded = true
	h.app.runRollback(p)
	h.settleUntil("rollback completes", func() bool { return !p.review.rollback.busy })
	for _, n := range h.app.notifications.list {
		if n.kind == ui.ToastError {
			t.Fatalf("unexpected error notification after rollback: %+v", n)
		}
	}
	for _, rel := range []string{"bulk/faa.txt", "bulk/nested/deep.txt"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s still exists after rollback: err=%v", rel, err)
		}
	}
	if status := gitRun(t, dir, "status", "--porcelain"); strings.Contains(status, "bulk") {
		t.Fatalf("status still contains bulk after rollback: %q", status)
	}
}

func TestGitNormalizeChangeTargetsPreservesSiblingPrefixAndNestedRepo(t *testing.T) {
	dir := newBulkUntrackedRepository(t)
	kernel := &gitKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	p := h.openCommit(dir)

	summary, childFile, _ := bulkSummaryAndChildren(t, kernel, p, dir)
	sibling := core.GitChange{Path: "bulk-extra.txt", Status: "??", Untracked: true, CanToggleStaging: true}
	nestedRepo := core.GitChange{Path: "subrepo/", Status: "??", Untracked: true, CanToggleStaging: true, UntrackedFileCount: 0}
	nestedRepoFile := core.GitChange{Path: "subrepo/a.txt", Status: "??", Untracked: true, CanToggleStaging: true}

	h.app.openRollback(p, []core.GitChange{summary, sibling, nestedRepo, nestedRepoFile, childFile})
	if !p.review.rollback.open {
		t.Fatal("rollback confirmation dialog did not open")
	}
	var got []string
	for _, ch := range p.review.rollback.changes {
		got = append(got, ch.Path)
	}
	want := []string{"bulk/", "bulk-extra.txt", "subrepo/", "subrepo/a.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("rollback paths = %v, want %v", got, want)
	}
}

func TestGitNormalizeChangeTargetsStageCommitAndChangeList(t *testing.T) {
	dir := newBulkUntrackedRepository(t)
	base := &gitKernel{Client: core.NewClient()}
	kernel := &recordingChangeTargetsKernel{gitKernel: base}
	h := newHarness(t, kernel)
	p := h.openCommit(dir)

	summary, childFile, nestedSummary := bulkSummaryAndChildren(t, base, p, dir)
	mixed := []core.GitChange{summary, childFile, nestedSummary}

	h.app.stageChanges(p, mixed, surfaceButton)
	h.settleUntil("stage queue drains", func() bool { return !p.commit.stagingRunning && len(p.commit.stagingQueue) == 0 })
	if got := kernel.stagedBatches(); len(got) != 1 || !slices.Equal(got[0], []string{"bulk/"}) {
		t.Fatalf("stageChanges staged = %v, want [[bulk/]]", got)
	}

	h.app.commitTreeBatchChanges(p, mixed)
	h.settleUntil("batch commit stage queue drains", func() bool { return !p.commit.stagingRunning && len(p.commit.stagingQueue) == 0 })
	if got := kernel.stagedBatches(); len(got) != 2 || !slices.Equal(got[1], []string{"bulk/"}) {
		t.Fatalf("commitTreeBatchChanges staged = %v, want [[bulk/] [bulk/]]", got)
	}

	h.app.openChangeListDialog(p, changeListCreate, mixed)
	if p.lists.dialog != changeListCreate {
		t.Fatal("changeListCreate dialog did not open")
	}
	if len(p.lists.move) != 1 || p.lists.move[0].Path != "bulk/" {
		t.Fatalf("openChangeListDialog move = %+v, want [bulk/]", p.lists.move)
	}
	h.app.closeChangeListDialog(p)

	h.app.moveToChangeList(p, mixed, changeListDefaultID)
	h.settleUntil("move change list completes", func() bool { return !p.lists.running })
	if kernel.calls() < 4 {
		t.Fatalf("expected >=4 GitNormalizeChangeTargets calls, got %d", kernel.calls())
	}
	if p.lists.failed != nil {
		t.Fatalf("moveToChangeList failed: %v", p.lists.failed)
	}
	root := p.git.repositoryRoot(p.root)
	if got := p.lists.state.Assignments[root]["bulk/"]; got != changeListDefaultID {
		t.Fatalf("moveToChangeList assignment for bulk/ = %q, want %q (assignments=%+v)", got, changeListDefaultID, p.lists.state.Assignments)
	}
	if _, hasChild := p.lists.state.Assignments[root][childFile.Path]; hasChild {
		t.Fatalf("moveToChangeList kept descendant %q in assignments: %+v", childFile.Path, p.lists.state.Assignments)
	}
	if _, hasNested := p.lists.state.Assignments[root][nestedSummary.Path]; hasNested {
		t.Fatalf("moveToChangeList kept nested summary %q in assignments: %+v", nestedSummary.Path, p.lists.state.Assignments)
	}
}

func TestGitNormalizeChangeTargetsFailsClosedAndLogsOnCoreError(t *testing.T) {
	dir := newBulkUntrackedRepository(t)
	summary := core.GitChange{Path: "bulk/", Status: "??", Untracked: true, CanToggleStaging: true, UntrackedFileCount: 102}
	childFile := core.GitChange{Path: "bulk/faa.txt", Status: "??", Untracked: true, CanToggleStaging: true}

	cases := []struct {
		name      string
		selection []core.GitChange
		err       error
		override  bool
		indices   []int
	}{
		{
			name:      "core error",
			selection: []core.GitChange{summary, childFile},
			err:       &core.Error{Command: "git.normalizeChangeTargets", Code: core.CodeInvalidRequest, Message: "rejected"},
		},
		{
			name:      "out of bounds index",
			selection: []core.GitChange{summary, childFile},
			override:  true,
			indices:   []int{0, 5},
		},
		{
			name:      "duplicate index",
			selection: []core.GitChange{summary, childFile},
			override:  true,
			indices:   []int{0, 0},
		},
		{
			name: "malformed summary missing trailing slash",
			selection: []core.GitChange{
				{Path: "bulk", Status: "??", Untracked: true, CanToggleStaging: true, UntrackedFileCount: 102},
				childFile,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logger := &treeRecordingLog{}
			kernel := &recordingChangeTargetsKernel{
				gitKernel:        &gitKernel{Client: core.NewClient()},
				normalizeErr:     tc.err,
				overrideIndices:  tc.override,
				normalizeIndices: tc.indices,
			}
			h := newHarness(t, kernel)
			h.app.logSink = logger
			p := h.openCommit(dir)
			p.lists.selected = "bulk/"
			p.lists.batchTargets = []string{"bulk/", "bulk/faa.txt"}

			runChecked := func(action string, fn func()) {
				t.Helper()
				beforeFailed := failedOpCount(logger, "git_normalize_change_targets")
				beforeToasts := errorNotificationCount(h.app)
				fn()
				if got := failedOpCount(logger, "git_normalize_change_targets") - beforeFailed; got != 1 {
					t.Fatalf("%s: operation_failed(git_normalize_change_targets) delta = %d, want 1 (%+v)", action, got, loggedEvents(logger, operationFailedEvent))
				}
				if got := errorNotificationCount(h.app) - beforeToasts; got != 1 {
					t.Fatalf("%s: ToastError delta = %d, want 1", action, got)
				}
			}

			runChecked("openRollback", func() {
				h.app.openRollback(p, tc.selection)
				if p.review.rollback.open {
					t.Fatal("openRollback opened dialog after normalization failure")
				}
			})

			runChecked("stageChanges", func() {
				h.app.stageChanges(p, tc.selection, surfaceButton)
				if len(kernel.stagedBatches()) != 0 {
					t.Fatalf("stageChanges staged after normalization failure: %v", kernel.stagedBatches())
				}
			})

			runChecked("commitTreeBatchChanges", func() {
				h.app.commitTreeBatchChanges(p, tc.selection)
				if len(kernel.stagedBatches()) != 0 {
					t.Fatalf("commitTreeBatchChanges staged after normalization failure: %v", kernel.stagedBatches())
				}
			})

			runChecked("moveToChangeList", func() {
				h.app.moveToChangeList(p, tc.selection, changeListDefaultID)
				if p.lists.selected != "bulk/" || len(p.lists.batchTargets) != 2 {
					t.Fatalf("moveToChangeList cleared selection after normalization failure: selected=%q targets=%v", p.lists.selected, p.lists.batchTargets)
				}
			})

			runChecked("openChangeListDialog", func() {
				h.app.openChangeListDialog(p, changeListCreate, tc.selection)
				if p.lists.dialog != changeListNoDialog {
					t.Fatalf("openChangeListDialog opened dialog after normalization failure: %v", p.lists.dialog)
				}
			})
		})
	}
}

func TestOpenRollbackPreservesExistingLinkedWorktreeDialogOnFailure(t *testing.T) {
	dir := newBulkUntrackedRepository(t)
	logger := &treeRecordingLog{}
	base := &gitKernel{Client: core.NewClient()}
	kernel := &recordingChangeTargetsKernel{gitKernel: base}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openCommit(dir)

	summary, childFile, _ := bulkSummaryAndChildren(t, base, p, dir)
	linkedRoot := filepath.Join(t.TempDir(), "linked")
	linkedChange := core.GitChange{Path: "linked.txt", Status: " M", Worktree: true, CanToggleStaging: true}

	h.app.openRollbackIn(p, linkedRoot, []core.GitChange{linkedChange})
	if !p.review.rollback.open || p.review.rollback.root != linkedRoot || p.review.rollback.console ||
		len(p.review.rollback.changes) != 1 || p.review.rollback.changes[0].Path != linkedChange.Path {
		t.Fatalf("initial linked rollback = %+v, want open linked dialog with console=false", p.review.rollback)
	}

	// Empty changes return early without mutating the open linked-worktree dialog.
	h.app.openRollback(p, nil)
	if !p.review.rollback.open || p.review.rollback.root != linkedRoot || p.review.rollback.console ||
		len(p.review.rollback.changes) != 1 || p.review.rollback.changes[0].Path != linkedChange.Path {
		t.Fatalf("after empty openRollback: rollback = %+v, want unchanged linked dialog with console=false", p.review.rollback)
	}

	// Normalization failure returns early without flipping console=true on the existing dialog.
	beforeFailed := failedOpCount(logger, "git_normalize_change_targets")
	beforeToasts := errorNotificationCount(h.app)
	kernel.mu.Lock()
	kernel.normalizeErr = &core.Error{Command: "git.normalizeChangeTargets", Code: core.CodeInvalidRequest, Message: "rejected"}
	kernel.mu.Unlock()
	h.app.openRollback(p, []core.GitChange{summary, childFile})
	if !p.review.rollback.open || p.review.rollback.root != linkedRoot || p.review.rollback.console ||
		len(p.review.rollback.changes) != 1 || p.review.rollback.changes[0].Path != linkedChange.Path {
		t.Fatalf("after failing openRollback: rollback = %+v, want unchanged linked dialog with console=false", p.review.rollback)
	}
	if got := failedOpCount(logger, "git_normalize_change_targets") - beforeFailed; got != 1 {
		t.Fatalf("operation_failed(git_normalize_change_targets) delta = %d, want 1", got)
	}
	if got := errorNotificationCount(h.app) - beforeToasts; got != 1 {
		t.Fatalf("ToastError delta = %d, want 1", got)
	}

	// A succeeding openRollback replaces the dialog and sets console=true.
	kernel.mu.Lock()
	kernel.normalizeErr = nil
	kernel.mu.Unlock()
	h.app.openRollback(p, []core.GitChange{summary, childFile})
	wantRoot := p.git.repositoryRoot(p.root)
	if !p.review.rollback.open || p.review.rollback.root != wantRoot || !p.review.rollback.console ||
		len(p.review.rollback.changes) != 1 || p.review.rollback.changes[0].Path != "bulk/" {
		t.Fatalf("after succeeding openRollback: rollback = %+v, want open %q with [bulk/] and console=true", p.review.rollback, wantRoot)
	}
}

func openTreeBatchMenuDriver(t *testing.T, h *harness, p *project, nodes []*treeNode, beforeMenu func()) *app.Driver {
	t.Helper()
	var inv app.Invalidator
	bg := h.app.colors.Chrome
	page := ui.NewPage(ui.PageConfig{
		View: func() {
			ui.Column().Fill().Children(func() {
				target := ui.Button("BatchMenuTarget")
				ui.ContextMenu(target, func(menu *ui.MenuItems) {
					if beforeMenu != nil {
						beforeMenu()
					}
					h.app.treeBatchMenu(p, menu, nodes)
				})
			})
		},
		Theme:            &h.app.theme,
		Background:       &bg,
		Invalidator:      &inv,
		BarStyle:         uistyle.Bars,
		EllipsisTooltips: true,
	})
	config := desktop.Configure(page, app.Config{
		Title:       "tree-batch-menu-test",
		Width:       1000,
		Height:      700,
		Invalidator: &inv,
	})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func rightClickDriverLabel(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	var target gfx.Hit
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			target = hit
			found = true
		}
	}
	if !found {
		t.Fatalf("no hit labeled %q", label)
	}
	if err := driver.ClickButton(target.Bounds.X+target.Bounds.Width/2, target.Bounds.Y+target.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
}

func TestTreeBatchMenuUnstageNormalizesAndFailsClosed(t *testing.T) {
	dir := newBulkUntrackedRepository(t)
	if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("staged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "other.txt")

	logger := &treeRecordingLog{}
	base := &gitKernel{Client: core.NewClient()}
	kernel := &recordingChangeTargetsKernel{gitKernel: base}
	h := newHarness(t, kernel)
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	p := h.openCommit(dir)

	summary, childFile, _ := bulkSummaryAndChildren(t, base, p, dir)
	stagedChild := childFile
	stagedChild.Status = "A "
	stagedChild.Untracked = false
	stagedChild.Staged = true
	stagedChild.CanToggleStaging = true
	stagedOther := core.GitChange{Path: "other.txt", Status: "A ", Staged: true, CanToggleStaging: true}
	p.git.status.Changes = []core.GitChange{summary, stagedChild, stagedOther}

	nodes := []*treeNode{{path: "bulk", dir: true}, {path: "other.txt"}}
	driver := openTreeBatchMenuDriver(t, h, p, nodes, nil)
	gitLabel := i18n.Shared(h.app.language(), "desktop.files.gitSubmenu")
	unstageLabel := i18n.Shared(h.app.language(), "git.diff.unstage")

	// Normal unstage normalizes out bulk/faa.txt covered by bulk/ and unstages only other.txt.
	rightClickDriverLabel(t, driver, "BatchMenuTarget")
	clickPageHitLabel(t, driver, gitLabel)
	clickPageHitLabel(t, driver, unstageLabel)
	h.settleUntil("batch unstage drains", func() bool { return !p.commit.stagingRunning && len(p.commit.stagingQueue) == 0 })
	if got := kernel.unstagedBatches(); len(got) != 1 || !slices.Equal(got[0], []string{"other.txt"}) {
		t.Fatalf("treeBatchMenu unstage batches = %v, want [[other.txt]]", got)
	}

	// Re-stage other.txt and verify Core normalization failure fails closed without calling GitUnstage.
	gitRun(t, dir, "add", "other.txt")
	p.git.status.Changes = []core.GitChange{summary, stagedChild, stagedOther}
	beforeFailed := failedOpCount(logger, "git_normalize_change_targets")
	beforeToasts := errorNotificationCount(h.app)
	kernel.mu.Lock()
	kernel.normalizeErr = &core.Error{Command: "git.normalizeChangeTargets", Code: core.CodeInvalidRequest, Message: "rejected"}
	kernel.mu.Unlock()

	rightClickDriverLabel(t, driver, "BatchMenuTarget")
	clickPageHitLabel(t, driver, gitLabel)
	clickPageHitLabel(t, driver, unstageLabel)
	h.settleUntil("idle after failed unstage", func() bool { return !p.commit.stagingRunning && len(p.commit.stagingQueue) == 0 })
	if got := kernel.unstagedBatches(); len(got) != 1 {
		t.Fatalf("treeBatchMenu unstage called GitUnstage after normalization failure: %v", got)
	}
	if got := failedOpCount(logger, "git_normalize_change_targets") - beforeFailed; got != 1 {
		t.Fatalf("operation_failed(git_normalize_change_targets) delta = %d, want 1", got)
	}
	if got := errorNotificationCount(h.app) - beforeToasts; got != 1 {
		t.Fatalf("ToastError delta = %d, want 1", got)
	}
}

func TestTreeBatchMenuDropsStaleProjectCallbacks(t *testing.T) {
	cases := []struct {
		name      string
		submenu   string
		itemLabel func(h *harness, p *project) string
	}{
		{
			name:      "stage",
			itemLabel: func(h *harness, _ *project) string { return i18n.Shared(h.app.language(), "git.diff.stage") },
		},
		{
			name:      "unstage",
			itemLabel: func(h *harness, _ *project) string { return i18n.Shared(h.app.language(), "git.diff.unstage") },
		},
		{
			name:      "rollback",
			itemLabel: func(h *harness, _ *project) string { return i18n.Shared(h.app.language(), "git.rollback") },
		},
		{
			name:      "moveToChangeList",
			submenu:   "native.moveToChangeList",
			itemLabel: func(h *harness, p *project) string { return h.app.changeListName(p.lists.state.Lists[0]) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := newBulkUntrackedRepository(t)
			if err := os.WriteFile(filepath.Join(dir, "other.txt"), []byte("staged\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", "other.txt")

			base := &gitKernel{Client: core.NewClient()}
			kernel := &recordingChangeTargetsKernel{gitKernel: base}
			h := newHarness(t, kernel)
			p := h.openCommit(dir)
			summary, childFile, _ := bulkSummaryAndChildren(t, base, p, dir)
			stagedOther := core.GitChange{Path: "other.txt", Status: "A ", Staged: true, CanToggleStaging: true}
			p.git.status.Changes = []core.GitChange{summary, childFile, stagedOther}
			nodes := []*treeNode{{path: "bulk", dir: true}, {path: "other.txt"}}

			otherProject := &project{root: filepath.Join(t.TempDir(), "other")}
			var switchArmed, switched atomic.Bool
			t.Cleanup(func() { h.app.project = p })
			driver := openTreeBatchMenuDriver(t, h, p, nodes, func() {
				if switchArmed.Load() {
					ui.After(func() {
						if switchArmed.CompareAndSwap(true, false) {
							switched.Store(true)
							h.app.project = otherProject
						}
					})
				}
			})

			rightClickDriverLabel(t, driver, "BatchMenuTarget")
			clickPageHitLabel(t, driver, i18n.Shared(h.app.language(), "desktop.files.gitSubmenu"))
			if tc.submenu != "" {
				clickPageHitLabel(t, driver, i18n.Shared(h.app.language(), tc.submenu))
			}
			switchArmed.Store(true)
			clickPageHitLabel(t, driver, tc.itemLabel(h, p))

			if !switched.Load() || h.app.project != otherProject {
				t.Fatalf("expected stale-project switch to run before menu callback (switched=%v, sameProject=%v)", switched.Load(), h.app.project == p)
			}
			h.settleChain()
			if got := kernel.calls(); got != 0 {
				t.Fatalf("%s called GitNormalizeChangeTargets %d times after project switch", tc.name, got)
			}
			if p.commit.stagingRunning || len(p.commit.stagingQueue) != 0 {
				t.Fatalf("%s queued staging work after project switch (running=%v queued=%d)", tc.name, p.commit.stagingRunning, len(p.commit.stagingQueue))
			}
			if got := kernel.stagedBatches(); len(got) != 0 {
				t.Fatalf("%s staged after project switch: %v", tc.name, got)
			}
			if got := kernel.unstagedBatches(); len(got) != 0 {
				t.Fatalf("%s unstaged after project switch: %v", tc.name, got)
			}
			if p.review.rollback.open {
				t.Fatalf("%s opened rollback dialog after project switch", tc.name)
			}
			if p.lists.running || len(p.lists.state.Assignments) != 0 {
				t.Fatalf("%s started or updated changelist move after project switch (running=%v assignments=%+v)", tc.name, p.lists.running, p.lists.state.Assignments)
			}
		})
	}
}
