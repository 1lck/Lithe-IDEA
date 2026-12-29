package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

// writeTreeFiles makes the files at the slash-separated paths under root, with the folders
// above them.
func writeTreeFiles(t *testing.T, root string, paths ...string) {
	t.Helper()
	for _, name := range paths {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// openTree opens the project at root and waits for its tree's root listing.
func (h *harness) openTree(t *testing.T, root string) *project {
	t.Helper()
	h.open(root)
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
	h.settle()
	return p
}

// treeAction is the hit the last frame declared for the header button action of the Project
// tool window.
func (h *harness) treeAction(action int) gfx.Hit {
	h.t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == treeActionLabel(h, action) && !hit.IsLabel {
			return hit
		}
	}
	h.t.Fatalf("no header button %d in the project tree", action)
	return gfx.Hit{}
}

// treeIdle says no listing of the tree is asked for or being read.
func treeIdle(p *project) bool { return !p.tree.reading && len(p.tree.pending) == 0 }

func TestProjectTreeLocatesTheActiveFile(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a/b/c.go", "a/other.txt", "top.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	if !h.treeAction(treeActionLocate).Disabled {
		t.Fatal("locate is enabled with no file open")
	}
	h.app.openFile(p, filepath.Join(root, "a", "b", "c.go"))
	awaitDocumentState(t, h, func() bool { _, ok := activeTreePath(p); return ok })
	h.settle()
	locate := h.treeAction(treeActionLocate)
	if locate.Disabled || locate.Label != "在项目树中定位当前文件" {
		t.Fatalf("locate button %+v", locate)
	}
	h.click(center(locate.Bounds))
	awaitDocumentState(t, h, func() bool { return p.tree.selected != nil && p.tree.selected.path == "a/b/c.go" })
	for _, dir := range []string{"a", "a/b"} {
		if n := p.tree.find(dir); n == nil || !n.expanded || !n.listed {
			t.Fatalf("folder %s above the located file is %+v", dir, n)
		}
	}
	if p.tree.reveal != "" || p.tree.revealAsked != nil {
		t.Fatalf("locating did not end: %q", p.tree.reveal)
	}
	h.settle()
	if i := p.tree.view.Selected(); i < 0 || p.tree.rows[i] != p.tree.selected {
		t.Fatalf("the located row is not the tree's current row: %d", i)
	}
}

// A large tree must expose the selected row after the Locate click alone, not
// after another pointer event. The Viva List ScrollTo request is applied in
// the same frame (the stale-offset regression tracked by #1820).
func TestProjectTreeLocatePaintsAnOffscreenFileAfterOneClick(t *testing.T) {
	root := t.TempDir()
	paths := make([]string, 96)
	for i := range paths {
		paths[i] = fmt.Sprintf("file-%03d.go", i)
	}
	writeTreeFiles(t, root, paths...)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	target := filepath.Join(root, paths[len(paths)-1])
	h.app.openFile(p, target)
	awaitDocumentState(t, h, func() bool { return p.docs.byPath(target) != nil })
	h.settle()
	// Opening a document may reveal its tree node automatically; force an
	// offscreen starting viewport before testing the Locate scroll itself.
	p.tree.view.ScrollTo(0, ui.ListStart)
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == "file-095.go" && !hit.IsLabel && h.treeRowOwned(hit.ID) {
			t.Fatal("the target row was already visible before Locate")
		}
	}

	locate := h.treeAction(treeActionLocate)
	if locate.Disabled {
		t.Fatal("Locate is unavailable for the active file")
	}
	point := center(locate.Bounds)
	if err := h.driver.Click(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if p.tree.selected == nil || p.tree.selected.path != paths[len(paths)-1] {
		t.Fatalf("Locate selected %+v, want %s", p.tree.selected, paths[len(paths)-1])
	}
	// treeRowHit reads the last completed paint. A stale List scroll offset would
	// leave this offscreen hit absent until another frame or mouse movement.
	if hit := h.treeRowHit("file-095.go"); hit.Bounds.Height <= 0 {
		t.Fatalf("Locate did not paint the requested row: %+v", hit)
	}
}

func TestProjectTreeLocateGivesUpOnAFileThatIsGone(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	locateMissingTreeFile(t, h)
}

func locateMissingTreeFile(t *testing.T, h *harness) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "MissingFileProject")
	writeTreeFiles(t, root, "a/gone.go", "a/kept.go")
	p := h.openTree(t, root)
	p.tree.selected = p.tree.root
	h.app.openFile(p, filepath.Join(root, "a", "gone.go"))
	awaitDocumentState(t, h, func() bool { _, ok := activeTreePath(p); return ok })
	if err := os.Remove(filepath.Join(root, "a", "gone.go")); err != nil {
		t.Fatal(err)
	}
	h.app.revealActiveFile(p)
	awaitDocumentState(t, h, func() bool { return p.tree.reveal == "" && treeIdle(p) })
	if p.tree.selected != p.tree.root {
		t.Fatalf("locating a file that is gone selected %+v", p.tree.selected)
	}
	if n := p.tree.find("a"); n == nil || !n.expanded || p.tree.find("a/kept.go") == nil {
		t.Fatalf("the folder of the file that is gone did not open: %+v", n)
	}
}

