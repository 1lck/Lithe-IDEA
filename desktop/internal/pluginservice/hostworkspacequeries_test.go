package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

type workspaceActionWindow struct {
	fakeWorkbench
	received []string
	onCall   func()
}

func (w *workspaceActionWindow) WorkspaceAction(_ context.Context, workspace WorkspaceContext, method string, _ json.RawMessage) any {
	w.received = append(w.received, method)
	if w.onCall != nil {
		w.onCall()
	}
	return map[string]any{"contextID": workspace.ContextID}
}

func TestWorkspaceActionRejectsExpiredOwnerOrContext(t *testing.T) {
	w := &workspaceActionWindow{}
	s, ws := openDecodedEditorService(t, w)
	if granted := pluginhost.GrantServices([]string{methodWorkspaceRetain}, hostAPICatalog(t), s.HostServices); len(granted) != 1 || granted[0] != methodWorkspaceRetain {
		t.Fatalf("GrantServices(%s) = %v, want [%s]", methodWorkspaceRetain, granted, methodWorkspaceRetain)
	}
	s.Contexts.SetTrusted(ws.Path, true)
	runningActionSession(s, "fixture", "current")
	call := func(session string, ref ContextRef) (json.RawMessage, *pluginhost.Failure) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"context": ref})
		if err != nil {
			t.Fatal(err)
		}
		ctx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: "fixture", SessionID: session})
		return s.HostServices.Respond(ctx, pluginhost.MethodPrefix+"build/inspect", raw)
	}
	if _, rejected := call("ended", ws.ContextRef); rejected == nil {
		t.Fatal("accepted expired session")
	}
	next := ws.ContextRef
	next.Generation++
	if _, rejected := call("current", next); rejected == nil {
		t.Fatal("accepted foreign generation")
	}
	if len(w.received) != 0 {
		t.Fatal("stale request entered the window")
	}
	value, rejected := call("current", ws.ContextRef)
	if rejected != nil || len(value) == 0 || len(w.received) != 1 || w.received[0] != "build/inspect" {
		t.Fatalf("valid request %s %+v, received %v", value, rejected, w.received)
	}
	w.onCall = func() { s.Contexts.Close(ws.Path); s.Contexts.Open(ws.Path) }
	if value, rejected := call("current", ws.ContextRef); rejected == nil || len(value) != 0 {
		t.Fatal("returned a reply after the project reopened")
	}
	s.Contexts.Close(ws.Path)
	ws = s.Contexts.OpenWithTrust(ws.Path, false)
	if _, rejected := call("current", ws.ContextRef); rejected == nil || rejected.Code != pluginhost.CodePermissionDenied || len(w.received) != 2 {
		t.Fatalf("untrusted project reached host: %v", rejected)
	}
	s.Contexts.SetTrusted(ws.Path, true)
	w.onCall = nil
	for _, tc := range []struct {
		action string
		params map[string]any
	}{
		{"diagnostics/read", map[string]any{"context": ws.ContextRef, "operationID": "ide-build-1", "severity": "error"}},
		{"diagnostics/checkDocument", map[string]any{"context": ws.ContextRef, "path": "src/App.java"}},
		{"symbols/query", map[string]any{"context": ws.ContextRef, "kind": "workspace", "query": "Main"}},
	} {
		raw, err := json.Marshal(tc.params)
		if err != nil {
			t.Fatal(err)
		}
		ctx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: "fixture", SessionID: "current"})
		if value, refused := s.HostServices.Respond(ctx, pluginhost.MethodPrefix+tc.action, raw); refused != nil || len(value) == 0 {
			t.Fatalf("%s refused=%+v value=%s", tc.action, refused, value)
		}
		if got := w.received[len(w.received)-1]; got != tc.action {
			t.Fatalf("received %q, want %q", got, tc.action)
		}
	}
}

