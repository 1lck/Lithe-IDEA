package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type delayedTreeKernel struct {
	*testKernel
	armed   atomic.Bool
	calls   atomic.Int32
	started [2]chan struct{}
	release [2]chan struct{}
}

type countedTreeFilterKernel struct {
	*testKernel
	listings atomic.Int32
	filtered chan struct{}
}

type blockedTreeFilterKernel struct {
	*testKernel
	armed            atomic.Bool
	started, release chan struct{}
}

type failingTreeListingKernel struct {
	*testKernel
	armed atomic.Bool
}

// nativeIOBudgetTreeKernel models an adapter that needs more than a pure computation's
// budget, without making the test wait for disk or a real timeout.
type nativeIOBudgetTreeKernel struct {
	*testKernel
}

func (k *nativeIOBudgetTreeKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	deadline, bounded := ctx.Deadline()
	if !bounded || time.Until(deadline) < 3*time.Second || time.Until(deadline) > time.Minute {
		return nil, context.DeadlineExceeded
	}
	return k.Client.ListDirectories(ctx, root, paths)
}

func TestProjectTreeDirectoryReadsAllowNativeIO(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "visible.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &nativeIOBudgetTreeKernel{testKernel: &testKernel{Client: core.NewClient()}})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return !p.tree.reading })
	if p.tree.failed != "" || p.tree.find("visible.txt") == nil {
		t.Fatalf("directory I/O did not populate the project tree: %q", p.tree.failed)
	}
}

type cancelledTreeListingKernel struct {
	*testKernel
	armed   atomic.Bool
	started chan struct{}
	stopped chan struct{}
	release chan struct{}
}

func (k *cancelledTreeListingKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	if !k.armed.Load() {
		return k.Client.ListDirectories(ctx, root, paths)
	}
	close(k.started)
	defer close(k.stopped)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-k.release:
		return nil, context.Canceled
	}
}

func TestProjectTreeDirectoryReadCancelsWhenProjectCloses(t *testing.T) {
	kernel := &cancelledTreeListingKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    make(chan struct{}),
		stopped:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	h := newHarness(t, kernel)
	t.Cleanup(func() { close(kernel.release) })
	p := h.openTree(t, t.TempDir())
	// A recursive native watch can queue another root read after openTree's first
	// listing. Wait for that read to finish on the window thread before arming
	// the blocked request. Otherwise listTree only enqueues the request while
	// this test waits for started without pumping the preceding result.
	h.await("initial project tree listings", func() bool { return treeIdle(p) })
	h.app.closeTree(p)
	kernel.armed.Store(true)
	h.app.listTree(p, "")
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	select {
	case <-kernel.started:
	case <-deadline.C:
		t.Fatal("directory read did not start")
	}
	h.app.closeProject()
	h.await("project close", func() bool { return h.app.project == nil })
	select {
	case <-kernel.stopped:
	case <-deadline.C:
		t.Fatal("closing the project did not cancel the directory read")
	}
	h.settle()
	if h.app.project != nil {
		t.Fatal("a closed project's listing restored the project")
	}
}

func (k *failingTreeListingKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	if k.armed.Load() {
		return nil, errors.New("directory listing failed")
	}
	return k.Client.ListDirectories(ctx, root, paths)
}

type treeRecordingLog struct {
	logwindow.Source
	mu     sync.Mutex
	events []core.LogEvent
}

func (l *treeRecordingLog) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, core.LogEvent{Level: level, Event: event, Fields: fields})
}

// Registering the recursive watcher refreshes the root and invalidates cached empty
// folders. Finish that refresh before probing a child or changing its contents.
func (h *harness) openWatchedTree(t *testing.T, root string) *project {
	t.Helper()
	p := h.openTree(t, root)
	h.await("watch registration and initial tree listings", func() bool {
		return (!treeUsesRecursiveWatch() || p.search.watchReady) && treeIdle(p)
	})
	return p
}

func openTreeForListingFailures(t *testing.T) (*harness, *project, *failingTreeListingKernel, *treeRecordingLog) {
	t.Helper()
	root := t.TempDir()
	writeTreeFiles(t, root, "a/one.txt", "b/two.txt")
	kernel := &failingTreeListingKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	p := h.openWatchedTree(t, root)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	return h, p, kernel, logger
}

func TestProjectTreeBatchFailureLogsOnce(t *testing.T) {
	h, p, kernel, logger := openTreeForListingFailures(t)
	kernel.armed.Store(true)
	h.app.listTree(p, "a", "b")
	h.await("failed child listing", func() bool { return treeIdle(p) })
	logger.mu.Lock()
	defer logger.mu.Unlock()
	// Folders that cannot be listed just close again, which the window shows by no notice: the
	// failure is background work, recorded once for the batch.
	if len(logger.events) != 1 || logger.events[0].Event != backgroundFailedEvent || logger.events[0].Fields["operation"] != "project_tree_list" {
		t.Fatalf("batch failure logs = %+v", logger.events)
	}
}

// treeFailureCount reports how many failure events the recorder holds.
func treeFailureCount(logger *treeRecordingLog) int {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	return len(logger.events)
}

func TestProjectTreeRepeatedFailureLogsOnceUntilItListsAgain(t *testing.T) {
	h, p, kernel, logger := openTreeForListingFailures(t)
	settled := func() bool { return treeIdle(p) }

	kernel.armed.Store(true)
	h.app.listTree(p, "a", "b")
	h.await("first failed listing", settled)
	// One user action can need more than one request, because a frame that paints
	// while the first is in flight adds more paths. Every one of them failing is
	// still the same problem to the user.
	h.app.listTree(p, "a", "b")
	h.await("repeated failed listing", settled)
	if count := treeFailureCount(logger); count != 1 {
		t.Fatalf("repeated failures logged %d events: %+v", count, logger.events)
	}

	// Once the tree lists again, a later failure is a new problem.
	kernel.armed.Store(false)
	h.app.listTree(p, "a", "b")
	h.await("successful listings of both children", func() bool {
		return settled() && p.tree.find("a/one.txt") != nil && p.tree.find("b/two.txt") != nil
	})
	kernel.armed.Store(true)
	h.app.listTree(p, "a", "b")
	h.await("new failed listing after recovery", settled)
	if count := treeFailureCount(logger); count != 2 {
		t.Fatalf("a failure after a successful listing logged %d events in total", count)
	}
}