func TestProjectTreeExpandsAndCollapsesAll(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a/b/c/x.go", "a/y.go", "d/z.go", "top.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	folders := []string{"a", "a/b", "a/b/c", "d"}

	h.click(center(h.treeAction(treeActionExpand).Bounds))
	awaitDocumentState(t, h, func() bool { return !p.tree.expandingAll })
	for _, dir := range folders {
		if n := p.tree.find(dir); n == nil || !n.expanded || !n.listed {
			t.Fatalf("Expand All left %s as %+v", dir, n)
		}
	}
	h.settle()
	if h.treeAction(treeActionExpand).Disabled {
		t.Fatal("Expand All stayed disabled after it ended")
	}

	p.tree.selected = p.tree.find("a/b/c/x.go")
	h.click(center(h.treeAction(treeActionCollapse).Bounds))
	for _, dir := range folders {
		if n := p.tree.find(dir); n == nil || n.expanded {
			t.Fatalf("Collapse All left %s open", dir)
		}
	}
	if !p.tree.root.expanded {
		t.Fatal("Collapse All closed the root")
	}
	h.settle()
	if a := p.tree.find("a"); p.tree.selected != a {
		t.Fatalf("the hidden selection moved to %+v", p.tree.selected)
	}
	if rows := len(p.tree.rows); rows != 4 {
		t.Fatalf("Collapse All shows %d rows, want the root and its three entries", rows)
	}
}

// expandLimitTreeKernel keeps the limit test independent of 512 native Git/ignore
// queries. The root still comes from Core; each fixture provides its known children.
// Small-tree expansion above covers real directory reads through the same queue.
type expandLimitTreeKernel struct {
	*testKernel
	mu        sync.Mutex
	fixtures  map[string]core.DirectoryListing
	requested map[string]bool
	reads     int
	maxBatch  int
}

func (k *expandLimitTreeKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.maxBatch = max(k.maxBatch, len(paths))
	listings := make([]core.DirectoryListing, 0, len(paths))
	var native []string
	for _, path := range paths {
		listing, ok := k.fixtures[path]
		if !ok {
			native = append(native, path)
			continue
		}
		k.requested[path] = true
		k.reads++
		listings = append(listings, listing)
	}
	k.mu.Unlock()
	if len(native) != 0 {
		actual, err := k.Client.ListDirectories(ctx, root, native)
		if err != nil {
			return nil, err
		}
		listings = append(listings, actual...)
	}
	return listings, nil
}

