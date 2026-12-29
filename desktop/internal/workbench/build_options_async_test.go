package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type blockingBuildPrefsStore struct {
	inner  *store.Store
	mu     sync.Mutex
	onLoad func(name string)
	onSave func(name string)
}

func (s *blockingBuildPrefsStore) Dir() string {
	return s.inner.Dir()
}

func (s *blockingBuildPrefsStore) Path(name string) string {
	return s.inner.Path(name)
}

func (s *blockingBuildPrefsStore) Load(name string, value any) (bool, error) {
	s.mu.Lock()
	hook := s.onLoad
	s.mu.Unlock()
	if hook != nil {
		hook(name)
	}
	return s.inner.Load(name, value)
}

func (s *blockingBuildPrefsStore) Save(name string, value any) error {
	s.mu.Lock()
	hook := s.onSave
	s.mu.Unlock()
	if hook != nil {
		hook(name)
	}
	return s.inner.Save(name, value)
}

func (s *blockingBuildPrefsStore) setHooks(onLoad, onSave func(name string)) {
	s.mu.Lock()
	s.onLoad = onLoad
	s.onSave = onSave
	s.mu.Unlock()
}

type asyncBuildOptionsKernel struct {
	*testKernel
	mu     sync.Mutex
	onEdit func(ctx context.Context, buildSystemID string, req core.BuildOptionEditRequest)
}

func (k *asyncBuildOptionsKernel) EditStoredBuildOption(ctx context.Context, manifest json.RawMessage, buildSystemID string, req core.BuildOptionEditRequest) (core.BuildOptionEdit, error) {
	k.mu.Lock()
	hook := k.onEdit
	k.mu.Unlock()
	if hook != nil {
		hook(ctx, buildSystemID, req)
	}
	return k.testKernel.EditStoredBuildOption(ctx, manifest, buildSystemID, req)
}

func setupAsyncPluginWorkspace(t testing.TB, storeDir, pluginID, manifest string, files map[string]string) (*store.Store, string, string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(storeDir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, pluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(installed, "icons"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "icons", "offline.svg"), []byte(treeOptionsToggleIcon), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return preferences, pluginRoot, root
}

func openAsyncTreeHarness(t *testing.T, storeDir string, kernel Kernel, root string, pluginRoot string) (*harness, *project, *blockingBuildPrefsStore) {
	t.Helper()
	preferences := store.At(storeDir)
	bs := &blockingBuildPrefsStore{inner: preferences}
	if kernel == nil {
		kernel = &testKernel{Client: core.NewClient()}
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en-US"},
	})
	h.app.buildPrefs = bs
	h.open(root)
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	h.app.reduceChrome(core.ToggleChrome(itemBuild))
	h.awaitBuildDetection(p)
	h.settleUntil("tree layout and watch markers ready", func() bool {
		return !p.runConfigs.loading &&
			len(p.build.instances) > 0 &&
			p.build.instances[0].trees.whole != nil &&
			!p.build.instances[0].trees.wholeOut &&
			p.build.watchReady &&
			!p.build.markerRefreshing &&
			!p.build.markerRefreshPending
	})
	h.settle()
	return h, p, bs
}

