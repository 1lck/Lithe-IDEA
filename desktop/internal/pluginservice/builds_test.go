package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

func TestBuildProviderManifestNeedsTheBuildCapabilities(t *testing.T) {
	// The fixture plugins also require settings; this minimal declaration keeps
	// the test about the build gate itself, not about the settings surface that
	// this client does not advertise yet.
	manifest := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.lithe.fixture.build-gate",
		"displayName": "Build Gate",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildProviders": 0, "buildSystems": 0},
		"vendor": {"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions": ["languageServer.launch", "process.build"],
		"activationEvents": ["onBuildSystem:fixture"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture",
			"displayName": "Fixture",
			"detection": {"markers": ["fixture.marker"], "nesting": "outermost"},
			"invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
			"provider": {
				"launch": {"kind": "packaged", "path": "provider"},
				"arguments": [],
				"executesProjectCode": false,
				"mayUseNetwork": false
			},
			"model": {"source": "provider"},
			"tasks": [{
				"id": "build",
				"displayName": "Build",
				"group": "build",
				"scopes": ["workspace"],
				"source": "provider",
				"arguments": []
			}]
		}]
	}`)
	client, ctx := core.NewClient(), context.Background()
	_, err := client.ValidatePluginManifest(ctx, manifest, map[string][]int{
		"languages": {0}, "languageServers": {0},
	})
	var rejection *core.MarketplaceRejection
	if !errors.As(err, &rejection) || rejection.Code != "plugin.api.unsupported" {
		t.Fatalf("a build provider installed without its capabilities: %v", err)
	}
	if rejection.Field != "requires.buildProviders" && rejection.Field != "requires.buildSystems" {
		t.Fatalf("the refusal named %q, want a build capability", rejection.Field)
	}
	if _, err := client.ValidatePluginManifest(ctx, manifest, pluginhost.Declared().Clone()); err != nil {
		t.Fatalf("the declared build capabilities did not admit the provider: %v", err)
	}
}

func TestBuildPluginsReadsProviderTasksAndRuns(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-providers/build-provider-run-preparation.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	directory := filepath.Join(root, "dev.lithe.fixture.run", "1.0.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	service := &Service{kernel: &fakeKernel{}}
	plugins, err := service.BuildPlugins(context.Background(), []pluginmanager.Entry{{
		Installed: pluginpkg.Installed{ID: "dev.lithe.fixture.run", Version: "1.0.0", Path: directory},
		Enabled:   true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plugins) != 1 {
		t.Fatalf("plugins = %+v", plugins)
	}
	system := plugins[0].Systems["gradle"]
	if !system.Provider {
		t.Fatal("the provider flag was lost")
	}
	if len(system.Tasks) == 0 || system.Tasks[0].Source != "provider" {
		t.Fatalf("tasks = %+v", system.Tasks)
	}
	if len(system.Runs) != 1 || system.Runs[0].ID != "application" || len(system.Runs[0].Tags) != 1 || system.Runs[0].Tags[0] != "application" {
		t.Fatalf("runs = %+v", system.Runs)
	}
	if system.NativeConfiguration {
		t.Fatal("build system without configuration declaration must have NativeConfiguration false")
	}
}

func TestBuildPluginsReadsNativeConfigurationFlag(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-providers/build-provider-configuration.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	directory := filepath.Join(root, "dev.lithe.fixture.build-provider-configuration", "0.1.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	service := &Service{kernel: &fakeKernel{}}
	plugins, err := service.BuildPlugins(context.Background(), []pluginmanager.Entry{{
		Installed: pluginpkg.Installed{ID: "dev.lithe.fixture.build-provider-configuration", Version: "0.1.0", Path: directory},
		Enabled:   true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plugins) != 1 || !plugins[0].Systems["gradle"].NativeConfiguration {
		t.Fatalf("plugins = %+v, want NativeConfiguration true", plugins)
	}
}

func TestBuildPluginsSkipsDisabledPlugins(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-providers/build-provider-execution.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	directory := filepath.Join(root, "disabled", "1.0.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	service := &Service{kernel: &fakeKernel{}}
	plugins, err := service.BuildPlugins(context.Background(), []pluginmanager.Entry{{
		Installed: pluginpkg.Installed{ID: "disabled", Version: "1.0.0", Path: directory},
		Enabled:   false,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plugins) != 0 {
		t.Fatalf("plugins = %+v", plugins)
	}
}

// Ensure the manifest stays valid JSON if a future fixture carries a comment.
var _ = json.Valid

// A run without a name is called after its target, as the contract's run.name says, not after
// its ID. Which runs Core lists, and with what name, is covered by the installed-contributions
// fixture.
func TestBuildRunNamesFollowTheirTarget(t *testing.T) {
	unnamed, named := BuildRunDeclaration{ID: "service"}, BuildRunDeclaration{ID: "tool", Name: "Tool"}
	if unnamed.EntryName("ServerMain") != "ServerMain" || unnamed.ActionName("ServerMain") != "ServerMain" {
		t.Fatalf("the unnamed run's entry %q, action %q", unnamed.EntryName("ServerMain"), unnamed.ActionName("ServerMain"))
	}
	if named.EntryName("Main") != "Tool Main" || named.ActionName("Main") != "Tool" {
		t.Fatalf("the named run's entry %q, action %q", named.EntryName("Main"), named.ActionName("Main"))
	}
}

func TestBuildPluginsReadsModelSharingAndSortedModelInputs(t *testing.T) {
	root := t.TempDir()
	writePlugin := func(id, version string, manifest []byte) pluginmanager.Entry {
		dir := filepath.Join(root, id, version)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
			t.Fatal(err)
		}
		return pluginmanager.Entry{
			Installed: pluginpkg.Installed{ID: id, Version: version, Path: dir},
			Enabled:   true,
		}
	}

	producerFixture, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-model-producer.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	consumerFixture, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-model-consumer.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	emptySharing := []byte(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.empty-sharing",
		"displayName": "Empty Sharing",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildProviders": 0, "buildSystems": 0, "buildModelInputs": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["languageServer.launch", "process.build"],
		"activationEvents": ["onBuildSystem:alpha", "onBuildSystem:private"],
		"languages": [],
		"buildSystems": [
			{
				"id": "alpha",
				"displayName": "Alpha",
				"detection": {"markers": ["alpha.marker"]},
				"invocation": {"executables": [{"kind": "command", "command": "alpha"}]},
				"provider": {"launch": {"kind": "packaged", "path": "provider"}, "arguments": [], "executesProjectCode": false, "mayUseNetwork": false},
				"model": {"source": "provider"},
				"modelSharing": {}
			},
			{
				"id": "private",
				"displayName": "Private",
				"detection": {"markers": ["private.marker"]},
				"invocation": {"executables": [{"kind": "command", "command": "private"}]},
				"provider": {"launch": {"kind": "packaged", "path": "provider"}, "arguments": [], "executesProjectCode": false, "mayUseNetwork": false},
				"model": {"source": "provider"}
			}
		]
	}`)
	unsortedConsumer := []byte(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.unsorted-consumer",
		"displayName": "Unsorted Consumer",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildProviders": 0, "buildSystems": 0, "buildModelInputs": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["languageServer.launch", "process.build"],
		"activationEvents": ["onBuildSystem:consumer"],
		"languages": [],
		"buildSystems": [{
			"id": "consumer",
			"displayName": "Consumer",
			"detection": {"markers": ["consumer.marker"]},
			"invocation": {"executables": [{"kind": "command", "command": "consumer"}]},
			"provider": {"launch": {"kind": "packaged", "path": "provider"}, "arguments": [], "executesProjectCode": false, "mayUseNetwork": false},
			"model": {"source": "provider"},
			"modelInputs": [
				{"pluginID": "dev.lithe.test.z", "buildSystemID": "b"},
				{"pluginID": "dev.lithe.test.a", "buildSystemID": "z"},
				{"pluginID": "dev.lithe.test.a", "buildSystemID": "a"}
			]
		}]
	}`)

	entries := []pluginmanager.Entry{
		writePlugin("dev.lithe.fixture.model-producer", "0.1.0", producerFixture),
		writePlugin("dev.lithe.fixture.model-consumer", "0.1.0", consumerFixture),
		writePlugin("dev.lithe.test.empty-sharing", "1.0.0", emptySharing),
		writePlugin("dev.lithe.test.unsorted-consumer", "1.0.0", unsortedConsumer),
	}
	service := &Service{kernel: &fakeKernel{}}
	plugins, err := service.BuildPlugins(context.Background(), entries)
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]BuildPlugin, len(plugins))
	for _, plugin := range plugins {
		byID[plugin.PluginID] = plugin
	}
	if !byID["dev.lithe.fixture.model-producer"].Systems["source"].ModelSharing {
		t.Fatal("model-producer source should set ModelSharing true")
	}
	wantFixtureInputs := []core.BuildModelInputSlot{{PluginID: "dev.lithe.fixture.model-producer", BuildSystemID: "source"}}
	if got := byID["dev.lithe.fixture.model-consumer"].Systems["gradle"].ModelInputs; !slices.Equal(got, wantFixtureInputs) {
		t.Fatalf("model-consumer ModelInputs = %+v, want %+v", got, wantFixtureInputs)
	}
	if !byID["dev.lithe.test.empty-sharing"].Systems["alpha"].ModelSharing {
		t.Fatal("empty modelSharing object {} should opt into ModelSharing")
	}
	if byID["dev.lithe.test.empty-sharing"].Systems["private"].ModelSharing {
		t.Fatal("omitted modelSharing should leave ModelSharing false")
	}
	wantSorted := []core.BuildModelInputSlot{
		{PluginID: "dev.lithe.test.a", BuildSystemID: "a"},
		{PluginID: "dev.lithe.test.a", BuildSystemID: "z"},
		{PluginID: "dev.lithe.test.z", BuildSystemID: "b"},
	}
	if got := byID["dev.lithe.test.unsorted-consumer"].Systems["consumer"].ModelInputs; !slices.Equal(got, wantSorted) {
		t.Fatalf("unsorted consumer ModelInputs = %+v, want %+v", got, wantSorted)
	}
}

func TestDeclaredNativeConfigurationReportsDecodeError(t *testing.T) {
	if configs, err := declaredBuildPresentation(nil); configs != nil || err != nil {
		t.Fatalf("empty manifest = (%v, %v), want (nil, nil)", configs, err)
	}
	for _, tc := range []struct {
		name     string
		manifest json.RawMessage
		wantErr  func(error) bool
	}{
		{
			name:     "malformed JSON",
			manifest: json.RawMessage(`{`),
			wantErr: func(err error) bool {
				var target *json.SyntaxError
				return errors.As(err, &target)
			},
		},
		{
			name:     "invalid configuration field type",
			manifest: json.RawMessage(`{"buildSystems":[{"id":"fixture","configuration":"bad"}]}`),
			wantErr: func(err error) bool {
				var target *json.UnmarshalTypeError
				return errors.As(err, &target)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := InstalledSnapshot{
				manifests: []installedManifest{{
					entry:    pluginmanager.Entry{Installed: pluginpkg.Installed{ID: "dev.lithe.test.bad-config", Version: "1.0.0"}, Enabled: true},
					manifest: tc.manifest,
				}},
				catalog: core.InstalledContributions{
					Plugins: []core.PluginContributions{{
						BuildSystems: []core.ContributedBuildSystem{{ID: "fixture", Provider: true}},
					}},
				},
			}
			plugins, err := snapshot.BuildPlugins()
			if !tc.wantErr(err) {
				t.Fatalf("BuildPlugins() error = %v, want matching JSON decode error", err)
			}
			if len(plugins) != 1 || plugins[0].Systems["fixture"].NativeConfiguration {
				t.Fatalf("plugins = %+v, want fixture preserved with NativeConfiguration false", plugins)
			}
		})
	}
}

func TestBuildPresentationKeepsTheDeclaredToolIcon(t *testing.T) {
	data := json.RawMessage(`{"buildSystems":[{"id":"builder","icon":{"path":"icons/tool.svg","darkPath":"icons/tool-dark.svg","mode":"original"}},{"id":"other","configuration":{"source":"provider"}}]}`)
	configs, err := declaredBuildPresentation(data)
	if err != nil {
		t.Fatal(err)
	}
	if configs["builder"].icon != (core.ContributedIcon{Path: "icons/tool.svg", DarkPath: "icons/tool-dark.svg", Mode: "original"}) || configs["builder"].native || !configs["other"].native {
		t.Fatalf("build presentations: %+v", configs)
	}
}

func TestProjectFileNamesUseDeduplicatedCoreDeclarations(t *testing.T) {
	if got := (InstalledSnapshot{}).ProjectFileNames(); got != nil {
		t.Fatalf("unavailable catalog gave %v", got)
	}
	plugin := func(markers ...string) core.PluginContributions {
		return core.PluginContributions{BuildSystems: []core.ContributedBuildSystem{{Markers: markers}}}
	}
	s := InstalledSnapshot{catalog: core.InstalledContributions{Plugins: []core.PluginContributions{plugin("project.demo", "build.demo"), plugin("build.demo", "module.demo")}}}
	names := s.ProjectFileNames()
	if len(names) != 3 || !names["project.demo"] || !names["build.demo"] || !names["module.demo"] {
		t.Fatalf("names = %v", names)
	}
}