func TestProjectTreeExpandAllStopsAtItsLimit(t *testing.T) {
	root := t.TempDir()
	count := treeExpandAllLimit + 2
	paths := make([]string, count)
	fixtures := make(map[string]core.DirectoryListing, count)
	for i := range paths {
		folder := fmt.Sprintf("d%04d", i)
		paths[i] = folder + "/f.txt"
		fixtures[folder] = core.DirectoryListing{Path: folder, Children: []core.WorkspaceNode{{Path: paths[i], Name: "f.txt", Leaf: true}}}
	}
	writeTreeFiles(t, root, paths[1:]...)
	if err := os.Mkdir(filepath.Join(root, "d0000"), 0o700); err != nil {
		t.Fatal(err)
	}
	fixtures["d0000"] = core.DirectoryListing{Path: "d0000"}
	kernel := &expandLimitTreeKernel{testKernel: &testKernel{Client: core.NewClient()}, fixtures: fixtures, requested: make(map[string]bool)}
	h := newHarness(t, kernel)
	p := h.openTree(t, root)
	// Check the initial reservations as well as the final count after the empty probe.
	// The button dispatch is exercised by TestProjectTreeExpandsAndCollapsesAll.
	h.app.expandProjectTree(p)
	expanded := 0
	for _, child := range p.tree.root.children {
		if child.expanded {
			expanded++
		}
	}
	if expanded != treeExpandAllLimit {
		t.Fatalf("Expand All opened %d folders, want %d", expanded, treeExpandAllLimit)
	}
	awaitDocumentState(t, h, func() bool { return treeIdle(p) })
	if p.tree.expandingAll || h.app.notice != i18n.Shared(h.app.language(), "desktop.project.expandAllIncomplete") {
		t.Fatal("expected the expansion limit notice after reads settled")
	}
	kernel.mu.Lock()
	defer kernel.mu.Unlock()
	if len(kernel.requested) != treeExpandAllLimit+1 || kernel.maxBatch > treeListingBatch {
		t.Fatalf("read %d folders, largest batch %d; want %d folders in batches of at most %d", len(kernel.requested), kernel.maxBatch, treeExpandAllLimit+1, treeListingBatch)
	}
	loadedExpanded := 0
	for _, child := range p.tree.root.children {
		if child.expanded {
			loadedExpanded++
			if !child.listed || child.loading || !kernel.requested[child.path] || p.tree.find(child.path+"/f.txt") == nil {
				t.Fatalf("expanded folder %q did not finish loading its file", child.path)
			}
		} else if child.path == "d0000" {
			if !child.listed || !child.empty {
				t.Fatal("empty folder was not resolved")
			}
		} else if child.listed || child.loading || kernel.requested[child.path] {
			t.Fatalf("closed folder %q was read past the expansion limit", child.path)
		}
	}
	if len(p.tree.root.children) != count || loadedExpanded != treeExpandAllLimit {
		t.Fatalf("final tree has %d folders, %d expanded; want %d folders, %d expanded", len(p.tree.root.children), loadedExpanded, count, treeExpandAllLimit)
	}
}

func TestProjectTreeExpandAllBoundsEmptyProbes(t *testing.T) {
	root := t.TempDir()
	fixtures := make(map[string]core.DirectoryListing)
	for i := 0; i < treeExpandAllReadLimit+2; i++ {
		name := fmt.Sprintf("empty-%04d", i)
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		fixtures[name] = core.DirectoryListing{Path: name}
	}
	kernel := &expandLimitTreeKernel{testKernel: &testKernel{Client: core.NewClient()}, fixtures: fixtures, requested: make(map[string]bool)}
	h := newHarness(t, kernel)
	p := h.openTree(t, root)
	// Isolate action reads from the per-directory watcher's registration resyncs.
	p.remote = &remoteProject{binding: core.NewRemoteWorkspace(root, "/project", nil)}
	defer func() { p.remote = nil }()
	h.app.expandProjectTree(p)
	awaitDocumentState(t, h, func() bool { return !p.tree.expandingAll && treeIdle(p) })
	kernel.mu.Lock()
	defer kernel.mu.Unlock()
	if got := kernel.reads; got != treeExpandAllReadLimit || len(kernel.requested) != got {
		t.Fatalf("one Expand All read %d empty directories, want %d", got, treeExpandAllReadLimit)
	}
}