func (k *blockedTreeFilterKernel) FilterWorkspaceChanges(ctx context.Context, paths []string) ([]string, error) {
	if k.armed.Load() {
		close(k.started)
		select {
		case <-k.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return k.Client.FilterWorkspaceChanges(ctx, paths)
}

func (k *countedTreeFilterKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	k.listings.Add(1)
	return k.Client.ListDirectories(ctx, root, paths)
}

func (k *countedTreeFilterKernel) FilterWorkspaceChanges(ctx context.Context, paths []string) ([]string, error) {
	filtered, err := k.Client.FilterWorkspaceChanges(ctx, paths)
	select {
	case k.filtered <- struct{}{}:
	default:
	}
	return filtered, err
}

func TestProjectTreeUsesCoreToFilterHiddenEvents(t *testing.T) {
	k := &countedTreeFilterKernel{testKernel: &testKernel{Client: core.NewClient()}, filtered: make(chan struct{}, 1)}
	h := newHarness(t, k)
	h.open(t.TempDir())
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed && !p.tree.reading })
	h.app.closeTree(p)
	p.tree.recursiveWatch = true
	p.search.watch = &documentWatch{}
	before := k.listings.Load()
	h.app.applyTreeRecursiveWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{".worktrees/copy/generated.js"}})
	select {
	case <-k.filtered:
	case <-time.After(8 * time.Second):
		t.Fatal("Core did not filter the native event")
	}
	h.app.wait()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if got := k.listings.Load(); got != before {
		t.Fatalf("hidden event caused a directory read: %d to %d", before, got)
	}
}

func TestProjectTreeFindsNewParentFromNestedEvent(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed && !p.tree.reading })
	h.app.closeTree(p)
	p.tree.recursiveWatch = true
	p.search.watch = &documentWatch{}
	if err := os.Mkdir(filepath.Join(root, "newdir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "newdir", "child.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// Model an OS batch that names only the child, not its newly created parent.
	h.app.applyTreeRecursiveWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{"newdir/child.txt"}})
	awaitDocumentState(t, h, func() bool { return p.tree.find("newdir") != nil })
}

func TestProjectTreeWindowsEventMatchesDirectoryCase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows native names are case-insensitive")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	folder := p.tree.find("src")
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed && !p.tree.reading })
	h.app.closeTree(p)
	p.tree.recursiveWatch = true
	p.search.watch = &documentWatch{}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.applyTreeRecursiveWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{"SRC/new.txt"}})
	awaitDocumentState(t, h, func() bool { return p.tree.find("src/new.txt") != nil })
}

