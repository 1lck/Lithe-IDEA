package pluginservice

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

func TestBackendHostIdlePolicyStopsIdleSessionAndRespectsHolds(t *testing.T) {
	service := openHostService(t)
	service.Host = newBackendHost(service)

	var allowStop atomic.Bool
	const pluginID = "dev.lithe.test.idle"
	serveCtx, cancel := context.WithCancel(context.Background())
	session := &BackendSession{
		host:       service.Host,
		PluginID:   pluginID,
		Session:    pluginbackend.Session{ID: "session-idle-1"},
		cancel:     cancel,
		done:       make(chan struct{}),
		functions:  make(map[string]bool),
		waiters:    make(map[string]chan core.BackendEvent),
		progress:   make(map[string]func(json.RawMessage)),
		changed:    make(chan struct{}),
		lastActive: time.Now(),
	}
	service.Host.mu.Lock()
	service.Host.sessions[pluginID] = session
	service.Host.mu.Unlock()
	go func() {
		defer close(session.done)
		defer session.stopIdleTimer()
		<-serveCtx.Done()
		session.mu.Lock()
		session.ended = true
		session.signal()
		session.mu.Unlock()
	}()
	t.Cleanup(func() {
		service.Host.StopAll()
		<-session.done
	})

	// Register a host resource and keep allowStop=false: idle checks must not stop the session.
	subID := service.resources.add(pluginhost.Caller{PluginID: pluginID, SessionID: session.Session.ID}, ContextRef{ContextID: "ctx", Generation: 1}, func() {})
	service.Host.SetIdlePolicy(25*time.Millisecond, func(id string) bool {
		return id == pluginID && allowStop.Load()
	})
	time.Sleep(60 * time.Millisecond)
	if service.Host.Running(pluginID) == nil {
		t.Fatal("backend stopped while holding host resource and external hold")
	}

	// Release host resource and external hold: idle policy should detach and stop the session.
	service.resources.dispose(pluginhost.Caller{PluginID: pluginID, SessionID: session.Session.ID}, subID)
	allowStop.Store(true)

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	select {
	case <-session.done:
	case <-deadline.C:
		t.Fatal("idle backend was not stopped after holds cleared")
	}
	if service.Host.Running(pluginID) != nil {
		t.Fatal("idle backend remained registered in host after stopping")
	}
}
