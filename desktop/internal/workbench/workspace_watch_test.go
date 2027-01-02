package workbench

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
)

// hideDirectories sets the folder names the plugins hide for one test.
func hideDirectories(t testing.TB, names ...string) {
	t.Helper()
	before := hiddenDirectoryNames.Load()
	t.Cleanup(func() { hiddenDirectoryNames.Store(before) })
	setHiddenDirectoryNames(names)
}

// scriptedWatch is a native watch whose changes the test supplies.
type scriptedWatch struct {
	mu      sync.Mutex
	pending app.DirectoryChanges
	closed  atomic.Bool
}

func (w *scriptedWatch) put(resync bool, names ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending.Names = append(w.pending.Names, names...)
	w.pending.Resync = w.pending.Resync || resync
}

func (w *scriptedWatch) Changes(buffer []string) app.DirectoryChanges {
	w.mu.Lock()
	defer w.mu.Unlock()
	changes := app.DirectoryChanges{Names: append(buffer[:0], w.pending.Names...), Resync: w.pending.Resync}
	w.pending = app.DirectoryChanges{}
	return changes
}

func (w *scriptedWatch) Close() { w.closed.Store(true) }

func numbered(format string, count int) []string {
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf(format, i)
	}
	return names
}

func TestGeneratedFolder(t *testing.T) {
	hideDirectories(t, "target", "Node_Modules")
	for name, want := range map[string]string{
		"src/main.rs":                       "",
		"targets/main.rs":                   "",
		"target":                            "target",
		"target/debug/app":                  "target",
		"crates/core/Target/x":              "crates/core/Target",
		"web/node_modules/a/node_modules/b": "web/node_modules",
		".git/index":                        "",
		"target/checkout/.git":              "",
		"target/checkout/.git/HEAD":         "",
		"target/checkout/.github/ci.yml":    "target",
		"":                                  "",
	} {
		if got := generatedFolder(name); got != want {
			t.Errorf("generatedFolder(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestWorkspaceWatchKeepsSourcesThroughABuild(t *testing.T) {
	hideDirectories(t, "target")
	w := newWorkspaceWatch(func() {})
	if got := w.add(app.DirectoryChanges{Names: numbered("target/debug/%d.o", 20000)}); got != workspaceWakeSoon {
		t.Fatalf("build output asked for wake %d, want the delayed one", got)
	}
	if got := w.add(app.DirectoryChanges{Names: []string{"src/main.rs", "target/pkg/.git/HEAD"}}); got != workspaceWakeNow {
		t.Fatalf("a source change asked for wake %d, want an immediate one", got)
	}
	if got := w.add(app.DirectoryChanges{Names: []string{"src/lib.rs", "src/main.rs"}}); got != workspaceWakeNone {
		t.Fatalf("the window was asked to wake again (%d) before it read the changes", got)
	}
	changes := w.Changes(nil)
	if changes.Resync {
		t.Fatal("a build made the window read everything again")
	}
	if len(changes.Names) != workspaceWatchGenerated+4 {
		t.Fatalf("the window got %d names", len(changes.Names))
	}
	for _, want := range []string{"src/main.rs", "src/lib.rs", "target/pkg/.git/HEAD", "target"} {
		if !slices.Contains(changes.Names, want) {
			t.Errorf("the change of %s is missing", want)
		}
	}
	if again := w.Changes(nil); len(again.Names) != 0 || again.Resync {
		t.Fatalf("the changes were reported twice: %+v", again)
	}
}

func TestWorkspaceWatchLosesOnlyWhatItCannotKeep(t *testing.T) {
	hideDirectories(t, "target")
	w := newWorkspaceWatch(func() {})
	if w.add(app.DirectoryChanges{Names: numbered("src/%d.rs", searchEventLimit)}); w.resync {
		t.Fatal("the limit itself was already too many changes")
	}
	w.add(app.DirectoryChanges{Names: []string{"src/one-more.rs"}})
	if changes := w.Changes(nil); !changes.Resync || len(changes.Names) != 0 {
		t.Fatalf("too many source changes gave %d names, resync %v", len(changes.Names), changes.Resync)
	}
	w.add(app.DirectoryChanges{Names: []string{"src/a.rs"}})
	if got := w.add(app.DirectoryChanges{Resync: true}); got != workspaceWakeNone {
		t.Fatalf("wake %d while the window was already woken", got)
	}
	if changes := w.Changes(nil); !changes.Resync {
		t.Fatal("events the system lost did not reach the window")
	}
}

func TestWorkspaceWatchWakesOnceUntilRead(t *testing.T) {
	native := &scriptedWatch{}
	wakes := make(chan struct{}, 8)
	w := newWorkspaceWatch(func() { wakes <- struct{}{} })
	w.start(native)
	defer w.Close()
	for round := range 2 {
		native.put(false, "src/main.rs")
		w.nudge()
		select {
		case <-wakes:
		case <-time.After(8 * time.Second):
			t.Fatalf("round %d: the change did not wake the window", round)
		}
		if changes := w.Changes(nil); !slices.Equal(changes.Names, []string{"src/main.rs"}) {
			t.Fatalf("round %d: the window read %v", round, changes.Names)
		}
	}
	w.Close()
	if !native.closed.Load() {
		t.Fatal("closing left the native watch open")
	}
	if len(wakes) != 0 {
		t.Fatal("the window was woken without a change")
	}
}

func TestWorkspaceWatchDeliversGeneratedChangesAlone(t *testing.T) {
	hideDirectories(t, "target")
	native := &scriptedWatch{}
	wakes := make(chan struct{}, 8)
	w := newWorkspaceWatch(func() { wakes <- struct{}{} })
	w.start(native)
	defer w.Close()
	native.put(false, "target/a.o")
	w.nudge()
	select {
	case <-wakes:
	case <-time.After(8 * time.Second):
		t.Fatal("a change inside a hidden folder never reached the window")
	}
	if changes := w.Changes(nil); !slices.Equal(changes.Names, []string{"target/a.o"}) {
		t.Fatalf("the window read %v", changes.Names)
	}
}

// buildOutputKernel counts what the window asks Core for after a change.
type buildOutputKernel struct {
	*testKernel
	listings, invalidations atomic.Int64
}

func (k *buildOutputKernel) ListDirectories(ctx context.Context, root string, paths []string) ([]core.DirectoryListing, error) {
	k.listings.Add(1)
	return k.testKernel.ListDirectories(ctx, root, paths)
}

func (k *buildOutputKernel) InvalidateWorkspaceSearch(ctx context.Context, root string) error {
	k.invalidations.Add(1)
	return k.testKernel.InvalidateWorkspaceSearch(ctx, root)
}

func TestBuildOutputDoesNotRebuildTheWorkspace(t *testing.T) {
	hideDirectories(t, "target")
	k := &buildOutputKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	h.open(t.TempDir())
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed && !p.tree.reading })
	h.app.closeTree(p)
	native := &scriptedWatch{}
	slot := &documentWatch{}
	replaceSearchWatchForTest(p, slot)
	watch := newWorkspaceWatch(func() {})
	watch.native = native
	slot.finish(watch, nil)
	p.tree.recursiveWatch = true
	p.lspWatch.watchAttached = true
	h.app.drainProjectSearchWatch(p, slot)
	h.app.wait()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	p.search.fullResync, p.search.pending = false, nil
	listings, invalidations := k.listings.Load(), k.invalidations.Load()

	watch.add(app.DirectoryChanges{Names: numbered("target/debug/%d.o", 20000)})
	h.app.drainProjectSearchWatch(p, slot)
	if p.search.watch != slot {
		t.Fatal("build output started the watch again")
	}
	if p.search.fullResync || len(p.search.pending) != 0 || len(p.tree.eventPending) != 0 || len(p.lspWatch.pending) != 0 {
		t.Fatalf("build output reached the search index, the tree or the language servers: full %v, %d, %d, %d",
			p.search.fullResync, len(p.search.pending), len(p.tree.eventPending), len(p.lspWatch.pending))
	}
	h.app.wait()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if k.listings.Load() != listings || k.invalidations.Load() != invalidations {
		t.Fatalf("build output read %d folders again and dropped the index %d times",
			k.listings.Load()-listings, k.invalidations.Load()-invalidations)
	}

	watch.add(app.DirectoryChanges{Names: append(numbered("target/debug/%d.o", 20000), "src/main.rs")})
	h.app.drainProjectSearchWatch(p, slot)
	if !slices.Equal(p.search.pending, []string{"src/main.rs"}) {
		t.Fatalf("the search index was told of %v", p.search.pending)
	}
	h.app.wait()
}

func TestGeneratedBuildPathsKeepIncludedBuilds(t *testing.T) {
	hideDirectories(t, "target", "build")
	p := &project{}
	p.build.instances = []buildInstance{{Root: "app", presentModuleRoots: []string{"app/build/included"}}}
	p.build.syncWatchPaths = map[string]struct{}{"target/lock.json": {}}
	relevant, lost := p.generatedBuildPaths([]string{"app/build/included/pom.xml", "target/lock.json", "web/build/x.js"})
	if want := []string{"app/build/included/pom.xml", "target/lock.json"}; !slices.Equal(relevant, want) || lost {
		t.Fatalf("relevant %v, lost %v", relevant, lost)
	}
	if relevant, lost = p.generatedBuildPaths([]string{"target"}); !slices.Equal(relevant, []string{"target"}) || !lost {
		t.Fatalf("a whole folder gave %v, lost %v", relevant, lost)
	}
	if relevant, lost = (&project{}).generatedBuildPaths([]string{"target"}); relevant != nil || lost {
		t.Fatalf("a project without builds got %v, lost %v", relevant, lost)
	}
}

func TestGitignoreReloadsOnlyTheBuildsAroundIt(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.app.wait()
	p := h.app.project
	h.app.cancelBuildMarkerRefresh(p, false)
	// A loading model only notes that it has to be read again, and detection waits for the one
	// running, so the test needs no build plugin.
	p.build.loading = true
	p.build.watchAttached = true
	p.build.markerNames = map[string]struct{}{"go.mod": {}}
	for _, root := range []string{"", "desktop", "module/agent", "tools"} {
		p.build.instances = append(p.build.instances, buildInstance{ID: "build:" + root, Root: root, ModelSource: "backend", modelLoading: true})
	}
	p.build.instances[3].presentModuleRoots = []string{"module/shared"}
	reloaded := func(names ...string) []string {
		t.Helper()
		p.build.markerRefreshFolders = nil
		for i := range p.build.instances {
			p.build.instances[i].modelReloadPending = false
		}
		h.app.applyBuildMarkerWatch(p, false, true, nil, app.DirectoryChanges{Names: names})
		if p.build.markerRefreshReloadAll {
			t.Fatalf("%v asked for every build", names)
		}
		h.app.reloadAffectedBuildModels(p, nil, nil, nil, nil, false, p.build.markerRefreshFolders...)
		var ids []string
		for _, instance := range p.build.instances {
			if instance.modelReloadPending {
				ids = append(ids, instance.ID)
			}
		}
		return ids
	}
	for _, test := range []struct {
		name string
		want []string
	}{
		{".claude/worktrees/new/.gitignore", []string{"build:"}},
		{"desktop/internal/.gitignore", []string{"build:", "build:desktop"}},
		{"module/.gitignore", []string{"build:", "build:module/agent", "build:tools"}},
		{".gitignore", []string{"build:", "build:desktop", "build:module/agent", "build:tools"}},
	} {
		if got := reloaded(test.name); !slices.Equal(got, test.want) {
			t.Errorf("%s reads %v again, want %v", test.name, got, test.want)
		}
	}
	if got := reloaded(numbered("desktop/src/file_%d.go", 3000)...); got != nil {
		t.Errorf("thousands of sources read %v again", got)
	}
}

func TestBuildMarkerProbeBatchMergesLikeOneByOne(t *testing.T) {
	batch := []buildMarkerProbeItem{
		{rel: "a"},
		{rel: "b", shallowOnly: true, excludedMarkers: []string{"m", "n"}},
		{rel: "a", trackedRoot: true, expectedMarkers: []string{"a/m"}},
		{rel: "b", shallowOnly: true, excludedMarkers: []string{"n"}},
		{rel: "a", trackedRoot: true, expectedMarkers: []string{"a/n"}},
		{rel: "b", expectedWatch: []string{"b/lock"}},
		{rel: "c"},
		{rel: "a"},
	}
	first := []buildMarkerProbeItem{{rel: "c", shallowOnly: true}}
	want := slices.Clone(first)
	for _, item := range batch {
		want = appendUniqueBuildMarkerProbeItem(want, item)
	}
	got := appendUniqueBuildMarkerProbeItems(slices.Clone(first), batch)
	if !slices.EqualFunc(got, want, sameBuildMarkerProbeItem) {
		t.Fatalf("the batch gave %+v, want %+v", got, want)
	}
}