// assertAsyncBuildIODoesNotBlockWindow runs trigger in a single shot (no concurrent driver calls)
// while build-local-options.json I/O blocks on gate. It verifies neither trigger nor Pump blocks on
// the I/O, drives nextUI while the I/O remains blocked, and finally releases the gate.
func assertAsyncBuildIODoesNotBlockWindow(
	t *testing.T,
	h *harness,
	bs *blockingBuildPrefsStore,
	blockOn string,
	trigger func() error,
	verifyUIWhileBlocked func(),
) {
	t.Helper()
	entered := make(chan struct{})
	gate := make(chan struct{})
	var enterOnce sync.Once
	release := sync.OnceFunc(func() { close(gate) })
	defer release()

	block := func(name string) {
		if name != buildprefs.LocalFile {
			return
		}
		enterOnce.Do(func() { close(entered) })
		<-gate
	}
	switch blockOn {
	case "load":
		bs.setHooks(block, nil)
	case "save":
		bs.setHooks(nil, block)
	default:
		t.Fatalf("unsupported blockOn %q", blockOn)
	}
	defer bs.setHooks(nil, nil)

	triggerErr := make(chan error, 1)
	go func() {
		triggerErr <- trigger()
	}()

	triggerDeadline := time.NewTimer(2 * time.Second)
	defer triggerDeadline.Stop()
	select {
	case err := <-triggerErr:
		if err != nil {
			t.Fatalf("trigger failed: %v", err)
		}
	case <-triggerDeadline.C:
		release()
		<-triggerErr
		t.Fatalf("window thread blocked before returning from trigger while %s was gated", blockOn)
	}

	ioDeadline := time.NewTimer(5 * time.Second)
	defer ioDeadline.Stop()
	enteredClosed := false
	for !enteredClosed {
		select {
		case <-entered:
			enteredClosed = true
		case <-h.driver.Wakes():
			pumpErr := make(chan error, 1)
			go func() {
				pumpErr <- h.driver.Pump()
			}()
			pumpDeadline := time.NewTimer(2 * time.Second)
			select {
			case err := <-pumpErr:
				pumpDeadline.Stop()
				if err != nil {
					t.Fatalf("Pump failed while awaiting %s: %v", blockOn, err)
				}
			case <-pumpDeadline.C:
				release()
				<-pumpErr
				t.Fatalf("window thread Pump blocked while %s was gated", blockOn)
			}
		case <-ioDeadline.C:
			t.Fatalf("timed out waiting for build options %s to start", blockOn)
		}
	}

	// Verify real window input still responds immediately while the background I/O is blocked.
	verifyUIWhileBlocked()

	bs.setHooks(nil, nil)
	release()
}

func TestBuildDetectionAndMarkerRefreshDoNotBlockWindowThread(t *testing.T) {
	t.Run("loadBuildSystems", func(t *testing.T) {
		storeDir := t.TempDir()
		_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
			"fixture.toml": treeOptionsFixtureTOML,
		})
		h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

		if h.app.chrome.isOpen(catalogIndex[itemFind]) {
			t.Fatal("expected Find in Files tool window closed initially")
		}
		findBtn := center(h.button(itemFind))

		assertAsyncBuildIODoesNotBlockWindow(t, h, bs, "load", func() error {
			h.app.loadBuildSystems(p)
			return nil
		}, func() {
			if !p.build.loading {
				t.Fatal("expected p.build.loading=true while buildprefs.Read is blocked")
			}
			h.sendClick(findBtn)
			if !h.app.chrome.isOpen(catalogIndex[itemFind]) {
				t.Fatal("window did not handle Find in Files click while build detection Load was blocked")
			}
		})

		h.awaitBuildDetection(p)
		h.settle()
		if len(p.build.instances) != 1 {
			t.Fatalf("detected instances = %d, want 1", len(p.build.instances))
		}
	})

	t.Run("refreshBuildMarkers", func(t *testing.T) {
		storeDir := t.TempDir()
		_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
			"fixture.toml": treeOptionsFixtureTOML,
		})
		h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

		findBtn := center(h.button(itemFind))
		assertAsyncBuildIODoesNotBlockWindow(t, h, bs, "load", func() error {
			h.app.refreshBuildMarkers(p)
			return nil
		}, func() {
			if !p.build.markerRefreshing {
				t.Fatal("expected p.build.markerRefreshing=true while marker refresh Load is blocked")
			}
			h.sendClick(findBtn)
			if !h.app.chrome.isOpen(catalogIndex[itemFind]) {
				t.Fatal("window did not handle Find in Files click while marker refresh Load was blocked")
			}
		})

		awaitStateWithin(t, h, 8*time.Second, "marker refresh completes", func() bool {
			return !p.build.markerRefreshing
		})
		h.settle()
	})
}

