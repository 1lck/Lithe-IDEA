package workbench

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// treeCostKernel is the real Core that also counts what the project tree asks of it.
type treeCostKernel struct {
	*testKernel
	mu sync.Mutex
	// layouts counts the times the rows were laid out, and presentations keeps the paths of
	// every directory presentation asked for.
	layouts       int
	layoutRoots   []string
	presentations [][]string
	// hold, when set, keeps every directory presentation unanswered until it is closed.
	hold chan struct{}
}

func (k *treeCostKernel) ProjectTreeRows(ctx context.Context, query core.ProjectTreeQuery) (core.ProjectTreeRows, error) {
	k.mu.Lock()
	k.layouts++
	k.layoutRoots = append(k.layoutRoots, query.Nodes[0].Path)
	k.mu.Unlock()
	return k.testKernel.ProjectTreeRows(ctx, query)
}

func (k *treeCostKernel) ResolveDirectoryPresentation(ctx context.Context, rules, sharedRules json.RawMessage, pluginTypes []core.PluginDirectoryType, pluginMarks []core.PluginDirectoryMark, gitExcluded []string, caseInsensitive bool, paths []string) (core.DirectoryPresentationResult, error) {
	k.mu.Lock()
	k.presentations = append(k.presentations, slices.Sorted(slices.Values(paths)))
	hold := k.hold
	k.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return core.DirectoryPresentationResult{}, ctx.Err()
		}
	}
	return k.testKernel.ResolveDirectoryPresentation(ctx, rules, sharedRules, pluginTypes, pluginMarks, gitExcluded, caseInsensitive, paths)
}

func (k *treeCostKernel) counts() (layouts int, presentations [][]string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.layouts, slices.Clone(k.presentations)
}

// treeCostFixture opens a project with the files at paths and waits for its tree.
func treeCostFixture(t *testing.T, paths ...string) (*harness, *treeCostKernel, *project) {
	t.Helper()
	root := t.TempDir()
	writeTreeFiles(t, root, paths...)
	kernel := &treeCostKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	p := h.openTree(t, root)
	h.treeAtRest(p)
	return h, kernel, p
}

// treeAtRest paints until the tree has listed and laid out everything it was asked to and no
// background work is left.
func (h *harness) treeAtRest(p *project) {
	h.t.Helper()
	h.await("the tree to come to rest", func() bool {
		if err := h.driver.Paint(); err != nil {
			h.t.Fatal(err)
		}
		if !h.tasksIdle() {
			return false
		}
		// What the tasks that just ended answered is applied by the next turn of the window.
		if err := h.driver.Pump(); err != nil {
			h.t.Fatal(err)
		}
		return treeIdle(p) && !p.tree.rowsDirty && h.tasksIdle()
	})
}

// tasksIdle reports whether no background task runs or waits to run.
func (h *harness) tasksIdle() bool {
	h.app.tasks.mu.Lock()
	defer h.app.tasks.mu.Unlock()
	return len(h.app.tasks.pending) == 0 && h.app.tasks.running.Count() == 0
}

func treeRowPaths(p *project) []string {
	paths := make([]string, 0, len(p.tree.rows))
	for _, n := range p.tree.rows {
		paths = append(paths, n.path)
	}
	return paths
}