func TestProjectTreeEventOverflowRescansWhileFilterIsBlocked(t *testing.T) {
	k := &blockedTreeFilterKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan struct{}), release: make(chan struct{})}
	h := newHarness(t, k)
	var released sync.Once
	t.Cleanup(func() { released.Do(func() { close(k.release) }) })
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed && !p.tree.reading })
	h.app.closeTree(p)
	p.tree.recursiveWatch = true
	p.search.watch = &documentWatch{}
	k.armed.Store(true)
	h.app.applyTreeRecursiveWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{"stale.txt"}})
	select {
	case <-k.started:
	case <-time.After(8 * time.Second):
		t.Fatal("event filter did not start")
	}
	if err := os.WriteFile(filepath.Join(root, "latest.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.applyTreeRecursiveWatch(p, false, true, nil, app.DirectoryChanges{Names: make([]string, searchEventLimit+1)})
	awaitDocumentState(t, h, func() bool { return p.tree.find("latest.txt") != nil })
	if len(p.tree.eventPending) != 0 {
		t.Fatal("overflow retained an unbounded event batch")
	}
	released.Do(func() { close(k.release) })
	awaitDocumentState(t, h, func() bool { return !p.tree.eventFiltering })
	if p.tree.find("latest.txt") == nil {
		t.Fatal("a stale filtered result replaced the rescan")
	}
}

func TestProjectTreeReattachesToExistingSearchWatch(t *testing.T) {
	if !treeUsesRecursiveWatch() {
		t.Skip("shared recursive stream is used on macOS and Windows")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "src")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "before.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed && p.search.watchReady })
	folder := p.tree.find("src")
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed && !p.tree.reading })
	// Simulate another search retaining the stream while the tree is detached.
	p.search.watchAttached = true
	h.app.closeTree(p)
	replaceSearchWatchForTest(p, &documentWatch{})
	p.search.watchReady, p.search.watchAvailable = true, true
	if err := os.WriteFile(filepath.Join(dir, "during.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.listTree(p, "")
	awaitDocumentState(t, h, func() bool { return p.tree.find("src/during.txt") != nil })
	if !folder.expanded {
		t.Fatal("reattaching lost the expanded directory")
	}
}

func (k *delayedTreeKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	listings, err := k.Client.ListDirectories(ctx, root, paths)
	if !k.armed.Load() {
		return listings, err
	}
	index := int(k.calls.Add(1)) - 1
	if index >= len(k.started) {
		return listings, err
	}
	close(k.started[index])
	select {
	case <-k.release[index]:
		return listings, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestProjectTreeDiscardsListingSupersededByChange(t *testing.T) {
	kernel := &delayedTreeKernel{testKernel: &testKernel{Client: core.NewClient()}}
	var released [2]sync.Once
	for i := range kernel.started {
		kernel.started[i], kernel.release[i] = make(chan struct{}), make(chan struct{})
	}
	h := newHarness(t, kernel)
	t.Cleanup(func() {
		for i := range kernel.release {
			i := i
			released[i].Do(func() { close(kernel.release[i]) })
		}
	})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed && !p.tree.reading })
	// Suppress unrelated native notifications so the test owns the event order.
	h.app.closeTree(p)
	if treeUsesRecursiveWatch() {
		p.tree.recursiveWatch = true
		p.search.watch = &documentWatch{}
	} else {
		p.tree.watches = map[string]*documentWatch{"": {}}
	}
	if err := os.WriteFile(filepath.Join(root, "first.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	kernel.armed.Store(true)
	h.app.listTree(p, "")
	wait := func(signal <-chan struct{}) {
		t.Helper()
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-signal:
				return
			case <-h.driver.Wakes():
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
			case <-timer.C:
				t.Fatal("directory read did not reach its synchronization point")
			}
		}
	}
	wait(kernel.started[0])
	if err := os.WriteFile(filepath.Join(root, "second.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.listTree(p, "")
	released[0].Do(func() { close(kernel.release[0]) })
	wait(kernel.started[1])
	if p.tree.find("first.txt") != nil {
		t.Fatal("a superseded listing was published before the replacement completed")
	}
	released[1].Do(func() { close(kernel.release[1]) })
	awaitDocumentState(t, h, func() bool { return p.tree.find("second.txt") != nil })
	if p.tree.find("first.txt") == nil {
		t.Fatal("replacement listing omitted the first file")
	}
}

func TestProjectTreeRefreshPreservesSurvivingState(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := &project{}
	tree := &p.tree
	tree.root = &treeNode{dir: true, expanded: true}
	// replace lists a folder again and lays the rows out as Core says, as a listing does.
	replace := func(n *treeNode, nodes []core.WorkspaceNode) {
		t.Helper()
		p.replaceChildren(n, nodes)
		if !tree.rowsDirty {
			t.Fatal("a listing left the rows as they were")
		}
		h.app.refreshTreeRows(p, nil)
	}
	replace(tree.root, []core.WorkspaceNode{{Path: "src", Name: "src", IsDirectory: true}})
	folder := tree.root.children[0]
	folder.expanded, folder.listed = true, true
	replace(folder, []core.WorkspaceNode{{Path: "src/a.go", Name: "a.go"}})
	file := folder.children[0]
	tree.selected = file
	replace(tree.root, []core.WorkspaceNode{
		{Path: "src", Name: "src", IsDirectory: true},
		{Path: "new", Name: "new"},
	})
	if tree.root.children[0] != folder || !folder.expanded || !folder.listed || tree.selected != file {
		t.Fatal("refresh lost a surviving folder or its selected descendant")
	}
	replace(folder, nil)
	if tree.selected != folder {
		t.Fatal("removing the selected file did not move selection to its parent")
	}
	// The selection is a path: a file in place of the selected folder is the selected row now.
	replace(tree.root, []core.WorkspaceNode{{Path: "src", Name: "src"}})
	if replaced := tree.root.children[0]; replaced == folder || tree.selected != replaced || len(tree.rows) != 2 {
		t.Fatalf("replacing a directory with a file left %+v selected and %d rows", tree.selected, len(tree.rows))
	}
	replace(tree.root, nil)
	if tree.selected != tree.root {
		t.Fatalf("removing the selected file selected %+v, want the root", tree.selected)
	}
}

func TestProjectTreeBatchSelectionFollowsCore(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a/x.go", "b.txt", "c.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	folder := p.tree.find("a")
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed && p.tree.find("a/x.go") != nil })
	h.settle()
	if len(p.tree.rows) != 5 {
		t.Fatalf("the open folder shows %d rows, want the root, a, a/x.go, b.txt and c.txt", len(p.tree.rows))
	}
	paths := func(nodes []*treeNode) []string {
		out := make([]string, len(nodes))
		for i, n := range nodes {
			out[i] = n.path
		}
		return out
	}

	h.app.treeModifiedClick(p, p.tree.root, ui.Primary)
	if len(p.tree.marked) != 0 {
		t.Fatal("a Cmd click marked the root")
	}
	h.app.treeModifiedClick(p, folder, ui.Primary)
	h.app.treeModifiedClick(p, p.tree.find("b.txt"), gfx.ModifierShift)
	if got := paths(p.tree.batchTargets()); !slices.Equal(got, []string{"a", "b.txt"}) {
		t.Fatalf("batch targets = %v, want the marked folder standing for a/x.go, and b.txt", got)
	}
	if p.tree.selected != p.tree.find("b.txt") || p.tree.anchor != "a" || !p.tree.marked["a/x.go"] {
		t.Fatalf("selection = %v marked %v anchor %q", p.tree.selected, p.tree.marked, p.tree.anchor)
	}

	// Closing the folder keeps the marks inside it; the batch is what it was.
	h.app.toggleFolder(p, folder)
	h.app.invalidator.Invalidate()
	h.settle()
	if !p.tree.marked["a/x.go"] || len(p.tree.rows) != 4 {
		t.Fatalf("closing the folder left marks %v and %d rows", p.tree.marked, len(p.tree.rows))
	}
	h.app.treeModifiedClick(p, folder, ui.Primary)
	if got := paths(p.tree.batchTargets()); !slices.Equal(got, []string{"a/x.go", "b.txt"}) {
		t.Fatalf("unmarking the folder left targets %v", got)
	}

	// A plain click drops the marks, and a batch that ends drops them too.
	hit := h.treeRowHit("c.txt")
	h.click(center(hit.Bounds))
	if len(p.tree.marked) != 0 || p.tree.anchor != "" || p.tree.selected != p.tree.find("c.txt") {
		t.Fatalf("a plain click left marks %v anchor %q selected %v", p.tree.marked, p.tree.anchor, p.tree.selected)
	}
	if got := paths(p.tree.batchTargets()); !slices.Equal(got, []string{"c.txt"}) {
		t.Fatalf("without marks the batch is %v, want the selected row", got)
	}
	h.app.treeModifiedClick(p, p.tree.find("b.txt"), ui.Primary)
	stubTreeTrash(t)
	h.app.removeTreeItems(p, paths(p.tree.batchTargets()), false)
	h.settleChain()
	if len(p.tree.marked) != 0 || len(p.tree.targets) != 0 {
		t.Fatalf("the end of a batch left marks %v targets %v", p.tree.marked, p.tree.targets)
	}
}

func TestProjectTreePrimaryClickPreservesAndTogglesSelection(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.click(center(h.treeRowHit("a.txt").Bounds))
	h.settleChain()
	key := gfx.KeyControlLeft
	if primaryModifier() == gfx.ModifierMeta {
		key = gfx.KeyMetaLeft
	}
	if err := h.driver.KeyDown(key, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.driver.KeyUp(key, "") })
	h.click(center(h.treeRowHit("b.txt").Bounds))
	h.settleChain()
	if !p.tree.marked["a.txt"] || !p.tree.marked["b.txt"] {
		t.Fatalf("primary click lost the previous selection: %v", p.tree.marked)
	}
	for i, n := range p.tree.rows {
		if (n.path == "a.txt" || n.path == "b.txt") && !p.tree.describe(i).Selected {
			t.Fatalf("marked row %s is not painted selected", n.path)
		}
	}
	h.click(center(h.treeRowHit("a.txt").Bounds))
	h.settleChain()
	if p.tree.marked["a.txt"] || !p.tree.marked["b.txt"] {
		t.Fatalf("primary click did not toggle one row: %v", p.tree.marked)
	}
	if err := h.driver.KeyUp(key, ""); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.treeRowHit("c.txt").Bounds))
	h.settleChain()
	if len(p.tree.marked) != 0 || p.tree.selected != p.tree.find("c.txt") {
		t.Fatalf("plain click left selection: %v", p.tree.marked)
	}
}