func TestBuildOptionWritesDoNotBlockWindowThread(t *testing.T) {
	for _, tc := range []struct {
		name    string
		blockOn string
	}{
		{name: "saveBuildOptionChanges/load", blockOn: "load"},
		{name: "saveBuildOptionChanges/save", blockOn: "save"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storeDir := t.TempDir()
			_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
				"fixture.toml": treeOptionsFixtureTOML,
			})
			h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

			h.clickNamed(h.instanceOptions(p))
			h.awaitIgnoredPathsLoaded(p)
			h.typeIgnoredPaths(p, ".*\ndist/")
			saveBtn := center(h.pageHit(h.shared("ui.save")).Bounds)
			helpBtn := center(h.pageHit(h.shared("native.moreInformation")).Bounds)

			assertAsyncBuildIODoesNotBlockWindow(t, h, bs, tc.blockOn, func() error {
				if err := h.driver.Click(saveBtn.X, saveBtn.Y); err != nil {
					return err
				}
				return h.driver.Pump()
			}, func() {
				if err := h.driver.Move(helpBtn.X, helpBtn.Y); err != nil {
					t.Fatal(err)
				}
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
				tips := h.tooltips()
				var joined strings.Builder
				for i, tip := range tips {
					if i > 0 {
						joined.WriteByte(' ')
					}
					joined.WriteString(tip.Value)
				}
				if len(tips) == 0 || !strings.Contains(joined.String(), "One rule per line") {
					t.Fatalf("tooltips while %s blocked = %+v, want ignoredPathsHelp", tc.blockOn, tips)
				}
			})

			awaitStateWithin(t, h, 8*time.Second, "dialog save completes", func() bool {
				return !p.build.options.open && !p.build.optionSaving && !p.build.loading
			})
			h.settle()
			docs, err := buildprefs.Read(context.Background(), h.app.buildPrefsStore(), p.root)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(docs.Local), "dist/") {
				t.Fatalf("local doc %s missing saved ignored path dist/", docs.Local)
			}
		})
	}

	for _, tc := range []struct {
		name    string
		blockOn string
	}{
		{name: "toggleBuildTreeOptionChoice/load", blockOn: "load"},
		{name: "toggleBuildTreeOptionChoice/save", blockOn: "save"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storeDir := t.TempDir()
			_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
				"fixture.toml": treeOptionsFixtureTOML,
			})
			h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

			h.click(center(h.labelBounds("Profiles")))
			h.settle()
			label := i18n.SharedFormat(h.app.language(), "desktop.build.toggleOptionChoice", map[string]string{
				"option": "Profiles",
				"choice": "local",
			})
			choiceBtn := center(h.pageHit(label).Bounds)
			filterBtn := center(h.pageHit(h.shared("desktop.build.filter")).Bounds)

			assertAsyncBuildIODoesNotBlockWindow(t, h, bs, tc.blockOn, func() error {
				if err := h.driver.Click(choiceBtn.X, choiceBtn.Y); err != nil {
					return err
				}
				return h.driver.Pump()
			}, func() {
				h.sendClick(filterBtn)
				if err := h.driver.Type("shop"); err != nil {
					t.Fatal(err)
				}
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
				if p.panels.buildFilter != "shop" {
					t.Fatalf("build filter = %q while %s blocked, want %q", p.panels.buildFilter, tc.blockOn, "shop")
				}
			})

			awaitStateWithin(t, h, 8*time.Second, "tree option toggle completes", func() bool {
				return !p.build.optionSaving && p.build.loaded && !p.build.loading && !p.build.reloadPending
			})
			h.settle()
			docs, err := buildprefs.Read(context.Background(), h.app.buildPrefsStore(), p.root)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(docs.Local), `"local"`) {
				t.Fatalf("local doc %s missing toggled profile local", docs.Local)
			}
		})
	}

	t.Run("applyBuildLinkedRootEdits/save", func(t *testing.T) {
		storeDir := t.TempDir()
		_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.linked-roots", linkedRootsManifest, map[string]string{
			"fixture.build":            "",
			"nested/sub/fixture.build": "",
		})
		h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

		expandProjectTreeFolders(t, h, p, "nested", "nested/sub")
		addLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProject", map[string]string{"name": "Fixture Build"})
		rightClickProjectTreePath(t, h, p, "nested/sub/fixture.build")
		if !h.hasPopupItem(addLabel) {
			t.Fatalf("nested marker menu missing %q", addLabel)
		}
		addPt := center(h.popupHit(addLabel))
		filterBtn := center(h.pageHit(h.shared("desktop.build.filter")).Bounds)

		assertAsyncBuildIODoesNotBlockWindow(t, h, bs, "save", func() error {
			if err := h.driver.Click(addPt.X, addPt.Y); err != nil {
				return err
			}
			return h.driver.Pump()
		}, func() {
			h.sendClick(filterBtn)
			if err := h.driver.Type("Fixture"); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if p.panels.buildFilter != "Fixture" {
				t.Fatalf("build filter = %q while linked root save blocked, want %q", p.panels.buildFilter, "Fixture")
			}
		})

		awaitStateWithin(t, h, 8*time.Second, "linked root save completes", func() bool {
			return !p.build.optionSaving && !p.build.loading && len(p.build.instances) == 2
		})
		h.settle()
	})

	t.Run("relocateBuildLinkedRootsBatch/save", func(t *testing.T) {
		storeDir := t.TempDir()
		_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.linked-roots", linkedRootsManifest, map[string]string{
			"fixture.build":            "",
			"nested/sub/fixture.build": "",
		})
		h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

		h.app.editBuildLinkedRoot(p, "fixture-linked", "Fixture Build", "nested/sub", core.BuildLinkedRootsActionLink)
		awaitStateWithin(t, h, 8*time.Second, "initial link completes", func() bool {
			return !p.build.optionSaving && !p.build.loading && len(p.build.instances) == 2
		})
		h.settle()

		if err := os.Rename(filepath.Join(root, "nested", "sub"), filepath.Join(root, "nested", "moved")); err != nil {
			t.Fatal(err)
		}
		filterBtn := center(h.pageHit(h.shared("desktop.build.filter")).Bounds)

		assertAsyncBuildIODoesNotBlockWindow(t, h, bs, "save", func() error {
			h.app.relocateBuildLinkedRootsBatch(p, []buildRootMove{{from: "nested/sub", to: "nested/moved"}})
			return nil
		}, func() {
			h.sendClick(filterBtn)
			if err := h.driver.Type("moved"); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if p.panels.buildFilter != "moved" {
				t.Fatalf("build filter = %q while relocate save blocked, want %q", p.panels.buildFilter, "moved")
			}
		})

		awaitStateWithin(t, h, 8*time.Second, "relocate save completes", func() bool {
			return !p.build.optionSaving && !p.build.loading &&
				slices.Contains(p.build.localLinkedRoots["fixture-linked"], "nested/moved")
		})
		h.settle()
	})
}

