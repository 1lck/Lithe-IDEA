package workbench

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// servingPluginManifest is a plugin named displayName that declares the Example
// language and a packaged language server for it.
func servingPluginManifest(id, displayName string) string {
	return fmt.Sprintf(`{
  "schemaVersion": 0,
  "id": %q,
  "displayName": %q,
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"languages": 0, "languageServers": 0},
  "vendor": {"id": "io.github.example", "displayName": "Example", "signatureRequirement": "none"},
  "permissions": ["languageServer.launch"],
  "activationEvents": ["onLanguage:example"],
  "languages": [{"id": "example", "displayName": "Example", "fileExtensions": ["example"]}],
  "languageServers": [{"languageID": "example", "launch": {"kind": "packaged", "path": "bin/server"}}]
}`, id, displayName)
}

// writeServingPlugin writes a plugin archive whose manifest serves the Example
// language and returns its path.
func writeServingPlugin(t *testing.T, id, displayName string) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), id+"-1.0.0.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, content := range map[string]string{
		id + "/plugin.json": servingPluginManifest(id, displayName),
		id + "/bin/server":  "#!/bin/sh\n",
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return archive
}

// Installing or enabling a plugin that serves a language an enabled plugin serves keeps both on,
// makes the newer one's server the choice and tells the user; the user's own server stays.
func TestEnablingAPluginSelectsItsServerForSharedLanguages(t *testing.T) {
	const light, full = "io.github.example.light", "io.github.example.full"
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	state := func(id string) settingswindow.PluginState {
		states := h.app.pluginState.Load()
		if states == nil {
			return settingswindow.PluginState{}
		}
		return (*states)[id]
	}
	notice := func(plugin string) string {
		return i18n.SharedFormat(h.app.language(), "desktop.languageServers.selectedByPlugin", map[string]string{
			"plugin": plugin, "languages": "Example",
		})
	}
	chosen := func() core.ServerConfiguration {
		t.Helper()
		entries, err := service.CurrentInstalled(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		choice, err := service.LanguageServers(t.Context(), entries, "example", "", false)
		if err != nil || choice.Issues != nil || choice.Server == nil {
			t.Fatalf("choice = %+v, %v", choice, err)
		}
		return choice.ServerConfiguration
	}
	install := func(id, name string) {
		h.app.installPluginFromFile(writeServingPlugin(t, id, name), approvingPluginInstall(t))
		awaitStateWithin(t, h, 30*time.Second, "the installed "+name, func() bool { return state(id).Installed && state(id).Enabled })
	}

	install(light, "Light")
	if got := chosen(); got.ChosenBy != "" || got.Server.PluginID != light {
		t.Fatalf("the only server is not the automatic choice: %+v", got)
	}
	install(full, "Full")
	awaitStateWithin(t, h, 30*time.Second, "the notice about Full", func() bool { return h.app.notice == notice("Full") })
	if !state(light).Enabled || chosen().Server.PluginID != full {
		t.Fatalf("light enabled = %v, server = %+v", state(light).Enabled, chosen().Server)
	}

	h.app.setPluginEnabled(light, false)
	awaitStateWithin(t, h, 30*time.Second, "Light turned off", func() bool { return !state(light).Enabled })
	h.app.setPluginEnabled(light, true)
	awaitStateWithin(t, h, 30*time.Second, "the notice about Light", func() bool { return h.app.notice == notice("Light") })
	if !state(full).Enabled || chosen().Server.PluginID != light {
		t.Fatalf("full enabled = %v, server = %+v", state(full).Enabled, chosen().Server)
	}

	if _, err := service.EditServers(t.Context(), core.ServerLayerGlobal, "", "example", []core.ServerConfigurationEdit{
		{Kind: "setServer", Server: "mine", Value: json.RawMessage(`{"command":"example-server"}`)},
		{Kind: "select", Server: "mine"},
	}); err != nil {
		t.Fatal(err)
	}
	h.app.setPluginEnabled(full, false)
	awaitStateWithin(t, h, 30*time.Second, "Full turned off", func() bool { return !state(full).Enabled })
	h.app.setPluginEnabled(full, true)
	awaitStateWithin(t, h, 30*time.Second, "Full turned on", func() bool { return state(full).Enabled })
	h.settle()
	if got := chosen(); got.Server.Key != "mine" {
		t.Fatalf("enabling a plugin replaced the user's own server: %+v", got.Server)
	}
}
