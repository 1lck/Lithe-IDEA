package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type relayTestKernel struct {
	*fakeKernel
	plugins []core.RelayPlugin
	err     error
	planErr error
}

func (k *relayTestKernel) ConfigureFunctionRelay(_ context.Context, plugins []core.RelayPlugin, _ []core.RelayContext) error {
	k.plugins = plugins
	return k.err
}

func (k *relayTestKernel) PlanPluginLifecycle(ctx context.Context, request core.PluginLifecycleRequest) (core.PluginLifecycle, error) {
	if k.planErr != nil {
		return core.PluginLifecycle{}, k.planErr
	}
	return k.fakeKernel.PlanPluginLifecycle(ctx, request)
}

func TestSyncFunctionRelayReportsBrokenManifestAndKeepsValidDeclarations(t *testing.T) {
	broken := snapshotEntry(t, "dev.lithe.test.broken-relay", "1.0.0", "{")
	healthy := snapshotEntry(t, "dev.lithe.test.healthy-relay", "1.0.0",
		encodeManifest(t, fixtureDeclaration(t, "backend/plugin-functions-exporter.plugin.json", "dev.lithe.test.healthy-relay")))
	noRelay := snapshotEntry(t, "dev.lithe.test.no-relay", "1.0.0",
		encodeManifest(t, fixtureDeclaration(t, "manifest/hello-lithe.plugin.json", "dev.lithe.test.no-relay")))
	configureErr := errors.New("injected relay configuration failure")
	kernel := &relayTestKernel{fakeKernel: &fakeKernel{}, err: configureErr}
	service := &Service{kernel: kernel, Contexts: newWorkspaceContexts(t.TempDir())}

	err := service.SyncFunctionRelay(context.Background(), []pluginmanager.Entry{broken, healthy, noRelay})
	if len(kernel.plugins) != 1 || kernel.plugins[0].PluginID != healthy.Installed.ID {
		t.Fatalf("configured plugins = %+v, want only %s", kernel.plugins, healthy.Installed.ID)
	}
	var syntaxErr *json.SyntaxError
	if !errors.Is(err, configureErr) || !errors.As(err, &syntaxErr) ||
		!strings.Contains(err.Error(), broken.Installed.ID) || strings.Contains(err.Error(), noRelay.Installed.ID) {
		t.Fatalf("relay error = %v, want the malformed manifest and configuration failure", err)
	}
}

func TestWorkspaceContextObserverReportsRelayFailureOutsideLock(t *testing.T) {
	failure := errors.New("injected relay configuration failure")
	kernel := &relayTestKernel{fakeKernel: &fakeKernel{}, err: failure}
	root := t.TempDir()
	prefs := store.At(t.TempDir())
	service := &Service{
		kernel:   kernel,
		Manager:  pluginmanager.New(kernel, root, plugintrust.New(prefs), pluginstate.New(prefs)),
		Contexts: newWorkspaceContexts(t.TempDir()),
	}
	service.Host = newBackendHost(service)
	type report struct {
		err      error
		unlocked bool
	}
	reported := make(chan report, 1)
	service.ContextIssue = func(_ context.Context, err error) {
		unlocked := service.contextsNotifyMu.TryLock()
		if unlocked {
			service.contextsNotifyMu.Unlock()
		}
		reported <- report{err, unlocked}
	}
	service.Contexts.SetObserver(service.contextsChanged)
	path := t.TempDir()
	t.Cleanup(func() {
		service.Contexts.SetObserver(nil)
		service.Contexts.Close(path)
	})
	service.Contexts.Open(path)

	deadline, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	select {
	case got := <-reported:
		if !errors.Is(got.err, failure) || !got.unlocked {
			t.Fatalf("context diagnostic = %+v, want the relay error outside the notification lock", got)
		}
	case <-deadline.Done():
		t.Fatal("the workspace context observer did not report the relay failure")
	}
}