// Registering a watch can start a catch-up refresh after detection has finished.
// Let its UI callback run before installing a hook for the next explicit refresh.
func (h *harness) awaitBuildWatchIdle(p *project) {
	h.t.Helper()
	h.settleUntil("build watch ready and marker refresh complete", func() bool {
		b := &p.build
		return b.loaded && !b.loading && !b.reloadPending && b.watchReady &&
			!b.markerRefreshing && !b.markerRefreshPending &&
			!b.markerProbeRunning && len(b.markerProbePending) == 0
	})
}

func TestStaleBuildDetectionAndMarkerRefreshDroppedAfterProjectSwitch(t *testing.T) {
	storeDir := t.TempDir()
	_, pluginRoot, rootA := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
		"fixture.toml": treeOptionsFixtureTOML,
	})
	rootB := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootB, "fixture.toml"), []byte(strings.ReplaceAll(treeOptionsFixtureTOML, `name = "shop"`, `name = "warehouse"`)), 0o600); err != nil {
		t.Fatal(err)
	}

	h, pA, bs := openAsyncTreeHarness(t, storeDir, nil, rootA, pluginRoot)

	entered := make(chan struct{})
	gate := make(chan struct{})
	var once sync.Once
	release := sync.OnceFunc(func() { close(gate) })
	defer release()

	bs.setHooks(func(name string) {
		if name == buildprefs.LocalFile {
			once.Do(func() { close(entered) })
			<-gate
		}
	}, nil)

	h.app.loadBuildSystems(pA)
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	select {
	case <-entered:
	case <-deadline.C:
		t.Fatal("timed out waiting for project A loadBuildSystems to enter Load")
	}

	// Unblock future reads before opening project B while project A's blocked read is still in flight.
	// Use openProject + await (not h.open/settle) so we do not block on project A's still-gated task.
	bs.setHooks(nil, nil)
	h.app.openProjectHere(rootB)
	h.await("project B build detection", func() bool {
		p := h.app.project
		return p != nil && p.root == rootB && p.build.loaded && !p.build.loading &&
			len(p.build.instances) == 1 && p.build.instances[0].modelLoaded
	})
	pB := h.app.project
	genB := pB.build.generation

	// Release project A's late read and settle: project B's state must stay intact.
	release()
	h.settle()
	if h.app.project != pB || pB.build.generation != genB || len(pB.build.instances) != 1 ||
		len(pB.build.instances[0].Model.Projects) == 0 || pB.build.instances[0].Model.Projects[0].Name != "warehouse" {
		t.Fatalf("late detection from project A corrupted project B: project=%v gen=%d instances=%+v",
			h.app.project == pB, pB.build.generation, pB.build.instances)
	}

	// Also verify an older marker refresh overtaken by a newer full reload is dropped cleanly.
	h.awaitBuildWatchIdle(pB)
	markerEntered := make(chan struct{})
	markerGate := make(chan struct{})
	var markerOnce sync.Once
	releaseMarker := sync.OnceFunc(func() { close(markerGate) })
	defer releaseMarker()

	bs.setHooks(func(name string) {
		if name == buildprefs.LocalFile {
			markerOnce.Do(func() { close(markerEntered) })
			<-markerGate
		}
	}, nil)
	h.app.refreshBuildMarkers(pB)
	markerDeadline := time.NewTimer(5 * time.Second)
	defer markerDeadline.Stop()
	select {
	case <-markerEntered:
	case <-markerDeadline.C:
		t.Fatal("timed out waiting for marker refresh to enter Load")
	}

	bs.setHooks(nil, nil)
	h.app.requestBuildReload(pB)
	h.awaitBuildDetection(pB)
	genAfterReload := pB.build.generation
	if genAfterReload <= genB {
		t.Fatalf("full reload did not advance generation while the refresh was blocked: %d to %d", genB, genAfterReload)
	}

	releaseMarker()
	h.settle()
	if pB.build.markerRefreshing || pB.build.generation != genAfterReload || len(pB.build.instances) != 1 {
		t.Fatalf("stale marker refresh modified project B: refreshing=%v gen=%d want=%d",
			pB.build.markerRefreshing, pB.build.generation, genAfterReload)
	}
}

