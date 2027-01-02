package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const (
	buildBackendFixturePluginID       = "dev.lithe.test.build-backend"
	buildBackendSecondFixturePluginID = "dev.lithe.test.build-backend-cargo"
	buildBackendToolFixturePluginID   = "dev.lithe.test.build-backend-tool"
)

type buildBackendTestKernel struct {
	*testKernel
	mu                 sync.Mutex
	starts             []string
	notified           []string
	sessions           map[string]bool
	detectCalls        int
	onDetect           func(ctx context.Context, call int)
	onPlanModel        func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	onStartBackend     func(ctx context.Context, pluginID string) error
	blockReadyByPlugin map[string]chan struct{}
}

func (k *buildBackendTestKernel) PlanBuildModel(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
	k.mu.Lock()
	hook := k.onPlanModel
	k.mu.Unlock()
	if hook != nil {
		return hook(ctx, buildSystemID, request)
	}
	return k.testKernel.PlanBuildModel(ctx, manifest, buildSystemID, request)
}

func (k *buildBackendTestKernel) DetectBuildSystemsWithOptions(ctx context.Context, workspaceRoot string, manifests []json.RawMessage, options core.BuildDetectOptions) (core.BuildDetection, error) {
	k.mu.Lock()
	k.detectCalls++
	call := k.detectCalls
	hook := k.onDetect
	k.mu.Unlock()
	if hook != nil {
		hook(ctx, call)
	}
	return k.testKernel.DetectBuildSystemsWithOptions(ctx, workspaceRoot, manifests, options)
}

func (k *buildBackendTestKernel) StartPluginBackend(ctx context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	hook := k.onStartBackend
	k.starts = append(k.starts, request.PluginID)
	sessionID := "build-backend-" + request.PluginID
	if k.sessions == nil {
		k.sessions = make(map[string]bool)
	}
	k.sessions[sessionID] = false
	k.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, request.PluginID); err != nil {
			return core.PluginBackendStarted{}, err
		}
	}
	return core.PluginBackendStarted{SessionID: sessionID}, nil
}

