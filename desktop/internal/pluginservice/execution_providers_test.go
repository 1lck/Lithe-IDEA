package pluginservice

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func installedNamedPackage(t *testing.T, id, manifest string) pluginmanager.Entry {
	t.Helper()
	directory := filepath.Join(t.TempDir(), id, "1.0.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginmanager.Entry{
		Installed: pluginpkg.Installed{ID: id, Version: "1.0.0", Path: directory},
		Enabled:   true,
	}
}

func TestExecutionProvidersReadsEnabledValidatedManifests(t *testing.T) {
	both := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.exec-both",
		"displayName": "Exec Both",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"languages": 0, "executionProviders": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.run", "process.test"],
		"activationEvents": ["onRun:alpha", "onTest:alpha"],
		"languages": [{"id": "alpha", "displayName": "Alpha", "fileExtensions": ["alp"]}],
		"executionProviders": [{
			"languageID": "alpha",
			"run": {"executable": {"command": "alpha-run"}, "arguments": ["${file}"]},
			"test": {
				"frameworkID": "alpha-test",
				"workspaceLabel": "All Alpha Tests",
				"projectMarkers": ["alpha.proj"],
				"testFilePatterns": ["*_test.alp"],
				"executable": {"command": "alpha-run"},
				"workspaceArguments": ["test"],
				"fileArguments": ["test", "${file}"],
				"testCaseArguments": ["test", {"value": "${file}", "when": "fileSelected"}, "-k", "${testName}"]
			}
		}]
	}`
	runOnly := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.exec-run",
		"displayName": "Exec Run Only",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"languages": 0, "executionProviders": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.run"],
		"activationEvents": ["onRun:beta"],
		"languages": [{"id": "beta", "displayName": "Beta", "fileExtensions": ["bet"]}],
		"executionProviders": [{
			"languageID": "beta",
			"run": {"executable": {"command": "beta-run"}, "arguments": ["${file}"]}
		}]
	}`
	disabled := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.exec-disabled",
		"displayName": "Exec Disabled",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"languages": 0, "executionProviders": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.run"],
		"activationEvents": ["onRun:gamma"],
		"languages": [{"id": "gamma", "displayName": "Gamma", "fileExtensions": ["gam"]}],
		"executionProviders": [{
			"languageID": "gamma",
			"run": {"executable": {"command": "gamma-run"}, "arguments": ["${file}"]}
		}]
	}`
	broken := `{
		"schemaVersion": 0,
		"id": "dev.lithe.test.exec-broken",
		"unexpected": true,
		"executionProviders": [{"languageID": "bad", "run": {"executable": {"command": "bad"}, "arguments": ["${file}"]}}]
	}`

	service, err := Open(core.NewClient(), store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	disabledEntry := installedNamedPackage(t, "dev.lithe.test.exec-disabled", disabled)
	disabledEntry.Enabled = false
	entries := []pluginmanager.Entry{
		installedNamedPackage(t, "dev.lithe.test.exec-both", both),
		installedNamedPackage(t, "dev.lithe.test.exec-broken", broken),
		installedNamedPackage(t, "dev.lithe.test.exec-run", runOnly),
		disabledEntry,
	}

	providers, err := service.ExecutionProviders(context.Background(), entries)
	if err == nil {
		t.Fatal("expected error reporting the rejected manifest")
	}
	if len(providers) != 2 {
		t.Fatalf("len(providers) = %d, want 2 (%+v)", len(providers), providers)
	}
	if providers[0].PluginID != "dev.lithe.test.exec-both" || providers[0].LanguageID != "alpha" ||
		!providers[0].HasRun || !providers[0].HasTest || providers[0].FrameworkID != "alpha-test" || providers[0].WorkspaceLabel != "All Alpha Tests" {
		t.Fatalf("providers[0] = %+v", providers[0])
	}
	if providers[1].PluginID != "dev.lithe.test.exec-run" || providers[1].LanguageID != "beta" ||
		!providers[1].HasRun || providers[1].HasTest {
		t.Fatalf("providers[1] = %+v", providers[1])
	}
}

func TestExecutionProvidersReportsManifestDecodeFailure(t *testing.T) {
	snapshot := InstalledSnapshot{
		manifests: []installedManifest{{
			entry:    pluginmanager.Entry{Installed: pluginpkg.Installed{ID: "dev.lithe.test.corrupt", Version: "1.0.0"}, Enabled: true},
			manifest: []byte(`{"executionProviders": "not-an-array"}`),
		}},
		catalog: core.InstalledContributions{
			Plugins: []core.PluginContributions{{
				Identity: core.PluginIdentity{ID: "dev.lithe.test.corrupt"},
			}},
		},
	}
	providers, err := snapshot.ExecutionProviders()
	if err == nil {
		t.Fatal("expected JSON decode error for malformed executionProviders manifest")
	}
	if len(providers) != 0 {
		t.Fatalf("providers = %+v, want empty", providers)
	}
}
