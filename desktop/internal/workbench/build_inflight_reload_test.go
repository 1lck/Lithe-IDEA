package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

const buildInflightOutermostPluginID = "dev.lithe.test.build-inflight-outermost"

func installOutermostSyncToolBackendPackage(t *testing.T, pluginRoot string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, buildInflightOutermostPluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-inflight-outermost",
		"displayName": "Outermost Sync Tool Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"backend": 0, "buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["backend.launch", "process.build", "workspace.metadata"],
		"activationEvents": ["onBuildSystem:fixture-reactor-sync"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture-reactor-sync",
			"displayName": "Fixture Reactor Sync",
			"detection": {
				"markers": ["settings.gradle.kts", "build.gradle.kts"],
				"nesting": "outermost"
			},
			"invocation": {
				"executables": [{"kind": "command", "command": "gradle"}]
			},
			"model": {
				"source": "command",
				"arguments": ["model", "${outputFile}"],
				"output": "outputFile",
				"decoder": "litheBuildModel",
				"executesProjectCode": true,
				"mayUseNetwork": false
			},
			"sync": {"watch": ["lock.toml"]}
		}],
		"backend": {
			"launch": {"kind": "packaged", "path": "bin/backend"}
		}
	}`
	if _, err := core.NewClient().ValidatePluginManifest(t.Context(), json.RawMessage(manifest), map[string][]int{"backend": {0}, "buildSystems": {0}}); err != nil {
		t.Fatalf("invalid outermost sync tool test manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
}

// TestBuildInFlightOutermostDirProbesDoNotSelfChain verifies that directory
// notifications (unmodified submodule dirs, unmodified expectedWatch files,
// existing .gitignore dirs, and empty watchJustReady) arriving while an
// outermost multi-module model load is in flight do not falsely set
// modelReloadPending=true and chain redundant lithe/build/model calls.
func TestBuildInFlightOutermostDirProbesDoNotSelfChain(t *testing.T) {
	newSetup := func(t *testing.T, withSync bool, withSibling bool, files map[string]string) (*harness, *project, *buildBackendTestKernel, chan core.BuildPlanRequest, *sync.Mutex, *chan struct{}) {
		t.Helper()
		pluginRoot := t.TempDir()
		systemID := "fixture-reactor"
		if withSync {
			installOutermostSyncToolBackendPackage(t, pluginRoot)
			systemID = "fixture-reactor-sync"
		} else {
			installOutermostToolBackendPackage(t, pluginRoot)
		}
		if withSibling {
			installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")
		}

		planned := make(chan core.BuildPlanRequest, 16)
		var gateMu sync.Mutex
		var planGate chan struct{}
		kernel := &buildBackendTestKernel{
			testKernel: &testKernel{Client: core.NewClient()},
		}
		kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
			if buildSystemID == systemID {
				planned <- request
				gateMu.Lock()
				gate := planGate
				gateMu.Unlock()
				if gate != nil {
					select {
					case <-gate:
					case <-ctx.Done():
						return core.BuildPlan{}, ctx.Err()
					}
				}
				return core.BuildPlan{}, errors.New("synthetic command plan stop")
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
		if withSync {
			if err := h.app.plugins.Manager.SetEnabled(buildInflightOutermostPluginID, true); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := h.app.plugins.Manager.SetEnabled(buildBackendToolFixturePluginID, true); err != nil {
				t.Fatal(err)
			}
		}
		if withSibling {
			if err := h.app.plugins.Manager.SetEnabled(buildBackendSecondFixturePluginID, true); err != nil {
				t.Fatal(err)
			}
		}

		root := t.TempDir()
		writeFixture(t, root, files)

		gate := make(chan struct{})
		gateMu.Lock()
		planGate = gate
		gateMu.Unlock()

		// Replace native watches before the first pump so late notifications
		// from fixture writes cannot mix with the batches each case sends.
		h.app.openProject(root)
		p := h.app.project
		installQuietWorkspaceWatches(p)

		awaitStateWithin(t, h, 8*time.Second, "initial detection ready and watch active", func() bool {
			return p.build.loaded && !p.build.loading && p.build.watchReady &&
				len(p.build.instances) == 1 && p.build.instances[0].modelLoading
		})
		select {
		case <-planned:
		case <-time.After(8 * time.Second):
			t.Fatal("initial PlanBuildModel did not start")
		}
		awaitStateWithin(t, h, 5*time.Second, "initial marker refresh settles while modelLoading", func() bool {
			return !p.build.markerRefreshing && !p.build.markerProbeRunning
		})
		return h, p, kernel, planned, &gateMu, &planGate
	}

	releaseGate := func(gateMu *sync.Mutex, planGate *chan struct{}) {
		gateMu.Lock()
		gate := *planGate
		*planGate = nil
		gateMu.Unlock()
		if gate != nil {
			close(gate)
		}
	}

	completeInFlightModel := func(t *testing.T, h *harness, p *project, kernel Kernel, projects []core.BuildProject, release func()) {
		t.Helper()
		inst := p.build.instances[0]
		presentRoots, rootsErr := existingModuleRoots(p.root, projects)
		if rootsErr != nil {
			t.Fatalf("existingModuleRoots failed: %v", rootsErr)
		}
		syncRes, computed, syncErr := computeBuildSyncFingerprint(t.Context(), kernel, p.root, inst, buildProjectPaths(projects))
		if syncErr != nil || !computed {
			t.Fatalf("computeBuildSyncFingerprint failed: computed=%v err=%v", computed, syncErr)
		}
		h.app.post(func(a *App) {
			// Advance modelLoadSeq before completing synthetically so the still-blocked
			// background loadBuildModelWith goroutine is fenced as stale once released.
			p.build.modelLoadSeq++
			p.build.instances[0].modelLoadSeq = p.build.modelLoadSeq
			id := buildInstanceIdentityOf(p.build.instances[0])
			a.finishBuildModelWithSync(p, id, core.BuildModel{Projects: projects}, presentRoots, syncRes, true, nil)
		})
		release()
		h.settle()
	}

	t.Run("unmodified submodule dir during initial load does not chain reload", func(t *testing.T) {
		h, p, kernel, planned, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
			"mod-2/build.gradle.kts": "// mod 2\n",
		})
		defer releaseGate(gateMu, planGate)

		deliverWatchNames(h, p, "mod-1")
		awaitStateWithin(t, h, 5*time.Second, "mod-1 probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing
		})
		if p.build.instances[0].modelReloadPending {
			t.Fatal("unmodified submodule dir event mod-1 set modelReloadPending=true during initial modelLoading")
		}

		// Complete action-1 with mod-1 and mod-2 as loaded modules.
		projects := []core.BuildProject{
			{ID: "root", Name: "demo", Path: "."},
			{ID: "mod-1", Name: "mod-1", Path: "mod-1"},
			{ID: "mod-2", Name: "mod-2", Path: "mod-2"},
		}
		completeInFlightModel(t, h, p, kernel, projects, func() { releaseGate(gateMu, planGate) })
		awaitStateWithin(t, h, 5*time.Second, "post-load deferred probes settle", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
		select {
		case req := <-planned:
			t.Fatalf("unmodified submodule dir event chained unexpected follow-up PlanBuildModel: %+v", req)
		default:
		}
	})

	t.Run("unmodified expectedWatch file during in-flight reload does not chain reload", func(t *testing.T) {
		h, p, kernel, planned, gateMu, planGate := newSetup(t, true, false, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
			"mod-1/lock.toml":        "version = 1\n",
			"mod-1/src/Main.txt":     "hello\n",
		})
		defer releaseGate(gateMu, planGate)

		// Finish initial model so mod-1/lock.toml is part of syncWatchPaths, then start an in-flight reload.
		projects := []core.BuildProject{
			{ID: "root", Name: "demo", Path: "."},
			{ID: "mod-1", Name: "mod-1", Path: "mod-1"},
		}
		completeInFlightModel(t, h, p, kernel, projects, func() { releaseGate(gateMu, planGate) })
		for len(planned) > 0 {
			<-planned
		}

		// Start a second blocked load (modelLoading=true, modelLoaded=false, syncWatchPaths still has mod-1/lock.toml).
		gate2 := make(chan struct{})
		gateMu.Lock()
		*planGate = gate2
		gateMu.Unlock()
		h.app.post(func(a *App) {
			a.reloadAppliedBuildModel(p, 0)
		})
		awaitStateWithin(t, h, 5*time.Second, "reload starts in flight", func() bool {
			select {
			case <-planned:
				return p.build.instances[0].modelLoading
			default:
				return false
			}
		})

		deliverWatchNames(h, p, "mod-1", "mod-1/src/Main.txt")
		awaitStateWithin(t, h, 5*time.Second, "expectedWatch probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing
		})
		if p.build.instances[0].modelReloadPending {
			t.Fatal("unmodified expectedWatch file mod-1/lock.toml set modelReloadPending=true during in-flight reload")
		}

		completeInFlightModel(t, h, p, kernel, projects, func() { releaseGate(gateMu, planGate) })
		awaitStateWithin(t, h, 5*time.Second, "post-reload deferred probes settle", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
		select {
		case req := <-planned:
			t.Fatalf("unmodified expectedWatch event chained unexpected follow-up PlanBuildModel: %+v", req)
		default:
		}
	})

	t.Run("existing dir with gitignore during initial load does not chain reloadAll", func(t *testing.T) {
		h, p, kernel, planned, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts": "rootProject.name = \"demo\"\n",
			"mod-1/.gitignore":    "out/\n",
			"mod-1/Main.txt":      "hi\n",
		})
		defer releaseGate(gateMu, planGate)

		deliverWatchNames(h, p, "mod-1")
		awaitStateWithin(t, h, 5*time.Second, "mod-1 gitignore probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing
		})
		if p.build.instances[0].modelReloadPending {
			t.Fatal("existing dir mod-1 containing .gitignore set modelReloadPending=true during initial modelLoading")
		}

		projects := []core.BuildProject{
			{ID: "root", Name: "demo", Path: "."},
			{ID: "mod-1", Name: "mod-1", Path: "mod-1"},
		}
		completeInFlightModel(t, h, p, kernel, projects, func() { releaseGate(gateMu, planGate) })
		awaitStateWithin(t, h, 5*time.Second, "post-load gitignore probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
		select {
		case req := <-planned:
			t.Fatalf("existing dir with .gitignore chained unexpected follow-up PlanBuildModel: %+v", req)
		default:
		}
	})

	t.Run("empty watchJustReady during initial load does not set modelReloadPending", func(t *testing.T) {
		h, p, _, planned, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
		})
		defer releaseGate(gateMu, planGate)

		p.build.watchReady = false
		p.build.watchResyncPending = false
		h.app.applyBuildMarkerWatch(p, true, true, nil, app.DirectoryChanges{})
		if !p.build.watchReady || !p.build.markerRefreshing {
			t.Fatal("empty watchJustReady did not start a marker refresh")
		}
		awaitStateWithin(t, h, 5*time.Second, "watchJustReady refresh settles", func() bool {
			return !p.build.markerRefreshing
		})
		if p.build.instances[0].modelReloadPending {
			t.Fatal("empty watchJustReady set modelReloadPending=true during initial modelLoading")
		}
		releaseGate(gateMu, planGate)
		awaitStateWithin(t, h, 5*time.Second, "initial load finishes", func() bool {
			return !p.build.instances[0].modelLoading
		})
		select {
		case req := <-planned:
			t.Fatalf("empty watchJustReady chained unexpected follow-up PlanBuildModel: %+v", req)
		default:
		}
	})

	t.Run("newly moved-in submodule during initial load still reloads after action-1", func(t *testing.T) {
		h, p, kernel, planned, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
		})
		defer releaseGate(gateMu, planGate)

		writeFixture(t, p.root, map[string]string{
			"new-sub/build.gradle.kts": "// new sub\n",
		})
		deliverWatchNames(h, p, "new-sub")
		awaitStateWithin(t, h, 5*time.Second, "new-sub probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing
		})

		// Complete action-1 WITHOUT new-sub in Model.Projects.
		projects := []core.BuildProject{
			{ID: "root", Name: "demo", Path: "."},
			{ID: "mod-1", Name: "mod-1", Path: "mod-1"},
		}
		completeInFlightModel(t, h, p, kernel, projects, func() { releaseGate(gateMu, planGate) })
		awaitStateWithin(t, h, 8*time.Second, "new-sub triggers follow-up PlanBuildModel", func() bool {
			select {
			case <-planned:
				return true
			default:
				return false
			}
		})
		awaitStateWithin(t, h, 5*time.Second, "follow-up reload settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
	})

	t.Run("newly added sibling build system activates immediately without chaining reactor", func(t *testing.T) {
		h, p, kernel, planned, gateMu, planGate := newSetup(t, false, true, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
		})
		defer releaseGate(gateMu, planGate)

		writeFixture(t, p.root, map[string]string{
			"side/Cargo.toml": "[package]\nname = \"side\"\n",
		})
		deliverWatchNames(h, p, "side")
		awaitStateWithin(t, h, 8*time.Second, "sibling Cargo activates while reactor load is still blocked", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing &&
				len(p.build.instances) == 2 && kernel.startCount(buildBackendSecondFixturePluginID) == 1
		})
		reactorIdx := -1
		for i, inst := range p.build.instances {
			if inst.BuildSystemID == "fixture-reactor" {
				reactorIdx = i
			}
		}
		if reactorIdx < 0 {
			t.Fatalf("missing reactor instance: %+v", p.build.instances)
		}
		if p.build.instances[reactorIdx].modelReloadPending {
			t.Fatal("sibling Cargo activation falsely set reactor modelReloadPending=true")
		}
		releaseGate(gateMu, planGate)
		awaitStateWithin(t, h, 5*time.Second, "reactor finishes without follow-up reload", func() bool {
			return !p.build.instances[reactorIdx].modelLoading
		})
		select {
		case req := <-planned:
			t.Fatalf("sibling Cargo activation chained unexpected reactor PlanBuildModel: %+v", req)
		default:
		}
	})

	t.Run("large existing dir probe inside module does not wipe stamps or chain reload", func(t *testing.T) {
		files := map[string]string{
			"settings.gradle.kts": "rootProject.name = \"demo\"\n",
		}
		for i := range buildMarkerProbeMaxEntry + 8 {
			files[fmt.Sprintf("mod-1/f-%04d.txt", i)] = "x\n"
		}
		h, p, kernel, planned, gateMu, planGate := newSetup(t, false, false, files)
		defer releaseGate(gateMu, planGate)

		sentinelWatch := buildMarkerReloadKey{instanceID: p.build.instances[0].ID, rel: "settings.gradle.kts"}
		sentinelSaved := buildMarkerReloadKey{instanceID: p.build.instances[0].ID, rel: "build.gradle.kts"}
		sentinelStamp := buildFileStamp{size: 42}
		h.app.post(func(a *App) {
			recordBuildMarkerStamp(&p.build.watchMarkerStamps, sentinelWatch, sentinelStamp)
			recordBuildMarkerStamp(&p.build.savedMarkerStamps, sentinelSaved, sentinelStamp)
		})
		awaitStateWithin(t, h, 5*time.Second, "sentinel stamps recorded", func() bool {
			_, okW := p.build.watchMarkerStamps[sentinelWatch]
			_, okS := p.build.savedMarkerStamps[sentinelSaved]
			return okW && okS
		})

		deliverWatchNames(h, p, "mod-1")
		awaitStateWithin(t, h, 5*time.Second, "large mod-1 probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing
		})
		if p.build.instances[0].modelReloadPending {
			t.Fatal("large existing module dir mod-1 set modelReloadPending=true during initial modelLoading")
		}
		if _, ok := p.build.watchMarkerStamps[sentinelWatch]; !ok {
			t.Fatal("large existing module dir probe wiped watchMarkerStamps")
		}
		if _, ok := p.build.savedMarkerStamps[sentinelSaved]; !ok {
			t.Fatal("large existing module dir probe wiped savedMarkerStamps")
		}
		projects := []core.BuildProject{
			{ID: "root", Name: "demo", Path: "."},
			{ID: "mod-1", Name: "mod-1", Path: "mod-1"},
		}
		completeInFlightModel(t, h, p, kernel, projects, func() { releaseGate(gateMu, planGate) })
		awaitStateWithin(t, h, 5*time.Second, "post-load large dir probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
		if _, ok := p.build.watchMarkerStamps[sentinelWatch]; !ok {
			t.Fatal("post-load large dir probe wiped watchMarkerStamps")
		}
		if _, ok := p.build.savedMarkerStamps[sentinelSaved]; !ok {
			t.Fatal("post-load large dir probe wiped savedMarkerStamps")
		}
		select {
		case req := <-planned:
			t.Fatalf("large existing module dir chained unexpected follow-up PlanBuildModel: %+v", req)
		default:
		}
	})

	t.Run("direct marker edit during modelLoading still sets modelReloadPending", func(t *testing.T) {
		h, p, _, _, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
		})
		defer releaseGate(gateMu, planGate)

		writeFixture(t, p.root, map[string]string{
			"mod-1/build.gradle.kts": "// mod 1 edited\n",
		})
		deliverWatchNames(h, p, "mod-1/build.gradle.kts")
		awaitStateWithin(t, h, 5*time.Second, "direct marker edit sets modelReloadPending", func() bool {
			return !p.build.markerRefreshing && p.build.instances[0].modelReloadPending
		})
		releaseGate(gateMu, planGate)
		awaitStateWithin(t, h, 8*time.Second, "direct marker edit reload settles", func() bool {
			return !p.build.instances[0].modelLoading && !p.build.instances[0].modelReloadPending
		})
	})

	t.Run("deferredDirProbes overflow escalates to reloadAll", func(t *testing.T) {
		h, p, _, _, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts": "rootProject.name = \"demo\"\n",
		})
		defer releaseGate(gateMu, planGate)

		var overflowed bool
		var remaining int
		var reloadAllSet bool
		h.app.post(func(a *App) {
			for i := range buildMarkerProbeMaxQueued + 1 {
				if a.deferBuildDirProbe(p, buildMarkerProbeItem{rel: fmt.Sprintf("mod-%d", i)}) {
					overflowed = true
					break
				}
			}
			remaining = len(p.build.deferredDirProbes)
			reloadAllSet = p.build.markerRefreshReloadAll
		})
		releaseGate(gateMu, planGate)
		h.settle()
		if !overflowed {
			t.Fatal("expected deferBuildDirProbe to report overflow past buildMarkerProbeMaxQueued")
		}
		if remaining != 0 {
			t.Fatalf("expected deferredDirProbes cleared on overflow, got %d", remaining)
		}
		if !reloadAllSet {
			t.Fatal("expected markerRefreshReloadAll=true after deferredDirProbes overflow")
		}
		awaitStateWithin(t, h, 5*time.Second, "initial load finishes after overflow check", func() bool {
			return !p.build.instances[0].modelLoading
		})
	})

	t.Run("instance failure and removal clean up deferredDirProbes", func(t *testing.T) {
		h, p, _, _, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts":    "rootProject.name = \"demo\"\n",
			"mod-1/build.gradle.kts": "// mod 1\n",
		})
		defer releaseGate(gateMu, planGate)

		deliverWatchNames(h, p, "mod-1")
		awaitStateWithin(t, h, 5*time.Second, "mod-1 deferred while loading", func() bool {
			return !p.build.markerProbeRunning && len(p.build.deferredDirProbes) == 1
		})
		// Fail the load: deferred probe must be dropped without retrying.
		releaseGate(gateMu, planGate)
		awaitStateWithin(t, h, 5*time.Second, "failed load clears deferredDirProbes", func() bool {
			return !p.build.instances[0].modelLoading && p.build.instances[0].modelError != "" && len(p.build.deferredDirProbes) == 0
		})

		// Seed a deferred probe and remove all instances via finishBuildMarkerRefreshWithSync.
		h.app.post(func(a *App) {
			p.build.deferredDirProbes = []deferredBuildDirProbe{{item: buildMarkerProbeItem{rel: "mod-1"}}}
			p.build.generation++
			p.build.markerRefreshSeq++
			a.finishBuildMarkerRefreshWithSync(p, p.build.generation, p.build.markerRefreshSeq, nil, nil, nil, nil, false, buildDetectionSnapshot{}, nil)
		})
		h.settle()
		if len(p.build.deferredDirProbes) != 0 {
			t.Fatalf("expected deferredDirProbes cleared when merged instances is empty, got %+v", p.build.deferredDirProbes)
		}
	})

	t.Run("dual outermost sharing marker fires immediately for non-loading instance", func(t *testing.T) {
		instances := []buildInstance{
			{
				BuildInstance: core.BuildInstance{ID: "outer", Root: ".", BuildSystemID: "sys-a", ModelSource: "command", Markers: []string{"build.gradle.kts"}},
				System:        pluginservice.BuildSystemDeclaration{Outermost: true},
				modelLoading:  true,
			},
			{
				BuildInstance: core.BuildInstance{ID: "inner", Root: "sub", BuildSystemID: "sys-b", ModelSource: "command", Markers: []string{"build.gradle.kts"}},
				System:        pluginservice.BuildSystemDeclaration{Outermost: true},
				modelLoading:  false,
				modelLoaded:   true,
			},
		}
		systems := []core.BuildSystemSummary{
			{BuildSystemID: "sys-a", Markers: []string{"build.gradle.kts"}},
			{BuildSystemID: "sys-b", Markers: []string{"build.gradle.kts"}},
		}
		deferItem, immediate := probeResultBelongsOnlyToLoadingOutermost(
			buildMarkerProbeItem{rel: "sub/mod"},
			buildMarkerProbeResult{foundMarkers: []string{"sub/mod/build.gradle.kts"}},
			instances,
			systems,
		)
		if deferItem {
			t.Fatal("marker owned by non-loading inner outermost instance must not be deferred")
		}
		if len(immediate) != 1 || immediate[0] != "sub/mod/build.gradle.kts" {
			t.Fatalf("immediate = %v, want [sub/mod/build.gradle.kts]", immediate)
		}
	})

	t.Run("softReloadAll with non-loading sibling expectedWatch triggers immediate refresh", func(t *testing.T) {
		instances := []buildInstance{
			{
				BuildInstance: core.BuildInstance{ID: "outer", Root: ".", BuildSystemID: "sys-a", ModelSource: "command", Markers: []string{"pom.xml"}},
				System:        pluginservice.BuildSystemDeclaration{Outermost: true},
				modelLoading:  true,
			},
			{
				BuildInstance: core.BuildInstance{ID: "sibling", Root: "sub", BuildSystemID: "sys-b", ModelSource: "command", Markers: []string{"Cargo.toml"}},
				modelLoading:  false,
				modelLoaded:   true,
				syncWatch:     []string{"sub/Cargo.lock"},
			},
		}
		systems := []core.BuildSystemSummary{
			{BuildSystemID: "sys-a", Markers: []string{"pom.xml"}},
			{BuildSystemID: "sys-b", Markers: []string{"Cargo.toml"}},
		}
		deferItem, immediate := probeResultBelongsOnlyToLoadingOutermost(
			buildMarkerProbeItem{rel: "sub"},
			buildMarkerProbeResult{softReloadAll: true, foundMarkers: []string{"sub/Cargo.lock"}},
			instances,
			systems,
		)
		if !deferItem {
			t.Fatal("expected softReloadAll for loading outermost without non-loading enclosing outermost to stay deferred")
		}
		if len(immediate) != 1 || immediate[0] != "sub/Cargo.lock" {
			t.Fatalf("expected non-loading sibling expectedWatch preserved in immediate, got %v", immediate)
		}
	})

	t.Run("nested dual outermost inner success then outer failure still replays", func(t *testing.T) {
		h, p, _, _, gateMu, planGate := newSetup(t, false, false, map[string]string{
			"settings.gradle.kts":      "rootProject.name = \"demo\"\n",
			"sub/new/build.gradle.kts": "// new nested\n",
		})
		defer releaseGate(gateMu, planGate)

		var afterInner []deferredBuildDirProbe
		var afterOuter []deferredBuildDirProbe
		var replayed bool
		h.app.post(func(a *App) {
			p.build.instances = append(p.build.instances, buildInstance{
				BuildInstance: core.BuildInstance{ID: "inner", Root: "sub", BuildSystemID: "fixture-reactor", ModelSource: "command", Markers: []string{"build.gradle.kts"}},
				System:        pluginservice.BuildSystemDeclaration{Outermost: true},
				modelLoading:  true,
			})
			p.build.deferredDirProbes = []deferredBuildDirProbe{{item: buildMarkerProbeItem{rel: "sub/new"}}}
			// Inner finishes successfully while outer (.) is still loading.
			p.build.instances[1].modelLoading = false
			p.build.instances[1].modelLoaded = true
			a.reconcileDeferredBuildDirProbes(p, true)
			afterInner = append([]deferredBuildDirProbe(nil), p.build.deferredDirProbes...)
			// Outer subsequently fails: because inner succeeded, probe must still replay.
			p.build.instances[0].modelLoading = false
			p.build.instances[0].modelError = "outer failed"
			a.reconcileDeferredBuildDirProbes(p, false)
			afterOuter = append([]deferredBuildDirProbe(nil), p.build.deferredDirProbes...)
			replayed = p.build.markerProbeRunning || len(p.build.markerProbePending) > 0
		})
		releaseGate(gateMu, planGate)
		h.settle()
		if len(afterInner) != 1 || !afterInner[0].replayedOnSuccess {
			t.Fatalf("expected deferred probe retained with replayedOnSuccess=true, got %+v", afterInner)
		}
		if len(afterOuter) != 0 {
			t.Fatalf("expected deferredDirProbes drained after outer ended, got %+v", afterOuter)
		}
		if !replayed {
			t.Fatal("expected deferred probe to be replayed after inner succeeded despite later outer failure")
		}
		awaitStateWithin(t, h, 5*time.Second, "replayed probe settles", func() bool {
			return !p.build.markerProbeRunning && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
		})
	})
}