func TestTreeLayoutOnlyProjectsTheChangedFolder(t *testing.T) {
	const wide = "a/b/pkg/this-is-the-widest-file-in-the-whole-tree-by-a-long-way.txt"
	h, k, p := treeCostFixture(t, wide, "a/b/other.txt", "tail.txt")
	tree := &p.tree
	toggle := func(path, head string) {
		t.Helper()
		before, _ := k.counts()
		h.app.toggleFolder(p, tree.find(path))
		h.treeAtRest(p)
		k.mu.Lock()
		defer k.mu.Unlock()
		roots := k.layoutRoots[before:]
		if len(roots) == 0 || !slices.Equal(slices.Compact(slices.Clone(roots)), []string{head}) {
			t.Errorf("toggling %q projected roots %q, want only %q", path, roots, head)
		}
	}
	toggle("a", "a")
	width := tree.view.RowWidth
	tree.selected = tree.find("tail.txt")
	tree.anchor = "tail.txt"
	tree.marked = map[string]bool{"tail.txt": true}
	toggle("a/b/pkg", "a/b/pkg")
	if got := tree.find(wide); got == nil || got.rowDepth() != 3 || tree.view.RowWidth <= width {
		t.Fatalf("nested row = %+v, widths %v -> %v", got, width, tree.view.RowWidth)
	}
	if tree.selected != tree.find("tail.txt") || tree.anchor != "tail.txt" || !slices.Equal(tree.targets, []string{"tail.txt"}) {
		t.Fatal("opening a sibling lost the outside selection")
	}
	if got := tree.rowsRead(core.ExtendRow(wide), tree.selection()); !slices.Equal(got, []string{wide, "a/b/other.txt", "tail.txt"}) {
		t.Fatalf("range across inserted rows = %q", got)
	}
	tree.selected, tree.anchor, tree.marked[wide] = tree.find(wide), wide, true
	toggle("a/b/pkg", "a/b/pkg")
	if tree.selected != tree.find("a/b/pkg") || !tree.marked[wide] || tree.anchor != wide || tree.view.RowWidth != width {
		t.Fatalf("after collapse: selection %+v, width %v, want %v", tree.selection(), tree.view.RowWidth, width)
	}
	toggle("a/b/pkg", "a/b/pkg")
	toggle("a/b", "a")
	toggle("a/b", "a")
	if got := treeRowPaths(p); !slices.Equal(got, []string{"", "a/b", "a/b/pkg", wide, "a/b/other.txt", "tail.txt"}) {
		t.Fatalf("rows after reopening chain = %q", got)
	}
}

func TestTreeLayoutFallsBackForPendingSiblingChanges(t *testing.T) {
	h, k, p := treeCostFixture(t, "a/x", "b/y")
	for _, path := range []string{"a", "b"} {
		h.app.toggleFolder(p, p.tree.find(path))
		h.treeAtRest(p)
	}
	before, _ := k.counts()
	h.app.toggleFolder(p, p.tree.find("a"))
	h.app.toggleFolder(p, p.tree.find("b"))
	h.treeAtRest(p)
	k.mu.Lock()
	defer k.mu.Unlock()
	if got := k.layoutRoots[before:]; !slices.Equal(got, []string{""}) {
		t.Fatalf("two collapsed siblings projected %q, want one full layout", got)
	}
	if got := treeRowPaths(p); !slices.Equal(got, []string{"", "a", "b"}) {
		t.Fatalf("rows after collapse = %q", got)
	}
}

