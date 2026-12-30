package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// treeOptionsStaticManifest declares a synthetic build system whose static TOML model supplies
// choices and default-active choices for a tree-presented multi-select option with an exclusion
// prefix, plus a provider run so the Run Configuration editor also edits the option.
const treeOptionsStaticManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.tree-options",
  "displayName": "Tree Options Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildProviders": 0, "buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.build"],
  "activationEvents": ["onBuildSystem:fixture-profiles"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture-profiles",
    "displayName": "Fixture Build",
    "detection": {"markers": ["fixture.toml"]},
    "invocation": {
      "executables": [{"kind": "command", "command": "fixture-build"}],
      "globalArguments": ["${optionArguments:profiles}"]
    },
    "provider": {
      "launch": {"kind": "packaged", "path": "provider"},
      "arguments": [],
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "options": [{
      "id": "profiles",
      "displayName": "Profiles",
      "kind": "multiSelect",
      "choicesFromModel": true,
      "allowCustom": true,
      "excludePrefix": "-",
      "presentation": "tree",
      "arguments": ["-P", "${value}"]
    }],
    "model": {
      "source": "static",
      "file": "fixture.toml",
      "decoder": "toml",
      "map": {
        "projects": [{
          "each": "/package",
          "name": "/name",
          "targets": [{"each": "$/apps/*", "name": "/name", "tags": ["app"]}]
        }],
        "optionValues": {"profiles": {"each": "/profiles/*", "value": "@key"}},
        "optionDefaults": {"profiles": {"each": "/defaultProfiles/*", "value": "@key"}}
      }
    },
    "tasks": [{
      "id": "compile",
      "displayName": "compile",
      "group": "lifecycle",
      "category": ["Lifecycle"],
      "scopes": ["workspace", "project"],
      "arguments": ["compile"]
    }],
    "run": [{
      "id": "app",
      "name": "Run",
      "source": "provider",
      "execution": "service",
      "fromTargets": {"tags": ["app"]}
    }]
  }]
}`

const treeOptionsFixtureTOML = `[package]
name = "shop"
settings = "/home/me/.fixture/settings.xml"

[[apps]]
name = "ServerApp"

[profiles]
dev = true
local = false
prod = false