func (k *buildBackendTestKernel) WaitBackendEvents(ctx context.Context, sessionID string, _ int) ([]core.BackendEvent, error) {
	pluginID := strings.TrimPrefix(sessionID, "build-backend-")
	k.mu.Lock()
	sent := k.sessions[sessionID]
	gate := k.blockReadyByPlugin[pluginID]
	if !sent {
		k.sessions[sessionID] = true
	}
	k.mu.Unlock()
	if !sent {
		if gate != nil {
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return []core.BackendEvent{{Type: "stateChanged", State: "ready"}}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (k *buildBackendTestKernel) SendPluginHostNotification(_ context.Context, sessionID, method string, _ json.RawMessage) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.notified = append(k.notified, sessionID+":"+method)
	return true, nil
}

func (*buildBackendTestKernel) StopPluginBackend(context.Context, string, int) (core.PluginBackendStopReceipt, error) {
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}
func (*buildBackendTestKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}
func (*buildBackendTestKernel) CancelPluginOperation(context.Context, string, string) error {
	return nil
}

func (k *buildBackendTestKernel) startCount(pluginID string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	count := 0
	for _, id := range k.starts {
		if id == pluginID {
			count++
		}
	}
	return count
}

func (k *buildBackendTestKernel) detectCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.detectCalls
}

func (k *buildBackendTestKernel) notifyCount(pluginID string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	want := "build-backend-" + pluginID + ":lithe/host/workspace/didChangeContexts"
	count := 0
	for _, entry := range k.notified {
		if entry == want {
			count++
		}
	}
	return count
}

func installBuildBackendFixturePackage(t *testing.T, pluginRoot, pluginID, version, systemID, displayName, marker string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, pluginID, version)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{
		"schemaVersion": 0,
		"id": %q,
		"displayName": %q,
		"version": %q,
		"pluginAPIVersion": 0,
		"requires": {"backend": 0, "buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["backend.launch", "process.build", "workspace.metadata"],
		"activationEvents": ["onBuildSystem:%s"],
		"languages": [],
		"buildSystems": [{
			"id": %q,
			"displayName": %q,
			"detection": {"markers": [%q]},
			"invocation": {"executables": [{"kind": "command", "command": "mvn"}]},
			"model": {
				"source": "static",
				"file": %q,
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
	}`, pluginID, displayName, version, systemID, systemID, displayName, marker, marker)
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
}

func buildBackendFixtureHarnessWithLogger(t *testing.T, trustEveryWorkspace bool, logger *treeRecordingLog, extraPlugins ...func(pluginRoot string) string) (*harness, *buildBackendTestKernel) {
	t.Helper()
	pluginRoot := t.TempDir()
	installBuildBackendFixturePackage(t, pluginRoot, buildBackendFixturePluginID, "1.0.0", "fixture-maven", "Fixture Maven", "pom.xml")
	enabled := []string{buildBackendFixturePluginID}
	for _, add := range extraPlugins {
		if id := add(pluginRoot); id != "" {
			enabled = append(enabled, id)
		}
	}

	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	opts := Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        newBuildReloadStore(t),
	}
	if logger != nil {
		opts.Logs = logger
		opts.LogKernel = kernel
	}
	h := newHarnessWithOptions(t, opts)
	h.app.trustEveryWorkspace = trustEveryWorkspace
	for _, id := range enabled {
		if err := h.app.plugins.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	return h, kernel
}

func buildBackendFixtureHarness(t *testing.T, trustEveryWorkspace bool) (*harness, *buildBackendTestKernel) {
	t.Helper()
	return buildBackendFixtureHarnessWithLogger(t, trustEveryWorkspace, nil)
}

func TestBuildBackendActivatesOnOpenWithMarkerAndDeduplicates(t *testing.T) {
	h, kernel := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	pom := "[package]\nname = \"demo\"\n"
	writeFixture(t, root, map[string]string{
		"pom.xml":     pom,
		"sub/pom.xml": pom,
	})
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "build detection and backend activation", func() bool {
		return p.build.loaded && len(p.build.instances) == 2 &&
			kernel.startCount(buildBackendFixturePluginID) == 1 &&
			kernel.notifyCount(buildBackendFixturePluginID) >= 1
	})
	if got := kernel.startCount(buildBackendFixturePluginID); got != 1 {
		t.Fatalf("backend start count = %d, want 1", got)
	}
}

func TestBuildBackendNativeWatcherDetectsLateMarkerAndDottedDirectory(t *testing.T) {
	h, kernel := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	// Wait for initial empty detection and real native OS watch registration with panels closed.
	awaitStateWithin(t, h, 8*time.Second, "initial empty detection and native watch registration", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
			p.build.watchAttached && p.build.watchReady
	})
	if p.search.watchAttached || p.everywhere.watchAttached {
		t.Fatal("search panels should remain unattached during build-only marker watch test")
	}
	if got := kernel.startCount(buildBackendFixturePluginID); got != 0 {
		t.Fatalf("empty workspace started build backend %d times, want 0", got)
	}

	// Writing an extensionless regular file must not trigger a Core build traversal.
	beforeReadme := kernel.detectCount()
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Deliver a deterministic watch batch naming the on-disk regular file README and
	// confirm the background directory probe skips it without invoking build.detect.
	readmeSlot := &documentWatch{}
	readmeSlot.finish(&batchSearchWatch{names: []string{"README"}}, nil)
	readmeSlot.state()
	savedWatch := p.search.watch
	p.search.watch = readmeSlot
	h.app.drainProjectSearchWatch(p, readmeSlot)
	p.search.watch = savedWatch
	awaitStateWithin(t, h, 5*time.Second, "README probe settles without build detection", func() bool {
		return !p.build.markerProbeRunning && len(p.build.markerProbePending) == 0 && !p.build.markerRefreshing
	})
	if got := kernel.detectCount(); got != beforeReadme {
		t.Fatalf("extensionless regular file README triggered %d build detections, want 0", got-beforeReadme)
	}

	// Create pom.xml on disk and rely on the real native OS watcher (no synthetic watch swap).
	pom := "[package]\nname = \"late-demo\"\n"
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte(pom), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 8*time.Second, "native watcher late marker activation", func() bool {
		return len(p.build.instances) == 1 &&
			p.build.instances[0].Root == "." &&
			kernel.startCount(buildBackendFixturePluginID) == 1 &&
			kernel.notifyCount(buildBackendFixturePluginID) >= 1
	})

	// Move a populated dotted directory (module.v2) into the workspace in one atomic rename.
	staging := t.TempDir()
	stagedDir := filepath.Join(staging, "module.v2")
	if err := os.MkdirAll(stagedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedDir, "pom.xml"), []byte("[package]\nname = \"dotted\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	movedIn := filepath.Join(root, "module.v2")
	if err := os.Rename(stagedDir, movedIn); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 8*time.Second, "native watcher detects moved-in dotted directory", func() bool {
		return len(p.build.instances) == 2 && !p.build.markerRefreshing
	})

	// Move the dotted directory back out; tracked-root matching must remove it even if only module.v2 is reported.
	movedOut := filepath.Join(staging, "module.v2-removed")
	if err := os.Rename(movedIn, movedOut); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 8*time.Second, "native watcher removes deleted dotted directory", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].Root == "." && !p.build.markerRefreshing
	})
}

func TestBuildBackendWaitsForWorkspaceTrustInSafeMode(t *testing.T) {
	h, kernel := buildBackendFixtureHarness(t, false)
	dir := trustFolder(t, "untrusted-maven")
	writeFixture(t, dir, map[string]string{
		"pom.xml": "[package]\nname = \"safe-demo\"\n",
	})

	openAsking(t, h, dir)
	h.clickShared("desktop.trust.previewSafeMode")
	p := awaitOpened(t, h, dir)
	if !p.safeMode() {
		t.Fatal("project did not open in safe mode")
	}

	awaitStateWithin(t, h, 8*time.Second, "safe mode build detection", func() bool {
		return p.build.loaded && !p.build.loading && len(p.build.instances) == 1
	})
	h.settle()
	if got := kernel.startCount(buildBackendFixturePluginID); got != 0 {
		t.Fatalf("safe mode started build backend %d times, want 0", got)
	}

	h.app.post(func(a *App) {
		a.applyProjectTrust(p, true)
	})
	awaitStateWithin(t, h, 8*time.Second, "trusted build backend activation", func() bool {
		return !p.safeMode() &&
			kernel.startCount(buildBackendFixturePluginID) == 1 &&
			kernel.notifyCount(buildBackendFixturePluginID) >= 1
	})
}

func TestBuildMarkerRefreshNotWedgedByConcurrentFullReload(t *testing.T) {
	h, kernel := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "initial empty detection", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing
	})

	// Block the next DetectBuildSystems call (the marker refresh) while triggering a full reload.
	markerRefreshEntered := make(chan struct{}, 1)
	releaseMarkerRefresh := make(chan struct{})
	var blockedOnce sync.Once
	kernel.mu.Lock()
	kernel.onDetect = func(ctx context.Context, _ int) {
		blockedOnce.Do(func() {
			markerRefreshEntered <- struct{}{}
			select {
			case <-releaseMarkerRefresh:
			case <-ctx.Done():
			}
		})
	}
	kernel.mu.Unlock()

	h.app.refreshBuildMarkers(p)
	select {
	case <-markerRefreshEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("marker refresh did not reach DetectBuildSystems")
	}
	if !p.build.markerRefreshing {
		t.Fatal("expected markerRefreshing to be true while blocked")
	}

	// A full reload overtakes the in-flight marker refresh and advances generation.
	h.app.requestBuildReload(p)
	close(releaseMarkerRefresh)
	awaitStateWithin(t, h, 8*time.Second, "full reload settles after overtaking marker refresh", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing
	})

	// Clear hook and confirm a subsequent marker refresh is NOT wedged.
	kernel.mu.Lock()
	kernel.onDetect = nil
	kernel.mu.Unlock()
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte("[package]\nname = \"after-reload\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: []string{"pom.xml"}}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, slot)

	awaitStateWithin(t, h, 8*time.Second, "subsequent marker refresh succeeds after full reload", func() bool {
		return len(p.build.instances) == 1 && !p.build.markerRefreshing &&
			kernel.startCount(buildBackendFixturePluginID) == 1
	})
}

func TestBuildMarkerRefreshAppliesExternalStaticModelEditsAndErrors(t *testing.T) {
	h, _ := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"pom.xml": "[package]\nname = \"v1\"\n",
	})
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "initial static model v1", func() bool {
		return p.build.loaded && len(p.build.instances) == 1 &&
			p.build.instances[0].modelLoaded &&
			len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v1"
	})
	deliverMarkerEvent := func(names ...string) {
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		p.search.watchReady, p.search.watchAvailable = true, true
		h.app.drainProjectSearchWatch(p, slot)
	}

	// No-op marker event with unchanged file keeps modelVersion intact.
	p.build.instances[0].modelVersion = 42
	deliverMarkerEvent("pom.xml")
	awaitStateWithin(t, h, 5*time.Second, "unchanged static marker refresh idle", func() bool {
		return !p.build.markerRefreshing && !p.build.loading
	})
	if p.build.instances[0].modelVersion != 42 {
		t.Fatalf("unchanged marker reset modelVersion = %d, want 42", p.build.instances[0].modelVersion)
	}

	// External edit changing the static model updates decoded model and advances modelVersion.
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte("[package]\nname = \"v2\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliverMarkerEvent("pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "updated static model v2", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 1 &&
			p.build.instances[0].modelLoaded &&
			len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v2"
	})
	if p.build.instances[0].modelVersion != 43 {
		t.Fatalf("updated static modelVersion = %d, want 43", p.build.instances[0].modelVersion)
	}

	// External invalid edit surfaces modelError and clears modelLoaded instead of preserving stale v2.
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte("[package\nbroken"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliverMarkerEvent("pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "broken static model error applied", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 1 &&
			!p.build.instances[0].modelLoaded && p.build.instances[0].modelError != ""
	})

	// External fix recovers the static model and clears modelError.
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte("[package]\nname = \"v3\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliverMarkerEvent("pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "recovered static model v3", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 1 &&
			p.build.instances[0].modelLoaded && p.build.instances[0].modelError == "" &&
			len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v3"
	})
}

func TestBuildMarkerRefreshPreservesSelectionPendingOptionsAndFencesStaleModel(t *testing.T) {
	h, _ := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"z/pom.xml": "[package]\nname = \"zeta\"\n",
	})
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "initial z instance", func() bool {
		return p.build.loaded && len(p.build.instances) == 1 && p.build.instances[0].Root == "z"
	})

	// Select z and attach surviving runtime state (modelVersion, modelError, discovered tests).
	zID := p.build.instances[0].ID
	p.build.selected = 0
	p.build.projectID = p.build.instances[0].Model.Projects[0].ID
	p.build.targetID = "target-z"
	p.build.instances[0].modelVersion = 7
	p.build.instances[0].modelLoading = true
	p.build.discovered = map[string]*buildDiscoveredTests{
		zID: {pluginID: buildBackendFixturePluginID},
	}

	// Add a/pom.xml which sorts before z/pom.xml.
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "pom.xml"), []byte("[package]\nname = \"alpha\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: []string{"a/pom.xml"}}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, slot)

	awaitStateWithin(t, h, 8*time.Second, "both a and z instances detected", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 2
	})
	if p.build.instances[0].Root != "a" || p.build.instances[1].Root != "z" {
		t.Fatalf("instances order = [%s, %s], want [a, z]", p.build.instances[0].Root, p.build.instances[1].Root)
	}
	if p.build.selected != 1 {
		t.Fatalf("selected = %d, want 1 (kept z by identity)", p.build.selected)
	}
	if p.build.targetID != "target-z" {
		t.Fatalf("targetID = %q, want target-z preserved", p.build.targetID)
	}
	if !p.build.instances[1].modelLoading || p.build.instances[1].modelVersion != 7 {
		t.Fatalf("surviving instance lost runtime state: loading=%v version=%d", p.build.instances[1].modelLoading, p.build.instances[1].modelVersion)
	}
	p.build.instances[1].modelLoading = false

	// Stale completion with mismatched owner version is fenced and ignored.
	staleID := buildInstanceIdentity{
		id:            zID,
		pluginID:      buildBackendFixturePluginID,
		version:       "0.9.0",
		buildSystemID: "fixture-maven",
		modelLoadSeq:  p.build.instances[1].modelLoadSeq,
		strict:        true,
	}
	h.app.finishBuildModelFor(p, staleID, core.BuildModel{Projects: []core.BuildProject{{ID: "stale", Name: "stale"}}}, nil)
	if p.build.instances[1].Model.Projects[0].Name != "zeta" {
		t.Fatalf("stale model completion overwrote instance model: %+v", p.build.instances[1].Model)
	}

	// Removing z clears dependent selection and revokes z's discovered tests.
	if err := os.Remove(filepath.Join(root, "z", "pom.xml")); err != nil {
		t.Fatal(err)
	}
	delSlot := &documentWatch{}
	delSlot.finish(&batchSearchWatch{names: []string{"z/pom.xml"}}, nil)
	delSlot.state()
	replaceSearchWatchForTest(p, delSlot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, delSlot)

	awaitStateWithin(t, h, 8*time.Second, "z removed", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 1 && p.build.instances[0].Root == "a"
	})
	if p.build.selected != 0 || p.build.projectID != "" || p.build.targetID != "" || p.build.taskID != "" {
		t.Fatalf("selection after removing selected instance = (%d, %q, %q, %q), want (0, \"\", \"\", \"\")",
			p.build.selected, p.build.projectID, p.build.targetID, p.build.taskID)
	}
	if _, stillExists := p.build.discovered[zID]; stillExists {
		t.Fatalf("discovered tests for removed instance %s were not revoked", zID)
	}
}

func TestBuildBackendActivationCancellationTimeoutAndErrorFiltering(t *testing.T) {
	// 1. resolveBuildBackendTargets rejects invalid index/plugin mismatches instead of leaving Version empty.
	plugins := []pluginservice.BuildPlugin{{PluginID: "p1", Version: "1.2.3"}}
	targets := resolveBuildBackendTargets(plugins, []core.BuildBackendActivation{
		{Index: 0, PluginID: "p1", BuildSystemIDs: []string{"maven"}},
		{Index: 0, PluginID: "other", BuildSystemIDs: []string{"cargo"}},
		{Index: 5, PluginID: "p1", BuildSystemIDs: []string{"maven"}},
		{Index: -1, PluginID: "p1", BuildSystemIDs: []string{"maven"}},
	})
	if len(targets) != 1 || targets[0].PluginID != "p1" || targets[0].Version != "1.2.3" {
		t.Fatalf("resolved targets = %+v, want only p1@1.2.3", targets)
	}

	// 2. filterBuildBackendActivationError strips benign outcomes while preserving timeouts, crashes, and mixed causes.
	ioErr := errors.New("disk read failed")
	crashErr := fmt.Errorf("p2: %w", pluginservice.ErrBackendUnavailable)
	if got := filterBuildBackendActivationError(errors.Join(context.Canceled, pluginservice.ErrContextExpired, fmt.Errorf("p1: %w", pluginservice.ErrBackendSuperseded))); got != nil {
		t.Fatalf("benign joined errors = %v, want nil", got)
	}
	if got := filterBuildBackendActivationError(fmt.Errorf("p1: %w", context.DeadlineExceeded)); !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("deadline error = %v, want DeadlineExceeded preserved", got)
	}
	if got := filterBuildBackendActivationError(errors.Join(fmt.Errorf("p1: %w", context.Canceled), crashErr)); !errors.Is(got, pluginservice.ErrBackendUnavailable) || errors.Is(got, context.Canceled) {
		t.Fatalf("mixed cancel+crash = %v, want only crash preserved", got)
	}
	if got := filterBuildBackendActivationError(fmt.Errorf("p1: %w", errors.Join(pluginservice.ErrBackendSuperseded, ioErr))); !errors.Is(got, ioErr) || errors.Is(got, pluginservice.ErrBackendSuperseded) {
		t.Fatalf("wrapped superseded+ioErr = %v, want ioErr preserved", got)
	}

	// 3. Removing the last target cancels an in-flight multi-plugin activation before the second plugin starts.
	logger := &treeRecordingLog{}
	h, kernel := buildBackendFixtureHarnessWithLogger(t, true, logger, func(pluginRoot string) string {
		installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")
		return buildBackendSecondFixturePluginID
	})
	firstEntered := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	kernel.mu.Lock()
	kernel.blockReadyByPlugin = map[string]chan struct{}{
		buildBackendFixturePluginID: releaseFirst,
	}
	kernel.onStartBackend = func(_ context.Context, pluginID string) error {
		if pluginID == buildBackendFixturePluginID {
			select {
			case firstEntered <- struct{}{}:
			default:
			}
		}
		return nil
	}
	kernel.mu.Unlock()

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"pom.xml":    "[package]\nname = \"m\"\n",
		"Cargo.toml": "[package]\nname = \"c\"\n",
	})
	h.open(root)
	p := h.app.project

	select {
	case <-firstEntered:
	case <-time.After(8 * time.Second):
		t.Fatal("first plugin activation did not start")
	}

	// Remove both markers while the first plugin is still initializing; the empty target set must cancel the batch.
	if err := os.Remove(filepath.Join(root, "pom.xml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "Cargo.toml")); err != nil {
		t.Fatal(err)
	}
	rmSlot := &documentWatch{}
	rmSlot.finish(&batchSearchWatch{names: []string{"pom.xml", "Cargo.toml"}}, nil)
	rmSlot.state()
	replaceSearchWatchForTest(p, rmSlot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, rmSlot)

	awaitStateWithin(t, h, 8*time.Second, "empty targets cancel in-flight activation", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 0 && len(p.build.backendTargets) == 0 && p.build.backendActivationCancel == nil
	})
	close(releaseFirst)
	h.settle()
	if got := kernel.startCount(buildBackendSecondFixturePluginID); got != 0 {
		t.Fatalf("second plugin started %d times after targets became empty, want 0", got)
	}

	// 4. Timeout during activation is logged via backgroundFailed (not swallowed as context.Canceled).
	prevTimeout := buildBackendActivationTimeout
	buildBackendActivationTimeout = 80 * time.Millisecond
	t.Cleanup(func() { buildBackendActivationTimeout = prevTimeout })

	neverReady := make(chan struct{})
	t.Cleanup(func() { close(neverReady) })
	kernel.mu.Lock()
	kernel.onStartBackend = nil
	kernel.blockReadyByPlugin = map[string]chan struct{}{
		buildBackendFixturePluginID: neverReady,
	}
	kernel.mu.Unlock()
	// Detach any prior session so the next activation must initialize again and hit the timeout.
	h.app.plugins.Host.Stop(buildBackendFixturePluginID)

	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte("[package]\nname = \"timeout\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	toSlot := &documentWatch{}
	toSlot.finish(&batchSearchWatch{names: []string{"pom.xml"}}, nil)
	toSlot.state()
	replaceSearchWatchForTest(p, toSlot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, toSlot)

	awaitStateWithin(t, h, 8*time.Second, "activation timeout logged as backgroundFailed", func() bool {
		for _, event := range loggedEvents(logger, backgroundFailedEvent) {
			if event.Fields["operation"] == "plugin_backend_start" {
				return true
			}
		}
		return false
	})

	// 5. Watch registration failure logs build_marker_watch once, releases failed slot, and recovers on sync.
	p.search.watchAttached, p.everywhere.watchAttached, p.tree.recursiveWatch = false, false, false
	p.build.watchAttached = true
	p.build.watchErrorReported = false
	failSlot := &documentWatch{}
	failSlot.finish(nil, errors.New("watch limit reached"))
	replaceSearchWatchForTest(p, failSlot)
	h.app.drainProjectSearchWatch(p, failSlot)
	if p.search.watch != nil {
		t.Fatal("failed sole-consumer watch slot was not released")
	}
	watchFails := 0
	for _, event := range loggedEvents(logger, backgroundFailedEvent) {
		if event.Fields["operation"] == "build_marker_watch" {
			watchFails++
		}
	}
	if watchFails != 1 {
		t.Fatalf("build_marker_watch logged %d times, want 1", watchFails)
	}
	// A subsequent syncBuildMarkerWatch retries starting the watch when build is sole consumer.
	h.app.syncBuildMarkerWatch(p)
	if p.search.watch == nil {
		t.Fatal("syncBuildMarkerWatch did not restart watch after failed slot release")
	}

	// When an interactive consumer owns a failed shared slot, syncBuildMarkerWatch does NOT tear it down.
	p.tree.recursiveWatch = true
	sharedFailed := &documentWatch{}
	sharedFailed.finish(nil, errors.New("shared watch failed"))
	sharedFailed.state()
	replaceSearchWatchForTest(p, sharedFailed)
	p.search.watchReady, p.search.watchAvailable = true, false
	h.app.syncBuildMarkerWatch(p)
	if p.search.watch != sharedFailed {
		t.Fatal("syncBuildMarkerWatch tore down a failed shared watch slot owned by an interactive consumer")
	}
	p.tree.recursiveWatch = false

	// 6. invalidateBuild preserves monotonic backendActivationSeq so stale callbacks cannot clear new handles.
	seqBefore := p.build.backendActivationSeq
	h.app.invalidateBuild(p)
	if p.build.backendActivationSeq <= seqBefore {
		t.Fatalf("invalidateBuild reset backendActivationSeq: before=%d after=%d", seqBefore, p.build.backendActivationSeq)
	}

	// 7. Pure context.Canceled in finishBuildMarkerRefresh is not logged as backgroundFailed.
	beforeRefreshLogs := 0
	for _, event := range loggedEvents(logger, backgroundFailedEvent) {
		if event.Fields["operation"] == "build_marker_refresh" {
			beforeRefreshLogs++
		}
	}
	p.build.loaded = true
	p.build.markerRefreshing = true
	p.build.markerRefreshSeq++
	h.app.finishBuildMarkerRefresh(p, p.build.generation, p.build.markerRefreshSeq, nil, nil, false, buildDetectionSnapshot{}, context.Canceled)
	afterRefreshLogs := 0
	for _, event := range loggedEvents(logger, backgroundFailedEvent) {
		if event.Fields["operation"] == "build_marker_refresh" {
			afterRefreshLogs++
		}
	}
	if afterRefreshLogs != beforeRefreshLogs {
		t.Fatalf("pure context.Canceled logged build_marker_refresh: before=%d after=%d", beforeRefreshLogs, afterRefreshLogs)
	}
}

func TestBuildBackendWatchCoalescesWhileRefreshingAndHandlesResync(t *testing.T) {
	h, kernel := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "initial empty detection", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing
	})

	// Resync clears watchReady and triggers a follow-up refresh once replacement watch is ready.
	p.build.watchReady = true
	resyncSlot := &documentWatch{}
	resyncSlot.finish(&lostSearchWatch{}, nil)
	resyncSlot.state()
	replaceSearchWatchForTest(p, resyncSlot)
	h.app.drainProjectSearchWatch(p, resyncSlot)
	if p.build.watchReady {
		t.Fatal("watchReady was not cleared on resync")
	}

	// Marker created during the resync window is detected once the replacement watch becomes ready.
	pom := "[package]\nname = \"resync-demo\"\n"
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte(pom), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 8*time.Second, "resync replacement watch activation", func() bool {
		return len(p.build.instances) == 1 &&
			kernel.startCount(buildBackendFixturePluginID) == 1 &&
			kernel.notifyCount(buildBackendFixturePluginID) >= 1
	})

	// Channel-controlled coalescing: a second marker change arriving while a refresh is in flight
	// sets markerRefreshPending and runs exactly one follow-up refresh after the first completes.
	firstEntered := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	release := sync.OnceFunc(func() { close(releaseFirst) })
	t.Cleanup(release)
	var blockOnce sync.Once
	kernel.mu.Lock()
	kernel.onDetect = func(ctx context.Context, _ int) {
		blockOnce.Do(func() {
			firstEntered <- struct{}{}
			select {
			case <-releaseFirst:
			case <-ctx.Done():
			}
		})
	}
	kernel.mu.Unlock()

	h.app.refreshBuildMarkers(p)
	// A refresh left by the resync must be able to publish before the queued refresh starts.
	awaitValueWithin(t, h, 5*time.Second, firstEntered, "in-flight marker refresh start")
	// Write a second marker and trigger a watch event while the first refresh is blocked.
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "pom.xml"), []byte("[package]\nname = \"sub\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.refreshBuildMarkers(p)
	if !p.build.markerRefreshPending {
		t.Fatal("in-flight marker refresh did not coalesce pending refresh")
	}
	release()
	awaitStateWithin(t, h, 8*time.Second, "coalesced follow-up refresh picks up sub/pom.xml", func() bool {
		return !p.build.markerRefreshing && !p.build.markerRefreshPending && len(p.build.instances) == 2
	})
}

func installBuildBackendWithOptionsPackage(t *testing.T, pluginRoot string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, buildBackendFixturePluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-backend",
		"displayName": "Build Backend Options Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"backend": 0, "buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["backend.launch", "process.build", "workspace.metadata"],
		"activationEvents": ["onBuildSystem:fixture-maven"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture-maven",
			"displayName": "Fixture Maven",
			"detection": {"markers": ["pom.xml"]},
			"invocation": {
				"executables": [{"kind": "command", "command": "mvn"}],
				"globalArguments": ["${optionArguments:profiles}"]
			},
			"options": [{
				"id": "profiles",
				"displayName": "Profiles",
				"kind": "multiSelect",
				"choicesFromModel": true,
				"allowCustom": true,
				"excludePrefix": "-",
				"presentation": "tree",
				"arguments": ["-P", "${value}"]
			}],
			"model": {
				"source": "static",
				"file": "pom.xml",
				"decoder": "toml",
				"map": {
					"projects": [{
						"each": "/package",
						"name": "/name"
					}],
					"optionValues": {"profiles": {"each": "/profiles/*", "value": "@key"}},
					"optionDefaults": {"profiles": {"each": "/defaultProfiles/*", "value": "@key"}}
				}
			}
		}],
		"backend": {
			"launch": {"kind": "packaged", "path": "bin/backend"}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
}

func TestBuildMarkerRefreshPreservesPersistedPendingOptions(t *testing.T) {
	pluginRoot := t.TempDir()
	installBuildBackendWithOptionsPackage(t, pluginRoot)
	kernel := &buildBackendTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        newBuildReloadStore(t),
	})
	h.app.trustEveryWorkspace = true
	if err := h.app.plugins.Manager.SetEnabled(buildBackendFixturePluginID, true); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	pomContent := func(name string) string {
		return fmt.Sprintf("[package]\nname = %q\n\n[profiles]\ndev = true\nprod = false\n\n[defaultProfiles]\ndev = true\n", name)
	}
	writeFixture(t, root, map[string]string{
		"pom.xml": pomContent("v1"),
	})
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "initial static instance with options", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing && p.build.watchReady && len(p.build.instances) == 1 && p.build.instances[0].modelLoaded
	})
	p.build.instances[0].Model.OptionSelection = &core.BuildModelOptionSelection{
		Fingerprint:   p.build.instances[0].OptionFingerprint,
		ActiveChoices: map[string][]string{"profiles": {"dev"}},
	}

	// Persist a real option toggle through toggleBuildTreeOptionChoice -> buildprefs.UpdateLocal.
	h.app.toggleBuildTreeOptionChoice(p, 0, "profiles", "prod")
	awaitStateWithin(t, h, 8*time.Second, "optionSaving finishes", func() bool {
		return !p.build.optionSaving
	})
	if len(p.build.instances) != 1 || p.build.instances[0].pendingOptions == nil {
		t.Fatalf("after toggle: instances=%d pending=%+v options=%+v optionValues=%+v failed=%q status=%q",
			len(p.build.instances), p.build.instances[0].pendingOptions, p.build.instances[0].Options,
			p.build.instances[0].Model.OptionValues, p.build.failed, p.build.status)
	}
	if len(p.build.instances[0].Options["profiles"]) != 0 {
		t.Fatalf("pending option was prematurely applied before refresh: %s", string(p.build.instances[0].Options["profiles"]))
	}
	p.build.instances[0].modelVersion = 15

	deliver := func(names ...string) {
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		p.search.watchReady, p.search.watchAvailable = true, true
		h.app.drainProjectSearchWatch(p, slot)
	}

	// 1. Adding a sibling marker triggers reconcileBuildMarkerInstances, which must keep
	//    applied Options and persisted pendingOptions intact without auto-applying.
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "pom.xml"), []byte(pomContent("sub")), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("sub/pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "sibling detected while preserving persisted pendingOptions", func() bool {
		return !p.build.markerRefreshing && len(p.build.instances) == 2
	})
	if p.build.instances[0].pendingOptions == nil {
		t.Fatal("marker refresh destroyed persisted pendingOptions on root instance")
	}
	if len(p.build.instances[0].Options["profiles"]) != 0 {
		t.Fatalf("marker refresh auto-applied unconfirmed options: %s", string(p.build.instances[0].Options["profiles"]))
	}
	if p.build.instances[0].modelVersion != 15 {
		t.Fatalf("root modelVersion = %d, want 15 preserved across sibling addition", p.build.instances[0].modelVersion)
	}

	// 2. Externally editing root pom.xml while pendingOptions != nil re-decodes with applied options
	//    and still does NOT commit pendingOptions.
	if err := os.WriteFile(filepath.Join(root, "pom.xml"), []byte(pomContent("v2")), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "root static model updated with applied options only", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading &&
			p.build.instances[0].modelLoaded &&
			len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v2"
	})
	if p.build.instances[0].pendingOptions == nil || len(p.build.instances[0].Options["profiles"]) != 0 {
		t.Fatalf("external marker edit auto-applied pendingOptions: pending=%v options=%s", p.build.instances[0].pendingOptions, string(p.build.instances[0].Options["profiles"]))
	}

	// 3. Explicit reloadBuildModel commits pendingOptions.
	h.app.reloadBuildModel(p, 0)
	awaitStateWithin(t, h, 8*time.Second, "explicit reload commits pendingOptions", func() bool {
		return !p.build.instances[0].modelLoading && p.build.instances[0].pendingOptions == nil
	})
	if got := string(p.build.instances[0].Options["profiles"]); got != `["prod"]` {
		t.Fatalf("applied profiles after explicit reload = %s, want [\"prod\"]", got)
	}
}

func installOutermostToolBackendPackage(t *testing.T, pluginRoot string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, buildBackendToolFixturePluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-backend-tool",
		"displayName": "Outermost Tool Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"backend": 0, "buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["backend.launch", "process.build", "workspace.metadata"],
		"activationEvents": ["onBuildSystem:fixture-reactor"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture-reactor",
			"displayName": "Fixture Reactor",
			"detection": {
				"markers": ["settings.gradle.kts", "build.gradle.kts"],
				"nesting": "outermost"
			},
			"invocation": {
				"executables": [{"kind": "command", "command": "gradle"}],
				"globalArguments": ["${optionArguments:profiles}"]
			},
			"options": [{
				"id": "profiles",
				"displayName": "Profiles",
				"kind": "multiSelect",
				"choicesFromModel": true,
				"allowCustom": true,
				"excludePrefix": "-",
				"presentation": "tree",
				"arguments": ["-P", "${value}"]
			}],
			"model": {
				"source": "command",
				"arguments": ["model", "${outputFile}"],
				"output": "outputFile",
				"decoder": "litheBuildModel",
				"executesProjectCode": true,
				"mayUseNetwork": false
			}
		}],
		"backend": {
			"launch": {"kind": "packaged", "path": "bin/backend"}
		}
	}`
	if _, err := core.NewClient().ValidatePluginManifest(t.Context(), json.RawMessage(manifest), map[string][]int{"backend": {0}, "buildSystems": {0}}); err != nil {
		t.Fatalf("invalid outermost tool test manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, filepath.Join(dir, "bin", "backend"))
}

func TestBuildMarkerRefreshReloadsOutermostToolModelAndHandlesResyncOverflowAndSafeMode(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)
	installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")

	planned := make(chan core.BuildPlanRequest, 16)
	var blockNextPlan sync.Mutex
	var planGate chan struct{}
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
			planned <- request
			blockNextPlan.Lock()
			gate := planGate
			blockNextPlan.Unlock()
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
	for _, id := range []string{buildBackendToolFixturePluginID, buildBackendSecondFixturePluginID} {
		if err := h.app.plugins.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"settings.gradle.kts":  "rootProject.name = \"demo\"\n",
		"app/build.gradle.kts": "// module\n",
		"side/Cargo.toml":      "[package]\nname = \"side\"\n",
	})
	h.open(root)
	p := h.app.project

	awaitPlanned := func(what string) core.BuildPlanRequest {
		t.Helper()
		var req core.BuildPlanRequest
		awaitStateWithin(t, h, 8*time.Second, what, func() bool {
			select {
			case req = <-planned:
				return true
			default:
				return false
			}
		})
		return req
	}

	// Wait for initial detection + initial tool model plan + watch ready.
	awaitStateWithin(t, h, 8*time.Second, "initial outermost detection loaded", func() bool {
		return p.build.loaded && !p.build.loading
	})
	if len(p.build.instances) != 2 {
		t.Fatalf("detected instances = %d (%+v), systems = %+v, failed = %q, status = %q",
			len(p.build.instances), p.build.instances, p.build.systems, p.build.failed, p.build.status)
	}
	awaitPlanned("initial tool model load reaches PlanBuildModel")
	awaitStateWithin(t, h, 8*time.Second, "initial outermost detection settled", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
			p.build.watchReady && len(p.build.instances) == 2
	})
	// Normal project-open watchJustReady must NOT trigger a second redundant model sync.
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
	if extra := drainPlanned(); extra != 0 {
		t.Fatalf("initial watchJustReady caused %d redundant tool model reloads, want 0", extra)
	}

	reactorIdx := -1
	cargoIdx := -1
	for i, inst := range p.build.instances {
		if inst.BuildSystemID == "fixture-reactor" {
			reactorIdx = i
		}
		if inst.BuildSystemID == "fixture-cargo" {
			cargoIdx = i
		}
	}
	if reactorIdx < 0 || cargoIdx < 0 {
		t.Fatalf("missing expected instances: %+v", p.build.instances)
	}
	// Mark reactor as loaded with a module root, persist a real pendingOptions toggle, and set sentinel version on sibling Cargo.
	awaitStateWithin(t, h, 8*time.Second, "initial reactor load finished", func() bool {
		return !p.build.instances[reactorIdx].modelLoading
	})
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	p.build.instances[reactorIdx].Model = core.BuildModel{
		Projects:       []core.BuildProject{{ID: "mod", Name: "module.v2", Path: "module.v2"}},
		OptionValues:   map[string][]string{"profiles": {"dev", "prod"}},
		OptionDefaults: map[string][]string{"profiles": {"dev"}},
		OptionSelection: &core.BuildModelOptionSelection{
			Fingerprint:   p.build.instances[reactorIdx].OptionFingerprint,
			ActiveChoices: map[string][]string{"profiles": {"dev"}},
		},
	}
	p.tree.changeModuleRoots(p.build.instances[reactorIdx].Model.Projects, 1)
	h.app.toggleBuildTreeOptionChoice(p, reactorIdx, "profiles", "prod")
	awaitStateWithin(t, h, 8*time.Second, "reactor option persisted as pendingOptions", func() bool {
		return !p.build.optionSaving && p.build.instances[reactorIdx].pendingOptions != nil
	})
	p.build.instances[cargoIdx].modelVersion = 99

	deliver := func(names ...string) {
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		p.search.watchReady, p.search.watchAvailable = true, true
		h.app.drainProjectSearchWatch(p, slot)
	}

	// 1. Editing a nested outermost submodule marker (app/build.gradle.kts) reloads ONLY the
	//    outermost reactor instance while keeping persisted pendingOptions and sibling Cargo intact.
	deliver("app/build.gradle.kts")
	req := awaitPlanned("nested outermost submodule edit reloads tool-backed model")
	if req.Root != "." {
		t.Fatalf("submodule edit reloaded root %q, want \".\"", req.Root)
	}
	if len(req.Options["profiles"]) != 0 {
		t.Fatalf("submodule reload used unconfirmed pendingOptions: %s", string(req.Options["profiles"]))
	}
	awaitStateWithin(t, h, 8*time.Second, "submodule reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[reactorIdx].modelLoading
	})
	if p.build.instances[reactorIdx].pendingOptions == nil || len(p.build.instances[reactorIdx].Options["profiles"]) != 0 {
		t.Fatalf("submodule marker reload lost or applied reactor pendingOptions: pending=%v options=%s",
			p.build.instances[reactorIdx].pendingOptions, string(p.build.instances[reactorIdx].Options["profiles"]))
	}
	if p.build.instances[cargoIdx].modelVersion != 99 {
		t.Fatalf("sibling Cargo modelVersion = %d, want 99 untouched", p.build.instances[cargoIdx].modelVersion)
	}

	// 2. Deleting a known outermost module directory (tracked in presentModuleRoots) triggers reload even
	//    when the watcher reports only the dotted directory name "module.v2".
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	p.build.instances[reactorIdx].presentModuleRoots = []string{"module.v2"}
	p.tree.changeModuleRoots([]core.BuildProject{{ID: "mod", Name: "module.v2", Path: "module.v2"}}, 1)
	deliver("module.v2")
	awaitPlanned("deleting tracked outermost module directory reloads tool model")
	awaitStateWithin(t, h, 8*time.Second, "deleted module directory reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[reactorIdx].modelLoading
	})

	// 3. Watcher Resync sets watchResyncPending and reloads cached tool models once the replacement watch is ready.
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	p.build.watchReady = true
	resyncSlot := &documentWatch{}
	resyncSlot.finish(&lostSearchWatch{}, nil)
	resyncSlot.state()
	replaceSearchWatchForTest(p, resyncSlot)
	h.app.drainProjectSearchWatch(p, resyncSlot)
	awaitPlanned("watcher resync reloads cached tool-backed model")
	awaitStateWithin(t, h, 8*time.Second, "resync reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[reactorIdx].modelLoading
	})

	// 4. Path-cap overflow (>256 changed marker paths) triggers reloadAll instead of dropping later paths.
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	overflow := make([]string, 0, buildMarkerWatchPathCap+2)
	for i := 0; i < buildMarkerWatchPathCap+1; i++ {
		overflow = append(overflow, fmt.Sprintf("unused-%d/Cargo.toml", i))
	}
	overflow = append(overflow, "app/build.gradle.kts")
	deliver(overflow...)
	awaitPlanned("marker path-cap overflow reloads affected tool-backed model")
	awaitStateWithin(t, h, 8*time.Second, "overflow reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[reactorIdx].modelLoading
	})

	// 5. An in-flight tool model load survives an unrelated marker event without being marked reloadPending.
	gate := make(chan struct{})
	blockNextPlan.Lock()
	planGate = gate
	blockNextPlan.Unlock()
	h.app.reloadAppliedBuildModel(p, reactorIdx)
	awaitPlanned("in-flight tool load starts")
	deliver("side/Cargo.toml")
	awaitStateWithin(t, h, 8*time.Second, "unrelated marker refresh finishes while tool model loads", func() bool {
		return !p.build.markerRefreshing
	})
	if !p.build.instances[reactorIdx].modelLoading || p.build.instances[reactorIdx].modelReloadPending {
		t.Fatalf("unrelated marker event disturbed in-flight tool load: loading=%v reloadPending=%v",
			p.build.instances[reactorIdx].modelLoading, p.build.instances[reactorIdx].modelReloadPending)
	}
	blockNextPlan.Lock()
	planGate = nil
	blockNextPlan.Unlock()
	close(gate)
	awaitStateWithin(t, h, 8*time.Second, "blocked tool load settles", func() bool {
		return !p.build.instances[reactorIdx].modelLoading
	})

	// 6. In safe mode, an external marker edit marks modelUntrusted without popping askToTrustProject.
	p.trust.codeAllowed.Store(false)
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	p.build.instances[reactorIdx].modelUntrusted = false
	deliver("app/build.gradle.kts")
	awaitStateWithin(t, h, 8*time.Second, "safe mode external marker edit handled", func() bool {
		return !p.build.markerRefreshing && p.build.instances[reactorIdx].modelUntrusted
	})
	if p.trust.asking {
		t.Fatal("background external marker edit in safe mode triggered modal askToTrustProject")
	}
	if extra := drainPlanned(); extra != 0 {
		t.Fatalf("safe mode external marker edit ran PlanBuildModel %d times, want 0", extra)
	}
}