func TestConcurrentInterleavedBuildOptionWritesAcrossTwoProjectsSurviveReopen(t *testing.T) {
	storeDir := t.TempDir()
	_, pluginRootA, rootA := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
		"fixture.toml": treeOptionsFixtureTOML,
	})
	rootB := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootB, "fixture.toml"), []byte(strings.ReplaceAll(treeOptionsFixtureTOML, `name = "shop"`, `name = "billing"`)), 0o600); err != nil {
		t.Fatal(err)
	}

	var eventsMu sync.Mutex
	var events []string
	recordEvent := func(ev string) {
		eventsMu.Lock()
		events = append(events, ev)
		eventsMu.Unlock()
	}

	editEnteredA := make(chan struct{})
	editGateA := make(chan struct{})
	var editOnceA sync.Once
	releaseEditA := sync.OnceFunc(func() { close(editGateA) })
	defer releaseEditA()

	kernelA := &asyncBuildOptionsKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernelB := &asyncBuildOptionsKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}

	hA, pA, bsA := openAsyncTreeHarness(t, storeDir, kernelA, rootA, pluginRootA)
	hB, pB, bsB := openAsyncTreeHarness(t, storeDir, kernelB, rootB, pluginRootA)

	kernelA.mu.Lock()
	kernelA.onEdit = func(ctx context.Context, _ string, _ core.BuildOptionEditRequest) {
		recordEvent("A:edit")
		editOnceA.Do(func() { close(editEnteredA) })
		select {
		case <-editGateA:
		case <-ctx.Done():
		}
	}
	kernelA.mu.Unlock()

	kernelB.mu.Lock()
	kernelB.onEdit = func(context.Context, string, core.BuildOptionEditRequest) {
		recordEvent("B:edit")
	}
	kernelB.mu.Unlock()

	bsA.setHooks(
		func(name string) {
			if name == buildprefs.LocalFile {
				recordEvent("A:load")
			}
		},
		func(name string) {
			if name == buildprefs.LocalFile {
				recordEvent("A:save")
			}
		},
	)
	bsB.setHooks(
		func(name string) {
			if name == buildprefs.LocalFile {
				recordEvent("B:load")
			}
		},
		func(name string) {
			if name == buildprefs.LocalFile {
				recordEvent("B:save")
			}
		},
	)

	// Start A saving "local" and pause inside Core EditStoredBuildOption while holding the shared local lock.
	hA.app.toggleBuildTreeOptionChoice(pA, 0, "profiles", "local")
	editDeadline := time.NewTimer(5 * time.Second)
	defer editDeadline.Stop()
	for {
		select {
		case <-editEnteredA:
			goto AEditEntered
		case <-hA.driver.Wakes():
			if err := hA.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-editDeadline.C:
			t.Fatal("timed out waiting for project A to enter EditStoredBuildOption")
		}
	}