// TestProjectTreeShowsUnixNamesWithBackslashes is #2009: on macOS and Linux a backslash is part
// of a file name, as in the folder `D:\logs` that Spring Boot creates for a Windows-style
// `logging.file.path`. Core used to report it as `D:/logs`, two levels deep, so the rows of the
// tree failed with "A project tree node is not in the folder above it" and the tree stayed empty.
func TestProjectTreeShowsUnixNamesWithBackslashes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a backslash separates the folders of a path on Windows")
	}
	root := t.TempDir()
	writeTreeFiles(t, root, `D:\logs/spring.log`, `D:\logs\app.log`)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	folder := p.tree.find(`D:\logs`)
	if folder == nil {
		t.Fatalf("the root lists no folder named D:\\logs; notifications %q", noticeTexts(h.app))
	}
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed && p.tree.find(`D:\logs/spring.log`) != nil })
	h.settle()

	var rows []string
	for _, row := range p.tree.rows {
		rows = append(rows, row.path)
	}
	if want := []string{"", `D:\logs`, `D:\logs/spring.log`, `D:\logs\app.log`}; !slices.Equal(rows, want) {
		t.Fatalf("rows = %q, want %q", rows, want)
	}
	if notices := noticeTexts(h.app); len(notices) != 0 {
		t.Fatalf("the tree reported %q", notices)
	}
}

func TestChangeListRowSelectionFollowsCore(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := &project{}
	p.git.status.Changes = []core.GitChange{{Path: "a.go"}, {Path: "b.go"}, {Path: "c.go"}, {Path: "new/"}}
	click := func(at int, mods gfx.Modifiers) { h.app.clickChangeRow(p, p.git.status.Changes[at], mods) }
	selected := func() []string {
		var out []string
		for _, change := range p.selectedChanges() {
			out = append(out, change.Path)
		}
		return out
	}

	click(2, gfx.ModifierShift)
	if got := selected(); !slices.Equal(got, []string{"c.go"}) || p.lists.anchor != "" {
		t.Fatalf("a Shift click without an anchor selected %v anchor %q, want c.go alone", got, p.lists.anchor)
	}
	click(0, ui.Primary)
	click(3, gfx.ModifierShift)
	if got := selected(); !slices.Equal(got, []string{"a.go", "b.go", "c.go", "new/"}) || p.lists.anchor != "a.go" {
		t.Fatalf("a Shift click from a.go selected %v anchor %q", got, p.lists.anchor)
	}
	click(1, ui.Primary)
	if got := selected(); !slices.Equal(got, []string{"a.go", "c.go", "new/"}) || p.lists.anchor != "b.go" {
		t.Fatalf("a Cmd click on a selected change left %v anchor %q", got, p.lists.anchor)
	}
	click(0, 0)
	if got := selected(); !slices.Equal(got, []string{"a.go"}) || len(p.lists.marked) != 0 || p.lists.anchor != "" || p.lists.selected != "a.go" {
		t.Fatalf("a plain click left selection %v marked %v anchor %q selected %q, want a.go alone", got, p.lists.marked, p.lists.anchor, p.lists.selected)
	}
}

func TestRollbackChangesFollowTheChangeSelection(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := &project{}
	p.git.status.Changes = []core.GitChange{{Path: "a.go"}, {Path: "b.go"}, {Path: "c.go"}}
	click := func(at int, mods gfx.Modifiers) { h.app.clickChangeRow(p, p.git.status.Changes[at], mods) }
	rollback := func() []string {
		t.Helper()
		changes, err := h.app.rollbackChanges(p)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(changes))
		for i, change := range changes {
			out[i] = change.Path
		}
		return out
	}

	if got := rollback(); !slices.Equal(got, []string{"a.go", "b.go", "c.go"}) {
		t.Fatalf("rollback without a selection targets %v, want every active change", got)
	}
	click(0, 0)
	if got := rollback(); !slices.Equal(got, []string{"a.go"}) {
		t.Fatalf("rollback with a selected row targets %v, want a.go alone", got)
	}
	click(2, ui.Primary)
	if got := rollback(); !slices.Equal(got, []string{"a.go", "c.go"}) {
		t.Fatalf("rollback with marked rows targets %v, want a.go and c.go", got)
	}
	p.git.status.Changes[1].Staged = true
	if got := rollback(); !slices.Equal(got, []string{"b.go"}) {
		t.Fatalf("rollback with a staged change targets %v, want the staged b.go", got)
	}
	p.git.status.Changes = []core.GitChange{{Path: "d.go"}, {Path: "e.go"}}
	if got := rollback(); !slices.Equal(got, []string{"d.go", "e.go"}) {
		t.Fatalf("rollback with a stale selection targets %v, want every active change", got)
	}
	p.git.status.Changes = nil
	if got := rollback(); len(got) != 0 {
		t.Fatalf("rollback of an empty list targets %v, want no changes", got)
	}
}

func TestProjectTreePathIndexDropsReplacedSubtree(t *testing.T) {
	p := &project{tree: fileTree{root: &treeNode{dir: true, expanded: true}}}
	tree := &p.tree
	p.replaceChildren(tree.root, []core.WorkspaceNode{{Path: "src", Name: "src", IsDirectory: true}})
	folder := tree.root.children[0]
	p.replaceChildren(folder, []core.WorkspaceNode{{Path: "src/main.go", Name: "main.go"}})
	if tree.find("src/main.go") == nil {
		t.Fatal("loaded child was not indexed")
	}
	p.replaceChildren(tree.root, []core.WorkspaceNode{{Path: "src", Name: "src"}})
	if tree.find("src/main.go") != nil || tree.find("src") == nil || tree.find("src").dir {
		t.Fatal("replacing a directory left its old subtree in the path index")
	}
}

