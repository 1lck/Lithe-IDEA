package workbench

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

type gatedEnableKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (k *gatedEnableKernel) PlanPluginLifecycle(ctx context.Context, request core.PluginLifecycleRequest) (core.PluginLifecycle, error) {
	if request.Action == core.PluginEnable {
		k.once.Do(func() { close(k.entered) })
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.PluginLifecycle{}, ctx.Err()
		}
	}
	return k.testKernel.PlanPluginLifecycle(ctx, request)
}

type gatedConfirmKernel struct {
	*testKernel
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (k *gatedConfirmKernel) PlanPluginLifecycle(ctx context.Context, request core.PluginLifecycleRequest) (core.PluginLifecycle, error) {
	if request.Action == core.PluginConfirmInstall {
		k.once.Do(func() { close(k.entered) })
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.PluginLifecycle{}, ctx.Err()
		}
	}
	return k.testKernel.PlanPluginLifecycle(ctx, request)
}

type gatedDisplacementDescribeKernel struct {
	*controllableStopBackendKernel
	gateOnSelection atomic.Bool
	entered         chan struct{}
	release         chan struct{}
	once            sync.Once
}

func (k *gatedDisplacementDescribeKernel) SelectInstalledPluginVersions(ctx context.Context, entries []core.InstalledPluginFact, includeDisabled bool) (core.InstalledPluginSelection, error) {
	if k.gateOnSelection.Load() {
		k.once.Do(func() { close(k.entered) })
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.InstalledPluginSelection{}, ctx.Err()
		}
	}
	return k.testKernel.SelectInstalledPluginVersions(ctx, entries, includeDisabled)
}

type gatedRefreshPluginStateKernel struct {
	*controllableStopBackendKernel
	gateRefresh atomic.Bool
	release     chan struct{}
}

func (k *gatedRefreshPluginStateKernel) SelectInstalledPluginVersions(ctx context.Context, entries []core.InstalledPluginFact, includeDisabled bool) (core.InstalledPluginSelection, error) {
	if includeDisabled && len(entries) > 0 && k.gateRefresh.Load() {
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.InstalledPluginSelection{}, ctx.Err()
		}
	}
	return k.controllableStopBackendKernel.SelectInstalledPluginVersions(ctx, entries, includeDisabled)
}

type controllableStopBackendKernel struct {
	*testKernel
	mu        sync.Mutex
	nextSeq   int
	sessions  map[string]bool
	stopGate  atomic.Bool
	stopFail  atomic.Bool
	stopErr   error
	stopCalls atomic.Int32
	entered   chan struct{}
	release   chan struct{}
	once      sync.Once
}

func (k *controllableStopBackendKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.sessions == nil {
		k.sessions = make(map[string]bool)
	}
	k.nextSeq++
	sessionID := fmt.Sprintf("tx-backend-%s-%d", request.PluginID, k.nextSeq)
	k.sessions[sessionID] = false
	return core.PluginBackendStarted{SessionID: sessionID}, nil
}

func (k *controllableStopBackendKernel) StartPluginLanguageServer(ctx context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	return k.StartPluginBackend(ctx, request)
}

func (k *controllableStopBackendKernel) StopPluginBackend(ctx context.Context, sessionID string, _ int) (core.PluginBackendStopReceipt, error) {
	k.stopCalls.Add(1)
	if k.stopGate.Load() {
		k.once.Do(func() { close(k.entered) })
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.PluginBackendStopReceipt{}, ctx.Err()
		}
	}
	if k.stopFail.Load() {
		return core.PluginBackendStopReceipt{State: "failed", Disposable: true}, k.stopErr
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *controllableStopBackendKernel) DestroyPluginBackend(_ context.Context, _ string) (core.PluginBackendDestroyReceipt, error) {
	if k.stopFail.Load() {
		return core.PluginBackendDestroyReceipt{}, k.stopErr
	}
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func (k *controllableStopBackendKernel) WaitBackendEvents(ctx context.Context, sessionID string, _ int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	if k.sessions == nil {
		k.sessions = make(map[string]bool)
	}
	sent := k.sessions[sessionID]
	if !sent {
		k.sessions[sessionID] = true
	}
	k.mu.Unlock()
	if !sent {
		return []core.BackendEvent{{Type: "stateChanged", State: "ready"}}, nil
	}
	if k.stopFail.Load() {
		return nil, k.stopErr
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (*controllableStopBackendKernel) SendPluginHostNotification(context.Context, string, string, json.RawMessage) (bool, error) {
	return true, nil
}

func (*controllableStopBackendKernel) CancelPluginOperation(context.Context, string, string) error {
	return nil
}

func writeTxPluginPackage(t *testing.T, pluginRoot, id, version, manifest string, withProviderBinary bool) string {
	t.Helper()
	dir := filepath.Join(pluginRoot, id, version)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if withProviderBinary {
		copyTestBinary(t, filepath.Join(dir, "provider"))
	}
	return dir
}

func writeTxPluginArchive(t *testing.T, id, version, manifest string) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), id+"-"+version+".zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create(id + "/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return archive
}

func txBasicManifest(id, version string) string {
	return fmt.Sprintf(`{
  "schemaVersion": 0,
  "id": %q,
  "displayName": %q,
  "version": %q,
  "pluginAPIVersion": 0,
  "requires": {"outputLinkMatchers": 0},
  "outputLinkMatchers": [{"id": "frame", "pattern": "at (?P<path>[\\w/.]+\\.txt):(?P<line>\\d+)", "scope": "run"}],
  "vendor": {"id": "io.github.example", "displayName": "Example", "signatureRequirement": "none"},
  "permissions": [],
  "activationEvents": [],
  "languages": []
}`, id, id, version)
}

func txLanguageManifest(id, name string) string {
	return fmt.Sprintf(`{
  "schemaVersion": 0,
  "id": %q,
  "displayName": %q,
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"languages": 0, "languageServers": 0},
  "vendor": {"id": "io.github.example", "displayName": "Example", "signatureRequirement": "none"},
  "permissions": ["languageServer.launch"],
  "activationEvents": ["onLanguage:txlang"],
  "languages": [{"id": "txlang", "displayName": "TxLang", "fileExtensions": ["txlang"]}],
  "languageServers": [{"languageID": "txlang", "launch": {"kind": "packaged", "path": "bin/server"}}]
}`, id, name)
}

func writeTxServerExecutable(t *testing.T, dir string) {
	t.Helper()
	server := filepath.Join(dir, "bin", "server")
	if err := os.MkdirAll(filepath.Dir(server), 0o700); err != nil {
		t.Fatal(err)
	}
	copyTestBinary(t, server)
}

func linkWorkbenchDirectory(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if output, err := exec.CommandContext(ctx, "cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("create directory junction: %v\n%s", err, output)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func awaitWakeClosedWithin(t *testing.T, h *harness, ch <-chan struct{}, limit time.Duration, msg string) {
	t.Helper()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		select {
		case <-ch:
			return
		default:
		}
		select {
		case <-ch:
			return
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-timer.C:
			t.Fatal(msg)
		}
	}
}

func awaitClosedWithin(t *testing.T, ch <-chan struct{}, limit time.Duration, msg string) {
	t.Helper()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatal(msg)
	}
}