// recordingTreeKernel records the folders each listing asks for.
type recordingTreeKernel struct {
	*testKernel
	mu       sync.Mutex
	requests [][]string
}

func (k *recordingTreeKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	k.mu.Lock()
	k.requests = append(k.requests, slices.Clone(paths))
	k.mu.Unlock()
	return k.testKernel.ListDirectories(ctx, root, paths)
}

// since is every folder the listings asked for after the first n requests.
func (k *recordingTreeKernel) since(n int) []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var paths []string
	for _, request := range k.requests[n:] {
		paths = append(paths, request...)
	}
	slices.Sort(paths)
	return paths
}

func (k *recordingTreeKernel) count() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.requests)
}

func TestProjectTreeRefreshReadsTheOpenFoldersAgain(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "open/a.go", "closed/b.go")
	kernel := &recordingTreeKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	p := h.openTree(t, root)
	open := p.tree.find("open")
	h.app.toggleFolder(p, open)
	awaitDocumentState(t, h, func() bool { return open.listed && treeIdle(p) })
	h.settle()

	// The button is disabled for as long as the refresh reads.
	before := kernel.count()
	h.app.refreshProjectTree(p)
	if !p.tree.refreshing {
		t.Fatal("the refresh did not start")
	}
	awaitDocumentState(t, h, func() bool { return !p.tree.refreshing })
	if got := kernel.since(before); !slices.Contains(got, "") || !slices.Contains(got, "open") || slices.Contains(got, "closed") {
		t.Fatalf("refresh listed %q, want the root and the open folder", got)
	}
	h.settle()
	refresh := h.treeAction(treeActionRefresh)
	if refresh.Disabled || refresh.Label != "刷新" {
		t.Fatalf("refresh button after it ended: %+v", refresh)
	}
	before = kernel.count()
	h.click(center(refresh.Bounds))
	awaitDocumentState(t, h, func() bool { return !p.tree.refreshing && treeIdle(p) })
	if got := kernel.since(before); !slices.Contains(got, "open") {
		t.Fatalf("the refresh button listed %q", got)
	}
}

func TestProjectTreeRefreshRetriesARootThatIsGone(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	writeTreeFiles(t, root, "first.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.tree.failed != "" })
	h.settle()
	for _, action := range []int{treeActionLocate, treeActionExpand, treeActionCollapse} {
		if !h.treeAction(action).Disabled {
			t.Fatalf("header button %d is enabled without a tree", action)
		}
	}
	writeTreeFiles(t, root, "restored.txt")
	h.click(center(h.treeAction(treeActionRefresh).Bounds))
	awaitDocumentState(t, h, func() bool { return p.tree.failed == "" && p.tree.find("restored.txt") != nil })
}

// treeRowHit is the hit of the tree's row named name, the control the Tree declared for it.
func (h *harness) treeRowHit(name string) gfx.Hit {
	h.t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel && hit.Bounds.Width > 100 && h.treeRowOwned(hit.ID) {
			return hit
		}
	}
	h.t.Fatalf("the tree shows no row named %q", name)
	return gfx.Hit{}
}

// treeNameHit is the hit over the name of the tree's row named name, narrower than the row and
// after its chevron.
func (h *harness) treeNameHit(name string) gfx.Hit {
	h.t.Helper()
	row := h.treeRowHit(name).Bounds
	for _, hit := range h.driver.Snapshot().Hits {
		b := hit.Bounds
		if hit.Label == name && b.Width > 0 && b.Width < row.Width/2 && b.X > row.X+treeChevron &&
			b.Y >= row.Y && b.Y+b.Height <= row.Y+row.Height {
			return hit
		}
	}
	h.t.Fatalf("the tree shows no name hit for %q", name)
	return gfx.Hit{}
}

