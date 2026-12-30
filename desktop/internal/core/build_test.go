package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// readBuildFixture returns a shared build-provider manifest.
func readBuildFixture(t *testing.T, name string) json.RawMessage {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(contractfixture.Path("fixtures/build-providers"), name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestBuildDetectFindsProviderInstance(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "build.gradle.kts"), []byte("plugins {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := readBuildFixture(t, "build-provider-execution.plugin.json")
	detection, err := client.DetectBuildSystems(ctx, root, []json.RawMessage{manifest})
	if err != nil {
		t.Fatal(err)
	}
	if len(detection.Instances) != 1 {
		t.Fatalf("instances = %+v", detection.Instances)
	}
	instance := detection.Instances[0]
	if instance.BuildSystemID != "gradle" || instance.PluginID != "dev.lithe.fixture.build-provider-execution" ||
		instance.Root != "." || instance.ModelSource != "provider" {
		t.Fatalf("instance = %+v", instance)
	}
}

func TestBuildTaskPlanCarriesProviderParams(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	manifest := readBuildFixture(t, "build-provider-execution.plugin.json")
	plan, err := client.PlanBuildTask(ctx, manifest, "gradle", BuildPlanRequest{
		Root:          ".",
		WorkspaceRoot: root,
		Task:          "build",
		UserArguments: []string{"--warning-mode", "all"},
		Options:       map[string]json.RawMessage{"offline": json.RawMessage("true")},
		// The task runs the build tool on the workspace, which needs its trust.
		ProjectCodeAllowed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Provider == nil || plan.Provider.Method != "lithe/build/execute" || len(plan.Arguments) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	var params struct {
		BuildSystemID string          `json:"buildSystemID"`
		Root          string          `json:"root"`
		Task          string          `json:"task"`
		UserArguments []string        `json:"userArguments"`
		Options       map[string]bool `json:"options"`
	}
	if err := json.Unmarshal(plan.Provider.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.BuildSystemID != "gradle" || params.Root != "." || params.Task != "build" ||
		len(params.UserArguments) != 2 || !params.Options["offline"] {
		t.Fatalf("params = %+v", params)
	}
}

func TestBuildDecodeModelKeepsTargetsAndModelTasks(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := readBuildFixture(t, "build-provider.plugin.json")
	result := json.RawMessage(`{
		"format": "litheBuildModel",
		"version": 0,
		"projects": [{"path": ".", "name": "shop"}],
		"targets": [{"project": ".", "name": "app", "path": "app", "tags": ["application"]}],
		"tasks": [{"project": ".", "name": "bootRun", "template": "gradle-task", "execution": "service"}]
	}`)
	model, err := client.DecodeBuildModel(ctx, manifest, "gradle", BuildDecodeModelRequest{
		WorkspaceRoot: root,
		Root:          ".",
		Result:        result,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Projects) != 1 || model.Projects[0].Name != "shop" {
		t.Fatalf("projects = %+v", model.Projects)
	}
	if len(model.Targets) != 1 || len(model.Targets[0].Tags) != 1 || model.Targets[0].Tags[0] != "application" {
		t.Fatalf("targets = %+v", model.Targets)
	}
	if len(model.Tasks) != 1 || model.Tasks[0].Template != "gradle-task" || model.Tasks[0].Execution != "service" {
		t.Fatalf("tasks = %+v", model.Tasks)
	}
}

// TestBuildDecodeModelDerivesCommandRunEntries decodes a `go list -json` stream with the
// shared Go fixture: its command run declaration becomes one Run entry per main package,
// bound to the package's target, with `go run <import path>` expanded and the module as the
// working directory. The Build window runs these entries; a library package has none.
func TestBuildDecodeModelDerivesCommandRunEntries(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{"cmd/hello", "lib"} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-command-stdout.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	module := map[string]string{"Path": "example.com/m", "Dir": root, "GoVersion": "1.21"}
	var output []byte
	for _, pkg := range []map[string]any{
		{"Dir": filepath.Join(root, "cmd", "hello"), "ImportPath": "example.com/m/cmd/hello", "Name": "main", "Module": module},
		{"Dir": filepath.Join(root, "lib"), "ImportPath": "example.com/m/lib", "Name": "lib", "Module": module},
	} {
		line, err := json.Marshal(pkg)
		if err != nil {
			t.Fatal(err)
		}
		output = append(append(output, line...), '\n')
	}
	model, err := client.DecodeBuildModel(ctx, manifest, "go", BuildDecodeModelRequest{
		WorkspaceRoot: root,
		Root:          ".",
		Output:        string(output),
	})
	if err != nil {
		t.Fatal(err)
	}
	var application *BuildTarget
	for index := range model.Targets {
		if model.Targets[index].Name == "example.com/m/cmd/hello" {
			application = &model.Targets[index]
		}
	}
	if application == nil {
		t.Fatalf("targets = %+v", model.Targets)
	}
	if len(model.Run) != 1 {
		t.Fatalf("run entries = %+v, want one for the main package", model.Run)
	}
	entry := model.Run[0]
	if entry.Name != "hello" || entry.ID == "" || entry.Execution != "application" {
		t.Fatalf("entry = %+v", entry)
	}
	if len(entry.Arguments) != 2 || entry.Arguments[0] != "run" || entry.Arguments[1] != "example.com/m/cmd/hello" {
		t.Fatalf("arguments = %q, want go run of the import path", entry.Arguments)
	}
	if entry.WorkingDirectory != "." {
		t.Fatalf("working directory = %q, want the module", entry.WorkingDirectory)
	}
	if entry.BuildSystem.TargetID != application.ID || entry.BuildSystem.ProjectID != application.ProjectID || entry.BuildSystem.TaskID != "" {
		t.Fatalf("binding = %+v, want target %s of project %s", entry.BuildSystem, application.ID, application.ProjectID)
	}
}

func TestBuildDecodeRunKeepsValidatedExecutable(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := readBuildFixture(t, "build-provider-run-preparation.plugin.json")
	raw, err := os.ReadFile(contractfixture.Path("fixtures/build-providers/build-run-preparation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(fixture.Result, &result); err != nil {
		t.Fatal(err)
	}
	result["outputEncoding"] = "cp936"
	fixture.Result, err = json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	launch, err := client.DecodeBuildRun(ctx, manifest, "gradle", BuildDecodeRunRequest{
		WorkspaceRoot: root,
		Root:          ".",
		Result:        fixture.Result,
	})
	if err != nil {
		t.Fatal(err)
	}
	if launch.Executable.Kind != "toolchain" || launch.Executable.Value != "project-jdk" {
		t.Fatalf("executable = %+v", launch.Executable)
	}
	if launch.WorkingDirectory != "app" || len(launch.Arguments) != 4 || launch.Environment["APP_ENV"] != "test" {
		t.Fatalf("launch = %+v", launch)
	}
	if launch.OutputEncoding != "gbk" {
		t.Fatalf("output encoding = %q, want normalized GBK", launch.OutputEncoding)
	}
}

func TestBuildProviderRequestNeedsAnOpenSession(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	_, err := client.RequestPluginBuild(ctx, PluginBuildProviderRequest{
		SessionID: "missing",
		Method:    "lithe/build/model",
		Params:    json.RawMessage(`{}`),
	})
	if err == nil {
		t.Fatal("a build request to a missing session succeeded")
	}
}

// A native debug preparation decodes with the run it was planned for: Core answers the adapter
// that run declares and the workspace-relative program the provider prepared.
func TestBuildDecodeDebugAnswersTheDeclaredAdapter(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app", "bin", "sample"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := readBuildFixture(t, "build-provider-debug-preparation.plugin.json")
	raw, err := os.ReadFile(contractfixture.Path("fixtures/build-providers/build-debug-preparation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	preparation, err := client.DecodeBuildDebug(ctx, manifest, "gradle", BuildDecodeDebugRequest{
		WorkspaceRoot: root,
		Root:          ".",
		Run:           "application",
		Result:        fixture.Result,
	})
	if err != nil {
		t.Fatal(err)
	}
	if preparation.Adapter != "native" || preparation.Program != "app/bin/sample" || preparation.WorkingDirectory != "app" ||
		len(preparation.Arguments) != 2 || preparation.Environment["SAMPLE"] != "debug" {
		t.Fatalf("preparation = %+v", preparation)
	}
}

func TestBuildDetectBackendActivationsFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("build/detect-backend-activations-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Files                       []string                 `json:"files"`
		Plugins                     []json.RawMessage        `json:"plugins"`
		ShadowingWinner             json.RawMessage          `json:"shadowingWinner"`
		ExpectedDetectedActivations []BuildBackendActivation `json:"expectedDetectedActivations"`
		DuplicatePluginVersions     struct {
			Plugins             []json.RawMessage        `json:"plugins"`
			ExpectedActivations []BuildBackendActivation `json:"expectedActivations"`
		} `json:"duplicatePluginVersions"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)

	emptyRoot := t.TempDir()
	empty, err := client.DetectBuildSystems(ctx, emptyRoot, fixture.Plugins)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.BackendActivations) != 0 {
		t.Fatalf("empty workspace activations = %+v, want none", empty.BackendActivations)
	}

	root := t.TempDir()
	for _, rel := range fixture.Files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	detected, err := client.DetectBuildSystems(ctx, root, fixture.Plugins)
	if err != nil {
		t.Fatal(err)
	}
	if len(detected.BackendActivations) != len(fixture.ExpectedDetectedActivations) {
		t.Fatalf("activations = %+v, want %+v", detected.BackendActivations, fixture.ExpectedDetectedActivations)
	}
	for i, want := range fixture.ExpectedDetectedActivations {
		got := detected.BackendActivations[i]
		if got.Index != want.Index || got.PluginID != want.PluginID || !slices.Equal(got.BuildSystemIDs, want.BuildSystemIDs) {
			t.Fatalf("activation[%d] = %+v, want %+v", i, got, want)
		}
	}

	shadowed, err := client.DetectBuildSystems(ctx, root, []json.RawMessage{fixture.Plugins[0], fixture.ShadowingWinner})
	if err != nil {
		t.Fatal(err)
	}
	if len(shadowed.BackendActivations) != 0 {
		t.Fatalf("shadowed activations = %+v, want none", shadowed.BackendActivations)
	}

	duplicates, err := client.DetectBuildSystems(ctx, root, fixture.DuplicatePluginVersions.Plugins)
	if err != nil {
		t.Fatal(err)
	}
	if len(duplicates.BackendActivations) != len(fixture.DuplicatePluginVersions.ExpectedActivations) {
		t.Fatalf("duplicate activations = %+v, want %+v", duplicates.BackendActivations, fixture.DuplicatePluginVersions.ExpectedActivations)
	}
	for i, want := range fixture.DuplicatePluginVersions.ExpectedActivations {
		got := duplicates.BackendActivations[i]
		if got.Index != want.Index || got.PluginID != want.PluginID || !slices.Equal(got.BuildSystemIDs, want.BuildSystemIDs) {
			t.Fatalf("duplicate activation[%d] = %+v, want %+v", i, got, want)
		}
	}
}

func TestLocalizeBuildOptionsBuildOnlyPlugin(t *testing.T) {
	manifest := json.RawMessage(`{
  "schemaVersion": 0,
  "id": "dev.lithe.test.minimal-build",
  "displayName": "Minimal Build",
  "version": "0.1.0",
  "pluginAPIVersion": 0,
  "requires": { "buildSystems": 0, "buildProviders": 0 },
  "vendor": { "id": "dev.lithe", "displayName": "Lithe", "signatureRequirement": "publisherPackage" },
  "permissions": ["process.build", "languageServer.launch"],
  "activationEvents": ["onBuildSystem:simple"],
  "languages": [],
  "buildSystems": [{
    "id": "simple",
    "displayName": "Simple Tool",
    "detection": { "markers": ["simple.cfg"] },
    "invocation": { "executables": [{ "kind": "command", "command": "simple" }] },
    "provider": {
      "launch": { "kind": "systemCommand", "commands": ["simple-provider"] },
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "model": { "source": "provider" },
    "tasks": [{
      "id": "check",
      "displayName": "Check",
      "group": "verification",
      "scopes": ["workspace"],
      "source": "provider",
      "arguments": []
    }],
    "run": [{
      "id": "serve",
      "source": "provider",
      "name": "Serve App",
      "fromTargets": { "tags": ["application"] },
      "arguments": [],
      "execution": "service"
    }]
  }]
}`)
	client, ctx := NewClient(), testContext(t)
	plan, err := client.LocalizeBuildOptions(ctx, "zh-Hans", []BuildOptionPlugin{{Manifest: manifest}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Localizations) != 1 || !plan.Localizations[0].ReadRequired || plan.Localizations[0].PluginID != "dev.lithe.test.minimal-build" {
		t.Fatalf("plan localizations = %+v, want readRequired for build-only plugin", plan.Localizations)
	}

	zh := `{"buildSystems":{"simple":{"displayName":"简易工具","run":{"serve":{"name":"启动服务"}},"tasks":{"check":{"displayName":"检查"}}}}}`
	translated, err := client.LocalizeBuildOptions(ctx, "zh-Hans", []BuildOptionPlugin{{
		Manifest:      manifest,
		Localizations: map[string]string{"l10n/zh-Hans.json": zh},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(translated.Localizations) != 1 || translated.Localizations[0].Applied == nil || *translated.Localizations[0].Applied != "l10n/zh-Hans.json" {
		t.Fatalf("translated localizations = %+v", translated.Localizations)
	}
	var decoded struct {
		BuildSystems []struct {
			DisplayName string `json:"displayName"`
			Tasks       []struct {
				DisplayName string `json:"displayName"`
			} `json:"tasks"`
			Run []struct {
				Name string `json:"name"`
			} `json:"run"`
		} `json:"buildSystems"`
	}
	if err := json.Unmarshal(translated.Manifests[0], &decoded); err != nil {
		t.Fatal(err)
	}
	bs := decoded.BuildSystems[0]
	if bs.DisplayName != "简易工具" || bs.Tasks[0].DisplayName != "检查" || bs.Run[0].Name != "启动服务" {
		t.Fatalf("localized manifest buildSystems = %+v", bs)
	}

	// Rejected translation leaves manifest unchanged and reports plugin.build.invalidLocalization.
	broken := `{"buildSystems":{"simple":{"tasks":{"unknown":{"displayName":"无效"}}}}}`
	refused, err := client.LocalizeBuildOptions(ctx, "zh-Hans", []BuildOptionPlugin{{
		Manifest:      manifest,
		Localizations: map[string]string{"l10n/zh-Hans.json": broken},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if refused.Localizations[0].Applied != nil || len(refused.Localizations[0].Rejected) != 1 ||
		refused.Localizations[0].Rejected[0].Error.Code != "plugin.build.invalidLocalization" {
		t.Fatalf("refused = %+v, want plugin.build.invalidLocalization", refused.Localizations)
	}
	var wantManifest, gotManifest any
	if err := json.Unmarshal(manifest, &wantManifest); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(refused.Manifests[0], &gotManifest); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotManifest, wantManifest) {
		t.Fatalf("manifest changed on rejection: got %s, want %s", refused.Manifests[0], manifest)
	}
}
