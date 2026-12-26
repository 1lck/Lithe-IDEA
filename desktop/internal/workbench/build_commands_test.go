package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

func TestBuildProviderManagedCommandRefresh(t *testing.T) {
	// Exercise the pinned Core's manifest validation and per-command requirements.
	var declaration map[string]any
	if err := json.Unmarshal([]byte(providerSettingsManifest(t)), &declaration); err != nil {
		t.Fatal(err)
	}
	declaration["requires"].(map[string]any)["commandInstallers"] = 1
	declaration["permissions"] = append(declaration["permissions"].([]any), "commands.install")
	declaration["requiresTools"] = []string{"builder"}
	declaration["commandInstallers"] = []any{map[string]any{
		"id": "helpers", "buildProvider": true, "commands": []string{"fixture-first-helper", "fixture-second-helper"},
		"tool": "builder", "arguments": []string{"install", "helpers"}, "mayUseNetwork": true,
		"targets": map[string]any{"managed": map[string]any{"environment": map[string]string{"BUILDER_BIN": "${installDirectory}"}}},
	}}
	encoded, err := json.Marshal(declaration)
	if err != nil {
		t.Fatal(err)
	}
	manifest := string(encoded)
	h := providerTestsHarnessWith(t, manifest)
	p := openProviderSettingsFixture(t, h, "record-path.marker")
	instance := settingsFixtureInstance(h, manifest)
	entries, err := h.app.plugins.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	plugins, err := h.app.plugins.BuildPlugins(t.Context(), entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, plugin := range plugins {
		if plugin.PluginID == instance.PluginID {
			instance.System = plugin.Systems[instance.BuildSystemID]
		}
	}
	if !instance.System.PackagedProvider {
		t.Fatal("Core did not identify the fixture's packaged provider")
	}
	original := os.Getenv("PATH")
	first := requestProvider(t, h, p, instance)
	store := h.app.plugins.Commands
	root, err := store.InstallDirectory(instance.PluginID, "helpers")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "bin with spaces")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	command := "fixture-first-helper"
	if runtime.GOOS == "windows" {
		command += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, command), []byte("fixture"), 0755); err != nil {
		t.Fatal(err)
	}
	check := func(count int) {
		t.Helper()
		missing, err := (settingsCommandInstalls{app: h.app}).Missing(commandInstallContext(t), instance.PluginID)
		if err != nil || len(missing) != count || missing[count-1].Commands[0] != "fixture-second-helper" || missing[count-1].Installer != "helpers" {
			t.Fatalf("missing = %+v, %v", missing, err)
		}
	}
	record := func(target string) {
		t.Helper()
		if err := store.Record(instance.PluginID, pluginhost.CommandInstallation{Installer: "helpers", Target: target, Directory: dir}); err != nil {
			t.Fatal(err)
		}
	}
	record(core.CommandInstallToolDefault)
	check(2)
	if requestProvider(t, h, p, instance) != first {
		t.Fatal("tool default changed provider")
	}
	record(core.CommandInstallManaged)
	check(1)
	env := map[string]string{"PATH": "explicit", "FIXTURE": "kept"}
	ctx := commandInstallContext(t)
	file, child, err := h.app.resolveBuildRunCommand(ctx, instance, "fixture-first-helper", env, true)
	if err != nil || file != filepath.Join(dir, command) || child["PATH"] != "explicit"+string(os.PathListSeparator)+dir || child["FIXTURE"] != "kept" || env["PATH"] != "explicit" {
		t.Fatalf("managed run = %q, %v, %v", file, child, err)
	}
	if _, _, err := h.app.resolveBuildRunCommand(ctx, instance, "fixture-first-helper", env, false); err == nil {
		t.Fatal("unsafe workspace gained a managed executable")
	}
	other := instance
	other.PluginID = "dev.lithe.test.other"
	if _, _, err := h.app.resolveBuildRunCommand(ctx, other, "fixture-first-helper", env, true); err == nil {
		t.Fatal("another plugin gained a managed executable")
	}
	next := requestProvider(t, h, p, instance)
	if next == first || requestProvider(t, h, p, instance) != next {
		t.Fatal("expected one restart after installation")
	}
	got, err := os.ReadFile(filepath.Join(p.root, "provider-path"))
	if err != nil || string(got) != original+string(os.PathListSeparator)+dir || os.Getenv("PATH") != original {
		t.Fatalf("provider PATH was not privately extended: %v", err)
	}
	record(core.CommandInstallToolDefault)
	if requestProvider(t, h, p, instance) == next {
		t.Fatal("provider kept a revoked directory")
	}
}