func TestProjectTreeFollowsExternalDirectoryChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(root, "src", "old.go")
	if err := os.WriteFile(old, []byte("package old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	folder := p.tree.find("src")
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed })
	selected := p.tree.find("src/old.go")
	p.tree.selected = selected
	if err := os.WriteFile(filepath.Join(root, "new.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.tree.find("new.txt") != nil })
	if p.tree.find("src") != folder || !folder.expanded || p.tree.selected != selected {
		t.Fatal("root change lost an expanded folder or its selected child")
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.tree.find("src/old.go") == nil })
	if p.tree.selected != folder {
		t.Fatal("removing the selected file did not select its parent")
	}
	if err := os.WriteFile(filepath.Join(root, "src", "restored.go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.tree.find("src/restored.go") != nil })
	if !folder.expanded {
		t.Fatal("a previously expanded directory lost its expansion after becoming empty")
	}
	var watches []*documentWatch
	if treeUsesRecursiveWatch() {
		watches = []*documentWatch{p.search.watch}
	} else {
		watches = []*documentWatch{p.tree.watches[""], p.tree.watches["src"]}
	}
	for _, watch := range watches {
		if watch == nil {
			t.Fatal("expected active project watches")
		}
	}
	h.app.closeProject()
	awaitDocumentState(t, h, func() bool { return h.app.project == nil })
	for _, watch := range watches {
		watch.mu.Lock()
		closed := watch.closed
		watch.mu.Unlock()
		if !closed {
			t.Fatal("closing the project retained a directory watch")
		}
	}
}

func TestProjectTreeRefreshesCollapsedEmptyLinkOnTargetEvent(t *testing.T) {
	alias := &treeNode{path: "alias", dir: true, listed: true, empty: true, linked: true}
	p := &project{remote: &remoteProject{}}
	p.tree.root = &treeNode{dir: true, expanded: true, children: []*treeNode{alias}}
	p.tree.reading = true // Inspect the next batch before any filesystem I/O.
	a := &App{}
	a.applyFilteredTreeEvents(p, []string{"target/new.txt"})
	if alias.empty || alias.listed || p.tree.pending["alias"] != nil {
		t.Fatal("target change should make the alias expandable without reading it")
	}
}

func TestProjectTreeResyncInvalidatesCollapsedEmptyWithoutReading(t *testing.T) {
	child := &treeNode{path: "outer/inner", dir: true, listed: true, empty: true}
	outer := &treeNode{path: "outer", dir: true, listed: true, children: []*treeNode{child}}
	p := &project{remote: &remoteProject{}}
	p.tree.root = &treeNode{dir: true, expanded: true, children: []*treeNode{outer}}
	p.tree.reading = true
	(&App{}).resyncTreeListings(p)
	if child.listed || child.empty || len(p.tree.pending) != 1 || p.tree.pending[""] != p.tree.root {
		t.Fatal("resync should queue only the open root and invalidate its empty child")
	}
}

func TestProjectTreeSameNameReplacement(t *testing.T) {
	for _, loading := range []bool{false, true} {
		child := &treeNode{path: "cache", dir: true, listed: true, empty: true, loading: loading}
		p := &project{remote: &remoteProject{}}
		p.tree.root = &treeNode{dir: true, expanded: true, children: []*treeNode{child}}
		p.tree.reading = true
		a := &App{}
		a.applyFilteredTreeEvents(p, []string{"cache"})
		if p.tree.pending[""] != p.tree.root {
			t.Fatal("the parent must still check for a rename or deletion")
		}
		if loading {
			if p.tree.pending["cache"] != child || child.revision == 0 {
				t.Fatal("the replaced directory's in-flight listing was not superseded")
			}
		} else {
			if child.empty || p.tree.pending["cache"] != nil {
				t.Fatal("replacement should enable disclosure without an eager read")
			}
			a.toggleFolder(p, child)
			if p.tree.pending["cache"] != child {
				t.Fatal("click did not request the replacement's contents")
			}
		}
	}
}

func TestProjectTreeRemoteWatchCoverage(t *testing.T) {
	for _, tc := range []struct {
		name      string
		watch     *remoteWatch
		keepEmpty bool
	}{
		{"healthy", &remoteWatch{watching: true}, true},
		{"partial", &remoteWatch{watching: true, partial: true}, false},
		{"disconnected", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			child := &treeNode{path: "empty", dir: true, listed: true, empty: true}
			p := &project{remote: &remoteProject{watch: tc.watch}}
			p.tree.root = &treeNode{dir: true, expanded: true, children: []*treeNode{child}}
			p.replaceChildren(p.tree.root, []core.WorkspaceNode{
				{Path: "empty", IsDirectory: true}, {Path: "new-sibling.txt"},
			})
			if child.empty != tc.keepEmpty || child.listed != tc.keepEmpty {
				t.Fatalf("after sibling change: empty=%t listed=%t, want %t", child.empty, child.listed, tc.keepEmpty)
			}
		})
	}
}

func TestProjectTreeEmptyFolderBecomesExpandable(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openWatchedTree(t, root)
	folder := p.tree.find("empty")
	if folder == nil || folder.listed || folder.empty {
		t.Fatal("the parent listing should leave its child unchecked")
	}
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.listed && folder.empty && !folder.expanded })
	if err := os.WriteFile(filepath.Join(root, "empty", "created.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return !folder.empty })
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return p.tree.find("empty/created.txt") != nil })
}

