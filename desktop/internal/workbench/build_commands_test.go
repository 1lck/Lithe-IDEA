package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// Supply Core's per-command consumers independently of the pinned manifest parser.
type buildCommandsKernel struct{ Kernel }

func (k buildCommandsKernel) CommandInstallerRequirements(context.Context, json.RawMessage, *core.CommandArchivePlatform) (core.CommandRequirements, error) {
	id, installer := "fixture-provider-tests", "helpers"
	result := core.CommandRequirements{Installers: []core.CommandInstaller{{ID: installer}}}
	for _, name := range []string{"fixture-first-helper", "fixture-second-helper"} {
		result.Consumers = append(result.Consumers, core.CommandConsumer{Kind: "buildProvider", ID: &id, Commands: []core.RequiredCommand{{Command: name, Installer: &installer}}})
	}
	return result, nil
}

func TestBuildProviderManagedCommandRefresh(t *testing.T) {
	manifest := providerSettingsManifest(t)
	h := providerTestsHarnessWith(t, manifest)
	h.app.kernel = buildCommandsKernel{h.app.kernel}
	p := openProviderSettingsFixture(t, h, "record-path.marker")
	instance := settingsFixtureInstance(h, manifest)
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