func TestWorkspaceContextRefreshReportsOncePerRevisionAndRetriesOnChange(t *testing.T) {
	failure := errors.New("injected inventory planning failure")
	kernel := &relayTestKernel{fakeKernel: &fakeKernel{}, planErr: failure}
	prefs := store.At(t.TempDir())
	service := &Service{
		kernel:   kernel,
		Manager:  pluginmanager.New(kernel, t.TempDir(), plugintrust.New(prefs), pluginstate.New(prefs)),
		Contexts: newWorkspaceContexts(t.TempDir()),
	}
	service.Host = newBackendHost(service)
	var reports []error
	service.ContextIssue = func(_ context.Context, err error) { reports = append(reports, err) }
	path := t.TempDir()
	t.Cleanup(func() { service.Contexts.Close(path) })
	service.Contexts.Open(path)
	service.refreshWorkspaceContexts(t.Context())
	service.refreshWorkspaceContexts(t.Context())
	if len(reports) != 1 || !errors.Is(reports[0], failure) {
		t.Fatalf("reports = %v, want one inventory diagnostic for the revision", reports)
	}
	service.Contexts.Close(path)
	kernel.planErr = nil
	kernel.err = context.Canceled
	service.refreshWorkspaceContexts(t.Context())
	if len(reports) != 1 {
		t.Fatalf("reports after pure cancellation = %v", reports)
	}
	service.Contexts.Open(path)
	kernel.err = errors.Join(context.Canceled, context.DeadlineExceeded)
	service.refreshWorkspaceContexts(t.Context())
	if len(reports) != 2 || !errors.Is(reports[1], context.DeadlineExceeded) {
		t.Fatalf("reports = %v, want a diagnostic for the later timeout despite cancellation", reports)
	}
}

type buildActivationTestKernel struct {
	*fakeKernel
	mu             sync.Mutex
	starts         []string
	notified       []string
	sessions       map[string]bool
	nextSession    int
	failInit       bool
	onNotify       func(sessionID string) error
	onReadySent    func(sessionID string)
	blockAfterInit chan struct{}
}

func (k *buildActivationTestKernel) PlanPluginBackend(_ context.Context, _ json.RawMessage, _ core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	var plan core.PluginBackendPlan
	plan.Launch.Kind = "packaged"
	plan.Launch.Path = "bin/backend"
	plan.Backend.Version = 0
	plan.Backend.HostServices = []string{grantWorkspace}
	return plan, nil
}

func (k *buildActivationTestKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.starts = append(k.starts, request.PluginID)
	k.nextSession++
	sessionID := "session-" + request.PluginID
	if k.nextSession > 1 {
		sessionID = sessionID + "-" + string(rune('0'+k.nextSession))
	}
	if k.sessions == nil {
		k.sessions = make(map[string]bool)
	}
	k.sessions[sessionID] = false
	return core.PluginBackendStarted{SessionID: sessionID}, nil
}

