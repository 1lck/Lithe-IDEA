package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

const updatedBackendPlugin = "dev.lithe.test.backend-update"

// Core still validates the packaged launch. This double controls backend
// readiness and exit, so replacement ordering does not depend on process timing.
type updatedBackendKernel struct {
	*testKernel
	mu        sync.Mutex
	sessions  map[string]chan core.BackendEvent
	destroyed map[string]bool
	started   []string
	notified  []string
}

func (k *updatedBackendKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	version := request.Arguments[0]
	if len(k.started) > 0 && !k.destroyed[k.started[len(k.started)-1]] {
		return core.PluginBackendStarted{}, errors.New("replacement started before the old backend was disposed")
	}
	events := make(chan core.BackendEvent, 4)
	functions := `{"functions":["fixture.old"]}`
	if version == "1.1.0" {
		functions = `{"functions":["fixture.commands"]}`
	}
	events <- core.BackendEvent{Type: "functionsChanged", Result: json.RawMessage(functions)}
	events <- core.BackendEvent{Type: "stateChanged", State: "ready"}
	k.sessions[version] = events
	k.started = append(k.started, version)
	return core.PluginBackendStarted{SessionID: version}, nil
}

func (k *updatedBackendKernel) WaitBackendEvents(ctx context.Context, id string, _ int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	events := k.sessions[id]
	k.mu.Unlock()
	select {
	case event := <-events:
		return []core.BackendEvent{event}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (k *updatedBackendKernel) StopPluginBackend(_ context.Context, id string, _ int) (core.PluginBackendStopReceipt, error) {
	k.mu.Lock()
	events := k.sessions[id]
	k.mu.Unlock()
	if events != nil {
		select {
		case events <- core.BackendEvent{Type: "stateChanged", State: "stopped"}:
		default:
		}
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *updatedBackendKernel) DestroyPluginBackend(_ context.Context, id string) (core.PluginBackendDestroyReceipt, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.destroyed[id] = true
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func (k *updatedBackendKernel) SendPluginHostNotification(_ context.Context, id, method string, _ json.RawMessage) (bool, error) {
	if method != "lithe/host/workspace/didChangeContexts" {
		return false, errors.New("unexpected backend notification")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.notified = append(k.notified, id)
	return true, nil
}

func TestPluginReloadReplacesUpdatedBackendBeforeFunctionDiscovery(t *testing.T) {
	kernel := &updatedBackendKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		sessions:   make(map[string]chan core.BackendEvent), destroyed: make(map[string]bool),
	}
	root := t.TempDir()
	install := func(version string) {
		t.Helper()
		manifest, err := json.Marshal(map[string]any{
			"schemaVersion": 0, "id": updatedBackendPlugin, "displayName": "Backend update fixture",
			"version": version, "pluginAPIVersion": 0, "requires": map[string]int{"backend": 0},
			"vendor":           map[string]string{"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
			"permissions":      []string{"backend.launch", "workspace.metadata"},
			"activationEvents": []string{"onWorkspaceOpen"},
			"backend":          map[string]any{"launch": map[string]string{"kind": "packaged", "path": "fixture.exe"}, "arguments": []string{version}},
		})
		if err != nil {
			t.Fatal(err)
		}
		directory := filepath.Join(root, updatedBackendPlugin, version)
		writeFixture(t, directory, map[string]string{pluginpkg.ManifestFile: string(manifest)})
		copyTestBinary(t, filepath.Join(directory, "fixture.exe"))
	}
	install("1.0.0")
	h := newHarnessWithOptions(t, Options{Kernel: kernel, PluginKernel: kernel, PluginRoot: root, Store: themedTestStore(t, "light")})
	h.settle()
	service := h.app.plugins
	t.Cleanup(func() { service.DetachWorkspaces()() })
	service.Contexts.SetObserver(nil)
	service.Contexts.Open(t.TempDir())
	if _, err := service.Manager.Enable(updatedBackendPlugin); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	functions, err := service.Host.Functions(ctx, updatedBackendPlugin)
	if err != nil || !slices.Equal(functions, []string{"fixture.old"}) {
		t.Fatalf("initial functions = %v, %v", functions, err)
	}
	old := service.Host.Running(updatedBackendPlugin)
	install("1.1.0")
	// This is the refresh the manual install completion runs, before the user
	// starts another agent or asks a plugin page for its newly added functions.
	h.app.applyPluginLifecycleChange(true)
	h.settle()
	if err := service.EnsureAgentBackend(ctx, updatedBackendPlugin, "fixture"); err != nil {
		t.Fatal(err)
	}
	functions, err = service.Host.Functions(ctx, updatedBackendPlugin)
	current := service.Host.Running(updatedBackendPlugin)
	if err != nil || !slices.Equal(functions, []string{"fixture.commands"}) || current == nil || current.Version != "1.1.0" || current == old {
		version := "stopped"
		if current != nil {
			version = current.Version
		}
		t.Fatalf("updated backend version = %s, functions = %v, error = %v; want the new version's command catalog function", version, functions, err)
	}
	kernel.mu.Lock()
	notified := slices.Clone(kernel.notified)
	kernel.mu.Unlock()
	if !slices.Equal(notified, []string{"1.1.0"}) {
		t.Fatalf("workspace context replay reached %v, want the replacement backend once", notified)
	}
	h.app.applyPluginLifecycleChange(true)
	h.settle()
	if service.Host.Running(updatedBackendPlugin) != current {
		t.Fatal("an unchanged installed snapshot restarted the current backend")
	}
	kernel.mu.Lock()
	notifications := len(kernel.notified)
	kernel.mu.Unlock()
	if notifications != 1 {
		t.Fatalf("unchanged refresh duplicated workspace context replay: %d notifications", notifications)
	}
}