func TestProjectTreeManyEmptyDirectoriesShareRecursiveWatch(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("recursive native stream is used on macOS and Windows")
	}
	root := t.TempDir()
	for i := 0; i < 140; i++ {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("folder-%03d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openWatchedTree(t, root)
	folder := p.tree.find("folder-139")
	if folder == nil || folder.listed {
		t.Fatal("expected an unloaded directory")
	}
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.empty })
	if err := os.WriteFile(filepath.Join(root, "folder-139", "new.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return !folder.empty })
	if p.search.watch == nil || len(p.tree.watches) != 0 {
		t.Fatalf("recursive watch was not shared: search=%v per-directory=%d", p.search.watch != nil, len(p.tree.watches))
	}
}

func TestProjectTreeCollapsedDirectoryBecomesEmpty(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("recursive native stream is used on macOS and Windows")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "collapsed")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "only.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openWatchedTree(t, root)
	folder := p.tree.find("collapsed")
	if folder == nil || folder.empty || folder.expanded {
		t.Fatal("expected a collapsed nonempty directory")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	h.app.toggleFolder(p, folder)
	awaitDocumentState(t, h, func() bool { return folder.empty })
}

func TestProjectTreeExternalInsertKeepsViewportAnchor(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 80; i++ {
		name := fmt.Sprintf("file-%03d.txt", i)
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	p.tree.view.ScrollTo(35, ui.ListStart)
	h.app.invalidator.Invalidate()
	h.settle()
	first, _ := p.tree.view.Visible()
	if first == 0 {
		t.Fatal("the tree did not scroll to the requested row")
	}
	anchor := p.tree.rows[first+treeOverscan]
	if err := os.WriteFile(filepath.Join(root, "aaa.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.tree.find("aaa.txt") != nil })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if now, _ := p.tree.view.Visible(); p.tree.rows[now+treeOverscan] != anchor {
		t.Fatalf("viewport anchor moved: row %d to %d", first, now)
	}
}

func TestProjectTreeCanRetryAfterRootDisappears(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "workspace")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "first.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	h.await("the initial tree listing", func() bool {
		return p.tree.find("first.txt") != nil && !p.tree.reading
	})
	// Project-open tasks such as repository discovery can still use the root
	// after the first listing. Drain them before replacing watches and removing
	// the directory, which Windows rejects while it is in use.
	h.treeAtRest(p)
	// Drive the invalidation through the watcher boundary. This case checks
	// relisting and Retry while the root really is missing, independent of native
	// delivery timing (the external change tests exercise that separately).
	h.app.closeTree(p)
	watch := &lostSearchWatch{}
	slot := &documentWatch{}
	slot.finish(watch, nil)
	if treeUsesRecursiveWatch() {
		p.tree.recursiveWatch = true
		replaceSearchWatchForTest(p, slot)
	} else {
		p.tree.watches = map[string]*documentWatch{"": slot}
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if treeUsesRecursiveWatch() {
		h.app.drainProjectSearchWatch(p, slot)
	} else {
		h.app.drainTreeWatch(p, "", slot)
	}
	h.await("the unavailable project root", func() bool { return p.tree.failed != "" })
	if !watch.closed || p.tree.recursiveWatch || len(p.tree.watches) != 0 {
		t.Fatal("an unavailable project root retained directory watches")
	}
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "restored.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.clickShared("ui.retry")
	h.await("the restored project root", func() bool {
		return p.tree.failed == "" && p.tree.find("restored.txt") != nil
	})
}

func TestProjectTreeWatchLimitReportsDegradedUpdates(t *testing.T) {
	if treeUsesRecursiveWatch() {
		t.Skip("the recursive stream does not use per-directory registrations")
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	h.app.closeTree(p)
	p.tree.watches = make(map[string]*documentWatch, treeWatchLimit)
	for i := 0; i < treeWatchLimit; i++ {
		p.tree.watches[fmt.Sprintf("fake-%d", i)] = &documentWatch{}
	}
	folder := &treeNode{path: "extra", dir: true, empty: true}
	h.app.watchTreeNode(p, folder)
	if len(p.tree.watches) != treeWatchLimit || p.tree.watches["extra"] != nil {
		t.Fatal("watch limit did not bound registrations")
	}
	if h.app.notice != i18n.Shared(h.app.language(), "desktop.project.watchUnavailable") {
		t.Fatalf("missing degraded-monitoring notice: %q", h.app.notice)
	}
}

func TestProjectTreeFolderSelectionAndDisclosure(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	folder := p.tree.find("src")
	if folder == nil || !folder.dir {
		t.Fatal("project folder is missing")
	}
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	_ = h.treeChevronHit("src")
	name := center(h.treeNameHit("src").Bounds)
	// A click on the name, not only on the arrow, opens the folder and selects it.
	if err := h.driver.Click(name.X, name.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.tree.selected != folder || !folder.expanded {
		t.Fatalf("single click selection=%v expanded=%v", p.tree.selected, folder.expanded)
	}
	awaitDocumentState(t, h, func() bool { return folder.listed })
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Click(name.X, name.Y); err != nil {
		t.Fatal(err)
	}
	if folder.expanded {
		t.Fatal("a second click did not close the folder")
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	// A double click toggles once: its second click leaves the folder as the first left it.
	if err := h.driver.DoubleClick(name.X, name.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !folder.expanded {
		t.Fatal("the double click toggled the folder twice")
	}
	arrow := center(h.treeChevronHit("src").Bounds)
	if err := h.driver.Click(arrow.X, arrow.Y); err != nil {
		t.Fatal(err)
	}
	if folder.expanded || p.tree.selected != folder {
		t.Fatal("disclosure did not collapse the selected folder")
	}
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	// The keys act on the row that has the keyboard, so the row is clicked first, past its
	// name; the click opens the folder, Left closes it and Right opens it again.
	row := h.treeRowHit("src").Bounds
	if err := h.driver.Click(row.X+row.Width-20, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if folder.expanded {
		t.Fatal("left arrow did not collapse folder")
	}
	if err := h.driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if !folder.expanded {
		t.Fatal("right arrow did not expand folder")
	}
}

// TestProjectTreeLeavesLineUpWithFolders checks that a file's icon starts where the icon of a
// folder at the same depth starts: the file keeps the room of the chevron it does not have.
func TestProjectTreeLeavesLineUpWithFolders(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	folder, file := h.labelBounds("src"), h.labelBounds("README.md")
	if folder.Width == 0 || file.Width == 0 {
		t.Fatalf("names not shown: folder=%v file=%v", folder, file)
	}
	if diff := folder.X - file.X; diff > 0.5 || diff < -0.5 {
		t.Fatalf("file name starts at %v, folder name at %v", file.X, folder.X)
	}
}

func TestProjectTreeRootIsVisibleAndCollapsible(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(p.tree.rows) != 2 || p.tree.rows[0] != p.tree.root || p.tree.rows[1].depth != 1 {
		t.Fatalf("expected root followed by its child: %#v", p.tree.rows)
	}
	styledRoot := false
	rootRow := h.treeRowHit(p.tree.root.name).Bounds
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == p.tree.root.name && label.Bounds.Y >= rootRow.Y && label.Bounds.Y < rootRow.Y+rootRow.Height && label.FontSize == 13 && label.Weight == gfx.WeightSemibold && label.Color == gfx.RGB24(0xD1D3D9) {
			styledRoot = true
		}
	}
	if !styledRoot {
		t.Fatal("root label is missing the native tree typography or color")
	}
	arrow := center(h.treeChevronHit(p.tree.root.name).Bounds)
	if err := h.driver.Click(arrow.X, arrow.Y); err != nil {
		t.Fatal(err)
	}
	if p.tree.root.expanded || len(p.tree.rows) != 1 || p.tree.selected != p.tree.root {
		t.Fatal("root disclosure did not collapse and select the root")
	}
	if !h.treeRowHit(p.tree.root.name).Selected {
		t.Fatal("the selected root is not marked selected")
	}
	row := h.treeRowHit(p.tree.root.name).Bounds
	if err := h.driver.Click(row.X+row.Width-20, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if !p.tree.root.expanded || len(p.tree.rows) != 2 {
		t.Fatal("right arrow did not reopen the root")
	}
}

func TestProjectTreeStylesLoadedBuildModuleRoots(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ModuleWorkspace")
	// common holds a file beside src, so it keeps a row of its own whether or not it is a
	// module root and compact folders do not join it to src.
	writeTreeFiles(t, root, "common/README.md", "common/src/file.txt", "docs/guide.txt", "module-a/file.txt", "module-b/file.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.click(center(h.treeRowHit("common").Bounds))

	checkRow := func(name string, weight float32, wantBadge bool) {
		t.Helper()
		row := h.treeRowHit(name).Bounds
		snapshot := h.driver.Snapshot()
		for _, label := range snapshot.Labels {
			if label.Value != name || label.Bounds.Y < row.Y || label.Bounds.Y >= row.Y+row.Height {
				continue
			}
			badge := slices.ContainsFunc(snapshot.Primitives, func(primitive app.Primitive) bool {
				if primitive.Kind != app.TrianglePrimitive {
					return false
				}
				color := primitive.Color
				point := primitive.Points[0]
				return color.Blue > color.Red+0.25 && color.Blue > color.Green+0.2 &&
					point.X >= label.Bounds.X-treelist.Icon-treelist.Gap && point.X < label.Bounds.X &&
					point.Y >= row.Y && point.Y < row.Y+row.Height
			})
			if label.Weight != weight || badge != wantBadge {
				t.Errorf("%s: weight=%g, blue badge=%v, want weight=%g, blue badge=%v", name, label.Weight, badge, weight, wantBadge)
			}
			return
		}
		t.Fatalf("no label for %q in the Project tree", name)
	}
	model := func(paths ...string) core.BuildModel {
		var result core.BuildModel
		for _, path := range paths {
			result.Projects = append(result.Projects, core.BuildProject{ID: path, Name: filepath.Base(path), Path: path})
		}
		return result
	}

	checkRow("ModuleWorkspace", gfx.WeightSemibold, false)
	checkRow("common", gfx.WeightRegular, false)
	a := h.app
	const pluginID = "dev.lithe.test.module-roots"
	// The second model is in flight. Deliver its result separately below.
	a.finishBuildDetection(p, p.build.generation, []buildInstance{
		{BuildInstance: core.BuildInstance{ID: "first"}, Model: model(".", "common"), modelLoaded: true},
		{BuildInstance: core.BuildInstance{ID: "second", ModelSource: "command"}, PluginID: pluginID, modelLoading: true},
	}, nil, nil)
	h.settle()
	checkRow("ModuleWorkspace", gfx.WeightBold, true)
	checkRow("common", gfx.WeightBold, true)
	checkRow("module-a", gfx.WeightRegular, false)

	a.finishBuildModel(p, "second", model("common", "module-a"), nil)
	h.settle()
	checkRow("module-a", gfx.WeightBold, true)
	checkRow("module-b", gfx.WeightRegular, false)
	checkRow("docs", gfx.WeightRegular, false)
	checkRow("src", gfx.WeightRegular, false)

	// Settings invalidate this unselected instance without loading a replacement yet.
	a.reloadPluginBuildModels(p, pluginID)
	h.settle()
	checkRow("common", gfx.WeightBold, true)
	checkRow("module-a", gfx.WeightRegular, false)

	a.finishBuildModel(p, "second", model("module-b"), nil)
	h.settle()
	checkRow("common", gfx.WeightBold, true)
	checkRow("module-a", gfx.WeightRegular, false)
	checkRow("module-b", gfx.WeightBold, true)
	checkRow("src", gfx.WeightRegular, false)

	a.invalidateBuild(p)
	if err := h.driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	checkRow("ModuleWorkspace", gfx.WeightSemibold, false)
	checkRow("common", gfx.WeightRegular, false)
	checkRow("module-b", gfx.WeightRegular, false)
}

func TestProjectTreeEmptyRootRemainsVisible(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if len(p.tree.rows) != 1 || p.tree.rows[0] != p.tree.root || !p.tree.root.empty {
		t.Fatal("empty project must still display its root")
	}
	_ = h.treeRowHit(p.tree.root.name)
}

func TestProjectTreeLightThemeUsesNativeLabelColor(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.settings.Theme = themeLight
	h.open(t.TempDir())
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Resize(1280, 720); err != nil {
		t.Fatal(err)
	}
	rootRow := h.treeRowHit(p.tree.root.name).Bounds
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == p.tree.root.name && label.Bounds.Y >= rootRow.Y && label.Bounds.Y < rootRow.Y+rootRow.Height && label.Color == gfx.RGB24(0x000000) {
			return
		}
	}
	t.Fatal("light tree root did not use the native text color")
}

func TestProjectTreeLongRootCanScrollToNameEnd(t *testing.T) {
	root := filepath.Join(t.TempDir(), strings.Repeat("m", 180))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	rootRow := h.treeRowHit(p.tree.root.name).Bounds
	var right float32
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == p.tree.root.name && label.Bounds.Y >= rootRow.Y && label.Bounds.Y < rootRow.Y+rootRow.Height {
			right = max(right, label.Bounds.X+label.Bounds.Width)
		}
	}
	if right <= 0 || p.tree.view.RowWidth < right-rootRow.X {
		t.Fatalf("long root end=%v rows are %v wide", right, p.tree.view.RowWidth)
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{X: rootRow.X + 20, Y: rootRow.Y + 10, DeltaX: 10000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if p.tree.view.ScrollX() <= 0 {
		t.Fatal("horizontal scroll cannot expose the end of the root name")
	}
}

func TestProjectTreeKeyboardKeepsSelectionVisible(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("folder-%02d", i)
		if i == 39 {
			name += strings.Repeat("x", 160)
		}
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	visibleHits := h.treeRowCount()
	if visibleHits == 0 || visibleHits >= len(p.tree.rows) {
		t.Fatalf("viewport declared %d of %d rows", visibleHits, len(p.tree.rows))
	}
	if p.tree.view.RowWidth < 800 {
		t.Fatal("offscreen long filename did not extend the horizontal scroll range")
	}
	first := p.tree.root.children[0]
	point := center(h.treeRowHit(first.name).Bounds)
	if err := h.driver.Click(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return first.listed && first.empty })
	if err := h.driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if first.expanded {
		t.Fatal("right arrow expanded an empty directory")
	}
	for i := 0; i < 35; i++ {
		if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatal(err)
		}
	}
	// The arrows move the keyboard, which the tree keeps in view; the row is found by name.
	if top, _ := p.tree.view.Visible(); h.focusedName() != p.tree.root.children[35].name || top <= 0 {
		t.Fatalf("focused=%q first visible row=%v", h.focusedName(), top)
	}
	if err := h.driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if h.focusedName() != p.tree.root.children[34].name {
		t.Fatal("keyboard focus was lost after scrolling")
	}
	area := h.treeRowHit(p.tree.root.children[34].name).Bounds
	if err := h.driver.Scroll(gfx.ScrollEvent{X: area.X + 20, Y: area.Y + 10, DeltaX: 200, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if p.tree.view.ScrollX() <= 0 {
		t.Fatal("long name could not be reached by horizontal scrolling")
	}
}

// The wheel over the open project menu stays in the menu: the project tree under the menu
// scrolls neither down nor sideways (Viva keeps a wheel over a popover in its panel and does
// not hand it to the window's OnScroll, which scrolls the tree sideways).
func TestProjectMenuWheelLeavesTheTreeUnderItAlone(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 60; i++ {
		name := fmt.Sprintf("folder-%02d", i)
		if i == 0 {
			name += strings.Repeat("x", 160)
		}
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.openProjectMenu() })
	h.settle()
	// The title of the recent projects is low in the menu, where the menu covers the tree.
	var title gfx.Rect
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == h.app.text.Title.RecentProjects {
			title = label.Bounds
		}
	}
	at := center(title)
	if area := p.tree.area; title.Width <= 0 || at.X < area.X || at.X >= area.Right() || at.Y < area.Y || at.Y >= area.Bottom() {
		t.Fatalf("the menu title at %v is not over the tree at %v", title, p.tree.area)
	}
	top, _ := p.tree.view.Visible()
	for _, event := range []gfx.ScrollEvent{
		{X: at.X, Y: at.Y, DeltaY: 40 * treelist.RowHeight, Precise: true},
		{X: at.X, Y: at.Y, DeltaX: 400, Precise: true},
	} {
		if err := h.driver.Scroll(event); err != nil {
			t.Fatal(err)
		}
	}
	if now, _ := p.tree.view.Visible(); now != top || p.tree.view.ScrollX() != 0 {
		t.Fatalf("the wheel over the menu scrolled the tree: first row %d -> %d, sideways %v", top, now, p.tree.view.ScrollX())
	}
	if !h.app.title.projectOpen {
		t.Fatal("the wheel closed the project menu")
	}
}

// The arrow keys move the selection with the keyboard focus, a click puts the focus on the row it
// chose, and locating the current file moves the focus to its row.
func TestProjectTreeSelectionFollowsTheKeyboardFocus(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	focusedRow := func() int {
		t.Helper()
		focused := h.driver.Snapshot().Focused
		for i := range p.tree.rows {
			if p.tree.view.RowID(i) == focused {
				return i
			}
		}
		return -1
	}
	rowOf := func(name string) int {
		t.Helper()
		for i, n := range p.tree.rows {
			if n.name == name {
				return i
			}
		}
		t.Fatalf("the tree has no row %q", name)
		return -1
	}

	// A click on a folder selects it and puts the keyboard on its row.
	a := h.treeRowHit("a").Bounds
	if err := h.driver.Click(a.X+a.Width-20, a.Y+a.Height/2); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := focusedRow(); got != rowOf("a") {
		t.Fatalf("after the click the focus is on row %d, want %d", got, rowOf("a"))
	}

	// The arrow keys move the focus down the rows and the selection goes with it.
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if p.tree.selected == nil || p.tree.selected.name != "b" {
		t.Fatalf("after the down arrow the selection is %+v, want b", p.tree.selected)
	}
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Advance(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if p.tree.selected == nil || p.tree.selected.name != "c" {
		t.Fatalf("after another down arrow the selection is %+v, want c", p.tree.selected)
	}
}

func TestProjectTreeKeepsSelectionWhenFocusClearsBeforeNewRowsPaint(t *testing.T) {
	root := t.TempDir()
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	tree := &h.openTree(t, root).tree
	tree.selected = tree.root
	tree.focused = tree.view.RowID(0)
	if tree.focused.IsZero() {
		t.Fatal("the painted root has no row ID")
	}

	// A directory listing has added a row to the model, but Viva has yet to paint it.
	// Project views follow the files, so the inserted file may reuse a painted
	// index. The last row of the expanded model has no ID yet.
	unpainted := len(tree.rows) + len(tree.views.rows)
	tree.rows = append(tree.rows, &treeNode{id: 1, name: "kept.go", path: "kept.go", depth: 1})
	if !tree.view.RowID(unpainted).IsZero() {
		t.Fatal("the new row already has a row ID")
	}

	h.app.syncTreeSelection(new(gfx.Canvas), tree)
	if tree.selected != tree.root || tree.view.Selected() != 0 {
		t.Fatalf("clearing focus selected %+v (row %d), want the root", tree.selected, tree.view.Selected())
	}
	if !tree.focused.IsZero() {
		t.Fatal("cleared focus was not recorded")
	}
}

// labelBounds is where the label that reads exactly value was painted in the last frame, or
// an empty rectangle when no label reads so.
func (h *harness) labelBounds(value string) gfx.Rect {
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == value {
			return label.Bounds
		}
	}
	return gfx.Rect{}
}

func (l *treeRecordingLog) actionCount(action string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, event := range l.events {
		if event.Event == "app.action.performed" && event.Fields["action"] == action {
			n++
		}
	}
	return n
}
