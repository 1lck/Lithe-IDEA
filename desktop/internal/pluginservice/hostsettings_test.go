package pluginservice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type settingsWatchKernel struct {
	*core.Client
	mu            sync.Mutex
	notifications []sentSettingsNotification
}

type sentSettingsNotification struct {
	sessionID string
	method    string
	params    json.RawMessage
}

func (k *settingsWatchKernel) SendPluginHostNotification(_ context.Context, sessionID, method string, params json.RawMessage) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.notifications = append(k.notifications, sentSettingsNotification{
		sessionID: sessionID,
		method:    method,
		params:    append(json.RawMessage(nil), params...),
	})
	return true, nil
}

func (k *settingsWatchKernel) takeNotifications() []sentSettingsNotification {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := append([]sentSettingsNotification(nil), k.notifications...)
	k.notifications = nil
	return out
}

func TestSettingsWatchDeliversEffectiveValuesAndDropsOnDisposal(t *testing.T) {
	ctx := t.Context()
	kernel := &settingsWatchKernel{Client: core.NewClient()}
	prefs := store.At(t.TempDir())
	root := t.TempDir()
	service, err := Open(kernel, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	pluginID := "dev.example.settingswatch"
	version := "1.0.0"
	manifest := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.example.settingswatch",
		"displayName": "Settings Watch Test",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": { "backend": 0, "settings": 0, "ui": 0 },
		"vendor": { "id": "dev.example", "displayName": "Test", "signatureRequirement": "none" },
		"permissions": ["backend.launch", "settings.watch", "ui.contribute", "workspace.metadata"],
		"activationEvents": ["onCommand:dev.example.settingswatch.open"],
		"ui": {
			"commands": [{ "id": "dev.example.settingswatch.open", "title": "Open", "placements": ["commandPalette"] }]
		},
		"settings": [
			{ "id": "enabled", "type": "boolean", "title": "Enabled", "default": false, "scope": "global", "effect": "restart" },
			{ "id": "label", "type": "text", "title": "Label", "default": "default", "pattern": "^[a-z]+$", "scope": "project", "effect": "restart" }
		],
		"backend": { "launch": { "kind": "packaged", "path": "backend.exe" } }
	}`)
	pkgDir := filepath.Join(root, pluginID, version)
	if err := os.MkdirAll(pkgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := service.Manager.SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}

	workspaceDir := t.TempDir()
	ws := service.Contexts.Open(workspaceDir)
	ref := ContextRef{ContextID: ws.ContextID, Generation: ws.Generation}
	session := &BackendSession{
		host: service.Host, manifest: manifest, PluginID: pluginID, Version: version,
		Session: pluginbackend.Session{ID: "session-watch-1"},
		waiters: map[string]chan core.BackendEvent{}, done: make(chan struct{}), changed: make(chan struct{}), ready: true,
	}
	service.Host.sessions[pluginID] = session

	// Before watching, PlanSettingsDelivery must not set NotifyBackend.
	editor, err := service.LoadSettingsEditor(ctx, pluginID, workspaceDir, "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := service.PlanSettingsDelivery(ctx, editor, "global", []string{"restart"}, workspaceDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !before.Refresh || before.NotifyBackend {
		t.Fatalf("delivery before watch = %+v, want refresh=true notifyBackend=false", before)
	}

	caller := pluginhost.Caller{PluginID: pluginID, SessionID: session.Session.ID}
	callCtx := pluginhost.WithCaller(ctx, caller)
	params, err := json.Marshal(map[string]any{"context": ref})
	if err != nil {
		t.Fatal(err)
	}

	// Initial watch returns revision 1 with effective defaults.
	raw, refusal := service.handleSettingsWatch(callCtx, params)
	if refusal != nil {
		t.Fatalf("settings/watch refused: %+v", refusal)
	}
	var snap struct {
		Revision uint64                     `json:"revision"`
		Values   map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Revision != 1 || string(snap.Values["enabled"]) != "false" || string(snap.Values["label"]) != `"default"` {
		t.Fatalf("initial watch = %+v", snap)
	}
	// A settings watch is passive and must not keep an idle backend alive.
	if service.resources.hasSession(session.Session.ID) {
		t.Fatal("settings/watch registered a non-passive resource")
	}

	// Repeat watch resyncs with revision 2 instead of adding another watch.
	raw2, refusal := service.handleSettingsWatch(callCtx, params)
	if refusal != nil {
		t.Fatalf("second settings/watch refused: %+v", refusal)
	}
	if err := json.Unmarshal(raw2, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Revision != 2 {
		t.Fatalf("resync revision = %d, want 2", snap.Revision)
	}

	// Save a committed setting change and plan delivery: Core must request NotifyBackend.
	saveRes, err := service.SaveSettingsEditor(ctx, editor, "global", []core.PluginSettingEdit{{ID: "enabled", Value: json.RawMessage(`true`)}}, nil)
	if err != nil || !saveRes.Committed {
		t.Fatalf("save global setting: committed=%v err=%v", saveRes.Committed, err)
	}
	delivery, err := service.PlanSettingsDelivery(ctx, editor, "global", saveRes.Effects, workspaceDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !delivery.Refresh || !delivery.NotifyBackend {
		t.Fatalf("delivery while watching = %+v, want refresh=true notifyBackend=true", delivery)
	}

	// NotifyBackendSettings sends lithe/host/settings/didChange with revision 3 and updated effective values.
	sent, err := service.NotifyBackendSettings(ctx, editor.SettingsOwner(), workspaceDir)
	if err != nil || !sent {
		t.Fatalf("NotifyBackendSettings: sent=%v err=%v", sent, err)
	}
	notes := kernel.takeNotifications()
	if len(notes) != 1 || notes[0].sessionID != session.Session.ID || notes[0].method != notifySettingsDidChange {
		t.Fatalf("notifications = %+v", notes)
	}
	var payload struct {
		Context  ContextRef                 `json:"context"`
		Revision uint64                     `json:"revision"`
		Values   map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(notes[0].params, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Context != ref || payload.Revision != 3 || string(payload.Values["enabled"]) != "true" {
		t.Fatalf("didChange payload = %+v", payload)
	}

	// Closing the context drops the watch.
	service.Contexts.Close(workspaceDir)
	if service.isBackendWatchingSettings(pluginID, version, workspaceDir) {
		t.Fatal("watch survived context closure")
	}
	sent, err = service.NotifyBackendSettings(ctx, editor.SettingsOwner(), workspaceDir)
	if err != nil || sent {
		t.Fatalf("NotifyBackendSettings after close: sent=%v err=%v", sent, err)
	}
}