func TestWorkspaceActionPluginInstallUninstallReinstall(t *testing.T) {
	const pluginID = "dev.lithe.test.workspace-client"
	const manifestJSON = `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.workspace-client",
		"displayName": "Synthetic Workspace Client",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"requires": {"backend": 0, "settings": 0, "ui": 0},
		"permissions": ["backend.launch", "ui.contribute"],
		"settingRegions": [{"id": "connection", "keywords": ["Workspace"], "view": {"function": "settings.view"}}],
		"backend": {"launch": {"kind": "packaged", "path": "bin/backend"}}
	}`

	w := &workspaceActionWindow{}
	s, ws := openEditorServiceWith(t, core.NewClient(), w)
	s.Contexts.SetTrusted(ws.Path, true)

	install := func() {
		t.Helper()
		staging, err := pluginpkg.NewStaging(s.Root)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(staging, pluginpkg.ManifestFile), []byte(manifestJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := pluginpkg.Install(s.Root, pluginID, "1.0.0", staging); err != nil {
			t.Fatal(err)
		}
		if err := s.Manager.SetEnabled(pluginID, true); err != nil {
			t.Fatal(err)
		}
	}
	attachBackend := func(sessionID string, stopped *bool) {
		t.Helper()
		done := make(chan struct{})
		session := &BackendSession{
			host: s.Host, PluginID: pluginID, Session: pluginbackend.Session{ID: sessionID},
			functions: map[string]bool{"settings.view": true},
			waiters:   map[string]chan core.BackendEvent{},
			done:      done, changed: make(chan struct{}), ready: true, disposed: true,
			cancel: func() { *stopped = true; close(done) },
		}
		s.Host.mu.Lock()
		s.Host.sessions[pluginID] = session
		s.Host.mu.Unlock()
	}
	invoke := func(sessionID string) (json.RawMessage, *pluginhost.Failure) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"context": ws.ContextRef})
		if err != nil {
			t.Fatal(err)
		}
		ctx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: pluginID, SessionID: sessionID})
		return s.HostServices.Respond(ctx, pluginhost.MethodPrefix+"build/inspect", raw)
	}

	// 1. Install + enable: settings region is discoverable, state exists, workspace action works.
	install()
	editor, err := s.LoadSettingsEditor(t.Context(), pluginID, ws.Path, "")
	if err != nil || editor.Snapshot.State.Region == nil || editor.Snapshot.State.Region.ID != "connection" {
		t.Fatalf("LoadSettingsEditor after install = %+v, err=%v", editor.Snapshot.State.Region, err)
	}
	stateDir := filepath.Join(pluginpkg.DataRoot(s.Root, pluginID), "connections")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "active.json"), []byte(`{"port":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	firstStopped := false
	attachBackend("session-1", &firstStopped)
	if value, refused := invoke("session-1"); refused != nil || len(value) == 0 {
		t.Fatalf("installed workspace action failed: value=%s refused=%+v", value, refused)
	}

	// 2. Uninstall: backend stops, package and state disappear, settings entry vanishes, old session rejected.
	if err := s.Uninstall(t.Context(), pluginID, nil); err != nil {
		t.Fatal(err)
	}
	if !firstStopped || s.Host.Running(pluginID) != nil {
		t.Fatalf("uninstall did not stop backend (stopped=%v, running=%v)", firstStopped, s.Host.Running(pluginID))
	}
	if _, err := os.Stat(filepath.Join(s.Root, pluginID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("package directory survived uninstall: %v", err)
	}
	if _, err := os.Stat(pluginpkg.StateRoot(s.Root, pluginID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state directory survived uninstall: %v", err)
	}
	if _, err := s.LoadSettingsEditor(t.Context(), pluginID, ws.Path, ""); !errors.Is(err, pluginmanager.ErrUnknownPlugin) {
		t.Fatalf("settings entry survived uninstall: err=%v", err)
	}
	if _, refused := invoke("session-1"); refused == nil || refused.Code != pluginhost.CodeCancelled {
		t.Fatalf("uninstalled session was not revoked: %+v", refused)
	}

	// 3. Reinstall + re-enable: settings region returns, old session stays dead, new session recovers.
	install()
	reloaded, err := s.LoadSettingsEditor(t.Context(), pluginID, ws.Path, "")
	if err != nil || reloaded.Snapshot.State.Region == nil || reloaded.Snapshot.State.Region.ID != "connection" {
		t.Fatalf("LoadSettingsEditor after reinstall = %+v, err=%v", reloaded.Snapshot.State.Region, err)
	}
	secondStopped := false
	attachBackend("session-2", &secondStopped)
	if _, refused := invoke("session-1"); refused == nil || refused.Code != pluginhost.CodeCancelled {
		t.Fatalf("old session resurrected after reinstall: %+v", refused)
	}
	if value, refused := invoke("session-2"); refused != nil || len(value) == 0 {
		t.Fatalf("reinstalled session failed: value=%s refused=%+v", value, refused)
	}
}

func TestWorkspaceRetainSurvivesIdleReclaimAndReleasesOnDisposeOrClose(t *testing.T) {
	const pluginID = "dev.lithe.test.retain-idle"
	w := &workspaceActionWindow{}
	s, ws := openDecodedEditorService(t, w)
	if granted := pluginhost.GrantServices([]string{methodWorkspaceRetain}, hostAPICatalog(t), s.HostServices); len(granted) != 1 || granted[0] != methodWorkspaceRetain {
		t.Fatalf("GrantServices(%s) = %v, want [%s]", methodWorkspaceRetain, granted, methodWorkspaceRetain)
	}
	s.Contexts.SetTrusted(ws.Path, true)
	s.Host.SetIdlePolicy(40*time.Millisecond, nil)

	startSession := func(sessionID string) *BackendSession {
		t.Helper()
		serveCtx, cancel := context.WithCancel(context.Background())
		session := &BackendSession{
			host:       s.Host,
			PluginID:   pluginID,
			Session:    pluginbackend.Session{ID: sessionID},
			cancel:     cancel,
			done:       make(chan struct{}),
			functions:  make(map[string]bool),
			waiters:    make(map[string]chan core.BackendEvent),
			progress:   make(map[string]func(json.RawMessage)),
			changed:    make(chan struct{}),
			lastActive: time.Now(),
		}
		s.Host.mu.Lock()
		s.Host.sessions[pluginID] = session
		s.Host.mu.Unlock()
		go func() {
			defer close(session.done)
			defer session.stopIdleTimer()
			<-serveCtx.Done()
			session.mu.Lock()
			session.ended = true
			session.signal()
			session.mu.Unlock()
			s.resources.releaseSession(session.Session.ID)
			s.Host.forget(session)
		}()
		session.touch()
		t.Cleanup(func() {
			cancel()
			<-session.done
		})
		return session
	}
	respond := func(sessionID, method string, body any) (json.RawMessage, *pluginhost.Failure) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		ctx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: pluginID, SessionID: sessionID})
		return s.HostServices.Respond(ctx, method, raw)
	}

	// 1. Acquire workspace/retain lease -> backend survives >3x idle timeout with 0 calls.
	first := startSession("retain-1")
	rawLease, refused := respond("retain-1", methodWorkspaceRetain, map[string]any{"context": ws.ContextRef})
	if refused != nil {
		t.Fatalf("workspace/retain failed: %+v", refused)
	}
	var lease struct {
		SubscriptionID string `json:"subscriptionID"`
	}
	if err := json.Unmarshal(rawLease, &lease); err != nil || lease.SubscriptionID == "" {
		t.Fatalf("workspace/retain reply = %s, err=%v", rawLease, err)
	}
	// Duplicate lease for the same (session, context) is refused with limitExceeded.
	if _, dup := respond("retain-1", methodWorkspaceRetain, map[string]any{"context": ws.ContextRef}); dup == nil || dup.Code != CodeLimitExceeded {
		t.Fatalf("duplicate workspace/retain = %+v, want %s", dup, CodeLimitExceeded)
	}
	waitIdle := time.NewTimer(160 * time.Millisecond)
	select {
	case <-first.done:
		waitIdle.Stop()
		t.Fatal("backend stopped during idle window while holding workspace/retain lease")
	case <-waitIdle.C:
	}
	if s.Host.Running(pluginID) == nil {
		t.Fatal("backend disappeared while holding workspace/retain lease")
	}
	if val, err := respond("retain-1", pluginhost.MethodPrefix+"build/inspect", map[string]any{"context": ws.ContextRef}); err != nil || len(val) == 0 {
		t.Fatalf("build/inspect after idle survival failed: val=%s err=%+v", val, err)
	}

	// 2. Disposing the lease restores idle reclamation and stops the backend cleanly.
	if _, refused := respond("retain-1", methodDisposeSub, map[string]any{"subscriptionID": lease.SubscriptionID}); refused != nil {
		t.Fatalf("subscriptions/dispose failed: %+v", refused)
	}
	stopDeadline := time.NewTimer(2 * time.Second)
	defer stopDeadline.Stop()
	select {
	case <-first.done:
	case <-stopDeadline.C:
		t.Fatal("backend did not reclaim after disposing workspace/retain lease")
	}

	// 3. Closing the workspace context automatically releases the lease and reclaims the backend.
	second := startSession("retain-2")
	if _, refused := respond("retain-2", methodWorkspaceRetain, map[string]any{"context": ws.ContextRef}); refused != nil {
		t.Fatalf("second workspace/retain failed: %+v", refused)
	}
	s.Contexts.Close(ws.Path)
	closeDeadline := time.NewTimer(2 * time.Second)
	defer closeDeadline.Stop()
	select {
	case <-second.done:
	case <-closeDeadline.C:
		t.Fatal("backend did not reclaim after workspace context closed")
	}
}
