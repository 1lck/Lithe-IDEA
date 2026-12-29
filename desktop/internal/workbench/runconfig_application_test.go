package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestApplicationPickerFiltersAndAppliesOnlyEditableFields(t *testing.T) {
	targets := []core.ApplicationTarget{
		{Title: "Main", Detail: "api · api/src/Main", Values: map[string]string{"entry": "api.Main", "module": "api"}},
		{Title: "Main", Detail: "app · ui/src/Main", Values: map[string]string{"entry": "ui.Main", "module": "app", "name": "bad"}},
	}
	picker := &applicationPicker{targets: targets, query: "UI/SRC", field: "entry"}
	picker.filter()
	if len(picker.matches) != 1 || picker.matches[0] != 1 {
		t.Fatalf("matches %v", picker.matches)
	}
	name, entry, module, vm := "", "", "", "-Xmx32m"
	form := &runConfigForm{open: true, application: picker, fields: []core.RunEditorField{{ID: "field:entry", Kind: runFieldText}, {ID: "field:module", Kind: runFieldText}}, texts: map[string]*string{"name": &name, "field:entry": &entry, "field:module": &module, "field:vmOptions": &vm}}
	if !form.applyApplicationTarget(picker, 0) || entry != "ui.Main" || module != "app" || name != "Main" || vm != "-Xmx32m" {
		t.Fatalf("got %q %q %q %q", entry, module, name, vm)
	}
	if form.applyApplicationTarget(picker, 0) {
		t.Fatal("closed picker applied twice")
	}
	name = "My test"
	form.application = picker
	picker.query = "api"
	picker.filter()
	if !form.applyApplicationTarget(picker, 0) || entry != "api.Main" || module != "api" || name != "My test" {
		t.Fatalf("next %q %q %q", entry, module, name)
	}
	picker.query = "absent"
	picker.filter()
	if len(picker.matches) != 0 {
		t.Fatal("unmatched search selected a target")
	}
	cancelled := false
	picker.cancel = func() { cancelled = true }
	form.application = picker
	form.close()
	if !cancelled || form.application != nil {
		t.Fatal("closing the draft must stop its picker")
	}
}

func TestWorkspaceApplicationReadyWithoutABuild(t *testing.T) {
	key := core.RunTypeKey{PluginID: "example.test.application", BuildSystemID: "@plugin", Type: "application"}
	p := &project{}
	p.runConfigs.types = []core.RunConfigurationType{{RunType: &key, Launcher: &core.ApplicationLauncher{Tool: "test", Function: "test.plan", DebugConfigurationType: "example"}}}
	if p.hasRunTypeInstance(key) {
		t.Fatal("unexpected build system")
	}
	if launcher := p.applicationLauncher(key); launcher == nil || launcher.DebugConfigurationType != "example" {
		t.Fatalf("launcher=%v", launcher)
	}
	p.runConfigs.types = nil
	if p.applicationLauncher(key) != nil {
		t.Fatal("disabled plugin still offers a launcher")
	}
}

func TestWorkspaceApplicationWaitsForTypesOnlyIfSelected(t *testing.T) {
	key := core.RunTypeKey{PluginID: "example.test.launch", BuildSystemID: "@plugin", Type: "app"}
	raw, err := json.Marshal(key)
	if err != nil {
		t.Fatal(err)
	}
	p := &project{}
	p.build.loaded = true
	s := &p.runConfigs
	s.selected = "run"
	s.list = []core.RunConfiguration{{ID: "run", Provider: core.RunTypeProvider, Extensions: map[string]json.RawMessage{"build": raw}}}
	s.typesLoading = true
	if p.runConfigsSettled() {
		t.Fatal("a toolbar press at reopen must wait for the plugin launcher")
	}
	s.currentFile = true
	if !p.runConfigsSettled() {
		t.Fatal("the current editor does not depend on the saved launcher")
	}
	s.currentFile = false
	s.typesLoading = false
	if !p.runConfigsSettled() {
		t.Fatal("a failed plugin read must also end the wait")
	}
	s.types = []core.RunConfigurationType{{RunType: &key, Launcher: &core.ApplicationLauncher{Tool: "test", Function: "test.plan"}}}
	if !p.runConfigsSettled() || p.applicationLauncher(key) == nil {
		t.Fatal("the selection must become runnable when the launchers arrive")
	}
}

func TestWorkspaceApplicationUsesOnlyVerifiedLocalRuntimeVersions(t *testing.T) {
	home := t.TempDir()
	installation := func(version, path string) toolInstall {
		return toolInstall{ProjectToolInstallation: core.ProjectToolInstallation{Version: version, Home: path}}
	}
	list := []toolInstall{
		installation("1.2.3", home),
		installation("1.2.3", filepath.Join(home, "duplicate")),
		installation("", home),
		installation("4.5", "relative"),
	}
	var versions applicationRuntimes
	versions.collect(list)
	if !slices.Equal(versions.versions, []string{"", "1.2.3"}) || versions.homes["1.2.3"] != home {
		t.Fatalf("runtime choices %+v", versions)
	}
	var app App
	app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Version: "21", Executable: "project"}, nil
	}
	discoveries := 0
	app.projectToolLists = func(_ context.Context, ids []string) (map[string]toolList, error) {
		discoveries++
		return map[string]toolList{ids[0]: {Installations: list}}, nil
	}
	for _, version := range []string{"", "21"} {
		result, err := app.resolveRunRuntime(t.Context(), home, ".", core.RunPlanExecutable{Toolchain: "vm", RuntimeVersion: version})
		if err != nil || result.Executable != "project" || discoveries != 0 {
			t.Fatalf("inherit %q: %+v, discoveries %d, err %v", version, result, discoveries, err)
		}
	}
	for _, version := range []string{"4.5", home, "1.2"} {
		if selection, err := app.resolveRunRuntime(t.Context(), home, ".", core.RunPlanExecutable{Toolchain: "vm", RuntimeVersion: version}); !errors.Is(err, errRunRuntimeMissing) || selection.Executable != "" {
			t.Fatalf("unverified choice %q selected %+v (%v)", version, selection, err)
		}
	}
}