func TestBuildMarkerWatchEventsDuringReloadBuildSystemsAreNotDropped(t *testing.T) {
	h, kernel := buildBackendFixtureHarness(t, true)
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	awaitStateWithin(t, h, 8*time.Second, "initial empty detection", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing && p.build.watchReady
	})

	// Block reloadBuildSystems' DetectBuildSystems while delivering both a direct marker event
	// and a dotted-directory probe candidate while p.build.loaded == false && p.build.loading == true.
	reloadEntered := make(chan struct{}, 1)
	releaseReload := make(chan struct{})
	var blockOnce sync.Once
	kernel.mu.Lock()
	kernel.onDetect = func(ctx context.Context, _ int) {
		blockOnce.Do(func() {
			reloadEntered <- struct{}{}
			select {
			case <-releaseReload:
			case <-ctx.Done():
			}
		})
	}
	kernel.mu.Unlock()

	h.app.reloadBuildSystems(p)
	select {
	case <-reloadEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("reloadBuildSystems did not reach DetectBuildSystems")
	}
	if p.build.loaded || !p.build.loading {
		t.Fatalf("expected loaded=false loading=true during reloadBuildSystems, got loaded=%v loading=%v", p.build.loaded, p.build.loading)
	}

	// Create sub/pom.xml and moved-in module.v2/pom.xml while reloadBuildSystems is blocked,
	// and deliver watch events for them while !loaded && loading.
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "pom.xml"), []byte("[package]\nname = \"sub\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "module.v2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "module.v2", "pom.xml"), []byte("[package]\nname = \"mod\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// First deliver ONLY the directory probe candidate to verify enqueueBuildMarkerDirProbe queues during !loaded && loading.
	probeSlot := &documentWatch{}
	probeSlot.finish(&batchSearchWatch{names: []string{"module.v2"}}, nil)
	probeSlot.state()
	replaceSearchWatchForTest(p, probeSlot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, probeSlot)
	if len(p.build.markerProbePending) == 0 {
		t.Fatal("watch directory probe candidate was dropped during reloadBuildSystems (!loaded && loading)")
	}

	// Also deliver a direct marker event while !loaded && loading and verify markerRefreshPending is set.
	markerSlot := &documentWatch{}
	markerSlot.finish(&batchSearchWatch{names: []string{"sub/pom.xml"}}, nil)
	markerSlot.state()
	replaceSearchWatchForTest(p, markerSlot)
	p.search.watchReady, p.search.watchAvailable = true, true
	h.app.drainProjectSearchWatch(p, markerSlot)
	if !p.build.markerRefreshPending {
		t.Fatal("direct marker watch event was dropped during reloadBuildSystems (!loaded && loading)")
	}

	close(releaseReload)
	awaitStateWithin(t, h, 8*time.Second, "deferred follow-up refresh after reloadBuildSystems detects both markers", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing &&
			!p.build.markerProbeRunning && len(p.build.instances) == 2 &&
			kernel.startCount(buildBackendFixturePluginID) == 1
	})
}