// Opening a folder the tree listed before lists it again, and a listing that says what the tree
// already holds does not lay the rows out a second time.
func TestOpeningAListedFolderAgainLaysTheRowsOutOnce(t *testing.T) {
	h, kernel, p := treeCostFixture(t, "dir/a.txt", "dir/b.txt", "top.txt")
	dir := p.tree.find("dir")
	if dir == nil {
		t.Fatal("the tree has no dir")
	}
	h.app.toggleFolder(p, dir)
	h.treeAtRest(p)
	want := []string{"", "dir", "dir/a.txt", "dir/b.txt", "top.txt"}
	if got := treeRowPaths(p); !slices.Equal(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	h.app.toggleFolder(p, dir)
	h.treeAtRest(p)
	before, _ := kernel.counts()

	h.app.toggleFolder(p, dir)
	h.treeAtRest(p)
	if got := treeRowPaths(p); !slices.Equal(got, want) {
		t.Fatalf("rows after opening again = %q, want %q", got, want)
	}
	if after, _ := kernel.counts(); after != before+1 {
		t.Fatalf("opening a listed folder again laid the rows out %d times, want 1", after-before)
	}
}

// A folder whose content changed while it was closed shows the change when it is opened again.
func TestOpeningAFolderThatChangedShowsItsNewContent(t *testing.T) {
	h, _, p := treeCostFixture(t, "dir/a.txt", "top.txt")
	dir := p.tree.find("dir")
	h.app.toggleFolder(p, dir)
	h.treeAtRest(p)
	h.app.toggleFolder(p, dir)
	h.treeAtRest(p)
	writeTreeFiles(t, p.root, "dir/b.txt")
	h.app.toggleFolder(p, dir)
	want := []string{"", "dir", "dir/a.txt", "dir/b.txt", "top.txt"}
	h.await("the new file's row", func() bool {
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		return slices.Equal(treeRowPaths(p), want)
	})
}

// A click gives Core only the rows the click reads, and Core answers as it does when it is
// given every row.
func TestTreeClickGivesCoreOnlyTheRowsItReads(t *testing.T) {
	h, kernel, p := treeCostFixture(t, "a/1.txt", "a/2.txt", "a/3.txt", "b/1.txt", "b/2.txt", "c.txt", "d.txt")
	for _, name := range []string{"a", "b"} {
		h.app.toggleFolder(p, p.tree.find(name))
		h.treeAtRest(p)
	}
	// "b" is closed again, so b/1.txt and b/2.txt are loaded and do not show.
	h.app.toggleFolder(p, p.tree.find("b"))
	h.treeAtRest(p)
	tree := &p.tree
	all := treeRowPaths(p)
	if want := []string{"", "a", "a/1.txt", "a/2.txt", "a/3.txt", "b", "c.txt", "d.txt"}; !slices.Equal(all, want) {
		t.Fatalf("rows = %q, want %q", all, want)
	}
	selections := []core.RowSelection{
		{},
		{Selected: new("a/2.txt")},
		{Selected: new("")},
		{Selected: new("d.txt"), Marked: []string{"a/1.txt", "d.txt"}, Anchor: "a/1.txt"},
		{Selected: new("a/3.txt"), Marked: []string{"a/3.txt", "c.txt"}, Anchor: "c.txt"},
		// The anchor and a mark are inside the closed folder.
		{Selected: new("c.txt"), Marked: []string{"b/1.txt", "c.txt"}, Anchor: "b/1.txt"},
		// The selected row is inside the closed folder.
		{Selected: new("b/2.txt")},
	}
	paths := append(slices.Clone(all), "b/1.txt", "gone.txt")
	for _, selection := range selections {
		for _, path := range paths {
			for _, action := range []core.RowAction{core.ChooseRow(path), core.ToggleRow(path), core.ExtendRow(path), core.ClearRows()} {
				read := tree.rowsRead(action, selection)
				want, err := kernel.ReduceRowSelection(context.Background(), all, selection, action)
				if err != nil {
					t.Fatal(err)
				}
				got, err := kernel.ReduceRowSelection(context.Background(), read, selection, action)
				if err != nil {
					t.Fatal(err)
				}
				encoded, _ := json.Marshal(action)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s on %+v with rows %q answers %+v, and with every row %+v", encoded, selection, read, got, want)
				}
				if kind, _ := action.Reads(selection); len(kind) == 1 && len(read) > 1 {
					t.Errorf("%s reads %q, want one row at most", encoded, read)
				}
			}
		}
	}
	// A plain click reads one row however many the tree shows.
	if read := tree.rowsRead(core.ChooseRow("c.txt"), tree.selection()); !slices.Equal(read, []string{"c.txt"}) {
		t.Fatalf("a plain click reads %q, want its own row", read)
	}
	// A Shift click reads the rows from the selected one to the clicked one.
	if read := tree.rowsRead(core.ExtendRow("a/3.txt"), core.RowSelection{Selected: new("a/1.txt")}); !slices.Equal(read, []string{"a/1.txt", "a/2.txt", "a/3.txt"}) {
		t.Fatalf("a Shift click reads %q, want the rows between", read)
	}
}

