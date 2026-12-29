package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// viewParams is what viewEvent sends for call, by key.
func viewParams(t *testing.T, s *Service, call ViewCall) map[string]json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	data, err := s.viewEvent(ctx, call)
	if err != nil {
		t.Fatal(err)
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(data, &params); err != nil {
		t.Fatal(err)
	}
	return params
}

// viewSettingsOf is the settings params carried.
func viewSettingsOf(t *testing.T, params map[string]json.RawMessage) ViewSettings {
	t.Helper()
	var settings ViewSettings
	if err := json.Unmarshal(params["settings"], &settings); err != nil {
		t.Fatalf("settings %s: %v", params["settings"], err)
	}
	return settings
}

// A settings page's event keeps the settings it carries, the draft with them, and gains the
// surface it is shown on.
func TestViewEventKeepsTheSettingsThePageSent(t *testing.T) {
	s := &Service{Settings: pluginsettings.New(core.NewClient(), t.TempDir())}
	params := viewParams(t, s, ViewCall{
		Manifest: json.RawMessage(`{}`),
		Surface:  core.PluginViewSurface{SettingRegionID: "overview"},
		Event:    json.RawMessage(`{"event":"click","node":"probe","settings":{"effective":{"threads":4},"draft":{"threads":8}}}`),
	})
	if string(params["event"]) != `"click"` || string(params["node"]) != `"probe"` {
		t.Fatalf("the event's own params changed: %v", params)
	}
	var surface core.PluginViewSurface
	if err := json.Unmarshal(params["surface"], &surface); err != nil || surface.SettingRegionID != "overview" {
		t.Fatalf("surface %s, %v", params["surface"], err)
	}
	settings := viewSettingsOf(t, params)
	if string(settings.Effective["threads"]) != `4` || string(settings.Draft["threads"]) != `8` {
		t.Fatalf("the page's settings were replaced: %+v", settings)
	}
}

