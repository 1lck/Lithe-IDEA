package pluginservice

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestViewBackendLastOwnerConsent(t *testing.T) {
	if !offersRelease(json.RawMessage(`{"releaseBackend":true}`)) {
		t.Fatal("release consent was ignored")
	}
	for _, answer := range []string{"", "null", "{}", `{"releaseBackend":false}`, `{"releaseBackend":"yes"}`, `{"releaseBackend":true,"other":"another"}`} {
		if offersRelease(json.RawMessage(answer)) {
			t.Fatalf("treated %q as release consent", answer)
		}
	}
	s := &Service{resources: newHostResources()}
	s.Host = newBackendHost(s)
	const id = "dev.lithe.test.view-lifetime"
	current := &BackendSession{host: s.Host, PluginID: id, Session: pluginbackend.Session{ID: "view-process"}, changed: make(chan struct{}), waiters: make(map[string]chan core.BackendEvent)}
	s.Host.sessions[id] = current
	old := &BackendSession{host: s.Host, PluginID: id}
	if s.detachIdleViewBackend(old) {
		t.Fatal("detached a replacement process")
	}
	unwatch := s.WatchView(id, "another", func() {})
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached while a new sibling view was opening")
	}
	unwatch()
	current.waiters["pending"] = make(chan core.BackendEvent, 1)
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached during a pending call")
	}
	delete(current.waiters, "pending")
	s.Host.starting[id] = &backendStart{}
	if s.detachIdleViewBackend(current) {
		t.Fatal("interfered with a restart")
	}
	delete(s.Host.starting, id)
	current.openChannels = 1
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached with a live backend channel")
	}
	current.openChannels = 0
	current.openViews = 1
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached with a process view")
	}
	current.openViews = 0
	caller := pluginhost.Caller{PluginID: id, SessionID: current.Session.ID}
	hold := s.resources.add(caller, ContextRef{ContextID: "ctx", Generation: 1}, func() {})
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached with a host resource")
	}
	s.resources.dispose(caller, hold)
	s.Host.SetIdlePolicy(0, func(string) bool { return false })
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached despite an external hold")
	}
	s.Host.SetIdlePolicy(0, nil)
	changed := current.changed
	defer s.WatchView("dev.lithe.test.another", "unrelated", func() {})()
	if !s.detachIdleViewBackend(current) || !current.isDetached() || s.Host.Running(id) != nil {
		t.Fatal("did not release the idle owner")
	}
	select {
	case <-changed:
	default:
		t.Fatal("waiters were not notified when the backend was retired")
	}
	if _, ok := s.Host.retiring[current]; !ok {
		t.Fatal("lost the process before disposal")
	}
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached twice")
	}
}

func TestViewBackendReleaseHintRequiresOneField(t *testing.T) {
	if offersRelease(json.RawMessage(`{"releaseBackend":false,"releaseBackend":true}`)) {
		t.Fatal("ambiguous close response released the backend")
	}
	if !offersRelease(json.RawMessage(` { "releaseBackend" : true } `)) {
		t.Fatal("rejected ordinary JSON whitespace")
	}
}

func TestCallViewReleaseRequiresTheSameOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	kernel := newViewHostTestKernel()
	pluginRoot := t.TempDir()
	manifest := loadViewPanelManifestWithoutTools(t)
	const id = "dev.lithe.fixture.view-panel"
	installViewHostPlugin(t, pluginRoot, id, "1.0.0", manifest)
	service, err := Open(kernel, store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })
	if err := service.Manager.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	workspace := service.Contexts.Open(t.TempDir())
	kernel.onInvoke = func(call viewInvocation, events chan core.BackendEvent) {
		var request struct{ Event string }
		if err := json.Unmarshal(call.params, &request); err != nil {
			t.Error(err)
		}
		value := json.RawMessage(`{"value":{"view":[]}}`)
		if request.Event == "close" {
			value = json.RawMessage(`{"value":{"releaseBackend":true}}`)
		}
		events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Result: value}
	}
	tool := ToolWindow{PluginID: id, Manifest: manifest, ID: id + ".explorer", View: "explorer.draw"}
	send := func(event, instance string, lifetime *ViewLifetime) {
		t.Helper()
		data, err := json.Marshal(map[string]string{"event": event, "instance": instance})
		if err != nil {
			t.Fatal(err)
		}
		call := ToolWindowViewCall(tool, workspace.Path, data, nil, event == "close")
		call.Lifetime = lifetime
		if _, _, err := service.CallView(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	// A plugin's reply cannot opt itself into a lifetime Core did not grant.
	send("open", "ordinary", nil)
	first := service.Host.Running(id)
	send("close", "ordinary", nil)
	if first == nil || service.Host.Running(id) != first {
		t.Fatal("ordinary close stopped the backend")
	}
	var lifetime ViewLifetime
	send("open", "current", &lifetime)
	send("close", "stale", &lifetime)
	if service.Host.Running(id) != first {
		t.Fatal("stale close stopped the active instance")
	}
	send("close", "current", &lifetime)
	if service.Host.Running(id) != nil {
		t.Fatal("last consenting view did not release its backend")
	}
	send("open", "replacement", nil)
	replacement := service.Host.Running(id)
	send("close", "current", &lifetime)
	if replacement == nil || replacement == first || service.Host.Running(id) != replacement {
		t.Fatal("old instance released the replacement process")
	}
}