func TestBuildMarkerNativeWatcherIgnoresRoutineChildEditsInTrackedRootsAndDetectsDeletion(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)
	installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")

	planned := make(chan core.BuildPlanRequest, 16)
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
			planned <- request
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
	for _, id := range []string{buildBackendToolFixturePluginID, buildBackendSecondFixturePluginID} {
		if err := h.app.plugins.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"settings.gradle.kts":   "rootProject.name = \"demo\"\n",
		"app/Main.kt":           "fun main() {}\n",
		"services/auth/Auth.kt": "class Auth\n",
		"side/Cargo.toml":       "[package]\nname = \"side\"\n",
		"side/Main.rs":          "fn main() {}\n",
	})
	h.open(root)
	p := h.app.project

	awaitPlanned := func(what string) core.BuildPlanRequest {
		t.Helper()
		var req core.BuildPlanRequest
		awaitStateWithin(t, h, 8*time.Second, what, func() bool {
			select {
			case req = <-planned:
				return true
			default:
				return false
			}
		})
		return req
	}
	drainPlanned := func() int {
		count := 0
		for {
			select {
			case <-planned:
				count++
			default:
				return count
			}
		}
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection loaded", func() bool {
		return p.build.loaded && !p.build.loading
	})
	awaitPlanned("initial tool plan")
	awaitStateWithin(t, h, 8*time.Second, "initial native watch ready and settled", func() bool {
		return p.build.watchReady && !p.build.markerRefreshing && !p.build.markerProbeRunning &&
			len(p.build.instances) == 2 && !p.build.instances[0].modelLoading && !p.build.instances[1].modelLoading
	})

	reactorIdx := -1
	for i, inst := range p.build.instances {
		if inst.BuildSystemID == "fixture-reactor" {
			reactorIdx = i
		}
	}
	if reactorIdx < 0 {
		t.Fatalf("missing fixture-reactor instance: %+v", p.build.instances)
	}
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	p.build.instances[reactorIdx].presentModuleRoots = []string{"app", "services/auth"}
	p.tree.changeModuleRoots([]core.BuildProject{
		{ID: "app", Name: "app", Path: "app"},
		{ID: "auth", Name: "auth", Path: "services/auth"},
	}, 1)

	drainPlanned()
	beforeDetect := kernel.detectCount()

	// 1. Perform real atomic temp-file-and-rename saves and subdirectory creation inside tracked
	//    instance ("side"), tracked moduleRoot ("app"), and nested moduleRoot ("services/auth"),
	//    plus a file in the ancestor directory ("services"). On Windows, ReadDirectoryChangesW
	//    emits FILE_ACTION_MODIFIED for each parent directory ("side", "app", "services", "services/auth").
	atomicWrite := func(dir, name, content string) {
		t.Helper()
		tmp := filepath.Join(dir, "."+name+".tmp")
		dst := filepath.Join(dir, name)
		if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, dst); err != nil {
			t.Fatal(err)
		}
	}
	atomicWrite(filepath.Join(root, "side"), "Main.rs", "fn main() { println!(\"v2\"); }\n")
	atomicWrite(filepath.Join(root, "app"), "Main.kt", "fun main() { println(\"v2\") }\n")
	if err := os.MkdirAll(filepath.Join(root, "app", "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app", "src", "Foo.kt"), []byte("class Foo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "services", "notes.txt"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	atomicWrite(filepath.Join(root, "services", "auth"), "Auth.kt", "class AuthV2\n")

	// Also deliver a deterministic Windows-style ReadDirectoryChangesW parent-mtime batch
	// so non-Windows platforms exercise the exact same code path.
	savedWatch := p.search.watch
	mtimeSlot := &documentWatch{}
	mtimeSlot.finish(&batchSearchWatch{names: []string{
		"side/.Main.rs.tmp", "side", "side/Main.rs",
		"app/.Main.kt.tmp", "app", "app/Main.kt", "app/src", "app/src/Foo.kt",
		"services", "services/notes.txt", "services/auth", "services/auth/Auth.kt",
	}}, nil)
	mtimeSlot.state()
	p.search.watch = mtimeSlot
	h.app.drainProjectSearchWatch(p, mtimeSlot)
	p.search.watch = savedWatch

	awaitStateWithin(t, h, 5*time.Second, "tracked-root mtime probes settle", func() bool {
		return !p.build.markerProbeRunning && len(p.build.markerProbePending) == 0 && !p.build.markerRefreshing
	})
	// Give the real OS watcher a brief window to deliver any queued native directory events,
	// then ensure probes settle cleanly with zero spurious detections or model plans.
	h.settle()
	awaitStateWithin(t, h, 5*time.Second, "native watcher probes settle", func() bool {
		return !p.build.markerProbeRunning && len(p.build.markerProbePending) == 0 && !p.build.markerRefreshing
	})
	if got := kernel.detectCount(); got != beforeDetect {
		t.Fatalf("routine child file edits inside tracked roots triggered %d build.detect calls, want 0", got-beforeDetect)
	}
	if got := drainPlanned(); got != 0 {
		t.Fatalf("routine child file edits inside tracked roots triggered %d PlanBuildModel calls, want 0", got)
	}

	// 2. Actually deleting a tracked moduleRoot directory ("services/auth") triggers a reload via the native watcher.
	if err := os.RemoveAll(filepath.Join(root, "services", "auth")); err != nil {
		t.Fatal(err)
	}
	awaitPlanned("deleting tracked moduleRoot directory triggers tool model reload")
	awaitStateWithin(t, h, 8*time.Second, "post-module-delete reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && !p.build.instances[reactorIdx].modelLoading
	})

	// 3. Actually deleting the tracked instance directory ("side") triggers re-detection and removes it.
	if err := os.RemoveAll(filepath.Join(root, "side")); err != nil {
		t.Fatal(err)
	}
	awaitStateWithin(t, h, 8*time.Second, "deleting tracked instance directory removes instance", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && len(p.build.instances) == 1 &&
			p.build.instances[0].BuildSystemID == "fixture-reactor"
	})
}