// A tool window's event carries the saved values in force with an empty draft: none for a
// host without a settings store, and Core's projection of the manifest's settings otherwise.
func TestViewEventAddsTheSavedSettingsForAToolWindow(t *testing.T) {
	bare := viewSettingsOf(t, viewParams(t, &Service{}, ViewCall{Event: json.RawMessage(`{"event":"open"}`)}))
	if bare.Effective == nil || len(bare.Effective) != 0 || bare.Draft == nil || len(bare.Draft) != 0 {
		t.Fatalf("a host without a settings store sent %+v", bare)
	}

	manifest, err := os.ReadFile(contractfixture.Path("fixtures/settings/settings.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Settings: pluginsettings.New(core.NewClient(), t.TempDir())}
	params := viewParams(t, s, ViewCall{
		Manifest: manifest, Workspace: t.TempDir(),
		Surface: core.PluginViewSurface{ToolWindowID: "fixture.tool"},
		Event:   json.RawMessage(`{"event":"open"}`),
	})
	settings := viewSettingsOf(t, params)
	for _, id := range []string{"dialyzer", "checks"} {
		if len(settings.Effective[id]) == 0 {
			t.Errorf("the saved value of %s is not carried: %v", id, settings.Effective)
		}
	}
	if settings.Draft == nil || len(settings.Draft) != 0 {
		t.Fatalf("a tool window carried the drafts %v", settings.Draft)
	}
}

// Settings that cannot be read fail the event, except a close, which still reaches the
// backend so the view's state ends.
func TestViewEventFailsWithoutTheSettingsUnlessItCloses(t *testing.T) {
	s := &Service{Settings: pluginsettings.New(core.NewClient(), t.TempDir())}
	call := ViewCall{Manifest: json.RawMessage(`{"not":"a manifest"}`), Event: json.RawMessage(`{"event":"open"}`)}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := s.viewEvent(ctx, call); err == nil {
		t.Fatal("an event went out without the settings it could not read")
	}
	call.Event, call.Close = json.RawMessage(`{"event":"close"}`), true
	params := viewParams(t, s, call)
	if string(params["event"]) != `"close"` {
		t.Fatalf("the close event = %v", params)
	}
	if settings, ok := params["settings"]; ok {
		t.Fatalf("a close carried settings it could not read: %s", settings)
	}
}

func TestViewEventRefusesParamsThatAreNotAnObject(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := (&Service{}).viewEvent(ctx, ViewCall{Event: json.RawMessage(`["open"]`)}); err == nil {
		t.Fatal("a list was sent as an event's params")
	}
}

type viewInvocation struct {
	session   string
	operation string
	function  string
	params    json.RawMessage
	workspace json.RawMessage
}

type viewHostTestKernel struct {
	*fakeKernel
	real *core.Client

	mu       sync.Mutex
	sessions map[string]chan core.BackendEvent
	starts   []string
	calls    []viewInvocation
	cancels  []string
	onInvoke func(call viewInvocation, events chan core.BackendEvent)
}

func newViewHostTestKernel() *viewHostTestKernel {
	return &viewHostTestKernel{
		fakeKernel: &fakeKernel{},
		real:       core.NewClient(),
		sessions:   make(map[string]chan core.BackendEvent),
	}
}

func (k *viewHostTestKernel) ValidatePluginManifest(ctx context.Context, manifest json.RawMessage, capabilities map[string][]int) (json.RawMessage, error) {
	return k.real.ValidatePluginManifest(ctx, manifest, capabilities)
}

func (k *viewHostTestKernel) PlanPluginBackend(ctx context.Context, manifest json.RawMessage, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.real.PlanPluginBackend(ctx, manifest, directories)
}

func (k *viewHostTestKernel) ReadPluginSettingsState(ctx context.Context, manifest json.RawMessage, workspace, scope *string, localization *core.PluginSettingsLocalizationRequest) (core.PluginSettingsState, error) {
	return k.real.ReadPluginSettingsState(ctx, manifest, workspace, scope, localization)
}

func (k *viewHostTestKernel) PluginWorkflow(ctx context.Context, request, result any) error {
	return k.real.PluginWorkflow(ctx, request, result)
}

func (k *viewHostTestKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	sessionID := "session-" + request.PluginID
	if _, exists := k.sessions[sessionID]; exists {
		sessionID += "-" + strconv.Itoa(len(k.starts)+1)
	}
	events := make(chan core.BackendEvent, 32)
	events <- core.BackendEvent{Type: "functionsChanged", Result: json.RawMessage(`{"functions":["explorer.draw","settings.overview"]}`)}
	events <- core.BackendEvent{Type: "stateChanged", State: "ready"}
	k.sessions[sessionID] = events
	k.starts = append(k.starts, request.PluginID)
	return core.PluginBackendStarted{SessionID: sessionID}, nil
}

func (k *viewHostTestKernel) WaitBackendEvents(ctx context.Context, sessionID string, _ int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	events := k.sessions[sessionID]
	k.mu.Unlock()
	if events == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	select {
	case event := <-events:
		return []core.BackendEvent{event}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *viewHostTestKernel) InvokePluginFunctionInContext(_ context.Context, sessionID, operation, _, function string, params, workspaceContext json.RawMessage, timeout int) (string, error) {
	if timeout != 2000 {
		return "", fmt.Errorf("declarative view timeout = %d ms, want 2000", timeout)
	}
	k.mu.Lock()
	events := k.sessions[sessionID]
	onInvoke := k.onInvoke
	call := viewInvocation{
		session:   sessionID,
		operation: operation,
		function:  function,
		params:    append(json.RawMessage(nil), params...),
		workspace: append(json.RawMessage(nil), workspaceContext...),
	}
	k.calls = append(k.calls, call)
	k.mu.Unlock()
	if onInvoke != nil && events != nil {
		onInvoke(call, events)
	}
	return operation, nil
}

func (k *viewHostTestKernel) CancelPluginOperation(_ context.Context, sessionID, operation string) error {
	k.mu.Lock()
	k.cancels = append(k.cancels, sessionID+":"+operation)
	k.mu.Unlock()
	return nil
}

func (k *viewHostTestKernel) StopPluginBackend(_ context.Context, sessionID string, _ int) (core.PluginBackendStopReceipt, error) {
	k.mu.Lock()
	events := k.sessions[sessionID]
	k.mu.Unlock()
	if events != nil {
		select {
		case events <- core.BackendEvent{Type: "stateChanged", State: "stopped"}:
		default:
		}
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *viewHostTestKernel) DestroyPluginBackend(_ context.Context, _ string) (core.PluginBackendDestroyReceipt, error) {
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func installViewHostPlugin(t *testing.T, pluginRoot, id, version string, manifest []byte) {
	t.Helper()
	dir := filepath.Join(pluginRoot, id, version)
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	data := runtimeFixtureBinary(t)
	if err := os.WriteFile(filepath.Join(dir, "bin", "backend"), data, 0o700); err != nil {
		t.Fatal(err)
	}
}

func loadViewPanelManifestWithoutTools(t *testing.T) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(contractfixture.Path("fixtures/ui/view-panel.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	// requiresTools is unrelated to view dispatch and would require a local node tool binary.
	delete(manifest, "requiresTools")
	trimmed, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return trimmed
}

func TestCallViewValidationActivationPatchRejectionAndClose(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	if _, _, err := (*Service)(nil).CallView(ctx, ViewCall{Function: "explorer.draw"}); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("nil Service err = %v, want ErrBackendUnavailable", err)
	}

	kernel := newViewHostTestKernel()
	pluginRoot := t.TempDir()
	manifest := loadViewPanelManifestWithoutTools(t)
	const pluginID = "dev.lithe.fixture.view-panel"
	installViewHostPlugin(t, pluginRoot, pluginID, "1.0.0", manifest)

	service, err := Open(kernel, store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}

	// A view's function comes from a manifest Core validated, and Core's function
	// request refuses one the session did not register; the host keeps no copy of
	// the function ID rule (#1892).

	// Close on a stopped backend returns without starting it.
	if view, changed, err := service.CallView(ctx, ToolWindowViewCall(ToolWindow{
		PluginID: pluginID, Manifest: manifest, ID: pluginID + ".explorer", View: "explorer.draw",
	}, "", json.RawMessage(`{"event":"close","instance":"v0"}`), nil, true)); err != nil || changed || view != nil {
		t.Fatalf("close on stopped backend = (%s, %v, %v)", view, changed, err)
	}
	if len(kernel.starts) != 0 {
		t.Fatalf("close started backend: %v", kernel.starts)
	}

	// Tool window without onView:<id> activation event does not start a stopped backend.
	if _, _, err := service.CallView(ctx, ToolWindowViewCall(ToolWindow{
		PluginID: pluginID, Manifest: manifest, ID: pluginID + ".other", View: "explorer.draw",
	}, "", json.RawMessage(`{"event":"open","instance":"v0"}`), nil, false)); !errors.Is(err, ErrViewNotActivating) {
		t.Fatalf("unactivated view err = %v, want ErrViewNotActivating", err)
	}
	if len(kernel.starts) != 0 {
		t.Fatalf("unactivated view started backend: %v", kernel.starts)
	}

	workspace := service.Contexts.Open(t.TempDir())
	var nextAnswer json.RawMessage
	kernel.onInvoke = func(call viewInvocation, events chan core.BackendEvent) {
		result, _ := json.Marshal(map[string]json.RawMessage{"value": nextAnswer})
		events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Result: result}
	}

	tool := ToolWindow{PluginID: pluginID, Manifest: manifest, ID: pluginID + ".explorer", View: "explorer.draw"}
	nextAnswer = json.RawMessage(`{"view":[{"type":"label","id":"count","text":"2 modules"}]}`)
	initialView, changed, err := service.CallView(ctx, ToolWindowViewCall(tool, workspace.Path, json.RawMessage(`{"event":"open","instance":"v1"}`), nil, false))
	if err != nil || !changed || !strings.Contains(string(initialView), `"2 modules"`) {
		t.Fatalf("initial CallView = (%s, %v, %v)", initialView, changed, err)
	}
	if len(kernel.starts) != 1 {
		t.Fatalf("starts = %v, want 1", kernel.starts)
	}
	firstCall := kernel.calls[len(kernel.calls)-1]
	if firstCall.function != "explorer.draw" || string(firstCall.workspace) == "" {
		t.Fatalf("first call = %+v", firstCall)
	}
	var sentParams map[string]json.RawMessage
	if err := json.Unmarshal(firstCall.params, &sentParams); err != nil {
		t.Fatal(err)
	}
	settings := viewSettingsOf(t, sentParams)
	if string(settings.Effective["offline"]) != "false" || string(settings.Effective["layout"]) != `"tree"` {
		t.Fatalf("effective settings = %+v", settings)
	}

	// Patch updates the drawn view via Core ApplyPluginViewResult.
	nextAnswer = json.RawMessage(`{"patches":[{"op":"set","id":"count","fields":{"text":"3 modules"}}]}`)
	patchedView, changed, err := service.CallView(ctx, ToolWindowViewCall(tool, workspace.Path, json.RawMessage(`{"event":"click","instance":"v1","node":"refresh"}`), initialView, false))
	if err != nil || !changed || !strings.Contains(string(patchedView), `"3 modules"`) {
		t.Fatalf("patched CallView = (%s, %v, %v)", patchedView, changed, err)
	}

	// SettingsViewCall delivers settingRegionID surface and preserves page settings.
	nextAnswer = json.RawMessage(`{"view":[{"type":"toggle","id":"offline","label":"Work offline","setting":"offline"}]}`)
	editor := SettingsEditor{entry: pluginmanager.Entry{Installed: pluginpkg.Installed{ID: pluginID}}, manifest: manifest}
	settingsView, changed, err := service.CallView(ctx, SettingsViewCall(editor, "overview", "settings.overview", workspace.Path, json.RawMessage(`{"event":"open","instance":"s1","settings":{"effective":{"offline":true},"draft":{}}}`), nil, false))
	if err != nil || !changed || !strings.Contains(string(settingsView), `"offline"`) {
		t.Fatalf("settings CallView = (%s, %v, %v)", settingsView, changed, err)
	}

	// Invalid view returned by backend is rejected by Core with *MarketplaceRejection.
	nextAnswer = json.RawMessage(`{"view":[{"type":"webview","url":"https://example.com"}]}`)
	_, _, err = service.CallView(ctx, ToolWindowViewCall(tool, workspace.Path, json.RawMessage(`{"event":"click","instance":"v1"}`), patchedView, false))
	var rejection *core.MarketplaceRejection
	if !errors.As(err, &rejection) || rejection.Code != "plugin.ui.invalidView" || rejection.Field != "result.view[0].type" {
		t.Fatalf("invalid view err = %v, want plugin.ui.invalidView on result.view[0].type", err)
	}

	// Close on a running backend sends close and returns nil without applying a view.
	nextAnswer = json.RawMessage(`null`)
	closedView, changed, err := service.CallView(ctx, ToolWindowViewCall(tool, workspace.Path, json.RawMessage(`{"event":"close","instance":"v1"}`), patchedView, true))
	if err != nil || changed || closedView != nil {
		t.Fatalf("close on running backend = (%s, %v, %v)", closedView, changed, err)
	}
	if last := kernel.calls[len(kernel.calls)-1]; !strings.Contains(string(last.params), `"event":"close"`) {
		t.Fatalf("last call params = %s, want close", last.params)
	}
}

func TestCallViewCancellationCancelsBackendOperation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	kernel := newViewHostTestKernel()
	pluginRoot := t.TempDir()
	manifest := loadViewPanelManifestWithoutTools(t)
	const pluginID = "dev.lithe.fixture.view-panel"
	installViewHostPlugin(t, pluginRoot, pluginID, "1.0.0", manifest)

	service, err := Open(kernel, store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}

	invoked := make(chan viewInvocation, 1)
	kernel.onInvoke = func(call viewInvocation, _ chan core.BackendEvent) {
		invoked <- call
	}

	callCtx, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	done := make(chan error, 1)
	go func() {
		_, _, err := service.CallView(callCtx, ToolWindowViewCall(ToolWindow{
			PluginID: pluginID, Manifest: manifest, ID: pluginID + ".explorer", View: "explorer.draw",
		}, "", json.RawMessage(`{"event":"open","instance":"v1"}`), nil, false))
		done <- err
	}()

	var call viewInvocation
	select {
	case call = <-invoked:
	case <-ctx.Done():
		t.Fatal("CallView did not invoke backend")
	}
	cancelCall()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled CallView err = %v, want context.Canceled", err)
		}
	case <-ctx.Done():
		t.Fatal("cancelled CallView did not return")
	}

	kernel.mu.Lock()
	cancels := append([]string(nil), kernel.cancels...)
	kernel.mu.Unlock()
	wantCancel := call.session + ":" + call.operation
	if len(cancels) != 1 || cancels[0] != wantCancel {
		t.Fatalf("cancels = %v, want [%s]", cancels, wantCancel)
	}
}

func TestWatchViewAndHostRefreshEnforcePluginSessionAndContext(t *testing.T) {
	kernel := newViewHostTestKernel()
	pluginRoot := t.TempDir()
	manifest := loadViewPanelManifestWithoutTools(t)
	const pluginID = "dev.lithe.fixture.view-panel"
	const otherPluginID = "dev.lithe.test.other"
	installViewHostPlugin(t, pluginRoot, pluginID, "1.0.0", manifest)
	otherManifest := json.RawMessage(strings.ReplaceAll(string(manifest), pluginID, otherPluginID))
	installViewHostPlugin(t, pluginRoot, otherPluginID, "1.0.0", otherManifest)

	service, err := Open(kernel, store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.AttachWorkbench(&workflowWindow{fakeWorkbench: &fakeWorkbench{}}); err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	if err := service.Manager.SetEnabled(otherPluginID, true); err != nil {
		t.Fatal(err)
	}

	workspace := service.Contexts.Open(t.TempDir())
	otherWorkspace := service.Contexts.Open(t.TempDir())

	// The interaction deadline starts after the fixture packages are installed.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	session, err := service.Host.EnsureBackend(ctx, pluginID)
	if err != nil {
		t.Fatal(err)
	}
	otherSession, err := service.Host.EnsureBackend(ctx, otherPluginID)
	if err != nil {
		t.Fatal(err)
	}

	wakes := 0
	unwatch := service.WatchView(pluginID, "view-1", func() { wakes++ })
	defer unwatch()

	refreshAs := func(caller pluginhost.Caller, ws WorkspaceContext, instance string) (json.RawMessage, *pluginhost.Failure) {
		cctx := pluginhost.WithCaller(ctx, caller)
		params := `{` + contextJSONOf(ws) + `,"instance":"` + instance + `"}`
		return service.HostServices.Respond(cctx, pluginhost.MethodPrefix+"views/refresh", json.RawMessage(params))
	}
	owner := pluginhost.Caller{PluginID: pluginID, SessionID: session.Session.ID}

	// Unbound watch has no session/context yet and is rejected.
	if _, refusal := refreshAs(owner, workspace, "view-1"); refusal == nil || refusal.Code != CodeNotFound || wakes != 0 {
		t.Fatalf("unbound refresh = %+v, wakes=%d", refusal, wakes)
	}

	// A CallView binds sessionID and workspace context to the watched instance.
	kernel.onInvoke = func(call viewInvocation, events chan core.BackendEvent) {
		events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Result: json.RawMessage(`{"value":{"view":[]}}`)}
	}
	if _, _, err := service.CallView(ctx, ToolWindowViewCall(ToolWindow{
		PluginID: pluginID, Manifest: manifest, ID: pluginID + ".explorer", View: "explorer.draw",
	}, workspace.Path, json.RawMessage(`{"event":"open","instance":"view-1"}`), nil, false)); err != nil {
		t.Fatal(err)
	}

	if _, refusal := refreshAs(pluginhost.Caller{PluginID: otherPluginID, SessionID: otherSession.Session.ID}, workspace, "view-1"); refusal == nil || refusal.Code != CodeNotFound || wakes != 0 {
		t.Fatalf("foreign plugin refresh = %+v, wakes=%d", refusal, wakes)
	}
	if _, refusal := refreshAs(pluginhost.Caller{PluginID: pluginID, SessionID: "stale-session"}, workspace, "view-1"); refusal == nil || refusal.Code != pluginhost.CodeCancelled || wakes != 0 {
		t.Fatalf("wrong session refresh = %+v, wakes=%d", refusal, wakes)
	}
	if _, refusal := refreshAs(owner, otherWorkspace, "view-1"); refusal == nil || refusal.Code != CodeNotFound || wakes != 0 {
		t.Fatalf("wrong workspace refresh = %+v, wakes=%d", refusal, wakes)
	}
	if _, refusal := refreshAs(owner, workspace, "view-999"); refusal == nil || refusal.Code != CodeNotFound || wakes != 0 {
		t.Fatalf("unknown instance refresh = %+v, wakes=%d", refusal, wakes)
	}

	res, refusal := refreshAs(owner, workspace, "view-1")
	if refusal != nil || !strings.Contains(string(res), `"refreshed":true`) || wakes != 1 {
		t.Fatalf("owner refresh = (%s, %+v), wakes=%d", res, refusal, wakes)
	}

	unwatch()
	if _, refusal := refreshAs(owner, workspace, "view-1"); refusal == nil || refusal.Code != CodeNotFound || wakes != 1 {
		t.Fatalf("after unwatch refresh = %+v, wakes=%d", refusal, wakes)
	}
}

func TestViewsNotifyGlobalWorkspaceAndPluginIsolation(t *testing.T) {
	kernel := newViewHostTestKernel()
	pluginRoot := t.TempDir()
	manifest := loadViewPanelManifestWithoutTools(t)
	const pluginID = "dev.lithe.fixture.view-panel"
	const otherPluginID = "dev.lithe.test.other"
	installViewHostPlugin(t, pluginRoot, pluginID, "1.0.0", manifest)
	otherManifest := json.RawMessage(strings.ReplaceAll(string(manifest), pluginID, otherPluginID))
	installViewHostPlugin(t, pluginRoot, otherPluginID, "1.0.0", otherManifest)

	service, err := Open(kernel, store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.AttachWorkbench(&workflowWindow{fakeWorkbench: &fakeWorkbench{}}); err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	if err := service.Manager.SetEnabled(otherPluginID, true); err != nil {
		t.Fatal(err)
	}

	wsA := service.Contexts.Open(t.TempDir())
	wsB := service.Contexts.Open(t.TempDir())

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	session, err := service.Host.EnsureBackend(ctx, pluginID)
	if err != nil {
		t.Fatal(err)
	}
	owner := pluginhost.Caller{PluginID: pluginID, SessionID: session.Session.ID}
	notifyAs := func(caller pluginhost.Caller, params string) (json.RawMessage, *pluginhost.Failure) {
		return service.HostServices.Respond(pluginhost.WithCaller(ctx, caller), pluginhost.MethodPrefix+"views/notify", json.RawMessage(params))
	}

	// Zero open native views is valid and returns {"notified":0}.
	res, refusal := notifyAs(owner, `{"topic":"account"}`)
	if refusal != nil || string(res) != `{"notified":0}` {
		t.Fatalf("empty notify = (%s, %+v), want {\"notified\":0}", res, refusal)
	}

	var gotA, gotB, gotSettings, gotOther []string
	unwatchA := service.WatchNativeView(pluginID, wsA.Path, func(topic string, payload []byte) bool {
		gotA = append(gotA, topic+":"+string(payload))
		return true
	})
	defer unwatchA()
	// A second project tab assembles its own service over the same installation.
	second, err := OpenAnother(kernel, service.preferences, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { second.DetachWorkspaces()() })
	unwatchB := second.WatchNativeView(pluginID, wsB.Path, func(topic string, payload []byte) bool {
		gotB = append(gotB, topic+":"+string(payload))
		return true
	})
	defer unwatchB()
	unwatchSettings := service.WatchNativeView(pluginID, "", func(topic string, payload []byte) bool {
		gotSettings = append(gotSettings, topic+":"+string(payload))
		return true
	})
	defer unwatchSettings()
	// A native view without lithe_native_notify returns false and does not count.
	unwatchNoHook := service.WatchNativeView(pluginID, wsA.Path, func(string, []byte) bool { return false })
	defer unwatchNoHook()
	// Another plugin's view is never notified.
	unwatchOther := service.WatchNativeView(otherPluginID, wsA.Path, func(topic string, payload []byte) bool {
		gotOther = append(gotOther, topic+":"+string(payload))
		return true
	})
	defer unwatchOther()
	separate, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { separate.DetachWorkspaces()() })
	defer separate.WatchNativeView(pluginID, wsA.Path, func(string, []byte) bool {
		t.Error("notification crossed plugin installations")
		return true
	})()

	// Global broadcast (no context) reaches every open view of this plugin across workspaces and settings.
	res, refusal = notifyAs(owner, `{"topic":"account.changed","payload":{"rev":2}}`)
	if refusal != nil || string(res) != `{"notified":3}` {
		t.Fatalf("global notify = (%s, %+v), want {\"notified\":3}", res, refusal)
	}
	if len(gotA) != 1 || gotA[0] != `account.changed:{"rev":2}` ||
		len(gotB) != 1 || gotB[0] != `account.changed:{"rev":2}` ||
		len(gotSettings) != 1 || gotSettings[0] != `account.changed:{"rev":2}` ||
		len(gotOther) != 0 {
		t.Fatalf("global targets: A=%v B=%v settings=%v other=%v", gotA, gotB, gotSettings, gotOther)
	}

	// Context-scoped notify reaches only views in wsA.
	res, refusal = notifyAs(owner, `{`+contextJSONOf(wsA)+`,"topic":"preferences"}`)
	if refusal != nil || string(res) != `{"notified":1}` {
		t.Fatalf("scoped notify = (%s, %+v), want {\"notified\":1}", res, refusal)
	}
	if len(gotA) != 2 || gotA[1] != "preferences:" || len(gotB) != 1 || len(gotSettings) != 1 || len(gotOther) != 0 {
		t.Fatalf("scoped targets: A=%v B=%v settings=%v other=%v", gotA, gotB, gotSettings, gotOther)
	}

	// Unwatching removes the view cleanly.
	unwatchA()
	res, refusal = notifyAs(owner, `{`+contextJSONOf(wsA)+`,"topic":"preferences"}`)
	if refusal != nil || string(res) != `{"notified":0}` {
		t.Fatalf("after unwatch notify = (%s, %+v), want {\"notified\":0}", res, refusal)
	}

	// Validation refusals from Core reject bad topics, null payloads, and unknown options.
	for _, bad := range []struct {
		params string
		code   string
	}{
		{`{"topic":""}`, CodeInvalidParams},
		{`{"topic":"account","payload":null}`, CodeInvalidParams},
		{`{"topic":"account","instance":"v1"}`, CodeUnsupportedOption},
	} {
		if _, refusal := notifyAs(owner, bad.params); refusal == nil || refusal.Code != bad.code {
			t.Fatalf("bad %s = %+v, want %s", bad.params, refusal, bad.code)
		}
	}
}
