package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/vivaui/viva/app"
)

const (
	buildSyncTestPluginID       = "dev.lithe.test.build-sync"
	buildSyncStaticTestPluginID = "dev.lithe.test.build-sync-static"
)

func installBuildSyncToolPlugin(t *testing.T, pluginRoot string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, buildSyncTestPluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-sync",
		"displayName": "Build Sync Tool Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"backend": 0, "buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["backend.launch", "process.build", "workspace.metadata"],
		"activationEvents": ["onBuildSystem:sync-cargo"],
		"languages": [],
		"buildSystems": [{
			"id": "sync-cargo",
			"displayName": "Sync Cargo",
			"detection": {"markers": ["Cargo.toml"]},
			"invocation": {"executables": [{"kind": "command", "command": "cargo"}]},
			"model": {
				"source": "command",
				"arguments": ["model", "${outputFile}"],
				"output": "outputFile",
				"decoder": "litheBuildModel",
				"executesProjectCode": true,
				"mayUseNetwork": false
			},
			"sync": {"watch": ["Cargo.toml", "Cargo.lock"]}
		}],
		"backend": {
			"launch": {"kind": "packaged", "path": "bin/backend"}
		}
	}`
	if _, err := core.NewClient().ValidatePluginManifest(t.Context(), json.RawMessage(manifest), map[string][]int{"backend": {0}, "buildSystems": {0}}); err != nil {
		t.Fatalf("invalid build sync tool test manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
}

func installBuildSyncStaticSeparateFilePlugin(t *testing.T, pluginRoot string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, buildSyncStaticTestPluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-sync-static",
		"displayName": "Build Sync Static Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"backend": 0, "buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["backend.launch", "process.build", "workspace.metadata"],
		"activationEvents": ["onBuildSystem:sync-static"],
		"languages": [],
		"buildSystems": [{
			"id": "sync-static",
			"displayName": "Sync Static",
			"detection": {"markers": ["marker.toml"]},
			"invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
			"model": {
				"source": "static",
				"file": "model.toml",
				"decoder": "toml",
				"map": {
					"projects": [{
						"each": "/package",
						"name": "/name"
					}]
				}
			}
		}],
		"backend": {
			"launch": {"kind": "packaged", "path": "bin/backend"}
		}
	}`
	if _, err := core.NewClient().ValidatePluginManifest(t.Context(), json.RawMessage(manifest), map[string][]int{"backend": {0}, "buildSystems": {0}}); err != nil {
		t.Fatalf("invalid build sync static test manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
}

func deliverWatchNames(h *harness, p *project, names ...string) {
	savedWatch := p.search.watch
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: names}, nil)
	slot.state()
	p.search.watch = slot
	h.app.drainProjectSearchWatch(p, slot)
	p.search.watch = savedWatch
}

func settleLoadedModelWithRealSync(t *testing.T, h *harness, p *project, kernel Kernel, projects []core.BuildProject) core.BuildSyncFingerprint {
	t.Helper()
	var syncRes core.BuildSyncFingerprint
	var syncErr error
	var computed bool
	inst := p.build.instances[0]
	syncRes, computed, syncErr = computeBuildSyncFingerprint(t.Context(), kernel, p.root, inst, buildProjectPaths(projects))
	if syncErr != nil || !computed {
		t.Fatalf("computeBuildSyncFingerprint failed: computed=%v err=%v", computed, syncErr)
	}
	h.app.post(func(a *App) {
		p.build.instances[0].modelLoading = true
		id := buildInstanceIdentityOf(p.build.instances[0])
		a.finishBuildModelWithSync(p, id, core.BuildModel{Projects: projects}, nil, syncRes, true, nil)
	})
	h.settle()
	return syncRes
}