// Opening a folder asks Core how the folder's rows are presented, not every row of the tree
// again, and keeps what it knew; a change of the rules asks for every row.
func TestOpeningAFolderResolvesThePresentationOfItsRowsOnly(t *testing.T) {
	h, kernel, p := treeCostFixture(t, "dir/a.txt", "dir/b.txt", "other/c.txt", "top.txt")
	_, asked := kernel.counts()
	if len(asked) == 0 {
		t.Fatal("the tree asked for no presentation when it opened")
	}
	first := len(asked)
	h.app.toggleFolder(p, p.tree.find("dir"))
	h.await("the presentation of the folder's rows", func() bool {
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		_, known := p.indexing.presentation["dir/b.txt"]
		return known
	})
	h.treeAtRest(p)
	_, asked = kernel.counts()
	if got, want := asked[first:], [][]string{{"dir/a.txt", "dir/b.txt"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("opening the folder asked for the presentation of %q, want %q", got, want)
	}
	for _, path := range []string{"dir", "dir/a.txt", "dir/b.txt", "other", "top.txt"} {
		if _, ok := p.indexing.presentation[path]; !ok {
			t.Errorf("the presentation of %q is not known", path)
		}
	}

	// Closing and opening it again asks for nothing: every row has its answer.
	h.app.toggleFolder(p, p.tree.find("dir"))
	h.treeAtRest(p)
	h.app.toggleFolder(p, p.tree.find("dir"))
	h.treeAtRest(p)
	if _, again := kernel.counts(); len(again) != len(asked) {
		t.Fatalf("opening the folder again asked for the presentation of %q", again[len(asked):])
	}

	// A folder marked as a test root changes the rules, so every row is asked for and the mark
	// shows.
	_, rules, err := kernel.SetDirectoryRole(context.Background(), "other", "tests", false, p.indexing.rules)
	if err != nil {
		t.Fatal(err)
	}
	p.indexing.rules = rules
	h.app.refreshDirectoryPresentation(p)
	h.await("the mark to show", func() bool {
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		return p.indexing.presentation["other"].Role == "tests"
	})
	_, after := kernel.counts()
	if got, want := after[len(asked):], [][]string{{"dir", "dir/a.txt", "dir/b.txt", "other", "top.txt"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after the rules changed the tree asked for the presentation of %q, want %q", got, want)
	}
	if entry := p.indexing.presentation["other"]; entry.Role != "tests" {
		t.Fatalf("the marked folder is presented as %+v, want a test root", entry)
	}
}

// The tree changes shape while a presentation is on its way: the answer still counts when it
// comes, and the next request asks only for the rows that were not asked for. It used to
// discard the answer and ask for every row it had none for again, each time the shape changed.
func TestTreeChangesKeepThePresentationOnItsWay(t *testing.T) {
	h, kernel, p := treeCostFixture(t, "dir/a.txt", "dir/b.txt", "other/c.txt", "top.txt")
	_, asked := kernel.counts()
	first := len(asked)
	hold := make(chan struct{})
	kernel.mu.Lock()
	kernel.hold = hold
	kernel.mu.Unlock()
	release := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release)
	requests := func(want int) {
		t.Helper()
		h.await("the presentation request", func() bool {
			if err := h.driver.Paint(); err != nil {
				t.Fatal(err)
			}
			_, asked := kernel.counts()
			return len(asked) == first+want
		})
	}
	h.app.toggleFolder(p, p.tree.find("dir"))
	requests(1)
	h.app.toggleFolder(p, p.tree.find("other"))
	requests(2)
	// Closing and opening a folder whose rows are asked for asks for nothing.
	h.app.toggleFolder(p, p.tree.find("dir"))
	h.app.toggleFolder(p, p.tree.find("dir"))
	release()
	h.treeAtRest(p)
	_, asked = kernel.counts()
	if got, want := asked[first:], [][]string{{"dir/a.txt", "dir/b.txt"}, {"other/c.txt"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the tree asked for the presentation of %q, want %q", got, want)
	}
	for _, path := range []string{"dir/a.txt", "dir/b.txt", "other/c.txt"} {
		if _, ok := p.indexing.presentation[path]; !ok {
			t.Errorf("the presentation of %q is not known", path)
		}
	}
}
