package workbench

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

// relayViewKernel records the plugins Core last accepted as the ones that may reach each other.
type relayViewKernel struct {
	*testKernel
	mu      sync.Mutex
	plugins []string
}

func (k *relayViewKernel) ConfigureFunctionRelay(ctx context.Context, plugins []core.RelayPlugin, contexts []core.RelayContext) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.Client.ConfigureFunctionRelay(ctx, plugins, contexts); err != nil {
		return err
	}
	k.plugins = k.plugins[:0]
	for _, plugin := range plugins {
		k.plugins = append(k.plugins, plugin.PluginID)
	}
	return nil
}

func (k *relayViewKernel) view() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Sorted(slices.Values(k.plugins))
}

// A plugin that is installed, disabled or enabled while a project stays open is known at once to
// the plugins it connects to; opening or closing a project must not be needed for it.
func TestPluginReloadTellsCoreWhichPluginsConnect(t *testing.T) {
	const hub, extension = "dev.lithe.test.relay-hub", "dev.lithe.test.relay-extension"
	manifest := func(id, extensions string) []byte {
		return fmt.Appendf(nil, `{
  "schemaVersion": 0, "id": %q, "displayName": "Relay Fixture", "version": "1.0.0", "pluginAPIVersion": 0,
  "requires": {"backend": 0, "pluginExtensions": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["backend.launch"],
  "backend": {"launch": {"kind": "packaged", "path": "bin/backend"}},
  "pluginExtensions": %s
}`, id, extensions)
	}
	preferences, root := newPluginSnapshotStore(t), t.TempDir()
	installHiddenFoldersPlugin(t, preferences, root, hub, manifest(hub, `{"points": [{"id": "fixture.echo", "version": 1}]}`))
	kernel := &relayViewKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, Options{Kernel: kernel, PluginKernel: kernel, PluginRoot: root, Store: preferences, Languages: []string{"en-US"}})
	h.settle()
	expect := func(change string, want ...string) {
		t.Helper()
		h.app.reloadPluginLanguages()
		h.settle()
		if got := kernel.view(); !slices.Equal(got, want) {
			t.Fatalf("after %s Core connects %v, want %v", change, got, want)
		}
	}
	installHiddenFoldersPlugin(t, preferences, root, extension, manifest(extension,
		`{"extensions": [{"point": "fixture.echo", "version": 1, "provider": {"id": "`+hub+`", "name": "Hub"}}]}`))
	expect("installing", extension, hub)
	for _, enabled := range []bool{false, true} {
		if err := pluginstate.New(preferences).SetEnabled(extension, enabled); err != nil {
			t.Fatal(err)
		}
		if enabled {
			expect("enabling", extension, hub)
		} else {
			expect("disabling", hub)
		}
	}
}
