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
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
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

func (k *recordingChangeTargetsKernel) calls() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.normalizeCalls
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

	h.app.openRollback(p, []core.GitChange{summary, sibling, nestedRepo, childFile})
	if !p.review.rollback.open {
		t.Fatal("rollback confirmation dialog did not open")
	}
	var got []string
	for _, ch := range p.review.rollback.changes {
		got = append(got, ch.Path)
	}
	want := []string{"bulk/", "bulk-extra.txt", "subrepo/"}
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
	if _, hasChild := p.lists.state.Assignments[dir][childFile.Path]; hasChild {
		t.Fatalf("moveToChangeList kept descendant %q in assignments: %+v", childFile.Path, p.lists.state.Assignments)
	}
	if _, hasNested := p.lists.state.Assignments[dir][nestedSummary.Path]; hasNested {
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

			checkFailure := func(action string, wantCount int) {
				t.Helper()
				if got := len(loggedEvents(logger, operationFailedEvent)); got != wantCount {
					t.Fatalf("%s: operation_failed count = %d, want %d (%+v)", action, got, wantCount, loggedEvents(logger, operationFailedEvent))
				}
				if !hasFailedEvent(logger, operationFailedEvent, "git_normalize_change_targets") {
					t.Fatalf("%s: missing operation_failed(git_normalize_change_targets): %+v", action, loggedEvents(logger, operationFailedEvent))
				}
				if !slices.ContainsFunc(h.app.notifications.list, func(n *notification) bool { return n.kind == ui.ToastError }) {
					t.Fatalf("%s: expected error notification", action)
				}
			}

			h.app.openRollback(p, tc.selection)
			if p.review.rollback.open {
				t.Fatal("openRollback opened dialog after normalization failure")
			}
			checkFailure("openRollback", 1)

			h.app.stageChanges(p, tc.selection, surfaceButton)
			if len(kernel.stagedBatches()) != 0 {
				t.Fatalf("stageChanges staged after normalization failure: %v", kernel.stagedBatches())
			}
			checkFailure("stageChanges", 2)

			h.app.commitTreeBatchChanges(p, tc.selection)
			if len(kernel.stagedBatches()) != 0 {
				t.Fatalf("commitTreeBatchChanges staged after normalization failure: %v", kernel.stagedBatches())
			}
			checkFailure("commitTreeBatchChanges", 3)

			h.app.moveToChangeList(p, tc.selection, changeListDefaultID)
			if p.lists.selected != "bulk/" || len(p.lists.batchTargets) != 2 {
				t.Fatalf("moveToChangeList cleared selection after normalization failure: selected=%q targets=%v", p.lists.selected, p.lists.batchTargets)
			}
			checkFailure("moveToChangeList", 4)

			h.app.openChangeListDialog(p, changeListCreate, tc.selection)
			if p.lists.dialog != changeListNoDialog {
				t.Fatalf("openChangeListDialog opened dialog after normalization failure: %v", p.lists.dialog)
			}
			checkFailure("openChangeListDialog", 5)
		})
	}
}