AEditEntered:
	// Start B saving "prod" while A is paused mid-transaction; B's window thread must not block.
	triggerBDone := make(chan struct{})
	go func() {
		defer close(triggerBDone)
		hB.app.toggleBuildTreeOptionChoice(pB, 0, "profiles", "prod")
	}()
	bTriggerDeadline := time.NewTimer(2 * time.Second)
	defer bTriggerDeadline.Stop()
	select {
	case <-triggerBDone:
	case <-bTriggerDeadline.C:
		releaseEditA()
		<-triggerBDone
		t.Fatal("project B window thread blocked while project A held build-local-options transaction")
	}
	hB.sendClick(center(hB.button(itemFind)))
	if !hB.app.chrome.isOpen(catalogIndex[itemFind]) {
		t.Fatal("project B window did not handle UI click while waiting for project A's save lock")
	}

	// Release A and let both A and B complete.
	releaseEditA()
	awaitStateWithin(t, hA, 8*time.Second, "project A option save finishes", func() bool {
		return !pA.build.optionSaving && !pA.build.loading
	})
	awaitStateWithin(t, hB, 8*time.Second, "project B option save finishes", func() bool {
		return !pB.build.optionSaving && !pB.build.loading
	})
	hA.settle()
	hB.settle()

	eventsMu.Lock()
	recorded := slices.Clone(events)
	eventsMu.Unlock()
	saveA := slices.Index(recorded, "A:save")
	loadB := slices.Index(recorded, "B:load")
	editB := slices.Index(recorded, "B:edit")
	saveB := slices.Index(recorded, "B:save")
	if saveA < 0 || loadB < 0 || editB < 0 || saveB < 0 || !(saveA < loadB && saveA < editB && saveA < saveB) {
		t.Fatalf("interleaved events = %v, want A:save strictly before B:load/B:edit/B:save", recorded)
	}

	// Reopen both projects in fresh harnesses sharing the same storeDir and verify both survived.
	reopenedA, rpA, _ := openAsyncTreeHarness(t, storeDir, nil, rootA, pluginRootA)
	reopenedB, rpB, _ := openAsyncTreeHarness(t, storeDir, nil, rootB, pluginRootA)

	tokensA, okA := storedProfileTokens(t, reopenedA, rpA)
	tokensB, okB := storedProfileTokens(t, reopenedB, rpB)
	if !okA || !slices.Contains(tokensA, "local") {
		t.Fatalf("reopened project A profile tokens = %v (ok=%v), want local preserved", tokensA, okA)
	}
	if !okB || !slices.Contains(tokensB, "prod") {
		t.Fatalf("reopened project B profile tokens = %v (ok=%v), want prod preserved", tokensB, okB)
	}
}

