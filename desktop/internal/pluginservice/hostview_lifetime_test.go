package pluginservice

import (
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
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
	s := &Service{}
	s.Host = newBackendHost(s)
	const id = "dev.lithe.test.view-lifetime"
	current := &BackendSession{PluginID: id, waiters: make(map[string]chan core.BackendEvent)}
	s.Host.sessions[id] = current
	old := &BackendSession{PluginID: id}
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
	defer s.WatchView("dev.lithe.test.another", "unrelated", func() {})()
	if !s.detachIdleViewBackend(current) || !current.isDetached() || s.Host.Running(id) != nil {
		t.Fatal("did not release the idle owner")
	}
	if s.detachIdleViewBackend(current) {
		t.Fatal("detached twice")
	}
}