func awaitWindowsWithin(t *testing.T, harnesses []*harness, limit time.Duration, what string, condition func() bool) {
	t.Helper()
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for !condition() {
		pumped := false
		for _, h := range harnesses {
			select {
			case <-h.driver.Wakes():
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
				pumped = true
			default:
			}
		}
		if pumped {
			continue
		}
		select {
		case <-tick.C:
			for _, h := range harnesses {
				if err := h.driver.Pump(); err != nil {
					t.Fatal(err)
				}
			}
		case <-deadline.C:
			t.Fatalf("%s did not happen before the deadline", what)
		}
	}
}

func TestWorkbenchPluginLifecycleEnableThenUninstallSuppressesLateCallback(t *testing.T) {
	const id = "dev.lithe.test.late-enable"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	writeTxPluginPackage(t, pluginRoot, id, "1.0.0", `{"id":"`+id+`","version":"1.0.0"}`, false)
	kernel := &gatedEnableKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(kernel.release) }) }

	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        prefs,
		Languages:    []string{"zh-Hans"},
	})
	t.Cleanup(unlock)
	h.app.refreshPluginState()
	h.settle()

	h.app.setPluginEnabled(id, true)
	awaitClosedWithin(t, kernel.entered, 10*time.Second, "enable never reached PlanPluginLifecycle")

	h.app.uninstallPlugin(id)
	unlock()
	h.settle()

	if _, err := os.Stat(filepath.Join(pluginRoot, id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("package survived after enable+uninstall overlap: %v", err)
	}
	h.app.pluginServerMu.Lock()
	suppressed := h.app.pluginServerSuppressed[id]
	h.app.pluginServerMu.Unlock()
	if !suppressed {
		t.Fatal("late enable callback reopened pluginServerSuppressed after uninstall")
	}
}