func TestBuildReloadBuildModelWhileAppliedReloadInFlightWithPendingOptionsDoesNotWedge(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)

	planned := make(chan core.BuildPlanRequest, 16)
	var gateMu sync.Mutex
	var planGate chan struct{}
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
			// Capture the destination and its gate together before publishing.
			// An earlier plan must never be blocked by a later test phase.
			gateMu.Lock()
			out, gate := planned, planGate
			gateMu.Unlock()
			select {
			case out <- request:
			case <-ctx.Done():
				return core.BuildPlan{}, ctx.Err()
			}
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
	if err := h.app.plugins.Manager.SetEnabled(buildBackendToolFixturePluginID, true); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"settings.gradle.kts": "rootProject.name = \"demo\"\n",
	})
	h.open(root)
	p := h.app.project

	awaitPlanned := func(what string) core.BuildPlanRequest {
		t.Helper()
		var req core.BuildPlanRequest
		awaitStateWithin(t, h, 8*time.Second, what, func() bool {
			select {
			case req = <-planned:
				return true
			default:
				return false
			}
		})
		return req
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection loaded", func() bool {
		return p.build.loaded && !p.build.loading && len(p.build.instances) == 1
	})
	awaitPlanned("initial plan")
	awaitStateWithin(t, h, 8*time.Second, "initial load settled", func() bool {
		return !p.build.instances[0].modelLoading && !p.build.markerRefreshing &&
			!p.build.markerProbeRunning && p.build.watchReady
	})
	// Native marker events are covered separately. Stop them before the option
	// write so that only the explicit reloads below can initiate the next plan.
	h.app.detachBuildMarkerWatch(p)

	// Mark loaded with real model option choices and toggle a persisted choice to populate pendingOptions (fpNew).
	p.build.instances[0].modelLoaded = true
	p.build.instances[0].modelError = ""
	fpOld := p.build.instances[0].OptionFingerprint
	p.build.instances[0].Model = core.BuildModel{
		Projects:       []core.BuildProject{{ID: "root", Name: "demo", Path: "."}},
		OptionValues:   map[string][]string{"profiles": {"dev", "prod"}},
		OptionDefaults: map[string][]string{"profiles": {"dev"}},
		OptionSelection: &core.BuildModelOptionSelection{
			Fingerprint:   fpOld,
			ActiveChoices: map[string][]string{"profiles": {"dev"}},
		},
	}
	h.app.toggleBuildTreeOptionChoice(p, 0, "profiles", "prod")
	awaitStateWithin(t, h, 5*time.Second, "pendingOptions persisted", func() bool {
		return !p.build.optionSaving && p.build.instances[0].pendingOptions != nil
	})
	fpNew := p.build.instances[0].pendingOptions.OptionFingerprint
	if fpNew == fpOld {
		t.Fatalf("expected distinct pending option fingerprint, both were %q", fpOld)
	}

	// Start an applied-option reload (fpOld) blocked in flight.
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	gateMu.Lock()
	// Keep any queued startup observations out of the two manual requests.
	if extra := len(planned); extra != 0 {
		t.Logf("%d additional startup plan(s) completed before manual reload", extra)
	}
	planned = make(chan core.BuildPlanRequest, 2)
	planGate = gate
	gateMu.Unlock()
	h.app.reloadAppliedBuildModel(p, 0)
	firstReq := awaitPlanned("applied-option reload starts in flight")
	if len(firstReq.Options["profiles"]) != 0 {
		t.Fatalf("in-flight applied reload unexpectedly sent pending profiles=%s", string(firstReq.Options["profiles"]))
	}
	if !p.build.instances[0].modelLoading {
		t.Fatal("expected modelLoading == true while applied reload is blocked")
	}

	// Invoke reloadBuildModel (as workspace service build/reload does) while the fpOld reload is still in flight.
	h.app.reloadBuildModel(p, 0)
	if p.build.instances[0].pendingOptions != nil {
		t.Fatal("reloadBuildModel should commit pendingOptions")
	}
	if p.build.instances[0].OptionFingerprint != fpNew {
		t.Fatalf("OptionFingerprint = %q, want %q", p.build.instances[0].OptionFingerprint, fpNew)
	}
	if !p.build.instances[0].modelLoading || !p.build.instances[0].modelReloadPending {
		t.Fatalf("expected modelLoading=true and modelReloadPending=true, got loading=%v pending=%v",
			p.build.instances[0].modelLoading, p.build.instances[0].modelReloadPending)
	}

	// Release the first (fpOld) load: finishBuildModelFor must NOT reject it or wedge modelLoading=true;
	// it must launch the follow-up load with fpNew and settle cleanly.
	release()

	secondReq := awaitPlanned("follow-up reload after committed pendingOptions runs")
	var profiles []string
	if err := json.Unmarshal(secondReq.Options["profiles"], &profiles); err != nil || !slices.Contains(profiles, "prod") {
		t.Fatalf("follow-up reload did not carry committed profiles=[\"prod\"], got %s", string(secondReq.Options["profiles"]))
	}
	awaitStateWithin(t, h, 8*time.Second, "follow-up reload settles without wedging modelLoading", func() bool {
		return !p.build.instances[0].modelLoading && !p.build.instances[0].modelReloadPending
	})
}