// treeRowCount is how many rows the tree declared in the last paint.
func (h *harness) treeRowCount() int {
	n := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && !hit.IsLabel && hit.Bounds.Width > 100 && h.treeRowOwned(hit.ID) {
			n++
		}
	}
	return n
}

// treeChevronHit is the hit of the chevron of the folder named name.
func (h *harness) treeChevronHit(name string) gfx.Hit {
	h.t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel && hit.Bounds.Width <= 40 && h.treeRowOwned(hit.ID) {
			return hit
		}
	}
	h.t.Fatalf("the tree shows no chevron for %q", name)
	return gfx.Hit{}
}

// treeActionLabel is the name of the header button action of the Project tool window.
func treeActionLabel(h *harness, action int) string {
	language := h.app.language()
	switch action {
	case treeActionLocate:
		return i18n.Shared(language, "native.revealActiveFileInProjectTree")
	case treeActionRefresh:
		return i18n.Shared(language, "ui.refresh")
	case treeActionExpand:
		return i18n.Shared(language, "outline.expandAll")
	case treeActionOptions:
		return i18n.Shared(language, "desktop.files.viewOptions")
	}
	return i18n.Shared(language, "files.collapseAll")
}

// treeRowOwned says id is the identity of one of the tree's rows or chevrons.
func (h *harness) treeRowOwned(id gfx.ID) bool {
	t := &h.app.project.tree
	for i := range t.rows {
		if t.view.RowID(i) == id || t.view.DisclosureID(i) == id {
			return true
		}
	}
	return false
}

// TestProjectTreeOpenSelectedFollowsTheKeymap opens the file the keyboard selected in the tree
// with the user's key for Open Selected File, and with F4 once the action has its default again.
// A click on a file would open it at once, so a click on an empty folder gives the tree the
// keyboard and the arrows pick the file.
func TestProjectTreeOpenSelectedFollowsTheKeymap(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTreeFiles(t, root, "a.txt", "b.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	opens := func() int { return countPerformed(log, "workspace.tree.openSelected") }
	press := func(key gfx.Key) {
		t.Helper()
		if err := h.driver.Key(key, 0); err != nil {
			t.Fatal(err)
		}
	}
	selectFile := func(name string, downs int) {
		t.Helper()
		h.click(center(h.treeRowHit("empty").Bounds))
		for range downs {
			press(gfx.KeyDown)
		}
		if p.tree.selected == nil || p.tree.selected.name != name {
			t.Fatalf("the tree selected %+v, want %s", p.tree.selected, name)
		}
	}

	h.app.settings.Keymap = h.app.settings.Keymap.With(shortcuts.OpenSelected, []keymap.Chord{chordF7(t)})
	selectFile("a.txt", 1)
	press(gfx.KeyF4)
	if n := opens(); n != 0 {
		t.Fatalf("F4 opened the selected file while Open Selected File is on F7 (%d opens)", n)
	}
	press(gfx.KeyF7)
	awaitDocumentState(t, h, func() bool { return opens() == 1 && p.docs.byPath(filepath.Join(root, "a.txt")) != nil })

	h.app.settings.Keymap = h.app.settings.Keymap.Without(shortcuts.OpenSelected)
	selectFile("b.txt", 2)
	press(gfx.KeyF4)
	awaitDocumentState(t, h, func() bool { return opens() == 2 && p.docs.byPath(filepath.Join(root, "b.txt")) != nil })
}

// countPerformed is how many times the log recorded the action as performed.
func countPerformed(log *treeRecordingLog, action string) int {
	log.mu.Lock()
	defer log.mu.Unlock()
	n := 0
	for _, event := range log.events {
		if event.Event == "app.action.performed" && event.Fields["action"] == action {
			n++
		}
	}
	return n
}

// chordF7 is F7 alone, a key no default action of the window takes (F6 moves between panes).
func chordF7(t *testing.T) keymap.Chord {
	t.Helper()
	chord, ok := keymap.Parse(0, "f7")
	if !ok {
		t.Fatal("F7 is not a chord")
	}
	return chord
}