func (k *buildActivationTestKernel) WaitBackendEvents(ctx context.Context, sessionID string, _ int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	failInit := k.failInit
	sent := k.sessions[sessionID]
	onReadySent := k.onReadySent
	blockAfterInit := k.blockAfterInit
	if !sent {
		k.sessions[sessionID] = true
	}
	k.mu.Unlock()
	if failInit {
		return nil, errors.New("backend exited during initialize")
	}
	if !sent {
		if onReadySent != nil {
			onReadySent(sessionID)
		}
		return []core.BackendEvent{{Type: "stateChanged", State: "ready"}}, nil
	}
	if blockAfterInit != nil {
		select {
		case <-blockAfterInit:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (k *buildActivationTestKernel) SendPluginHostNotification(_ context.Context, sessionID, method string, _ json.RawMessage) (bool, error) {
	k.mu.Lock()
	onNotify := k.onNotify
	k.notified = append(k.notified, sessionID+":"+method)
	k.mu.Unlock()
	if onNotify != nil {
		if err := onNotify(sessionID); err != nil {
			return false, err
		}
	}
	return true, nil
}

func installBuildBackendTestPackage(t *testing.T, pluginRoot, id, version string) {
	t.Helper()
	dir := filepath.Join(pluginRoot, id, version)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schemaVersion":0,"id":"` + id + `","displayName":"Fixture","version":"` + version + `","pluginAPIVersion":0,"requires":{"backend":0,"buildSystems":0},"vendor":{"id":"org.example","displayName":"Example","signatureRequirement":"publisherPackage"},"permissions":["backend.launch","process.build","workspace.metadata"],"activationEvents":["onBuildSystem:maven"],"languages":[],"buildSystems":[{"id":"maven","displayName":"Maven","detection":{"markers":["pom.xml"]},"invocation":{"executables":[{"kind":"command","command":"mvn"}]}}],"backend":{"launch":{"kind":"packaged","path":"bin/backend"}}}`
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "backend"), binary, 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestActivateBuildBackendsRespectsVersionContextAndDedup(t *testing.T) {
	const pluginID = "dev.lithe.test.build-backend"
	pluginRoot := t.TempDir()
	installBuildBackendTestPackage(t, pluginRoot, pluginID, "1.0.0")
	kernel := &buildActivationTestKernel{fakeKernel: &fakeKernel{}}
	prefs := store.At(t.TempDir())
	service, err := Open(kernel, prefs, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}

	workspace := service.Contexts.Open(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Empty targets start nothing.
	if err := service.ActivateBuildBackends(ctx, workspace.ContextRef, nil); err != nil {
		t.Fatalf("empty targets = %v", err)
	}
	if len(kernel.starts) != 0 {
		t.Fatalf("empty targets started backends: %v", kernel.starts)
	}

	// Duplicate targets for the same plugin start it once and deliver workspace context.
	targets := []BuildBackendTarget{
		{PluginID: pluginID, Version: "1.0.0"},
		{PluginID: pluginID, Version: "1.0.0"},
	}
	if err := service.ActivateBuildBackends(ctx, workspace.ContextRef, targets); err != nil {
		t.Fatalf("activate build backends = %v", err)
	}
	kernel.mu.Lock()
	starts := append([]string(nil), kernel.starts...)
	notified := append([]string(nil), kernel.notified...)
	kernel.mu.Unlock()
	if len(starts) != 1 || starts[0] != pluginID {
		t.Fatalf("starts = %v, want [%s]", starts, pluginID)
	}
	if len(notified) != 1 || notified[0] != "session-"+pluginID+":"+notifyDidChangeCtxs {
		t.Fatalf("notified = %v, want one %s delivery", notified, notifyDidChangeCtxs)
	}

	// A stale version target must not replace the running newer session and is classified as superseded.
	err = service.ActivateBuildBackends(ctx, workspace.ContextRef, []BuildBackendTarget{{PluginID: pluginID, Version: "0.9.0"}})
	if !errors.Is(err, ErrBackendSuperseded) || !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("stale version err = %v, want ErrBackendSuperseded (wrapping ErrBackendUnavailable)", err)
	}
	if running := service.Host.Running(pluginID); running == nil || running.Version != "1.0.0" {
		t.Fatalf("stale version disturbed running session: %+v", running)
	}

	// An expired context is rejected cleanly.
	service.DetachWorkspaces()()
	err = service.ActivateBuildBackends(ctx, workspace.ContextRef, targets)
	if !errors.Is(err, ErrContextExpired) {
		t.Fatalf("expired context err = %v, want ErrContextExpired", err)
	}
}

func TestActivateBuildBackendsSeparatesStaleVersionFromInitCrash(t *testing.T) {
	const pluginID = "dev.lithe.test.build-backend-crash"
	pluginRoot := t.TempDir()
	installBuildBackendTestPackage(t, pluginRoot, pluginID, "1.0.0")
	kernel := &buildActivationTestKernel{fakeKernel: &fakeKernel{}}
	prefs := store.At(t.TempDir())
	service, err := Open(kernel, prefs, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	workspace := service.Contexts.Open(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Empty version target is rejected rather than bypassing version pinning.
	err = service.ActivateBuildBackends(ctx, workspace.ContextRef, []BuildBackendTarget{{PluginID: pluginID, Version: ""}})
	if !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("empty version err = %v, want ErrBackendSuperseded", err)
	}
	if len(kernel.starts) != 0 {
		t.Fatalf("empty version target started backend: %v", kernel.starts)
	}

	// Stale version when no session is running yet fails with ErrBackendSuperseded without starting.
	err = service.ActivateBuildBackends(ctx, workspace.ContextRef, []BuildBackendTarget{{PluginID: pluginID, Version: "0.9.0"}})
	if !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("cold stale version err = %v, want ErrBackendSuperseded", err)
	}
	if len(kernel.starts) != 0 {
		t.Fatalf("cold stale version started backend: %v", kernel.starts)
	}

	// A backend that crashes during initialize reports ErrBackendUnavailable, NOT ErrBackendSuperseded.
	kernel.failInit = true
	err = service.ActivateBuildBackends(ctx, workspace.ContextRef, []BuildBackendTarget{{PluginID: pluginID, Version: "1.0.0"}})
	if !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("init crash err = %v, want ErrBackendUnavailable", err)
	}
	if errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("init crash err = %v, must not be classified as ErrBackendSuperseded", err)
	}
}

func TestActivateBuildBackendsDoesNotNotifyReplacementSession(t *testing.T) {
	const pluginID = "dev.lithe.test.build-backend-replace"
	pluginRoot := t.TempDir()
	installBuildBackendTestPackage(t, pluginRoot, pluginID, "1.0.0")
	kernel := &buildActivationTestKernel{fakeKernel: &fakeKernel{}}
	prefs := store.At(t.TempDir())
	service, err := Open(kernel, prefs, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	workspace := service.Contexts.Open(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Hold contextsNotifyMu so activation pauses right between WaitReady and notification.
	service.contextsNotifyMu.Lock()
	readySeen := make(chan string, 1)
	kernel.onReadySent = func(sessionID string) {
		select {
		case readySeen <- sessionID:
		default:
		}
	}
	resultCh := make(chan error, 1)
	go func() {
		resultCh <- service.ActivateBuildBackends(ctx, workspace.ContextRef, []BuildBackendTarget{{PluginID: pluginID, Version: "1.0.0"}})
	}()

	var firstSessionID string
	select {
	case firstSessionID = <-readySeen:
	case <-ctx.Done():
		service.contextsNotifyMu.Unlock()
		t.Fatal("timed out waiting for first backend session readiness")
	}
	// EnsureBackendVersion joins the in-flight start's completion channel and WaitReady
	// waits on the session's state channel without polling or sleeps.
	firstSession, err := service.Host.EnsureBackendVersion(ctx, pluginID, "1.0.0")
	if err != nil || firstSession.Session.ID != firstSessionID {
		service.contextsNotifyMu.Unlock()
		t.Fatalf("capture first session = (%v, %v), want %s", firstSession, err, firstSessionID)
	}
	if err := firstSession.WaitReady(ctx); err != nil {
		service.contextsNotifyMu.Unlock()
		t.Fatalf("wait first session ready = %v", err)
	}

	// Detach first session and start a replacement before releasing contextsNotifyMu.
	stopFirst := service.Host.Detach(pluginID)
	defer stopFirst()
	replacement, err := service.Host.EnsureBackendVersion(ctx, pluginID, "1.0.0")
	if err != nil {
		service.contextsNotifyMu.Unlock()
		t.Fatalf("start replacement session = %v", err)
	}
	if err := replacement.WaitReady(ctx); err != nil {
		service.contextsNotifyMu.Unlock()
		t.Fatalf("wait replacement ready = %v", err)
	}
	if replacement.Session.ID == firstSessionID {
		service.contextsNotifyMu.Unlock()
		t.Fatalf("replacement session reused first ID %s", firstSessionID)
	}
	// NotifySession on a detached session refuses delivery instead of hitting Core or replacement.
	if delivered, notifyErr := service.Host.NotifySession(ctx, firstSession, grantWorkspace, notifyDidChangeCtxs, json.RawMessage(`{"revision":1}`)); notifyErr != nil || delivered {
		service.contextsNotifyMu.Unlock()
		t.Fatalf("NotifySession on detached first session = (%v, %v), want (false, nil)", delivered, notifyErr)
	}
	service.contextsNotifyMu.Unlock()

	err = <-resultCh
	if !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("replaced activation err = %v, want ErrBackendSuperseded", err)
	}
	// Neither the superseded first session nor the replacement should have been marked notified by the stale call.
	kernel.mu.Lock()
	notified := append([]string(nil), kernel.notified...)
	kernel.mu.Unlock()
	if len(notified) != 0 {
		t.Fatalf("stale activation delivered notifications after replacement: %v", notified)
	}
	// A fresh activation delivers to the replacement session cleanly.
	if err := service.ActivateBuildBackends(ctx, workspace.ContextRef, []BuildBackendTarget{{PluginID: pluginID, Version: "1.0.0"}}); err != nil {
		t.Fatalf("fresh activation on replacement = %v", err)
	}
	kernel.mu.Lock()
	notified = append([]string(nil), kernel.notified...)
	kernel.mu.Unlock()
	want := replacement.Session.ID + ":" + notifyDidChangeCtxs
	if len(notified) != 1 || notified[0] != want {
		t.Fatalf("notified = %v, want [%s]", notified, want)
	}

	// Concurrent detach while SendPluginHostNotification is in flight classifies Core's
	// shutdown/not-ready error as ErrBackendSuperseded instead of a spurious failure.
	service.Contexts.Open(t.TempDir())
	var stopReplacement func()
	kernel.mu.Lock()
	kernel.onNotify = func(sessionID string) error {
		if sessionID == replacement.Session.ID {
			stopReplacement = service.Host.Detach(pluginID)
			return errors.New("Language server is not ready.")
		}
		return nil
	}
	kernel.mu.Unlock()
	service.contextsNotifyMu.Lock()
	err = service.notifyWorkspaceContextSessionLocked(ctx, replacement, service.Contexts.Revision(), json.RawMessage(`{"revision":99}`))
	service.contextsNotifyMu.Unlock()
	if stopReplacement != nil {
		defer stopReplacement()
	}
	if !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("notify error during concurrent detach = %v, want ErrBackendSuperseded", err)
	}
}