func TestWorkbenchPluginLifecycleInstallAndUninstallOverlap(t *testing.T) {
	t.Run("install then uninstall across tabs leaves uninstalled and suppressed", func(t *testing.T) {
		const id = "io.github.example.tab-install-uninstall"
		prefs := newPluginSnapshotStore(t)
		pluginRoot := t.TempDir()
		kernel := &gatedConfirmKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			entered:    make(chan struct{}),
			release:    make(chan struct{}),
		}
		var releaseOnce sync.Once
		unlock := func() { releaseOnce.Do(func() { close(kernel.release) }) }

		h := newHarnessWithOptions(t, Options{
			Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
		})
		tab2 := newHarnessWithOptions(t, Options{
			Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
		})
		t.Cleanup(unlock)
		h.app.sessions = &windowSessions{list: []*App{h.app, tab2.app}, active: h.app}
		tab2.app.sessions = h.app.sessions
		h.app.refreshPluginState()
		h.settle()

		archive := writeTxPluginArchive(t, id, "1.0.0", txBasicManifest(id, "1.0.0"))
		h.app.installPluginFromFile(archive, approvingPluginInstall(t))
		awaitClosedWithin(t, kernel.entered, 10*time.Second, "commit install never reached confirmInstall plan")

		// Tab 2 initiates uninstall while CommitInstall is still active (before
		// h.app.pluginState has recorded Installed=true).
		tab2.app.uninstallPlugin(id)
		unlock()
		h.settle()
		tab2.settle()

		if _, err := os.Stat(filepath.Join(pluginRoot, id)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("package survived overlapped install+uninstall: %v", err)
		}
		for idx, tab := range []*App{h.app, tab2.app} {
			tab.pluginServerMu.Lock()
			suppressed := tab.pluginServerSuppressed[id]
			tab.pluginServerMu.Unlock()
			if !suppressed {
				t.Fatalf("tab %d reopened suppression after overlapped uninstall", idx+1)
			}
			if states := tab.pluginState.Load(); states != nil && (*states)[id].Installed {
				t.Fatalf("tab %d still shows %s installed: %+v", idx+1, id, (*states)[id])
			}
		}
	})

	t.Run("disabled update keeps explicit disable and suppression", func(t *testing.T) {
		const id = "io.github.example.tab-disabled-update"
		prefs := newPluginSnapshotStore(t)
		pluginRoot := t.TempDir()
		writeTxPluginPackage(t, pluginRoot, id, "1.0.0", txBasicManifest(id, "1.0.0"), false)
		if err := pluginstate.New(prefs).SetEnabled(id, false); err != nil {
			t.Fatal(err)
		}
		h := newHarnessWithOptions(t, Options{
			Kernel:       &testKernel{Client: core.NewClient()},
			PluginKernel: &testKernel{Client: core.NewClient()},
			PluginRoot:   pluginRoot,
			Store:        prefs,
			Languages:    []string{"zh-Hans"},
		})
		h.app.refreshPluginState()
		h.settle()
		h.app.setPluginEnabled(id, false)
		h.settle()

		archive := writeTxPluginArchive(t, id, "2.0.0", txBasicManifest(id, "2.0.0"))
		h.app.installPluginFromFile(archive, approvingPluginInstall(t))
		awaitStateWithin(t, h, 15*time.Second, "updated version installed", func() bool {
			states := h.app.pluginState.Load()
			return states != nil && (*states)[id].Version == "2.0.0"
		})
		if (*h.app.pluginState.Load())[id].Enabled {
			t.Fatal("updating an explicitly disabled plugin enabled it")
		}
		h.app.pluginServerMu.Lock()
		suppressed := h.app.pluginServerSuppressed[id]
		h.app.pluginServerMu.Unlock()
		if !suppressed {
			t.Fatal("updating an explicitly disabled plugin cleared suppression")
		}
	})
}

func TestWorkbenchPluginLifecycleDuplicateUninstallAndRetryAfterFailure(t *testing.T) {
	const id = "dev.lithe.test.provider-tests"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	dir := writeTxPluginPackage(t, pluginRoot, id, "1.0.0", providerTestsManifest, true)
	if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	stopFailure := errors.New("fixture backend stop failed")
	kernel := &controllableStopBackendKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		stopErr:    stopFailure,
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(kernel.release) }) }

	logger := &treeRecordingLog{}
	h := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs,
		Logs: logger, LogKernel: kernel, Languages: []string{"zh-Hans"},
		PluginInitializeTimeout: 60 * time.Second,
	})
	t.Cleanup(unlock)
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "fixture.marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(proj)

	// Start a build provider so StopPluginBackend is invoked on uninstall.
	var client *buildprovider.Client
	appKernel := h.app.kernel
	h.app.background(h.app.project, 30*time.Second, func(ctx context.Context) func(*App) {
		started, err := h.app.buildProvider(ctx, appKernel, h.app.project, buildInstance{
			BuildInstance: core.BuildInstance{BuildSystemID: "fixture-provider-tests"},
			PluginID:      id, Version: "1.0.0", PackageDirectory: dir, Manifest: json.RawMessage(providerTestsManifest),
		})
		return func(*App) {
			if err != nil {
				t.Fatalf("start provider: %v", err)
			}
			client = started
		}
	})
	h.settle()
	if client == nil {
		t.Fatal("provider did not start")
	}

	h.app.refreshPluginState()
	h.settle()

	// Step 1: failed stop preserves package and logs one failure.
	kernel.stopFail.Store(true)
	h.app.uninstallPlugin(id)
	h.settle()
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("failed uninstall removed package: %v", err)
	}
	failedLogs := 0
	for _, ev := range loggedEvents(logger, operationFailedEvent) {
		if ev.Fields["operation"] == "plugin_uninstall" {
			failedLogs++
		}
	}
	if failedLogs != 1 {
		t.Fatalf("failed uninstall log count = %d, want 1", failedLogs)
	}

	// Step 2: retry while duplicate uninstall fires concurrently; succeeds with no new error log.
	kernel.stopFail.Store(false)
	kernel.stopGate.Store(true)
	h.app.uninstallPlugin(id)
	awaitWakeClosedWithin(t, h, kernel.entered, 10*time.Second, "retry uninstall StopPluginBackend")
	h.app.uninstallPlugin(id)
	unlock()
	h.settle()

	if _, err := os.Stat(filepath.Join(pluginRoot, id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("package survived retry + duplicate uninstall: %v", err)
	}
	afterLogs := 0
	for _, ev := range loggedEvents(logger, operationFailedEvent) {
		if ev.Fields["operation"] == "plugin_uninstall" {
			afterLogs++
		}
	}
	if afterLogs != failedLogs {
		t.Fatalf("duplicate concurrent uninstall logged unexpected error: before=%d after=%d", failedLogs, afterLogs)
	}
}