func TestBuildMarkerMixedWatchBatchPreservesDirProbesAndClearsStaleFailed(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)
	installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")

	planned := make(chan core.BuildPlanRequest, 16)
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
			planned <- request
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
	for _, id := range []string{buildBackendToolFixturePluginID, buildBackendSecondFixturePluginID} {
		if err := h.app.plugins.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"settings.gradle.kts": "rootProject.name = \"demo\"\n",
		"side/Cargo.toml":     "[package]\nname = \"side\"\n",
	})
	h.open(root)
	p := h.app.project

	awaitPlanned := func(what string) {
		t.Helper()
		awaitStateWithin(t, h, 8*time.Second, what, func() bool {
			select {
			case <-planned:
				return true
			default:
				return false
			}
		})
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection loaded", func() bool {
		return p.build.loaded && !p.build.loading
	})
	awaitPlanned("initial plan")
	awaitStateWithin(t, h, 8*time.Second, "initial load settled", func() bool {
		return p.build.watchReady && !p.build.markerRefreshing && len(p.build.instances) == 2 &&
			!p.build.instances[0].modelLoading && !p.build.instances[1].modelLoading
	})

	reactorIdx := -1
	for i, inst := range p.build.instances {
		if inst.BuildSystemID == "fixture-reactor" {
			reactorIdx = i
		}
	}
	if reactorIdx < 0 {
		t.Fatalf("missing fixture-reactor instance: %+v", p.build.instances)
	}

	deliver := func(names ...string) {
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		p.search.watchReady, p.search.watchAvailable = true, true
		h.app.drainProjectSearchWatch(p, slot)
	}

	// 1. Stale p.build.failed is cleared by a subsequent clean finishBuildMarkerRefresh (R2 P3-1).
	p.build.failed = "stale partial package error"
	deliver("side/Cargo.toml")
	awaitStateWithin(t, h, 8*time.Second, "clean refresh clears stale build.failed", func() bool {
		return !p.build.markerRefreshing && p.build.failed == ""
	})

	// 2. Mixed watch batch with BOTH a directTrigger sibling marker ("side/Cargo.toml") and a newly
	//    moved-in directory ("new-sub" containing "new-sub/build.gradle.kts") must NOT drop probeCandidates (R2 P2-1).
	p.build.instances[reactorIdx].modelLoaded = true
	p.build.instances[reactorIdx].modelError = ""
	if err := os.MkdirAll(filepath.Join(root, "new-sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new-sub", "build.gradle.kts"), []byte("// new sub\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("side/Cargo.toml", "new-sub")
	awaitPlanned("mixed watch batch preserves dir probe and reloads outermost tool model")
	awaitStateWithin(t, h, 8*time.Second, "mixed batch reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && !p.build.instances[reactorIdx].modelLoading
	})
}

func TestBuildMarkerTrustRevocationDuringInFlightModelLoad(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)

	planned := make(chan core.BuildPlanRequest, 16)
	var gateMu sync.Mutex
	var planGate chan struct{}
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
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
	if err := h.app.plugins.Manager.SetEnabled(buildBackendToolFixturePluginID, true); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"settings.gradle.kts":  "rootProject.name = \"demo\"\n",
		"app/build.gradle.kts": "// module\n",
	})
	h.open(root)
	p := h.app.project

	awaitPlanned := func(what string) {
		t.Helper()
		awaitStateWithin(t, h, 8*time.Second, what, func() bool {
			select {
			case <-planned:
				return true
			default:
				return false
			}
		})
	}
	deliver := func(names ...string) {
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		replaceSearchWatchForTest(p, slot)
		p.search.watchReady, p.search.watchAvailable = true, true
		h.app.drainProjectSearchWatch(p, slot)
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection loaded", func() bool {
		return p.build.loaded && !p.build.loading && len(p.build.instances) == 1
	})
	awaitPlanned("initial plan")
	awaitStateWithin(t, h, 8*time.Second, "initial load settled", func() bool {
		return p.build.watchReady && !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})

	// Subcase A: tool load is in flight while trusted, background marker edit sets modelReloadPending,
	// then workspace trust is revoked before the in-flight load finishes.
	gate := make(chan struct{})
	gateMu.Lock()
	planGate = gate
	gateMu.Unlock()
	h.app.reloadAppliedBuildModel(p, 0)
	awaitPlanned("in-flight tool load starts")
	deliver("app/build.gradle.kts")
	awaitStateWithin(t, h, 8*time.Second, "marker refresh marks modelReloadPending", func() bool {
		return !p.build.markerRefreshing && p.build.instances[0].modelReloadPending
	})

	h.app.applyProjectTrust(p, false)
	gateMu.Lock()
	planGate = nil
	gateMu.Unlock()
	close(gate)

	awaitStateWithin(t, h, 8*time.Second, "revoked-trust in-flight load settles in safe mode", func() bool {
		return !p.build.instances[0].modelLoading && p.build.instances[0].modelUntrusted
	})
	inst := p.build.instances[0]
	if inst.modelLoaded || inst.modelReloadPending || !inst.modelStopped || !inst.modelUntrusted {
		t.Fatalf("unexpected post-revocation state: loaded=%v reloadPending=%v stopped=%v untrusted=%v",
			inst.modelLoaded, inst.modelReloadPending, inst.modelStopped, inst.modelUntrusted)
	}
	if p.trust.asking || len(h.app.prompts.queue) != 0 {
		t.Fatalf("revoked-trust superseded load popped askToTrustProject: asking=%v prompts=%d",
			p.trust.asking, len(h.app.prompts.queue))
	}

	// Re-granting trust clears modelUntrusted and triggers a fresh load.
	h.app.applyProjectTrust(p, true)
	awaitPlanned("re-granting trust loads previously untrusted model")
	awaitStateWithin(t, h, 8*time.Second, "re-trusted load settles", func() bool {
		return !p.build.instances[0].modelLoading
	})

	// Subcase B: pre-safe-mode in-flight load completes with err == nil after trust was revoked
	// and a marker refresh already called skipUntrustedModel; must not leave modelLoaded && modelStopped.
	p.build.modelLoadSeq++
	p.build.instances[0].modelLoadSeq = p.build.modelLoadSeq
	p.build.instances[0].modelLoading = true
	p.build.instances[0].modelLoaded = false
	captured := p.build.instances[0]
	h.app.applyProjectTrust(p, false)
	deliver("app/build.gradle.kts")
	awaitStateWithin(t, h, 8*time.Second, "safe-mode marker refresh marks untrusted", func() bool {
		return !p.build.markerRefreshing && p.build.instances[0].modelUntrusted
	})
	h.app.finishBuildModelFor(p, buildInstanceIdentityOf(captured), core.BuildModel{
		Projects: []core.BuildProject{{ID: "root", Name: "demo", Path: "."}},
	}, nil)
	inst = p.build.instances[0]
	if inst.modelLoaded || inst.modelLoading || !inst.modelStopped || !inst.modelUntrusted {
		t.Fatalf("pre-safe-mode nil-err completion corrupted safe-mode state: loaded=%v loading=%v stopped=%v untrusted=%v",
			inst.modelLoaded, inst.modelLoading, inst.modelStopped, inst.modelUntrusted)
	}
}

