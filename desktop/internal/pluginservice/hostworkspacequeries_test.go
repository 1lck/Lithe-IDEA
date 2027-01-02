package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
	s.Contexts.SetTrusted(ws.Path, true)
	runningActionSession(s, "fixture", "current")
	call := func(session string, ref ContextRef) (json.RawMessage, *pluginhost.Failure) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"context": ref})
		if err != nil {
			t.Fatal(err)
		}
		ctx := pluginhost.WithCaller(t.Context(), pluginhost.Caller{PluginID: "fixture", SessionID: session})
		return s.HostServices.Respond(ctx, pluginhost.MethodPrefix+"diagnostics/read", raw)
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
	if rejected != nil || len(value) == 0 || len(w.received) != 1 || w.received[0] != "diagnostics/read" {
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
		return s.HostServices.Respond(ctx, pluginhost.MethodPrefix+"diagnostics/read", raw)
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