func TestWorkbenchPluginLifecycleDifferentPluginsRunInParallelAcrossTabs(t *testing.T) {
	const alpha, beta = "dev.lithe.test.provider-tests", "dev.lithe.test.beta-parallel"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	dirAlpha := writeTxPluginPackage(t, pluginRoot, alpha, "1.0.0", providerTestsManifest, true)
	writeTxPluginPackage(t, pluginRoot, beta, "1.0.0", txBasicManifest(beta, "1.0.0"), false)
	stateStore := pluginstate.New(prefs)
	if err := stateStore.SetEnabled(alpha, true); err != nil {
		t.Fatal(err)
	}
	if err := stateStore.SetEnabled(beta, true); err != nil {
		t.Fatal(err)
	}

	kernel := &controllableStopBackendKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		entered:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(kernel.release) }) }

	h := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs,
		Languages: []string{"zh-Hans"}, PluginInitializeTimeout: 60 * time.Second,
	})
	t.Cleanup(unlock)
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "fixture.marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(proj)

	appKernel := h.app.kernel
	h.app.background(h.app.project, 30*time.Second, func(ctx context.Context) func(*App) {
		_, err := h.app.buildProvider(ctx, appKernel, h.app.project, buildInstance{
			BuildInstance: core.BuildInstance{BuildSystemID: "fixture-provider-tests"},
			PluginID:      alpha, Version: "1.0.0", PackageDirectory: dirAlpha, Manifest: json.RawMessage(providerTestsManifest),
		})
		return func(*App) {
			if err != nil {
				t.Fatalf("start alpha provider: %v", err)
			}
		}
	})
	h.settle()
	h.app.refreshPluginState()
	h.settle()

	kernel.stopGate.Store(true)
	h.app.uninstallPlugin(alpha)
	awaitClosedWithin(t, kernel.entered, 15*time.Second, "alpha uninstall never blocked inside StopPluginBackend")

	// Disabling unrelated beta must finish while alpha's stop is still blocked.
	h.app.setPluginEnabled(beta, false)
	awaitStateWithin(t, h, 5*time.Second, "beta disabled while alpha uninstall is stopping", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && !(*states)[beta].Enabled
	})

	unlock()
	h.settle()
	if _, err := os.Stat(filepath.Join(pluginRoot, alpha)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("alpha survived after unlock: %v", err)
	}
}

func TestWorkbenchPluginLifecycleDisplacementCrossTabIsolation(t *testing.T) {
	const light, full = "io.github.example.light-disp", "io.github.example.full-disp"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	writeTxPluginPackage(t, pluginRoot, light, "1.0.0", txLanguageManifest(light, "Light"), false)
	writeTxPluginPackage(t, pluginRoot, full, "1.0.0", txLanguageManifest(full, "Full"), false)
	if err := pluginstate.New(prefs).SetEnabled(light, true); err != nil {
		t.Fatal(err)
	}

	kernel := &gatedDisplacementDescribeKernel{
		controllableStopBackendKernel: &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}},
		entered:                       make(chan struct{}),
		release:                       make(chan struct{}),
	}
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(kernel.release) }) }

	h := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	t.Cleanup(unlock)
	// The initial preferences scan can supersede an in-flight listing.
	// Finish it before gating the selection made by describeDisplacement.
	h.settle()
	h.app.refreshPluginState()
	h.await("initial plugin selection", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && (*states)[light].Enabled && (*states)[full].Installed && !(*states)[full].Enabled
	})
	initial := h.app.pluginState.Load()

	// Tab 1 enables full (displaces light), pausing right after EnableWithTicket
	// while describing the displacement.
	kernel.gateOnSelection.Store(true)
	h.app.setPluginEnabled(full, true)
	awaitClosedWithin(t, kernel.entered, 10*time.Second, "full enable never reached describeDisplacement")

	// Before full's UI callback drains, user re-enables light (displacing full).
	kernel.gateOnSelection.Store(false)
	h.app.setPluginEnabled(light, true)
	awaitStateWithin(t, h, 10*time.Second, "light re-enabled over full", func() bool {
		states := h.app.pluginState.Load()
		// The final selection matches the initial one. Require a new publication.
		return states != nil && states != initial && (*states)[light].Enabled && !(*states)[full].Enabled
	})

	// Release full's stale UI callback and verify it neither re-opens full nor suppresses light.
	unlock()
	h.settle()
	states := *h.app.pluginState.Load()
	if !states[light].Enabled || states[full].Enabled {
		t.Fatalf("stale displacement callback corrupted enablement: light=%+v full=%+v", states[light], states[full])
	}
	h.app.pluginServerMu.Lock()
	lightSuppressed := h.app.pluginServerSuppressed[light]
	fullSuppressed := h.app.pluginServerSuppressed[full]
	h.app.pluginServerMu.Unlock()
	if lightSuppressed || !fullSuppressed {
		t.Fatalf("suppression state corrupted: lightSuppressed=%v fullSuppressed=%v", lightSuppressed, fullSuppressed)
	}
}