[defaultProfiles]
dev = true
`

func openTreeOptionsProject(t *testing.T, kernel Kernel) (*harness, *project) {
	t.Helper()
	return openTreeOptionsProjectWith(t, kernel, treeOptionsStaticManifest)
}

// openTreeOptionsProjectWith is openTreeOptionsProject with the plugin's manifest.
func openTreeOptionsProjectWith(t *testing.T, kernel Kernel, manifest string) (*harness, *project) {
	t.Helper()
	preferences, pluginRoot, root := treeOptionsWorkspace(t, manifest, "dark")
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en-US"},
	})
	return h, showTreeOptionsProject(t, h, root)
}

// treeOptionsWorkspace installs and enables the fixture plugin with manifest, in preferences of
// the given theme, and makes a project it detects.
func treeOptionsWorkspace(t *testing.T, manifest, theme string) (preferences *store.Store, pluginRoot, root string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"`+theme+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences = store.At(dir)
	pluginRoot = t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.tree-options", "1.0.0")
	if err := os.MkdirAll(filepath.Join(installed, "icons"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	// The icon a toolbar option of the fixture may name.
	if err := os.WriteFile(filepath.Join(installed, "icons", "offline.svg"), []byte(treeOptionsToggleIcon), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.tree-options", true); err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.toml"), []byte(treeOptionsFixtureTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	return preferences, pluginRoot, root
}

// showTreeOptionsProject opens root in h with the Build window shown and waits for its tree.
func showTreeOptionsProject(t *testing.T, h *harness, root string) *project {
	t.Helper()
	h.open(root)
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	h.app.reduceChrome(core.ToggleChrome(itemBuild))
	h.awaitBuildDetection(p)
	h.settleUntil("initial tree and run configurations", func() bool {
		return !p.runConfigs.loading && p.build.instances[0].trees.whole != nil && !p.build.instances[0].trees.wholeOut
	})
	h.settle()
	return p
}

func storedProfileTokens(t *testing.T, h *harness, p *project) ([]string, bool) {
	t.Helper()
	docs, err := buildprefs.Read(context.Background(), h.app.buildPrefsStore(), p.root)
	if err != nil {
		t.Fatal(err)
	}
	storage, err := core.NewClient().ResolveStoredBuildOptions(context.Background(), docs.Team, docs.Local)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := buildDetectOptions(storage)
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := inputs.Options["fixture-profiles"]["profiles"]
	if !ok {
		return nil, false
	}
	var tokens []string
	if err := json.Unmarshal(raw, &tokens); err != nil {
		t.Fatal(err)
	}
	return tokens, true
}

// A tree-presented multi-select option starts closed with its active choices in its detail, opens
// to show checkboxes with default-active markers, keeps hidden checked choices when toggled under a
// filter, encodes exclusions when a default-active choice is unchecked, and prunes the local
// override once the user returns to the default selection.
func TestBuildTreePresentsAndTogglesModelOptionChoices(t *testing.T) {
	h, p := openTreeOptionsProject(t, &testKernel{Client: core.NewClient()})
	language := h.app.language()
	defaultBadge := i18n.Shared(language, "desktop.build.optionChoiceDefault")
	targets := h.app.text.Build.Targets

	expectBuildTree(t, h, p, "initial collapsed options", []string{
		"group Fixture Build: shop",
		"  folder Profiles (dev)",
		"  folder Lifecycle",
		"  folder " + targets,
	})

	// Click Profiles in the Build window to expand it and verify default-active choice is checked.
	h.click(center(h.labelBounds("Profiles")))
	h.settle()
	expectBuildTree(t, h, p, "expanded Profiles", []string{
		"group Fixture Build: shop",
		"  folder Profiles (dev)",
		"    choice [x] dev (" + defaultBadge + ")",
		"    choice [ ] local",
		"    choice [ ] prod",
		"  folder Lifecycle",
		"  folder " + targets,
	})

	toggleChoice := func(choice string) {
		t.Helper()
		h.settleUntil("tree layout before toggling "+choice, func() bool {
			trees := &p.build.instances[0].trees
			return !trees.wholeOut && !trees.filtered.pending
		})
		h.settle()
		label := i18n.SharedFormat(language, "desktop.build.toggleOptionChoice", map[string]string{
			"option": "Profiles",
			"choice": choice,
		})
		h.clickNamed(label)
		h.settleUntil("option toggle "+choice, func() bool {
			return !p.build.optionSaving && p.build.loaded && !p.build.loading && !p.build.reloadPending
		})
	}

	// Checking prod alongside default dev stores ["dev", "prod"] and keeps Profiles open across reload.
	toggleChoice("prod")
	if got, ok := storedProfileTokens(t, h, p); !ok || !slices.Equal(got, []string{"dev", "prod"}) {
		t.Fatalf("stored tokens after checking prod = %q (%v), want [dev prod]", got, ok)
	}
	expectBuildTree(t, h, p, "after checking prod", []string{
		"group Fixture Build: shop",
		"  folder Profiles (dev, prod)",
		"    choice [x] dev (" + defaultBadge + ")",
		"    choice [ ] local",
		"    choice [x] prod",
		"  folder Lifecycle",
		"  folder " + targets,
	})

	// Filtering by "dev" hides "prod"; unchecking "dev" while filtered preserves hidden "prod" and
	// encodes "-dev" so the default-active choice stays off.
	h.app.post(func(*App) { p.panels.buildFilter = "dev" })
	h.settle()
	expectBuildTree(t, h, p, "filtered to dev", []string{
		"group Fixture Build: shop",
		"  folder Profiles (dev, prod)",
		"    choice [x] dev (" + defaultBadge + ")",
	})
	toggleChoice("dev")
	if got, ok := storedProfileTokens(t, h, p); !ok || !slices.Equal(got, []string{"-dev", "prod"}) {
		t.Fatalf("stored tokens after unchecking dev under filter = %q (%v), want [-dev prod]", got, ok)
	}

	// Clearing the filter shows dev unchecked (still marked default) and prod checked.
	h.app.post(func(*App) { p.panels.buildFilter = "" })
	h.settle()
	expectBuildTree(t, h, p, "after clearing filter", []string{
		"group Fixture Build: shop",
		"  folder Profiles (prod)",
		"    choice [ ] dev (" + defaultBadge + ")",
		"    choice [ ] local",
		"    choice [x] prod",
		"  folder Lifecycle",
		"  folder " + targets,
	})

	// Unchecking prod leaves zero active choices, encoded as ["-dev"] so default dev does not come back.
	toggleChoice("prod")
	if got, ok := storedProfileTokens(t, h, p); !ok || !slices.Equal(got, []string{"-dev"}) {
		t.Fatalf("stored tokens with all choices unchecked = %q (%v), want [-dev]", got, ok)
	}
	expectBuildTree(t, h, p, "all choices unchecked", []string{
		"group Fixture Build: shop",
		"  folder Profiles",
		"    choice [ ] dev (" + defaultBadge + ")",
		"    choice [ ] local",
		"    choice [ ] prod",
		"  folder Lifecycle",
		"  folder " + targets,
	})

	// Re-checking dev returns to the model's default active set and prunes the local override.
	toggleChoice("dev")
	if got, ok := storedProfileTokens(t, h, p); ok {
		t.Fatalf("restoring default selection still stored %q, want pruned", got)
	}
	expectBuildTree(t, h, p, "restored default selection", []string{
		"group Fixture Build: shop",
		"  folder Profiles (dev)",
		"    choice [x] dev (" + defaultBadge + ")",
		"    choice [ ] local",
		"    choice [ ] prod",
		"  folder Lifecycle",
		"  folder " + targets,
	})
}

// Observed choices keep the last model available while several edits are saved.
func TestObservedTreeChoicesWaitForRefresh(t *testing.T) {
	h, p := openTreeOptionsProject(t, &testKernel{Client: core.NewClient()})
	instance := &p.build.instances[0]
	instance.Model.OptionSelection = &core.BuildModelOptionSelection{
		Fingerprint: instance.OptionFingerprint, ActiveChoices: map[string][]string{"profiles": {"dev"}},
	}
	generation := p.build.generation
	for _, step := range []struct {
		choice string
		want   []string
	}{{"prod", []string{"prod"}}, {"dev", []string{"-dev", "prod"}}} {
		h.app.toggleBuildTreeOptionChoice(p, 0, "profiles", step.choice)
		h.settleUntil("save "+step.choice, func() bool { return !p.build.optionSaving })
		if tokens, _ := storedProfileTokens(t, h, p); !slices.Equal(tokens, step.want) {
			t.Fatalf("after toggling %s stored %v, want %v", step.choice, tokens, step.want)
		}
		if p.build.generation != generation || p.build.loading || !p.build.instances[0].modelLoaded {
			t.Fatal("saving a choice discarded the loaded model")
		}
		if len(p.build.instances[0].Options["profiles"]) != 0 {
			t.Fatal("the loaded model would execute tasks with pending options")
		}
	}
	h.app.reloadBuildSystems(p)
	h.awaitBuildDetection(p)
	if got := string(p.build.instances[0].Options["profiles"]); got != `["-dev","prod"]` {
		t.Fatalf("reloaded options = %s", got)
	}
}

func TestSavedBuildMarkerKeepsPendingOptionsAndSiblingInstances(t *testing.T) {
	h, p := openTreeOptionsProject(t, &testKernel{Client: core.NewClient()})
	p.build.instances[0].pendingOptions = &core.BuildInstanceOptionState{
		Options: map[string]json.RawMessage{"profiles": json.RawMessage(`["prod"]`)},
	}
	p.build.instances = append(p.build.instances, buildInstance{BuildInstance: core.BuildInstance{ID: "sibling", Root: "other"}})
	version := p.build.instances[0].modelVersion
	h.app.reloadBuildForSavedFile(p, filepath.Join(p.root, "fixture.toml"))
	h.settleUntil("reload saved marker", func() bool { return p.build.instances[0].modelVersion > version })
	if len(p.build.instances) != 2 || p.build.instances[1].ID != "sibling" ||
		p.build.instances[0].pendingOptions == nil || len(p.build.instances[0].Options["profiles"]) != 0 {
		t.Fatal("saving a marker discarded another instance or applied a pending selection")
	}
	version = p.build.instances[0].modelVersion
	h.app.reloadBuildModel(p, 0)
	h.settleUntil("refresh with saved choices", func() bool { return p.build.instances[0].modelVersion > version })
	if p.build.instances[0].pendingOptions != nil || string(p.build.instances[0].Options["profiles"]) != `["prod"]` || p.build.instances[1].ID != "sibling" {
		t.Fatal("targeted reload did not apply the saved choices to just the refreshed instance")
	}
}

// Stop at the provider plan boundary to inspect the refresh and option inputs.
type captureModelRefresh struct {
	*testKernel
	planned chan core.BuildPlanRequest
}

func (k *captureModelRefresh) PlanBuildModel(_ context.Context, _ json.RawMessage, _ string, request core.BuildPlanRequest) (core.BuildPlan, error) {
	k.planned <- request
	return core.BuildPlan{}, context.Canceled
}

func TestPendingOptionsReachTheProviderAsAnExplicitRefresh(t *testing.T) {
	kernel := &captureModelRefresh{testKernel: &testKernel{Client: core.NewClient()}, planned: make(chan core.BuildPlanRequest, 1)}
	h, p := openTreeOptionsProject(t, kernel)
	installBuildTool(t)
	instance := &p.build.instances[0]
	instance.ModelSource = "provider"
	oldProject := instance.Model.Projects[0].ID
	instance.pendingOptions = &core.BuildInstanceOptionState{
		Options: map[string]json.RawMessage{"profiles": json.RawMessage(`["prod"]`)},
	}
	h.app.reloadBuildModel(p, 0)
	h.settleUntil("provider model request", func() bool { return !instance.modelLoading })
	select {
	case request := <-kernel.planned:
		if !request.Refresh || string(request.Options["profiles"]) != `["prod"]` {
			t.Fatalf("provider model plan has refresh=%v, options=%s", request.Refresh, request.Options)
		}
	default:
		t.Fatalf("provider model was not requested: %s", instance.modelError)
	}
	// The provider did not return a replacement. A palette action with the old
	// project's ID must not launch its task using the new options.
	if op, err := h.app.runBuildTask(p, oldProject, "", "compile", nil); op != nil || err == nil {
		t.Fatalf("task from the old project started after unsuccessful refresh: %v", err)
	}
}

// Both the Build options dialog and the Run Configuration options editor resolve model choices and
// default-active markers through Core and encode exclusions when saving changes.
func TestBuildAndRunOptionEditorsResolveAndSaveModelChoices(t *testing.T) {
	gate := &captureBuildPlan{Kernel: &testKernel{Client: core.NewClient()}, requests: make(chan core.BuildPlanRequest, 1)}
	h, p := openTreeOptionsProject(t, gate)
	language := h.app.language()

	// Open the Build options dialog on the selected instance.
	h.clickNamed(h.instanceOptions(p))
	h.settleUntil("build options dialog resolved", func() bool {
		e := &p.build.options
		return e.open && e.ignored.loaded && len(e.fields) == 1 && e.fields[0].kind == "multiSelect"
	})
	field := p.build.options.fields[0]
	if len(field.choices) != 3 || !field.choices[0].defaultActive || !slices.Equal(field.picks, []bool{true, false, false}) {
		t.Fatalf("build options dialog field = %+v", field)
	}
	defaultLabel := i18n.SharedFormat(language, "desktop.build.optionChoiceDefaultLabel", map[string]string{"title": "dev"})
	h.clickNamed(defaultLabel)
	h.clickNamed("local")
	h.clickNamed(h.shared("ui.save"))
	h.settleUntil("build options dialog closed", func() bool { return !p.build.options.open })
	h.awaitBuildDetection(p)
	if got, ok := storedProfileTokens(t, h, p); !ok || !slices.Equal(got, []string{"-dev", "local"}) {
		t.Fatalf("stored tokens after Build options save = %q (%v), want [-dev local]", got, ok)
	}

	// Open the Run Configuration editor on "Run ServerApp" and override Profiles for that run alone.
	awaitStateWithin(t, h, 10*time.Second, "provider run configuration", func() bool {
		return !p.runConfigs.loading && len(p.runConfigs.list) == 1
	})
	configID := p.runConfigs.list[0].ID
	dialog := &p.runConfigs.dialog
	h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
	awaitStateWithin(t, h, 10*time.Second, "run configuration editor resolved", func() bool {
		draft := dialog.drafts[configID]
		return draft != nil && draft.editor != nil && draft.editor.ready() && len(draft.editor.optionFields) == 1
	})
	editor := dialog.drafts[configID].editor
	runField := &editor.optionFields[0]
	if runField.kind != "multiSelect" || len(runField.choices) != 3 || !runField.choices[0].defaultActive || !slices.Equal(runField.picks, []bool{false, true, false}) {
		t.Fatalf("run configuration option field = %+v", *runField)
	}
	if editor.dirty() {
		t.Fatal("resolved choices mark an untouched run configuration dirty")
	}
	saveChoices := func(picks []bool, step runConfigDialogStep, want []string) {
		t.Helper()
		h.app.post(func(*App) { runField.picks = picks })
		applyDialog(t, h, p, step)
		if dialog.open != (step == runConfigDialogApply) || editor.failure != "" {
			t.Fatalf("dialog open %v, save failure %q", dialog.open, editor.failure)
		}
		config := p.runConfigs.configuration(configID)
		if config == nil {
			t.Fatal("the saved run configuration was not read back")
		}
		state, ok, err := providerRunEditorState(*config)
		if !ok || err != nil {
			t.Fatalf("providerRunEditorState ok=%v err=%v", ok, err)
		}
		var tokens []string
		if err := json.Unmarshal(state.options["profiles"], &tokens); err != nil || !slices.Equal(tokens, want) {
			t.Fatalf("run configuration profile override = %q (err %v), want %q", tokens, err, want)
		}
	}
	// Apply keeps the editor alive. Editing back to its original selection must replace the saved draft.
	saveChoices([]bool{false, false, true}, runConfigDialogApply, []string{"-dev", "prod"})
	saveChoices([]bool{false, true, false}, runConfigDialogApply, []string{"-dev", "local"})
	saveChoices([]bool{false, false, true}, runConfigDialogOK, []string{"-dev", "prod"})

	h.app.post(func(a *App) { a.runConfiguration(p, configID) })
	awaitStateWithin(t, h, 10*time.Second, "provider run plan", func() bool { return len(gate.requests) == 1 })
	request := <-gate.requests
	var runTokens []string
	if err := json.Unmarshal(request.OptionOverrides["profiles"], &runTokens); err != nil || !slices.Equal(runTokens, []string{"-dev", "prod"}) {
		t.Fatalf("profiles passed to the run plan = %q (err %v), want [-dev prod]", runTokens, err)
	}
	if err := json.Unmarshal(request.Options["profiles"], &runTokens); err != nil || !slices.Equal(runTokens, []string{"-dev", "local"}) {
		t.Fatalf("instance profiles passed to the run plan = %q (err %v), want [-dev local]", runTokens, err)
	}
}

// treeOptionsDirectoryFirstManifest declares a directory option, as a JDK is, before the
// multi-select Profiles option.
var treeOptionsDirectoryFirstManifest = strings.Replace(treeOptionsStaticManifest, `"options": [{
      "id": "profiles",`, `"options": [{"id": "home", "displayName": "Home", "kind": "directory", "environment": {"FIXTURE_HOME": "${value}"}}, {
      "id": "profiles",`, 1)

// A multi-select option after another option opens in both editors, and a text option shows its
// name: a text field's label only names it to accessibility. Its choices were keyed among
// the editor's fields, so the first choice took the key of the first field and the paint panicked:
// opening the Build options of a Maven project with profiles closed the application.
func TestOptionEditorsShowAMultiSelectAfterAnotherOption(t *testing.T) {
	h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsDirectoryFirstManifest)

	h.clickNamed(h.instanceOptions(p))
	h.settleUntil("build options dialog resolved", func() bool {
		e := &p.build.options
		return e.open && e.ignored.loaded && len(e.fields) == 2 && e.fields[1].kind == "multiSelect"
	})
	h.settle()
	if !h.shows("local") || !h.shows("prod") {
		t.Fatal("the Build options dialog does not show the profile choices")
	}
	if !h.shows("Home") {
		t.Fatal("the Build options dialog does not name its directory option")
	}
	// The directory is chosen with the system's dialog too, and the dialog is the build system's own.
	h.hitLabeled(i18n.Shared(h.app.language(), "desktop.runConfig.browse"))
	if !h.shows(h.instanceOptions(p)) {
		t.Fatalf("the dialog is not titled %q", h.instanceOptions(p))
	}
	h.app.post(func(a *App) { p.build.options.open = false })
	h.settle()

	awaitStateWithin(t, h, 10*time.Second, "provider run configuration", func() bool {
		return !p.runConfigs.loading && len(p.runConfigs.list) == 1
	})
	configID := p.runConfigs.list[0].ID
	dialog := &p.runConfigs.dialog
	h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
	awaitStateWithin(t, h, 10*time.Second, "run configuration editor resolved", func() bool {
		draft := dialog.drafts[configID]
		return draft != nil && draft.editor != nil && draft.editor.ready() && len(draft.editor.optionFields) == 2
	})
	h.settle()
	if !h.shows("local") || !h.shows("prod") {
		t.Fatal("the run configuration editor does not show the profile choices")
	}
	if !h.shows("Home") {
		t.Fatal("the run configuration editor does not name its directory option")
	}
}

// treeOptionsToggleIcon is the package icon of the fixture's toolbar option.
const treeOptionsToggleIcon = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><polygon fill="#6E6E6E" points="10.5 1 12 1 9 15 7.5 15"/></svg>`

// treeOptionsToolbarManifest adds a boolean option presented on the toolbar, as Maven's Offline.
var treeOptionsToolbarManifest = strings.Replace(treeOptionsStaticManifest, `"options": [{
      "id": "profiles",`, `"options": [{"id": "offline", "displayName": "Offline", "kind": "boolean", "presentation": "toolbar", "icon": {"path": "icons/offline.svg"}, "arguments": ["-o"]}, {
      "id": "profiles",`, 1)

// A boolean option a plugin presents on the toolbar is a toggle there, with the plugin's icon,
// as IDEA's Maven window has Toggle Offline Mode: a click stores the option in the local options
// the Build options dialog edits, the toggle stays pressed, and a second click turns it off.
func TestBuildToolbarTogglesABooleanOption(t *testing.T) {
	h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsToolbarManifest)
	language := h.app.language()
	toggle := func(on bool) string {
		state := i18n.Shared(language, "desktop.build.toggleOff")
		if on {
			state = i18n.Shared(language, "desktop.build.toggleOn")
		}
		return i18n.SharedFormat(language, "desktop.build.toggleOption", map[string]string{"option": "Offline", "state": state})
	}
	instance := p.selectedBuildInstance()
	awaitStateWithin(t, h, 10*time.Second, "the toggle's icon", func() bool {
		_, ok := h.app.pluginIcons.Lookup(instance.PluginID, pluginicons.Declaration{Path: "icons/offline.svg", Mode: pluginicons.ModeTemplate})
		return ok
	})
	h.settle()

	for _, on := range []bool{true, false} {
		h.clickNamed(toggle(!on))
		awaitStateWithin(t, h, 10*time.Second, "the option to be stored and the instance detected again", func() bool {
			instance := p.selectedBuildInstance()
			return !p.build.optionSaving && !p.build.loading && instance != nil && instance.optionOn("offline") == on
		})
		h.settle()
		if !h.shows(toggle(on)) && h.hitLabeled(toggle(on)).Width == 0 {
			t.Fatalf("the toggle is not shown as %v", on)
		}
		docs, err := buildprefs.Read(context.Background(), h.app.buildPrefsStore(), p.root)
		if err != nil {
			t.Fatal(err)
		}
		if stored := strings.Contains(strings.Join(strings.Fields(string(docs.Local)), ""), `"offline":true`); stored != on {
			t.Fatalf("local options %s, want offline stored as %v", docs.Local, on)
		}
	}
}

// treeOptionsPathOverrideManifest declares a file option the model reports the tool's own value
// for, as Maven's user settings file is, with a description for its ⓘ.
var treeOptionsPathOverrideManifest = strings.NewReplacer(
	`"options": [{
      "id": "profiles",`, `"options": [{"id": "settingsFile", "displayName": "User settings file", "kind": "file",
      "description": "The settings file passed to the tool.", "arguments": ["-s", "${value}"]}, {
      "id": "profiles",`,
	`"optionDefaults": {"profiles": {"each": "/defaultProfiles/*", "value": "@key"}}`,
	`"optionDefaults": {"profiles": {"each": "/defaultProfiles/*", "value": "@key"},
          "settingsFile": {"each": "/package", "value": "/settings"}}`,
).Replace(treeOptionsStaticManifest)

// A path option the tool fills itself shows the tool's value greyed until Override is checked, as
// IDEA's Maven settings do. Checking it starts from that value, the edited path is stored, and
// unchecking it removes the stored path so the tool decides again.
func TestPathOptionShowsTheToolValueUntilOverridden(t *testing.T) {
	h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsPathOverrideManifest)
	const implicit = "/home/me/.fixture/settings.xml"
	language := h.app.language()
	settingsField := func() *runOptionField {
		for index := range p.build.options.fields {
			if field := &p.build.options.fields[index]; field.id == "settingsFile" {
				return field
			}
		}
		return nil
	}
	openDialog := func() *runOptionField {
		h.clickNamed(h.instanceOptions(p))
		h.settleUntil("build options dialog resolved", func() bool {
			e := &p.build.options
			return e.open && !e.loading && e.ignored.loaded && settingsField() != nil && settingsField().implicit != ""
		})
		h.settle()
		return settingsField()
	}
	storedSettings := func() string {
		docs, err := buildprefs.Read(context.Background(), h.app.buildPrefsStore(), p.root)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(string(docs.Local)), "")
	}
	save := func(what string) {
		h.clickShared("ui.save")
		awaitStateWithin(t, h, 10*time.Second, what, func() bool {
			return !p.build.options.open && !p.build.loading && !p.build.instances[0].modelLoading
		})
		h.settle()
	}

	field := openDialog()
	if field.implicit != implicit || field.override || field.text != "" {
		t.Fatalf("the unset option = implicit %q, override %v, text %q; want the tool's %q, not overridden", field.implicit, field.override, field.text, implicit)
	}
	// The dialog's ignored paths have an ⓘ of their own; the option adds a second.
	infos := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == i18n.Shared(language, "native.moreInformation") && !hit.IsLabel {
			infos++
		}
	}
	if field.description != "The settings file passed to the tool." || infos != 2 {
		t.Fatalf("the option's description %q shows %d ⓘ in the dialog, want 2", field.description, infos)
	}

	h.clickShared("desktop.build.optionOverride")
	h.settle()
	if field = settingsField(); !field.override || field.text != implicit {
		t.Fatalf("checking Override = override %v, text %q; want the tool's path to edit", field.override, field.text)
	}
	field.text = "/work/settings.xml"
	save("the overridden path to be stored")
	if stored := storedSettings(); !strings.Contains(stored, `"settingsFile":"/work/settings.xml"`) {
		t.Fatalf("local options %s, want the overridden path", stored)
	}

	field = openDialog()
	if !field.override || field.text != "/work/settings.xml" {
		t.Fatalf("reopened, the option = override %v, text %q; want the stored path", field.override, field.text)
	}
	h.clickShared("desktop.build.optionOverride")
	h.settle()
	if field = settingsField(); field.override || field.text != "" {
		t.Fatalf("unchecking Override = override %v, text %q; want the path cleared", field.override, field.text)
	}
	save("the override to be removed")
	if stored := storedSettings(); strings.Contains(stored, "settingsFile") {
		t.Fatalf("local options %s still hold the path after Override was unchecked", stored)
	}
}

// treeOptionsTranslation is the fixture plugin's Chinese translation of its build options.
const treeOptionsTranslation = `{
  "buildOptions": {"fixture-profiles": {
    "profiles": {"displayName": "配置文件"},
    "offline": {"displayName": "离线模式"},
    "settingsFile": {"displayName": "用户设置文件", "description": "传给工具的设置文件。"}
  }}
}`

// A plugin's translation of its build options shows wherever the options do: the tree's option
// node, the toolbar toggle, and the options dialog with its ⓘ. The manifest is installed as
// written; only the instances carry the translated text.
func TestBuildOptionsShowThePluginsTranslation(t *testing.T) {
	manifest := strings.Replace(treeOptionsPathOverrideManifest, `"options": [{"id": "settingsFile"`,
		`"options": [{"id": "offline", "displayName": "Offline", "kind": "boolean", "presentation": "toolbar", "icon": {"path": "icons/offline.svg"}, "arguments": ["-o"]}, {"id": "settingsFile"`, 1)
	preferences, pluginRoot, root := treeOptionsWorkspace(t, manifest, "dark")
	installed := filepath.Join(pluginRoot, "dev.lithe.test.tree-options", "1.0.0")
	if err := os.MkdirAll(filepath.Join(installed, "l10n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "l10n", "zh-Hans.json"), []byte(treeOptionsTranslation), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot: pluginRoot, Store: preferences, Languages: []string{"zh-CN"},
	})
	p := showTreeOptionsProject(t, h, root)
	language := h.app.language()

	expectBuildTree(t, h, p, "the translated option node", []string{
		"group Fixture Build: shop",
		"  folder 配置文件 (dev)",
		"  folder Lifecycle",
		"  folder " + h.app.text.Build.Targets,
	})
	toggle := i18n.SharedFormat(language, "desktop.build.toggleOption", map[string]string{
		"option": "离线模式", "state": i18n.Shared(language, "desktop.build.toggleOff"),
	})
	h.hitLabeled(toggle)

	h.clickNamed(h.instanceOptions(p))
	h.settleUntil("build options dialog resolved", func() bool {
		e := &p.build.options
		return e.open && !e.loading && e.ignored.loaded && len(e.fields) == 3
	})
	h.settle()
	field := p.build.options.fields[1]
	if field.title != "用户设置文件" || field.description != "传给工具的设置文件。" || !h.shows("用户设置文件") {
		t.Fatalf("the dialog shows the option as %q (%q), want the translation", field.title, field.description)
	}

	installedManifest, err := os.ReadFile(filepath.Join(installed, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(installedManifest) != manifest {
		t.Fatal("translating the options changed the installed manifest")
	}
}

func TestBuildSystemRunAndTaskLabelsLocalizeAndRefreshOnLanguageSwitch(t *testing.T) {
	const manifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.tree-options",
  "displayName": "Build L10n Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildProviders": 0, "buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.build"],
  "activationEvents": ["onBuildSystem:simple-build"],
  "languages": [],
  "buildSystems": [{
    "id": "simple-build",
    "displayName": "Simple Build",
    "detection": {"markers": ["fixture.toml"]},
    "invocation": {"executables": [{"kind": "command", "command": "simple-build"}]},
    "provider": {
      "launch": {"kind": "packaged", "path": "provider"},
      "arguments": [],
      "executesProjectCode": false,
      "mayUseNetwork": false
    },
    "model": {
      "source": "static",
      "file": "fixture.toml",
      "decoder": "toml",
      "map": {
        "projects": [{
          "each": "/package",
          "name": "/name",
          "targets": [{"each": "$/apps/*", "name": "/name", "tags": ["app"]}]
        }]
      }
    },
    "tasks": [{
      "id": "check",
      "displayName": "Check",
      "group": "verification",
      "category": ["Verify"],
      "scopes": ["workspace", "project"],
      "arguments": ["check"]
    }],
    "run": [{
      "id": "serve",
      "name": "Serve App",
      "source": "provider",
      "execution": "service",
      "fromTargets": {"tags": ["app"]}
    }]
  }]
}`
	const zh = `{"buildSystems":{"simple-build":{"displayName":"简易构建","run":{"serve":{"name":"启动服务"}},"tasks":{"check":{"displayName":"检查"}}}}}`
	preferences, pluginRoot, root := treeOptionsWorkspace(t, manifest, "dark")
	l10nDir := filepath.Join(pluginRoot, "dev.lithe.test.tree-options", "1.0.0", "l10n")
	if err := os.MkdirAll(l10nDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l10nDir, "zh-Hans.json"), []byte(zh), 0o600); err != nil {
		t.Fatal(err)
	}
	log := &treeRecordingLog{}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot: pluginRoot, Store: preferences, Languages: []string{"zh-CN"}, Logs: log,
	})
	p := showTreeOptionsProject(t, h, root)
	inst := p.build.instances[0]
	if inst.DisplayName != "简易构建" || inst.System.DisplayName != "简易构建" ||
		inst.System.Tasks[0].DisplayName != "检查" || inst.System.Runs[0].Name != "启动服务" {
		t.Fatalf("zh-CN build labels = (%q, %+v)", inst.DisplayName, inst.System)
	}
	expectBuildTree(t, h, p, "localized build group", []string{
		"group 简易构建: shop",
		"  folder Verify",
		"  folder " + h.app.text.Build.Targets,
	})

	// Switching UI language refreshes build labels without dropping the loaded model.
	h.app.post(func(a *App) { a.setLanguage("en") })
	h.settleUntil("build labels refreshed to English", func() bool {
		return len(p.build.instances) == 1 && p.build.instances[0].System.DisplayName == "Simple Build"
	})
	h.settle()
	inst = p.build.instances[0]
	if !inst.modelLoaded || inst.DisplayName != "Simple Build" ||
		inst.System.Tasks[0].DisplayName != "Check" || inst.System.Runs[0].Name != "Serve App" {
		t.Fatalf("en build labels after switch = (loaded=%v, %q, %+v)", inst.modelLoaded, inst.DisplayName, inst.System)
	}

	// Verify the Build tool window tree reflects the English name after the language switch.
	expectBuildTree(t, h, p, "English build group after language switch", []string{
		"group Simple Build: shop",
		"  folder Verify",
		"  folder " + h.app.text.Build.Targets,
	})
	// Switching back to zh-CN with a rejected translation file logs invalid_localization and falls back.
	if err := os.WriteFile(filepath.Join(l10nDir, "zh-Hans.json"), []byte(`{"buildSystems":{"simple-build":{"tasks":{"missing":{"displayName":"无效"}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var seqBefore uint64
	runPosted(t, h, func(a *App) {
		a.buildOptionTexts.mu.Lock()
		a.buildOptionTexts.files = nil
		a.buildOptionTexts.mu.Unlock()
		seqBefore = p.build.markerRefreshSeq
		a.setLanguage("zh-CN")
	})
	h.settleUntil("rejected build l10n refresh completed and logged", func() bool {
		if p.build.markerRefreshSeq <= seqBefore || p.build.markerRefreshing || p.build.markerRefreshPending {
			return false
		}
		log.mu.Lock()
		defer log.mu.Unlock()
		for _, event := range log.events {
			if event.Fields["operation"] == "build_option_texts" && event.Fields["reason"] == "invalid_localization" {
				return true
			}
		}
		return false
	})
	h.settle()
	inst = p.build.instances[0]
	if inst.System.DisplayName != "Simple Build" || inst.System.Tasks[0].DisplayName != "Check" || inst.System.Runs[0].Name != "Serve App" {
		t.Fatalf("fallback labels after rejected l10n = %+v", inst.System)
	}
}