func TestCorruptBuildOptionDocumentsAbortDetectionAndFailSaveWithoutOverwriting(t *testing.T) {
	t.Run("corrupt local document", func(t *testing.T) {
		storeDir := t.TempDir()
		_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
			"fixture.toml": treeOptionsFixtureTOML,
		})
		const corruptLocal = `{not-valid-json`
		localPath := filepath.Join(storeDir, buildprefs.LocalFile)
		if err := os.WriteFile(localPath, []byte(corruptLocal), 0o600); err != nil {
			t.Fatal(err)
		}

		preferences := store.At(storeDir)
		h := newHarnessWithOptions(t, Options{
			Kernel:       &testKernel{Client: core.NewClient()},
			PluginKernel: &testKernel{Client: core.NewClient()},
			PluginRoot:   pluginRoot,
			Store:        preferences,
			Languages:    []string{"en-US"},
		})
		h.open(root)
		p := h.app.project
		h.app.reduceChrome(core.ToggleChrome(itemBuild))
		h.settleUntil("corrupt build detection settles", func() bool {
			return p.build.loaded && !p.build.loading
		})
		h.settle()

		if p.build.failed == "" || len(p.build.instances) != 0 {
			t.Fatalf("expected corrupt local document to fail detection without instances, got failed=%q instances=%d", p.build.failed, len(p.build.instances))
		}

		// A direct write attempt (e.g. linked-root edit) must fail without overwriting the corrupt bytes.
		var saveErr error
		done := make(chan struct{})
		h.app.applyBuildLinkedRootEdits(p, []buildLinkEdit{{
			systemID:    "fixture-profiles",
			displayName: "Fixture Build",
			root:        "nested",
			action:      core.BuildLinkedRootsActionLink,
		}}, func(err error) {
			saveErr = err
			close(done)
		})
		awaitStateWithin(t, h, 8*time.Second, "corrupt local save callback", func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		if saveErr == nil {
			t.Fatal("expected error saving against corrupt build-local-options.json")
		}
		gotBytes, err := os.ReadFile(localPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotBytes) != corruptLocal {
			t.Fatalf("corrupt local file was overwritten: got %q, want %q", string(gotBytes), corruptLocal)
		}
	})

	t.Run("corrupt team document", func(t *testing.T) {
		storeDir := t.TempDir()
		const corruptTeam = `{not-valid-team-json`
		_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
			"fixture.toml":      treeOptionsFixtureTOML,
			buildprefs.TeamFile: corruptTeam,
		})

		preferences := store.At(storeDir)
		h := newHarnessWithOptions(t, Options{
			Kernel:       &testKernel{Client: core.NewClient()},
			PluginKernel: &testKernel{Client: core.NewClient()},
			PluginRoot:   pluginRoot,
			Store:        preferences,
			Languages:    []string{"en-US"},
		})
		h.open(root)
		p := h.app.project
		h.app.reduceChrome(core.ToggleChrome(itemBuild))
		h.settleUntil("corrupt build detection settles", func() bool {
			return p.build.loaded && !p.build.loading
		})
		h.settle()

		if p.build.failed == "" || len(p.build.instances) != 0 {
			t.Fatalf("expected corrupt team document to fail detection without instances, got failed=%q instances=%d", p.build.failed, len(p.build.instances))
		}

		// Opening Build Options dialog must surface an error, and a save attempt against
		// the corrupt team document must fail without overwriting TeamFile or writing LocalFile.
		h.app.openBuildOptions(p, nil)
		h.settleUntil("dialog read finished with error", func() bool {
			return p.build.options.open && !p.build.options.loading
		})
		if p.build.options.failure == "" {
			t.Fatal("expected dialog failure message for corrupt team document")
		}

		var saveErr error
		done := make(chan struct{})
		target := &buildInstance{
			BuildInstance: core.BuildInstance{BuildSystemID: "fixture-profiles", Root: "."},
			PluginID:      "dev.lithe.test.tree-options",
			Manifest:      json.RawMessage(treeOptionsStaticManifest),
		}
		h.app.saveBuildOptionChanges(p, target, []buildOptionChange{{
			optionID:           "profiles",
			selectedChoices:    []string{"local"},
			hasSelectedChoices: true,
		}}, nil, func(_ json.RawMessage, err error) {
			saveErr = err
			close(done)
		})
		awaitStateWithin(t, h, 8*time.Second, "corrupt team save callback", func() bool {
			select {
			case <-done:
				return true
			default:
				return false
			}
		})
		if saveErr == nil {
			t.Fatal("expected error saving against corrupt team document")
		}
		teamPath := filepath.Join(root, filepath.FromSlash(buildprefs.TeamFile))
		gotTeam, err := os.ReadFile(teamPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotTeam) != corruptTeam {
			t.Fatalf("corrupt team file changed: got %q, want %q", string(gotTeam), corruptTeam)
		}
		if _, err := os.Stat(filepath.Join(storeDir, buildprefs.LocalFile)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected no local file written on corrupt team failure, stat err = %v", err)
		}
	})
}