func TestWorkbenchPluginLifecycleIndependentNativeWindowDetachesAndRefreshes(t *testing.T) {
	const id = "dev.lithe.test.provider-tests"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	dir := writeTxPluginPackage(t, pluginRoot, id, "1.0.0", providerTestsManifest, true)
	if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	// Also create a hidden tab in Window A and an isolated Window C on another root.
	kernelA := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernelB := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernelC := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	winA := newHarnessWithOptions(t, Options{
		Kernel: kernelA, PluginKernel: kernelA, PluginRoot: pluginRoot, Store: prefs,
		Languages: []string{"zh-Hans"}, PluginInitializeTimeout: 60 * time.Second,
	})
	hiddenA := newHarnessWithOptions(t, Options{
		Kernel: kernelA, PluginKernel: kernelA, PluginRoot: pluginRoot, Store: prefs,
		Languages: []string{"zh-Hans"}, PluginInitializeTimeout: 60 * time.Second,
	})
	winA.app.sessions = &windowSessions{list: []*App{winA.app, hiddenA.app}, active: winA.app}
	hiddenA.app.sessions = winA.app.sessions

	winB := newHarnessWithOptions(t, Options{
		Kernel: kernelB, PluginKernel: kernelB, PluginRoot: pluginRoot, Store: prefs,
		Languages: []string{"zh-Hans"}, PluginInitializeTimeout: 60 * time.Second,
	})

	otherRoot := t.TempDir()
	otherPrefs := newPluginSnapshotStore(t)
	writeTxPluginPackage(t, otherRoot, id, "1.0.0", providerTestsManifest, false)
	if err := pluginstate.New(otherPrefs).SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	winC := newHarnessWithOptions(t, Options{
		Kernel: kernelC, PluginKernel: kernelC, PluginRoot: otherRoot, Store: otherPrefs,
		Languages: []string{"zh-Hans"},
	})

	projA, projHidden, projB := t.TempDir(), t.TempDir(), t.TempDir()
	for _, proj := range []string{projA, projHidden, projB} {
		if err := os.WriteFile(filepath.Join(proj, "fixture.marker"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	winA.open(projA)
	hiddenA.open(projHidden)
	winB.open(projB)

	var clientHidden, clientB *buildprovider.Client
	startIn := func(h *harness, dst **buildprovider.Client) {
		appKernel := h.app.kernel
		h.app.background(h.app.project, 30*time.Second, func(ctx context.Context) func(*App) {
			started, err := h.app.buildProvider(ctx, appKernel, h.app.project, buildInstance{
				BuildInstance: core.BuildInstance{BuildSystemID: "fixture-provider-tests"},
				PluginID:      id, Version: "1.0.0", PackageDirectory: dir, Manifest: json.RawMessage(providerTestsManifest),
			})
			return func(*App) {
				if err != nil {
					t.Fatalf("start provider: %v", err)
				}
				*dst = started
			}
		})
		h.settle()
	}
	startIn(hiddenA, &clientHidden)
	startIn(winB, &clientB)
	if clientHidden == nil || clientB == nil {
		t.Fatal("providers did not start in hidden tab or peer window")
	}

	winA.app.refreshPluginState()
	hiddenA.app.refreshPluginState()
	winB.app.refreshPluginState()
	winC.app.refreshPluginState()
	winA.settle()
	hiddenA.settle()
	winB.settle()
	winC.settle()

	winA.app.uninstallPlugin(id)
	awaitWindowsWithin(t, []*harness{winA, hiddenA, winB}, 30*time.Second, "window A uninstall and peer window refresh", func() bool {
		_, err := os.Stat(dir)
		statesB := winB.app.pluginState.Load()
		statesHidden := hiddenA.app.pluginState.Load()
		return errors.Is(err, os.ErrNotExist) &&
			statesB != nil && !(*statesB)[id].Installed &&
			statesHidden != nil && !(*statesHidden)[id].Installed
	})
	if !clientHidden.Closed() || !clientB.Closed() {
		t.Fatalf("providers left open on uninstall: hiddenClosed=%v peerClosed=%v", clientHidden.Closed(), clientB.Closed())
	}
	winC.settle()
	if got := (*winC.app.pluginState.Load())[id]; !got.Installed {
		t.Fatalf("isolated window C was affected by window A uninstall: %+v", got)
	}
}

func TestWorkbenchPluginLifecyclePeerWindowClosureUnblocksDetach(t *testing.T) {
	const id = "dev.lithe.test.peer-close"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	writeTxPluginPackage(t, pluginRoot, id, "1.0.0", txBasicManifest(id, "1.0.0"), false)
	if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	kernel := &testKernel{Client: core.NewClient()}
	winA := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	winB := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	winA.app.refreshPluginState()
	winA.await("plugin installed in window A", func() bool {
		states := winA.app.pluginState.Load()
		return states != nil && (*states)[id].Installed
	})

	// Start uninstall from Window A while Window B never pumps, then close Window B's
	// subscription so Window A's detach unblocks via sub.done instead of hanging.
	winA.app.uninstallPlugin(id)
	winB.app.unsubscribeSettings()

	awaitStateWithin(t, winA, 5*time.Second, "uninstall completes after peer window unsubscribes", func() bool {
		_, err := os.Stat(filepath.Join(pluginRoot, id))
		states := winA.app.pluginState.Load()
		return errors.Is(err, os.ErrNotExist) && states != nil && !(*states)[id].Installed
	})
}

func TestWorkbenchPluginLifecycleSymlinkPeerWindowDetachesAndRefreshes(t *testing.T) {
	const id = "dev.lithe.test.provider-tests"
	prefs := newPluginSnapshotStore(t)
	realRoot := t.TempDir()
	linkRoot := filepath.Join(t.TempDir(), "plugins-link")
	linkWorkbenchDirectory(t, realRoot, linkRoot)
	dir := writeTxPluginPackage(t, realRoot, id, "1.0.0", providerTestsManifest, true)
	if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	kernelA := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernelB := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	winA := newHarnessWithOptions(t, Options{
		Kernel: kernelA, PluginKernel: kernelA, PluginRoot: realRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	winB := newHarnessWithOptions(t, Options{
		Kernel: kernelB, PluginKernel: kernelB, PluginRoot: linkRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})

	projB := t.TempDir()
	if err := os.WriteFile(filepath.Join(projB, "fixture.marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	winB.open(projB)

	var clientB *buildprovider.Client
	winBKernel := winB.app.kernel
	winB.app.background(winB.app.project, 30*time.Second, func(ctx context.Context) func(*App) {
		started, err := winB.app.buildProvider(ctx, winBKernel, winB.app.project, buildInstance{
			BuildInstance: core.BuildInstance{BuildSystemID: "fixture-provider-tests"},
			PluginID:      id, Version: "1.0.0", PackageDirectory: dir, Manifest: json.RawMessage(providerTestsManifest),
		})
		return func(*App) {
			if err != nil {
				t.Fatalf("start provider: %v", err)
			}
			clientB = started
		}
	})
	winB.settle()
	if clientB == nil {
		t.Fatal("provider did not start in symlink peer window")
	}
	winA.app.refreshPluginState()
	winB.app.refreshPluginState()
	winA.settle()
	winB.settle()

	winA.app.uninstallPlugin(id)
	awaitWindowsWithin(t, []*harness{winA, winB}, 10*time.Second, "symlink peer window detach and refresh", func() bool {
		_, err := os.Stat(dir)
		statesB := winB.app.pluginState.Load()
		return errors.Is(err, os.ErrNotExist) && statesB != nil && !(*statesB)[id].Installed
	})
	if !clientB.Closed() {
		t.Fatal("symlink peer window provider stayed open on uninstall")
	}
}

func TestWorkbenchPluginLifecycleMultiTabPeerWindowClosureDetachesAllServices(t *testing.T) {
	const id = "io.github.example.multitab-peer-close"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	dir := writeTxPluginPackage(t, pluginRoot, id, "1.0.0", txLanguageManifest(id, "TxLang"), false)
	writeTxServerExecutable(t, dir)
	if err := pluginstate.New(prefs).SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	kernelA := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernelB1 := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernelB2 := &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}}
	winA := newHarnessWithOptions(t, Options{
		Kernel: kernelA, PluginKernel: kernelA, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	tabB1 := newHarnessWithOptions(t, Options{
		Kernel: kernelB1, PluginKernel: kernelB1, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	tabB2 := newHarnessWithOptions(t, Options{
		Kernel: kernelB2, PluginKernel: kernelB2, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	peerSessions := &windowSessions{list: []*App{tabB1.app, tabB2.app}, active: tabB1.app}
	tabB1.app.sessions = peerSessions
	tabB2.app.sessions = peerSessions

	for idx, tab := range []*harness{tabB1, tabB2} {
		tabProj := t.TempDir()
		docPath := filepath.Join(tabProj, fmt.Sprintf("tab%d.txlang", idx+1))
		if err := os.WriteFile(docPath, []byte("tx\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		tab.open(tabProj)
		tab.app.reloadPluginLanguages()
		tab.app.refreshPluginState()
		tab.settle()
		tab.app.openFile(tab.app.project, docPath)
		awaitStateWithin(t, tab, 10*time.Second, fmt.Sprintf("tab B%d language server started", idx+1), func() bool {
			tab.app.pluginServerMu.Lock()
			defer tab.app.pluginServerMu.Unlock()
			return tab.app.pluginServers[id] != nil
		})
	}

	winA.app.refreshPluginState()
	winA.settle()

	// Start uninstall from Window A while neither peer tab pumps, then close both
	// peer tab subscriptions so awaitPeerDetach must stop ALL tabs' services.
	winA.app.uninstallPlugin(id)
	tabB1.app.unsubscribeSettings()
	tabB2.app.unsubscribeSettings()

	awaitStateWithin(t, winA, 10*time.Second, "uninstall completes after all peer tabs close", func() bool {
		_, err := os.Stat(filepath.Join(pluginRoot, id))
		states := winA.app.pluginState.Load()
		return errors.Is(err, os.ErrNotExist) && states != nil && !(*states)[id].Installed
	})
	if kernelB1.stopCalls.Load() == 0 || kernelB2.stopCalls.Load() == 0 {
		t.Fatalf("multi-tab peer closure skipped tab stop: b1Stops=%d b2Stops=%d", kernelB1.stopCalls.Load(), kernelB2.stopCalls.Load())
	}
}

func TestWorkbenchPluginLifecycleRapidDisplacementReenableStartsServer(t *testing.T) {
	const light, full = "io.github.example.rapid-light", "io.github.example.rapid-full"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	dirLight := writeTxPluginPackage(t, pluginRoot, light, "1.0.0", txLanguageManifest(light, "Light"), false)
	dirFull := writeTxPluginPackage(t, pluginRoot, full, "1.0.0", txLanguageManifest(full, "Full"), false)
	writeTxServerExecutable(t, dirLight)
	writeTxServerExecutable(t, dirFull)
	if err := pluginstate.New(prefs).SetEnabled(light, true); err != nil {
		t.Fatal(err)
	}

	kernel := &gatedDisplacementDescribeKernel{
		controllableStopBackendKernel: &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}},
		entered:                       make(chan struct{}),
		release:                       make(chan struct{}),
	}
	var releaseOnce sync.Once
	unlock := func() { releaseOnce.Do(func() { close(kernel.release) }) }

	h := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	t.Cleanup(unlock)
	proj := t.TempDir()
	docPath := filepath.Join(proj, "main.txlang")
	if err := os.WriteFile(docPath, []byte("tx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(proj)
	h.app.reloadPluginLanguages()
	h.app.refreshPluginState()
	h.settle()
	h.app.openFile(h.app.project, docPath)
	awaitStateWithin(t, h, 10*time.Second, "initial light language server started", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return h.app.pluginServers[light] != nil
	})

	// Step 1: Enable full (displacing light), pausing inside describeDisplacement
	// after EnableWithTicket has released its lifecycle lane ticket.
	kernel.gateOnSelection.Store(true)
	h.app.setPluginEnabled(full, true)
	awaitClosedWithin(t, kernel.entered, 10*time.Second, "full enable never reached describeDisplacement")

	// Step 2: Rapidly Disable(full) -> Enable(full) while light's server is still
	// held in a.pluginServers until step 1's stopDisplaced runs.
	kernel.gateOnSelection.Store(false)
	h.app.setPluginEnabled(full, false)
	h.app.setPluginEnabled(full, true)
	awaitStateWithin(t, h, 10*time.Second, "rapid disable then re-enable settled for full", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && (*states)[full].Enabled && !(*states)[light].Enabled
	})

	// Step 3: Release step 1's stopDisplaced; once light stops, full's server must start.
	unlock()
	awaitStateWithin(t, h, 10*time.Second, "full language server started after displaced light stopped", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return h.app.pluginServers[light] == nil &&
			h.app.pluginServers[full] != nil &&
			h.app.pluginServerLanguages["txlang"] == full
	})
}

func writeTxLanguageArchive(t *testing.T, id, name string) string {
	t.Helper()
	server := []byte("#!/bin/sh\nexit 0\n")
	if runtime.GOOS == "windows" {
		binary, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "where.exe"))
		if err != nil {
			t.Fatal(err)
		}
		server = binary
	}
	archive := filepath.Join(t.TempDir(), id+"-1.0.0.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create(id + "/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(txLanguageManifest(id, name))); err != nil {
		t.Fatal(err)
	}
	header := &zip.FileHeader{Name: id + "/bin/server", Method: zip.Deflate}
	header.SetMode(0o700)
	binEntry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := binEntry.Write(server); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return archive
}

func TestWorkbenchPluginLifecycleOverlappingSameVersionInstallPreservesActivation(t *testing.T) {
	const id = "io.github.example.overlap-same-version"
	prefs := newPluginSnapshotStore(t)
	pluginRoot := t.TempDir()
	kernel := &gatedRefreshPluginStateKernel{
		controllableStopBackendKernel: &controllableStopBackendKernel{testKernel: &testKernel{Client: core.NewClient()}},
		release:                       make(chan struct{}),
	}
	kernel.gateRefresh.Store(true)
	var releaseRefreshOnce sync.Once
	unlockRefresh := func() {
		releaseRefreshOnce.Do(func() {
			kernel.gateRefresh.Store(false)
			close(kernel.release)
		})
	}

	h := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: pluginRoot, Store: prefs, Languages: []string{"zh-Hans"},
	})
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	t.Cleanup(func() { h.disposeTabs() })
	t.Cleanup(unlockRefresh)

	proj := t.TempDir()
	proj2 := t.TempDir()
	docPath := filepath.Join(proj, "main.txlang")
	if err := os.WriteFile(docPath, []byte("tx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	diag := func() string {
		h.app.pluginServerMu.Lock()
		suppressed := h.app.pluginServerSuppressed[id]
		serverRunning := h.app.pluginServers[id] != nil
		langOwner := h.app.pluginServerLanguages["txlang"]
		h.app.pluginServerMu.Unlock()
		states := h.app.pluginState.Load()
		hasSnapshot := states != nil
		var state settingswindow.PluginState
		if hasSnapshot {
			state = (*states)[id]
		}
		_, hasLang := h.app.syntaxRegistry().PluginForPath(docPath)
		activeLifecycle := h.app.plugins != nil && h.app.plugins.HasActiveLifecycle(id)
		return fmt.Sprintf("snapshot=%v installed=%v enabled=%v activeLifecycle=%v suppressed=%v server=%v langOwner=%q hasLang=%v",
			hasSnapshot, state.Installed, state.Enabled, activeLifecycle, suppressed, serverRunning, langOwner, hasLang)
	}

	h.open(proj)
	h.app.openProject(proj2)
	h.settleTabs()
	var tab2App *App
	for _, tab := range h.app.openTabs() {
		if tab != h.app {
			tab2App = tab
		}
	}
	if tab2App == nil {
		t.Fatal("second project tab did not open")
	}
	archive0 := writeTxLanguageArchive(t, id, "OverlapTx")
	archive1 := writeTxLanguageArchive(t, id, "OverlapTx")
	archive2 := writeTxLanguageArchive(t, id, "OverlapTx")

	// Install once and open a matching document so doc.languageID is "txlang" and
	// a language server runs, then uninstall so suppression is active before the
	// overlapping reinstall test begins.
	initDone := make(chan bool, 1)
	initFeedback := approvingPluginInstall(t)
	initFeedback.Finish = func(failed bool) { initDone <- failed }
	h.app.installPluginFromFile(archive0, initFeedback)
	awaitStateWithinDiag(t, h, 10*time.Second, "initial plugin install finishes", func() bool {
		select {
		case failed := <-initDone:
			if failed {
				t.Fatal("initial plugin install failed")
			}
			return true
		default:
			return false
		}
	}, diag)
	awaitStateWithinDiag(t, h, 10*time.Second, "initial language registration", func() bool {
		lang, ok := h.app.syntaxRegistry().PluginForPath(docPath)
		return ok && lang.ID == "txlang"
	}, diag)
	h.app.openFile(h.app.project, docPath)
	awaitStateWithinDiag(t, h, 10*time.Second, "initial language server started", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return h.app.pluginServers[id] != nil
	}, diag)
	if current := h.app.pluginState.Load(); current != nil && (*current)[id].Installed {
		t.Fatalf("initial plugin state became visible while refreshPluginState was gated (%s)", diag())
	}

	unlockRefresh()
	awaitStateWithinDiag(t, h, 10*time.Second, "initial plugin state installed", func() bool {
		current := h.app.pluginState.Load()
		return current != nil && (*current)[id].Installed
	}, diag)

	h.app.uninstallPlugin(id)
	awaitStateWithinDiag(t, h, 10*time.Second, "initial plugin uninstalled and suppressed", func() bool {
		h.app.pluginServerMu.Lock()
		suppressed := h.app.pluginServerSuppressed[id]
		server := h.app.pluginServers[id]
		h.app.pluginServerMu.Unlock()
		states := h.app.pluginState.Load()
		_, hasLang := h.app.syntaxRegistry().PluginForPath(docPath)
		return suppressed && server == nil && !hasLang && states != nil && !(*states)[id].Installed
	}, diag)

	tab1Feedback := approvingPluginInstall(t)
	tab1Done := make(chan bool, 1)
	tab1Feedback.Finish = func(failed bool) { tab1Done <- failed }

	tab2Feedback := approvingPluginInstall(t)
	tab2Done := make(chan bool, 1)
	var tab2Err error
	tab2Feedback.Failure = func(err error) { tab2Err = err }
	tab2Feedback.Finish = func(failed bool) { tab2Done <- failed }

	// Step 1: Tab 1 commits 1.0.0 in the background and queues its UI callback,
	// before the window thread pumps it.
	h.app.installPluginFromFile(archive1, tab1Feedback)
	h.app.wait()

	// Step 2: Before Tab 1's UI callback runs, Tab 2 reserves a newer ticket for
	// the same plugin version and fails with ErrPackageExists.
	tab2App.installPluginFromFile(archive2, tab2Feedback)
	tab2App.wait()

	// Step 3: Drain both UI callbacks; activation, language reload, and language
	// server launch for the already-open .txlang document must still run.
	awaitStateWithinDiag(t, h, 10*time.Second, "tab1 install callback finishes", func() bool {
		select {
		case failed := <-tab1Done:
			if failed {
				t.Fatal("tab1 install unexpectedly failed")
			}
			return true
		default:
			return false
		}
	}, diag)
	awaitStateWithinDiag(t, h, 10*time.Second, "tab2 duplicate install callback finishes", func() bool {
		select {
		case failed := <-tab2Done:
			if !failed {
				t.Fatal("tab2 duplicate install unexpectedly succeeded")
			}
			return true
		default:
			return false
		}
	}, diag)
	if !errors.Is(tab2Err, pluginpkg.ErrPackageExists) {
		t.Fatalf("tab2 error = %v, want ErrPackageExists", tab2Err)
	}

	awaitStateWithinDiag(t, h, 10*time.Second, "plugin enabled, languages reloaded, and language server started", func() bool {
		h.app.pluginServerMu.Lock()
		suppressed := h.app.pluginServerSuppressed[id]
		server := h.app.pluginServers[id]
		langOwner := h.app.pluginServerLanguages["txlang"]
		h.app.pluginServerMu.Unlock()
		states := h.app.pluginState.Load()
		lang, hasLang := h.app.syntaxRegistry().PluginForPath(docPath)
		return !suppressed &&
			server != nil &&
			langOwner == id &&
			hasLang && lang.ID == "txlang" &&
			states != nil &&
			(*states)[id].Installed &&
			(*states)[id].Enabled
	}, diag)
}