func TestBuildMarkerInEditorSaveDeduplicatesWithNativeWatcherAcrossOrderings(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)

	planned := make(chan core.BuildPlanRequest, 16)
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
			planned <- request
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
	if err := h.app.plugins.Manager.SetEnabled(buildBackendToolFixturePluginID, true); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	settingsPath := filepath.Join(root, "settings.gradle.kts")
	if err := os.WriteFile(settingsPath, []byte("rootProject.name = \"demo\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project

	drainPlanned := func() int {
		count := 0
		for {
			select {
			case <-planned:
				count++
			default:
				return count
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
	deliver := func(names ...string) {
		t.Helper()
		savedWatch := p.search.watch
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		p.search.watch = slot
		h.app.drainProjectSearchWatch(p, slot)
		p.search.watch = savedWatch
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection and watch ready", func() bool {
		return p.build.loaded && !p.build.loading && p.build.watchReady && !p.build.markerRefreshing
	})
	awaitPlanned("initial tool model load")
	awaitStateWithin(t, h, 8*time.Second, "initial tool model settles", func() bool {
		return len(p.build.instances) == 1 && !p.build.instances[0].modelLoading && !p.build.markerRefreshing
	})
	drainPlanned()

	// Ordering A (standard on Windows/Linux/macOS): real saveDocumentMode edits and writes
	// settings.gradle.kts off-thread (computing the marker fingerprint off the window thread)
	// before the watcher delivers settings.gradle.kts.
	h.app.openFile(p, settingsPath)
	awaitStateWithin(t, h, 5*time.Second, "settings.gradle.kts opened in editor", func() bool {
		d := p.docs.byPath(settingsPath)
		return d != nil && d.view != nil
	})
	doc := p.docs.byPath(settingsPath)
	sessionsBeforeA := p.build.sessions
	doc.view.SetSelection(doc.view.TextSnapshot().Len(), doc.view.TextSnapshot().Len())
	h.app.insertForTest(doc, "// save-a\n")
	h.app.saveDocument(p, doc.id)
	awaitStateWithin(t, h, 5*time.Second, "Ordering A saveDocument completes", func() bool {
		return !doc.saving && !doc.dirty()
	})
	awaitPlanned("Ordering A in-editor save sync")
	deliver("settings.gradle.kts")
	awaitStateWithin(t, h, 8*time.Second, "Ordering A watcher refresh settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	h.settle()
	awaitStateWithin(t, h, 8*time.Second, "Ordering A native watcher settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	if extra := drainPlanned(); extra != 0 {
		t.Fatalf("Ordering A triggered %d duplicate PlanBuildModel calls after in-editor save", extra)
	}
	if got := p.build.sessions - sessionsBeforeA; got != 1 {
		t.Fatalf("Ordering A created %d Run-window sync sessions, want 1", got)
	}

	stampOf := func(filePath string) (buildFileStamp, bool) {
		t.Helper()
		stamp, ok, err := fingerprintBuildMarkerFile(filePath)
		if err != nil {
			t.Fatalf("fingerprintBuildMarkerFile(%q): %v", filePath, err)
		}
		return stamp, ok
	}

	// Ordering B: watcher starts async refreshBuildMarkers before saveDocumentMode's callback runs,
	// then finishBuildMarkerRefresh lands after reloadBuildForSavedFileWithStamp already started Sync #1.
	sessionsBeforeB := p.build.sessions
	detectEntered := make(chan struct{}, 1)
	releaseDetect := make(chan struct{})
	var blockOnce sync.Once
	kernel.mu.Lock()
	kernel.onDetect = func(ctx context.Context, _ int) {
		blockOnce.Do(func() {
			detectEntered <- struct{}{}
			select {
			case <-releaseDetect:
			case <-ctx.Done():
			}
		})
	}
	kernel.mu.Unlock()
	if err := os.WriteFile(settingsPath, []byte("rootProject.name = \"demo-b\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stampB, hasStampB := stampOf(settingsPath)
	deliver("settings.gradle.kts")
	select {
	case <-detectEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("Ordering B watcher refresh did not enter DetectBuildSystems")
	}
	h.app.reloadBuildForSavedFileWithStamp(p, settingsPath, stampB, hasStampB)
	awaitPlanned("Ordering B in-editor save sync")
	close(releaseDetect)
	kernel.mu.Lock()
	kernel.onDetect = nil
	kernel.mu.Unlock()
	awaitStateWithin(t, h, 8*time.Second, "Ordering B watcher refresh settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	h.settle()
	awaitStateWithin(t, h, 8*time.Second, "Ordering B native watcher settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	if extra := drainPlanned(); extra != 0 {
		t.Fatalf("Ordering B triggered %d duplicate PlanBuildModel calls", extra)
	}
	if got := p.build.sessions - sessionsBeforeB; got != 1 {
		t.Fatalf("Ordering B created %d Run-window sync sessions, want 1", got)
	}

	// Ordering C: watcher completes refreshBuildMarkers and starts Sync #1 BEFORE saveDocumentMode's
	// callback invokes reloadBuildForSavedFileWithStamp.
	sessionsBeforeC := p.build.sessions
	if err := os.WriteFile(settingsPath, []byte("rootProject.name = \"demo-c\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stampC, hasStampC := stampOf(settingsPath)
	deliver("settings.gradle.kts")
	awaitPlanned("Ordering C watcher sync")
	awaitStateWithin(t, h, 8*time.Second, "Ordering C watcher refresh settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	h.app.reloadBuildForSavedFileWithStamp(p, settingsPath, stampC, hasStampC)
	h.settle()
	awaitStateWithin(t, h, 8*time.Second, "Ordering C post-callback settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	if extra := drainPlanned(); extra != 0 {
		t.Fatalf("Ordering C triggered %d duplicate PlanBuildModel calls when callback arrived after watcher", extra)
	}
	if got := p.build.sessions - sessionsBeforeC; got != 1 {
		t.Fatalf("Ordering C created %d Run-window sync sessions, want 1", got)
	}

	// Subsequent external edit (same byte length to also verify content-hash discrimination
	// against coarse filesystem mtime ticks) MUST trigger a fresh sync.
	sessionsBeforeExt := p.build.sessions
	if err := os.WriteFile(settingsPath, []byte("rootProject.name = \"demo-x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("settings.gradle.kts")
	awaitPlanned("subsequent external edit triggers fresh sync")
	awaitStateWithin(t, h, 8*time.Second, "external edit sync settles", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading
	})
	if got := p.build.sessions - sessionsBeforeExt; got != 1 {
		t.Fatalf("external edit created %d Run-window sync sessions, want 1", got)
	}
}

func TestBuildMarkerAbsentLinkedRootAndVirtualModuleRootAvoidReloadStormsAndDetectMaterialization(t *testing.T) {
	pluginRoot := t.TempDir()
	installOutermostToolBackendPackage(t, pluginRoot)
	installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")

	planned := make(chan core.BuildPlanRequest, 16)
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error) {
		if buildSystemID == "fixture-reactor" {
			planned <- request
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
	for _, id := range []string{buildBackendToolFixturePluginID, buildBackendSecondFixturePluginID} {
		if err := h.app.plugins.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"settings.gradle.kts":       "rootProject.name = \"demo\"\n",
		".lithe/build/options.json": `{"version":1,"systems":{},"linkedRoots":{"fixture-cargo":["vendor/sub"]}}`,
	})
	if err := os.MkdirAll(filepath.Join(root, "services"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "vendor"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project

	drainPlanned := func() int {
		count := 0
		for {
			select {
			case <-planned:
				count++
			default:
				return count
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
	deliver := func(names ...string) {
		t.Helper()
		savedWatch := p.search.watch
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		p.search.watch = slot
		h.app.drainProjectSearchWatch(p, slot)
		p.search.watch = savedWatch
	}

	awaitStateWithin(t, h, 8*time.Second, "initial detection loaded", func() bool {
		return p.build.loaded && !p.build.loading && p.build.watchReady && !p.build.markerRefreshing
	})
	awaitPlanned("initial outermost model load")
	awaitStateWithin(t, h, 8*time.Second, "initial outermost model settles", func() bool {
		return len(p.build.instances) == 1 && !p.build.instances[0].modelLoading && !p.build.markerRefreshing
	})
	// Simulate Gradle returning a virtual moduleRoot "services/auth" that does not exist on disk:
	// existingModuleRoots must omit it from presentModuleRoots while p.tree.moduleRoots records it.
	virtualProjects := []core.BuildProject{
		{ID: "root", Name: "demo", Path: "."},
		{ID: "auth", Name: "auth", Path: "services/auth"},
	}
	presentRoots, err := existingModuleRoots(root, virtualProjects)
	if err != nil {
		t.Fatalf("existingModuleRoots failed: %v", err)
	}
	if len(presentRoots) != 0 {
		t.Fatalf("expected absent virtual moduleRoot to be omitted from presentModuleRoots, got %v", presentRoots)
	}
	p.build.instances[0].modelLoaded = true
	p.build.instances[0].modelError = ""
	p.build.instances[0].presentModuleRoots = presentRoots
	p.tree.changeModuleRoots(virtualProjects, 1)
	drainPlanned()
	beforeDetect := kernel.detectCount()

	// 1. Routine Windows parent-directory mtime events on "vendor" (parent of absent linkedRoot
	//    "vendor/sub") and "services" (parent of absent virtual moduleRoot "services/auth") must
	//    NOT trigger reloadAll storms.
	if err := os.WriteFile(filepath.Join(root, "vendor", "readme.txt"), []byte("hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "services", "notes.txt"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("vendor", "vendor/readme.txt", "services", "services/notes.txt")
	awaitStateWithin(t, h, 5*time.Second, "absent linked/module root probes settle", func() bool {
		return !p.build.markerProbeRunning && len(p.build.markerProbePending) == 0 && !p.build.markerRefreshing
	})
	h.settle()
	if got := kernel.detectCount(); got != beforeDetect {
		t.Fatalf("absent linkedRoot/virtual moduleRoot caused %d spurious build.detect calls, want 0", got-beforeDetect)
	}
	if got := drainPlanned(); got != 0 {
		t.Fatalf("absent linkedRoot/virtual moduleRoot caused %d spurious PlanBuildModel calls, want 0", got)
	}

	// 2. Materializing the configured linkedRoot ("vendor/sub" with Cargo.toml) by directory move
	//    (only directory path "vendor/sub" emitted) detects the linked instance and starts its backend.
	stagedLinked := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(stagedLinked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedLinked, "Cargo.toml"), []byte("[package]\nname = \"vendor-sub\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stagedLinked, filepath.Join(root, "vendor", "sub")); err != nil {
		t.Fatal(err)
	}
	deliver("vendor/sub")
	awaitStateWithin(t, h, 8*time.Second, "materialized linkedRoot detected and backend activated", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && len(p.build.instances) == 2 &&
			kernel.startCount(buildBackendSecondFixturePluginID) == 1
	})

	// 3. Materializing the previously absent virtual moduleRoot ("services/auth" with build.gradle.kts)
	//    by directory move triggers an outermost tool model reload.
	stagedMod := filepath.Join(t.TempDir(), "auth")
	if err := os.MkdirAll(stagedMod, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedMod, "build.gradle.kts"), []byte("plugins {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(stagedMod, filepath.Join(root, "services", "auth")); err != nil {
		t.Fatal(err)
	}
	deliver("services/auth")
	awaitPlanned("materialized virtual moduleRoot reloads outermost tool model")
	awaitStateWithin(t, h, 8*time.Second, "materialized virtual moduleRoot reload settles", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && !p.build.instances[0].modelLoading
	})
}

func TestBuildMarkerMovedInDirectoryCoalescedWithChildEventAndTeamOptionsWatch(t *testing.T) {
	h, kernel := buildBackendFixtureHarnessWithLogger(t, true, nil, func(pluginRoot string) string {
		installBuildBackendFixturePackage(t, pluginRoot, buildBackendSecondFixturePluginID, "1.0.0", "fixture-cargo", "Fixture Cargo", "Cargo.toml")
		return buildBackendSecondFixturePluginID
	})
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	deliver := func(names ...string) {
		t.Helper()
		savedWatch := p.search.watch
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		p.search.watch = slot
		h.app.drainProjectSearchWatch(p, slot)
		p.search.watch = savedWatch
	}

	awaitStateWithin(t, h, 8*time.Second, "initial empty detection settled", func() bool {
		return p.build.loaded && !p.build.loading && p.build.watchReady && !p.build.markerRefreshing
	})

	// 1. Move a pre-populated untracked directory "module.v2" (containing pom.xml) into the
	//    workspace and coalesce a non-marker child event ("module.v2/.DS_Store") in the same batch.
	//    parentWithChild must still perform a shallow direct-marker probe and activate the backend.
	staged := filepath.Join(t.TempDir(), "module.v2")
	if err := os.MkdirAll(staged, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, "pom.xml"), []byte("[package]\nname = \"mod-v2\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staged, ".DS_Store"), []byte("finder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, filepath.Join(root, "module.v2")); err != nil {
		t.Fatal(err)
	}
	deliver("module.v2", "module.v2/.DS_Store")
	awaitStateWithin(t, h, 8*time.Second, "coalesced moved-in directory detected and backend activated", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && len(p.build.instances) == 1 &&
			kernel.startCount(buildBackendFixturePluginID) == 1
	})

	// 2. Routine source edit inside a non-marker directory ("app/src/main/java" + child)
	//    must NOT trigger build.detect via shallowOnly probe.
	srcDir := filepath.Join(root, "app", "src", "main", "java")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "Foo.java"), []byte("class Foo {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.settle()
	awaitStateWithin(t, h, 5*time.Second, "settle before routine source batch", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning
	})
	beforeDetect := kernel.detectCount()
	deliver("app/src/main/java", "app/src/main/java/Foo.java")
	awaitStateWithin(t, h, 5*time.Second, "routine source shallow probe settles", func() bool {
		return !p.build.markerProbeRunning && len(p.build.markerProbePending) == 0 && !p.build.markerRefreshing
	})
	if got := kernel.detectCount(); got != beforeDetect {
		t.Fatalf("routine non-marker parent+child batch triggered %d build.detect calls, want 0", got-beforeDetect)
	}

	// 3. External edit to .lithe/build/options.json (adding a linkedRoot in a dot-directory)
	//    triggers refreshBuildMarkers and activates the newly matched backend.
	if err := os.MkdirAll(filepath.Join(root, ".hidden", "cargo-sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hidden", "cargo-sub", "Cargo.toml"), []byte("[package]\nname = \"hidden-cargo\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".lithe", "build"), 0o700); err != nil {
		t.Fatal(err)
	}
	teamOptions := `{"version":1,"systems":{},"linkedRoots":{"fixture-cargo":[".hidden/cargo-sub"]}}`
	if err := os.WriteFile(filepath.Join(root, ".lithe", "build", "options.json"), []byte(teamOptions), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver(".lithe/build/options.json")
	awaitStateWithin(t, h, 8*time.Second, "team options edit activates linked Cargo backend", func() bool {
		return !p.build.markerRefreshing && !p.build.markerProbeRunning && len(p.build.instances) == 2 &&
			kernel.startCount(buildBackendSecondFixturePluginID) == 1
	})
}

func TestBuildMarkerStaticRevertAfterPendingOptionClearAndUnmatchedModelErrorLogging(t *testing.T) {
	pluginRoot := t.TempDir()
	installBuildBackendWithOptionsPackage(t, pluginRoot)

	logger := &treeRecordingLog{}
	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        newBuildReloadStore(t),
		Logs:         logger,
	})
	h.app.trustEveryWorkspace = true
	if err := h.app.plugins.Manager.SetEnabled(buildBackendFixturePluginID, true); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	markerPath := filepath.Join(root, "pom.xml")
	pomContent := func(name string) string {
		return fmt.Sprintf("[package]\nname = %q\n\n[profiles]\ndev = true\nprod = false\n\n[defaultProfiles]\ndev = true\n", name)
	}
	v1 := pomContent("v1")
	v2 := pomContent("v2")
	if err := os.WriteFile(markerPath, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project

	deliver := func(names ...string) {
		t.Helper()
		savedWatch := p.search.watch
		slot := &documentWatch{}
		slot.finish(&batchSearchWatch{names: names}, nil)
		slot.state()
		p.search.watch = slot
		h.app.drainProjectSearchWatch(p, slot)
		p.search.watch = savedWatch
	}

	awaitStateWithin(t, h, 8*time.Second, "initial static v1 loaded", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.markerRefreshing && len(p.build.instances) == 1 &&
			p.build.instances[0].modelLoaded && len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v1" && p.build.watchReady
	})
	p.build.instances[0].Model.OptionSelection = &core.BuildModelOptionSelection{
		Fingerprint:   p.build.instances[0].OptionFingerprint,
		ActiveChoices: map[string][]string{"profiles": {"dev"}},
	}

	// 1. Toggle option choice to create pendingOptions.
	h.app.toggleBuildTreeOptionChoice(p, 0, "profiles", "prod")
	awaitStateWithin(t, h, 8*time.Second, "pendingOptions persisted", func() bool {
		return !p.build.optionSaving && p.build.instances[0].pendingOptions != nil
	})

	// 2. Externally edit pom.xml to v2 -> reloadStaticBuildModelWithAppliedOptions updates Model to v2
	//    and clears stale BuildInstance.Model raw bytes.
	if err := os.WriteFile(markerPath, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "static model updated to v2 with applied options", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading &&
			p.build.instances[0].modelLoaded && len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v2"
	})

	// 3. Toggle option choice back off so pendingOptions becomes nil without running build.detect,
	//    then externally revert pom.xml back to v1 -> must NOT stay stuck at v2.
	h.app.toggleBuildTreeOptionChoice(p, 0, "profiles", "prod")
	awaitStateWithin(t, h, 8*time.Second, "pendingOptions cleared back to nil", func() bool {
		return !p.build.optionSaving && p.build.instances[0].pendingOptions == nil
	})
	if err := os.WriteFile(markerPath, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	deliver("pom.xml")
	awaitStateWithin(t, h, 8*time.Second, "static model reverted cleanly back to v1", func() bool {
		return !p.build.markerRefreshing && !p.build.instances[0].modelLoading &&
			p.build.instances[0].modelLoaded && len(p.build.instances[0].Model.Projects) == 1 &&
			p.build.instances[0].Model.Projects[0].Name == "v1"
	})

	// 4. Unmatched-identity completion in finishBuildModelFor logs non-canceled errors via
	//    plugin_model_superseded, while context.Canceled is not logged.
	beforeCount := len(loggedEvents(logger, backgroundFailedEvent))
	h.app.finishBuildModelFor(p, buildInstanceIdentity{id: "removed-instance", strict: true}, core.BuildModel{}, context.Canceled)
	if got := len(loggedEvents(logger, backgroundFailedEvent)); got != beforeCount {
		t.Fatalf("unmatched context.Canceled logged %d backgroundFailed events, want 0", got-beforeCount)
	}
	h.app.finishBuildModelFor(p, buildInstanceIdentity{id: "removed-instance", strict: true}, core.BuildModel{}, errors.New("stale provider boom"))
	afterEvents := loggedEvents(logger, backgroundFailedEvent)
	if len(afterEvents) != beforeCount+1 {
		t.Fatalf("unmatched real error logged %d backgroundFailed events, want 1", len(afterEvents)-beforeCount)
	}
	if op, _ := afterEvents[len(afterEvents)-1].Fields["operation"].(string); op != "plugin_model_superseded" {
		t.Fatalf("unmatched real error operation = %q, want plugin_model_superseded", op)
	}
}