func TestWithinProjectBuildLocalWritesPreserveOrder(t *testing.T) {
	storeDir := t.TempDir()
	_, pluginRoot, root := setupAsyncPluginWorkspace(t, storeDir, "dev.lithe.test.linked-roots", linkedRootsManifest, map[string]string{
		"fixture.build":      "",
		"sub1/fixture.build": "",
		"sub2/fixture.build": "",
	})
	h, p, bs := openAsyncTreeHarness(t, storeDir, nil, root, pluginRoot)

	saveEntered := make(chan struct{})
	saveGate := make(chan struct{})
	var saveOnce sync.Once
	releaseSave := sync.OnceFunc(func() { close(saveGate) })
	defer releaseSave()

	bs.setHooks(nil, func(name string) {
		if name == buildprefs.LocalFile {
			saveOnce.Do(func() {
				close(saveEntered)
				<-saveGate
			})
		}
	})

	h.app.editBuildLinkedRoot(p, "fixture-linked", "Fixture Build", "sub1", core.BuildLinkedRootsActionLink)
	saveDeadline := time.NewTimer(5 * time.Second)
	defer saveDeadline.Stop()
	for {
		select {
		case <-saveEntered:
			goto SecondWrite
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-saveDeadline.C:
			t.Fatal("timed out waiting for first linked root write to enter Save")
		}
	}

SecondWrite:
	h.app.editBuildLinkedRoot(p, "fixture-linked", "Fixture Build", "sub2", core.BuildLinkedRootsActionLink)
	bs.setHooks(nil, nil)
	releaseSave()

	awaitStateWithin(t, h, 8*time.Second, "both queued linked-root writes complete", func() bool {
		return !p.build.optionSaving && !p.build.loading &&
			len(p.build.pendingLocalWrites) == 0 &&
			slices.Contains(p.build.localLinkedRoots["fixture-linked"], "sub1") &&
			slices.Contains(p.build.localLinkedRoots["fixture-linked"], "sub2")
	})
}

// BenchmarkOpenProjectWithSyntheticBuildBackend measures opening a project that has a synthetic
// build plugin enabled and both team and local build option files on disk.
func BenchmarkOpenProjectWithSyntheticBuildBackend(b *testing.B) {
	storeDir := b.TempDir()
	teamJSON := `{"version":1,"systems":{"fixture-profiles":{"options":{"profiles":["dev","local"]}}},"ignoredPaths":[".*","/tmp-ignore"]}`
	_, pluginRoot, root := setupAsyncPluginWorkspace(b, storeDir, "dev.lithe.test.tree-options", treeOptionsStaticManifest, map[string]string{
		"fixture.toml":      treeOptionsFixtureTOML,
		buildprefs.TeamFile: teamJSON,
		"src/main.go":       "package main\nfunc main() {}\n",
	})
	preferences := store.At(storeDir)
	local := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"profiles":["dev","prod"]}}}}}`)
	if err := preferences.Save(buildprefs.LocalFile, map[string]json.RawMessage{root: local}); err != nil {
		b.Fatal(err)
	}

	h := newHarnessWithOptions(b, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en-US"},
	})

	b.ReportAllocs()
	for b.Loop() {
		h.app.openProject(root)
		h.await("root listing", func() bool { return h.app.project != nil && perfTreeReady(h.app.project) })
		perfPaint(b, h)
		b.StopTimer()
		if p := h.app.project; p != nil {
			h.await("build detection settled", func() bool { return p.build.loaded && !p.build.loading })
		}
		h.app.closeProject()
		h.await("project closed", func() bool { return h.app.project == nil })
		h.settle()
		b.StartTimer()
	}
}