func TestBuildSyncFingerprintExternalWatchCreateEditAndNoOpTouch(t *testing.T) {
	pluginRoot := t.TempDir()
	installBuildSyncToolPlugin(t, pluginRoot)

	planned := make(chan core.BuildPlanRequest, 16)
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "sync-cargo" {
			planned <- request
			return core.BuildPlan{}, errors.New("synthetic sync model stop")
		}
		return kernel.testKernel.PlanBuildModel(ctx, nil, buildSystemID, request)
	}

	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        newBuildReloadStore(t),
	})
	h.app.trustEveryWorkspace = true
	if err := h.app.plugins.Manager.SetEnabled(buildSyncTestPluginID, true); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"Cargo.toml": "[package]\nname = \"demo\"\n",
	})
	h.open(root)
	p := h.app.project

	drainPlanned := func() int {
		n := 0
		for {
			select {
			case <-planned:
				n++
			default:
				return n
			}
		}
	}
	awaitPlanned := func(desc string) {
		t.Helper()
		awaitStateWithin(t, h, 8*time.Second, desc, func() bool {
			select {
			case <-planned:
				return true
			default:
				return false
			}
		})
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection and watch ready", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
			p.build.watchReady && len(p.build.instances) == 1
	})
	awaitPlanned("initial tool model load")
	awaitStateWithin(t, h, 8*time.Second, "initial model load settled", func() bool {
		return !p.build.instances[0].modelLoading && !p.build.markerRefreshing
	})

	projects := []core.BuildProject{
		{ID: "root", Name: "demo", Path: "."},
		{ID: "sub", Name: "sub", Path: "sub"},
	}
	baseSync := settleLoadedModelWithRealSync(t, h, p, kernel, projects)
	if p.build.instances[0].syncFingerprint == "" {
		t.Fatal("expected syncFingerprint to be populated on loaded model")
	}
	for _, want := range []string{"Cargo.lock", "Cargo.toml", "sub/Cargo.lock", "sub/Cargo.toml"} {
		if !slices.Contains(p.build.instances[0].syncWatch, want) {
			t.Fatalf("syncWatch = %v, missing %q", p.build.instances[0].syncWatch, want)
		}
		if _, ok := p.build.syncWatchPaths[want]; !ok {
			t.Fatalf("p.build.syncWatchPaths missing %q", want)
		}
	}

	// No-op watcher event for Cargo.lock (unchanged bytes): must not reload.
	drainPlanned()
	sessionsBefore := p.build.sessions
	deliverWatchNames(h, p, "Cargo.lock")
	awaitStateWithin(t, h, 5*time.Second, "no-op Cargo.lock refresh settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	h.settle()
	if extra := drainPlanned(); extra != 0 {
		t.Fatalf("no-op Cargo.lock event triggered %d redundant reloads", extra)
	}
	if got := p.build.sessions - sessionsBefore; got != 0 {
		t.Fatalf("no-op Cargo.lock event created %d sync sessions, want 0", got)
	}
	if p.build.instances[0].syncFingerprint != baseSync.Fingerprint {
		t.Fatalf("no-op event changed syncFingerprint: %q -> %q", baseSync.Fingerprint, p.build.instances[0].syncFingerprint)
	}

	// Creating Cargo.lock (declared in sync.watch, NOT in detection.markers) must reload.
	if err := os.WriteFile(filepath.Join(root, "Cargo.lock"), []byte("version = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliverWatchNames(h, p, "Cargo.lock")
	awaitPlanned("Cargo.lock creation triggers reload")
	awaitStateWithin(t, h, 8*time.Second, "Cargo.lock reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})

	// Simulate the reloaded model settling with Cargo.lock present, then verify sub/Cargo.lock edit triggers reload.
	afterCreate := settleLoadedModelWithRealSync(t, h, p, kernel, projects)
	if afterCreate.Fingerprint == baseSync.Fingerprint {
		t.Fatal("expected syncFingerprint to change after Cargo.lock creation")
	}
	drainPlanned()
	writeFixture(t, root, map[string]string{"sub/Cargo.lock": "version = 3\n"})
	deliverWatchNames(h, p, "sub/Cargo.lock")
	awaitPlanned("sub/Cargo.lock creation triggers reload")
	awaitStateWithin(t, h, 8*time.Second, "sub/Cargo.lock reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})

	// Startup gap: edit Cargo.lock while watchReady is false, then fire watchJustReady with empty Names.
	afterSub := settleLoadedModelWithRealSync(t, h, p, kernel, projects)
	drainPlanned()
	if err := os.WriteFile(filepath.Join(root, "Cargo.lock"), []byte("version = 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) {
		p.build.watchReady = false
		p.build.watchResyncPending = false
		a.applyBuildMarkerWatch(p, true, true, nil, app.DirectoryChanges{})
	})
	awaitPlanned("watchJustReady fingerprint mismatch reloads model")
	awaitStateWithin(t, h, 8*time.Second, "watchJustReady reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	if afterGap, ok, err := computeBuildSyncFingerprint(t.Context(), kernel, root, p.build.instances[0], buildProjectPaths(projects)); err != nil || !ok || afterGap.Fingerprint == afterSub.Fingerprint {
		t.Fatalf("expected changed fingerprint after watchJustReady edit: ok=%v err=%v", ok, err)
	}
}

func TestBuildSyncFingerprintInEditorSaveAndStaticSeparateModelFile(t *testing.T) {
	// Part A: in-editor save of a sync.watch file (Cargo.lock) triggers reload and deduplicates with watcher.
	t.Run("in-editor sync.watch save deduplicates with watcher", func(t *testing.T) {
		pluginRoot := t.TempDir()
		installBuildSyncToolPlugin(t, pluginRoot)

		planned := make(chan core.BuildPlanRequest, 16)
		kernel := &buildBackendTestKernel{
			testKernel: &testKernel{Client: core.NewClient()},
		}
		kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
			if buildSystemID == "sync-cargo" {
				planned <- request
				return core.BuildPlan{}, errors.New("synthetic sync model stop")
			}
			return kernel.testKernel.PlanBuildModel(ctx, nil, buildSystemID, request)
		}

		h := newHarnessWithOptions(t, Options{
			Kernel:       kernel,
			PluginKernel: kernel,
			PluginRoot:   pluginRoot,
			Store:        newBuildReloadStore(t),
		})
		h.app.trustEveryWorkspace = true
		if err := h.app.plugins.Manager.SetEnabled(buildSyncTestPluginID, true); err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		lockPath := filepath.Join(root, "Cargo.lock")
		writeFixture(t, root, map[string]string{
			"Cargo.toml": "[package]\nname = \"demo\"\n",
			"Cargo.lock": "version = 3\n",
		})
		h.open(root)
		p := h.app.project

		awaitStateWithin(t, h, 8*time.Second, "initial detection and watch ready", func() bool {
			return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
				p.build.watchReady && len(p.build.instances) == 1
		})
		awaitStateWithin(t, h, 8*time.Second, "initial plan consumed", func() bool {
			select {
			case <-planned:
				return true
			default:
				return false
			}
		})
		awaitStateWithin(t, h, 8*time.Second, "initial load settled", func() bool {
			return !p.build.instances[0].modelLoading && !p.build.markerRefreshing
		})
		if !p.isBuildMarkerFile(lockPath) {
			t.Fatal("expected Cargo.lock (in syncWatchPaths) to be recognized by isBuildMarkerFile")
		}

		h.app.openFile(p, lockPath)
		awaitStateWithin(t, h, 5*time.Second, "Cargo.lock opened", func() bool {
			d := p.docs.byPath(lockPath)
			return d != nil && d.view != nil
		})
		doc := p.docs.byPath(lockPath)
		sessionsBefore := p.build.sessions
		doc.view.SetSelection(doc.view.TextSnapshot().Len(), doc.view.TextSnapshot().Len())
		h.app.insertForTest(doc, "# edited\n")
		h.app.saveDocument(p, doc.id)
		awaitStateWithin(t, h, 5*time.Second, "Cargo.lock save completes", func() bool {
			return !doc.saving && !doc.dirty()
		})
		awaitStateWithin(t, h, 8*time.Second, "in-editor Cargo.lock save triggers reload", func() bool {
			select {
			case <-planned:
				return true
			default:
				return false
			}
		})
		deliverWatchNames(h, p, "Cargo.lock")
		awaitStateWithin(t, h, 8*time.Second, "watcher refresh after Cargo.lock save settles", func() bool {
			return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
		h.settle()
		extra := 0
		for {
			select {
			case <-planned:
				extra++
			default:
				goto drained
			}
		}
	drained:
		if extra != 0 {
			t.Fatalf("watcher event after in-editor Cargo.lock save caused %d duplicate reloads", extra)
		}
		if got := p.build.sessions - sessionsBefore; got != 1 {
			t.Fatalf("in-editor Cargo.lock save created %d sync sessions, want 1", got)
		}
	})

	// Part B: static build system whose model.file (model.toml) is NOT in detection.markers.
	t.Run("static separate model.file triggers watch and save refresh", func(t *testing.T) {
		pluginRoot := t.TempDir()
		installBuildSyncStaticSeparateFilePlugin(t, pluginRoot)

		kernel := &buildBackendTestKernel{
			testKernel: &testKernel{Client: core.NewClient()},
		}
		h := newHarnessWithOptions(t, Options{
			Kernel:       kernel,
			PluginKernel: kernel,
			PluginRoot:   pluginRoot,
			Store:        newBuildReloadStore(t),
		})
		h.app.trustEveryWorkspace = true
		if err := h.app.plugins.Manager.SetEnabled(buildSyncStaticTestPluginID, true); err != nil {
			t.Fatal(err)
		}

		root := t.TempDir()
		modelPath := filepath.Join(root, "model.toml")
		writeFixture(t, root, map[string]string{
			"marker.toml": "enabled = true\n",
			"model.toml":  "[package]\nname = \"v1\"\n",
		})
		h.open(root)
		p := h.app.project

		awaitStateWithin(t, h, 8*time.Second, "initial static model loaded", func() bool {
			return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
				p.build.watchReady && len(p.build.instances) == 1 &&
				p.build.instances[0].modelLoaded &&
				len(p.build.instances[0].Model.Projects) == 1 &&
				p.build.instances[0].Model.Projects[0].Name == "v1"
		})
		if _, ok := p.build.syncWatchPaths["model.toml"]; !ok {
			t.Fatalf("syncWatchPaths = %v, missing static model.file model.toml", p.build.syncWatchPaths)
		}

		beforeDetect := kernel.detectCount()
		if err := os.WriteFile(modelPath, []byte("[package]\nname = \"v2\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		deliverWatchNames(h, p, "model.toml")
		awaitStateWithin(t, h, 8*time.Second, "external model.toml edit refreshes static model to v2", func() bool {
			return kernel.detectCount() > beforeDetect && !p.build.markerRefreshing &&
				len(p.build.instances) == 1 && p.build.instances[0].modelLoaded &&
				len(p.build.instances[0].Model.Projects) == 1 &&
				p.build.instances[0].Model.Projects[0].Name == "v2"
		})

		if err := os.WriteFile(modelPath, []byte("[package]\nname = \"v3\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.reloadBuildForSavedFile(p, modelPath)
		awaitStateWithin(t, h, 8*time.Second, "in-editor save of model.toml refreshes static model to v3", func() bool {
			return !p.build.instances[0].modelLoading && p.build.instances[0].modelLoaded &&
				len(p.build.instances[0].Model.Projects) == 1 &&
				p.build.instances[0].Model.Projects[0].Name == "v3"
		})
	})
}

type failingBuildSyncKernel struct {
	*buildBackendTestKernel
	mu    sync.Mutex
	err   error
	calls int
}

func (k *failingBuildSyncKernel) BuildSyncFingerprint(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildSyncFingerprintRequest) (core.BuildSyncFingerprint, error) {
	k.mu.Lock()
	k.calls++
	err := k.err
	k.mu.Unlock()
	if err != nil {
		return core.BuildSyncFingerprint{}, err
	}
	return k.buildBackendTestKernel.BuildSyncFingerprint(ctx, manifest, buildSystemID, request)
}

func (k *failingBuildSyncKernel) callCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.calls
}

func TestBuildSyncFingerprintFailureLogsAndFailsSafe(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantEvent bool
	}{
		{name: "deadline exceeded logs background failure", err: context.DeadlineExceeded, wantEvent: true},
		{name: "unexpected error logs background failure", err: errors.New("hash read failed"), wantEvent: true},
		{name: "pure canceled is exempt", err: context.Canceled, wantEvent: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pluginRoot := t.TempDir()
			installBuildSyncToolPlugin(t, pluginRoot)

			planned := make(chan core.BuildPlanRequest, 16)
			base := &buildBackendTestKernel{
				testKernel: &testKernel{Client: core.NewClient()},
			}
			base.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
				if buildSystemID == "sync-cargo" {
					planned <- request
					return core.BuildPlan{}, errors.New("synthetic sync model stop")
				}
				return base.testKernel.PlanBuildModel(ctx, nil, buildSystemID, request)
			}
			kernel := &failingBuildSyncKernel{buildBackendTestKernel: base, err: tc.err}
			recorder := newBuildOptionLogRecorder()

			h := newHarnessWithOptions(t, Options{
				Kernel:       kernel,
				PluginKernel: kernel,
				LogKernel:    kernel,
				Logs:         recorder,
				PluginRoot:   pluginRoot,
				Store:        newBuildReloadStore(t),
			})
			h.app.trustEveryWorkspace = true
			if err := h.app.plugins.Manager.SetEnabled(buildSyncTestPluginID, true); err != nil {
				t.Fatal(err)
			}

			root := t.TempDir()
			writeFixture(t, root, map[string]string{
				"Cargo.toml": "[package]\nname = \"demo\"\n",
			})
			h.open(root)
			p := h.app.project

			awaitStateWithin(t, h, 8*time.Second, "initial detection settles", func() bool {
				return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
					p.build.watchReady && len(p.build.instances) == 1
			})
			awaitStateWithin(t, h, 8*time.Second, "initial model load finishes", func() bool {
				select {
				case <-planned:
				default:
				}
				return !p.build.instances[0].modelLoading
			})

			events := recorder.matching("app.background.operation_failed", "build_sync_fingerprint")
			if kernel.callCount() == 0 {
				t.Fatal("expected BuildSyncFingerprint to be invoked at least once")
			}
			if tc.wantEvent && len(events) == 0 {
				t.Fatalf("expected build_sync_fingerprint log event for %v, got none", tc.err)
			}
			if !tc.wantEvent && len(events) != 0 {
				t.Fatalf("expected no build_sync_fingerprint log event for %v, got %+v", tc.err, events)
			}

			// Fail-safe: when fingerprint fails, a watcher event on a marker MUST still reload.
			h.app.post(func(a *App) {
				p.build.instances[0].modelLoaded = true
				p.build.instances[0].modelError = ""
				p.build.instances[0].syncFingerprint = "stale-baseline"
				p.build.instances[0].syncWatch = []string{"Cargo.toml"}
			})
			h.settle()
			for len(planned) > 0 {
				<-planned
			}
			// Deliver a new stamp. A duplicate event for the unchanged marker can
			// be coalesced with startup even when fingerprinting failed.
			writeFixture(t, root, map[string]string{"Cargo.toml": "[package]\nname = \"updated\"\n"})
			deliverWatchNames(h, p, "Cargo.toml")
			awaitStateWithin(t, h, 8*time.Second, "marker event reloads despite fingerprint error", func() bool {
				select {
				case <-planned:
					return true
				default:
					return false
				}
			})
			awaitStateWithin(t, h, 8*time.Second, "reload settles", func() bool {
				return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
			})
		})
	}
}

func TestBuildSyncFingerprintIgnoresStaleConcurrentBaselineAndPreservesExpectedWatch(t *testing.T) {
	// P1-1: stale currentSync computed before modelLoadSeq/modelVersion advanced
	// must NOT unload or trigger a redundant reload of the newer loaded model.
	t.Run("stale baseline does not reload newer model generation", func(t *testing.T) {
		pluginRoot := t.TempDir()
		installBuildSyncToolPlugin(t, pluginRoot)

		planned := make(chan core.BuildPlanRequest, 8)
		base := &buildBackendTestKernel{
			testKernel: &testKernel{Client: core.NewClient()},
		}
		base.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
			if buildSystemID == "sync-cargo" {
				planned <- request
				return core.BuildPlan{}, errors.New("synthetic sync model stop")
			}
			return base.testKernel.PlanBuildModel(ctx, nil, buildSystemID, request)
		}
		h := newHarnessWithOptions(t, Options{
			Kernel:       base,
			PluginKernel: base,
			PluginRoot:   pluginRoot,
			Store:        newBuildReloadStore(t),
		})
		h.app.trustEveryWorkspace = true
		if err := h.app.plugins.Manager.SetEnabled(buildSyncTestPluginID, true); err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		writeFixture(t, root, map[string]string{
			"Cargo.toml": "[package]\nname = \"demo\"\n",
		})
		h.open(root)
		p := h.app.project

		awaitStateWithin(t, h, 8*time.Second, "initial detection settles", func() bool {
			return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
				p.build.watchReady && len(p.build.instances) == 1
		})
		awaitStateWithin(t, h, 8*time.Second, "initial model load finishes", func() bool {
			select {
			case <-planned:
			default:
			}
			return !p.build.instances[0].modelLoading
		})

		projects := []core.BuildProject{{ID: "root", Name: "demo", Path: "."}}
		settleLoadedModelWithRealSync(t, h, p, base, projects)
		staleBaselines := snapshotBuildSyncBaselines(p.build.instances)
		staleSync := map[string]core.BuildSyncFingerprint{
			p.build.instances[0].ID: {
				Fingerprint: "fp-old-before-reload",
				Watch:       []string{"Cargo.lock", "Cargo.toml"},
			},
		}

		// Isolate the synthetic generation check from real OS watcher events for Cargo.lock.
		h.app.post(func(a *App) {
			a.closeTree(p)
			replaceSearchWatchForTest(p, &documentWatch{})
		})
		h.settle()

		// Simulate a newer model load finishing before the older refresh returns.
		if err := os.WriteFile(filepath.Join(root, "Cargo.lock"), []byte("version = 3\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		newSync := settleLoadedModelWithRealSync(t, h, p, base, projects)
		for len(planned) > 0 {
			<-planned
		}

		h.app.post(func(a *App) {
			a.reloadAffectedBuildModels(p, nil, nil, staleBaselines, staleSync, false)
		})
		h.settle()
		if len(planned) != 0 {
			t.Fatalf("stale baseline triggered %d spurious reload(s)", len(planned))
		}
		if !p.build.instances[0].modelLoaded || p.build.instances[0].syncFingerprint != newSync.Fingerprint {
			t.Fatalf("newer model was disturbed: loaded=%v fp=%q want=%q",
				p.build.instances[0].modelLoaded, p.build.instances[0].syncFingerprint, newSync.Fingerprint)
		}
	})

	// P1-2 & P2-3: upgrading shallowOnly -> full preserves items[i].expectedWatch,
	// mergeExpectedWatch does not mutate shared backing arrays, and probeDirectoriesForBuildMarkers
	// detects an existing expectedWatch file while ignoring absent ones.
	t.Run("expectedWatch probe merge and immutability", func(t *testing.T) {
		shared := make([]string, 1, 4)
		shared[0] = "sub/a.lock"
		items := appendUniqueBuildMarkerProbeItem(nil, buildMarkerProbeItem{
			rel:           "sub",
			shallowOnly:   true,
			expectedWatch: shared,
		})
		items = appendUniqueBuildMarkerProbeItem(items, buildMarkerProbeItem{
			rel:           "sub",
			shallowOnly:   false,
			expectedWatch: []string{"sub/b.lock"},
		})
		if len(items) != 1 || items[0].shallowOnly {
			t.Fatalf("expected single upgraded full probe item, got %+v", items)
		}
		want := []string{"sub/a.lock", "sub/b.lock"}
		if !slices.Equal(items[0].expectedWatch, want) {
			t.Fatalf("upgraded expectedWatch = %v, want %v", items[0].expectedWatch, want)
		}
		if !slices.Equal(shared, []string{"sub/a.lock"}) {
			t.Fatalf("mergeExpectedWatch mutated caller backing slice: %v", shared)
		}

		root := t.TempDir()
		writeFixture(t, root, map[string]string{
			"sub/a.lock": "version = 3\n",
		})
		res := probeDirectoriesForBuildMarkers(t.Context(), root, []buildMarkerProbeItem{{
			rel:           "sub",
			shallowOnly:   true,
			expectedWatch: []string{"sub/a.lock", "sub/missing.lock"},
		}}, map[string]struct{}{"Cargo.toml": {}})
		if res.reloadAll {
			t.Fatal("absent expectedWatch file must not escalate to reloadAll")
		}
		if !slices.Equal(res.foundMarkers, []string{"sub/a.lock"}) {
			t.Fatalf("foundMarkers = %v, want [sub/a.lock]", res.foundMarkers)
		}
	})
}

func TestBuildProjectPathsDoesNotFoldEscapingPaths(t *testing.T) {
	got := buildProjectPaths([]core.BuildProject{
		{Path: ""},
		{Path: "."},
		{Path: "./"},
		{Path: "../outside"},
		{Path: "sub"},
	})
	want := []string{".", "sub"}
	if !slices.Equal(got, want) {
		t.Fatalf("buildProjectPaths = %v, want %v", got, want)
	}
}

func TestReloadBuildForSavedFileLeadingDotDotNames(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name     string
		instRoot string
		marker   string
		path     string
		wantHit  bool
	}{
		{
			name:     "leading dotdot filename at root",
			instRoot: ".",
			marker:   "..marker.toml",
			path:     filepath.Join(root, "..marker.toml"),
			wantHit:  true,
		},
		{
			name:     "leading dotdot directory inside root",
			instRoot: "..foo",
			marker:   "fixture.toml",
			path:     filepath.Join(root, "..foo", "fixture.toml"),
			wantHit:  true,
		},
		{
			name:     "parent directory itself",
			instRoot: ".",
			marker:   "fixture.toml",
			path:     filepath.Dir(root),
			wantHit:  false,
		},
		{
			name:     "escaping sibling directory",
			instRoot: ".",
			marker:   "fixture.toml",
			path:     filepath.Join(filepath.Dir(root), "outside", "fixture.toml"),
			wantHit:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := &App{}
			p := &project{
				root: root,
				build: buildState{
					instances: []buildInstance{{
						BuildInstance: core.BuildInstance{
							ID:      "inst",
							Root:    tc.instRoot,
							Markers: []string{tc.marker},
						},
						modelLoading: true,
					}},
					discovered: map[string]*buildDiscoveredTests{
						"inst": {loaded: true},
					},
				},
			}
			app.reloadBuildForSavedFile(p, tc.path)
			gotReload := p.build.instances[0].modelReloadPending
			_, testsStillPresent := p.build.discovered["inst"]
			if gotReload != tc.wantHit {
				t.Fatalf("modelReloadPending = %v, want %v", gotReload, tc.wantHit)
			}
			if testsStillPresent == tc.wantHit {
				t.Fatalf("discovered tests still present = %v, want %v", testsStillPresent, !tc.wantHit)
			}
		})
	}
}
