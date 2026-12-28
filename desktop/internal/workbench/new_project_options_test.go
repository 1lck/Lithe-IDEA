package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func optionFormForTest() *generatorForm {
	g := newGeneratorForm("example", core.ProjectGeneratorEntry{Generator: core.ProjectGeneratorDeclaration{
		ID: "example", OptionSource: &core.ProjectOptionSource{URLField: "url", Selector: "release", Items: "features"},
		Fields: []core.ProjectGeneratorField{
			{ID: "url", Type: fieldText}, {ID: "release", Type: fieldText, Optional: true},
			{ID: "features", Type: fieldMultiSelect, Options: []core.ProjectGeneratorOption{{Value: "common", Title: "Basic"}}},
		},
	}}, pluginservice.GeneratorPlugin{})
	g.toolsLoaded = true
	g.apply(core.ProjectGeneratorForm{Valid: true, OptionURL: "https://example.org/", Fields: []core.ProjectFieldState{
		{ID: "url", Value: "https://example.org", Visible: true},
		{ID: "release", Value: "", Visible: true},
		{ID: "features", Value: []any{}, Visible: true},
	}})
	return g
}

func TestProjectGeneratorReloadFiltersUnavailableChoicesAndResetsWhenServerChanges(t *testing.T) {
	g := optionFormForTest()
	version, items := g.byID["release"], g.byID["features"]
	if !g.onOptionPage(version) || !g.hasOptionPage() {
		t.Fatal("a short dynamic list lost its page")
	}
	base := g.input("demo")
	g.options.loading = true
	if g.ready() {
		t.Fatal("creation enabled during metadata load")
	}
	g.options.accept("https://example.org", &core.ProjectOptionSnapshot{URL: g.form.OptionURL, Catalog: json.RawMessage(`{"default":"2"}`)})
	first := *g.form
	first.ChoiceLists = map[string][]core.ProjectGeneratorOption{
		"release":  {{Value: "2", Title: "Current"}, {Value: "1", Title: "Previous"}},
		"features": {{Value: "common", Title: "Basic"}, {Value: "latest", Title: "New"}},
	}
	first.Fields[1].Value = "2"
	g.apply(first)
	if version.decl.Type != fieldEnum || !g.onOptionPage(version) || version.text != "2" || !slices.Equal(version.values, []string{"2", "1"}) {
		t.Fatal("missing release menu")
	}
	*items.chosen["common"], *items.chosen["latest"] = true, true
	g.picker = &projectOptionPicker{search: "ab", matches: map[int]bool{1: true}}
	version.text = "1"
	before := g.input("demo")
	if before.Choices == nil || before.Values["release"] != "1" || base.Choices != nil {
		t.Fatal("selection not attached")
	}
	old := first
	old.ChoiceLists = map[string][]core.ProjectGeneratorOption{"release": first.ChoiceLists["release"], "features": first.ChoiceLists["features"][:1]}
	old.Fields[1].Value = "1"
	old.Fields[2].Value = []any{"common"}
	old.Fields[2].Problem = "unsupportedValue"
	g.apply(old)
	after := g.input("demo")
	if !slices.Equal(items.selected(), []string{"common"}) || len(g.options.removed) != 1 || g.options.removed[0] != "New" || after.Choices == nil {
		t.Fatal("unavailable selections were retained or removed silently")
	}
	if g.picker == nil || g.picker.matches != nil || g.picker.search != "ab" {
		t.Fatal("search state is stale")
	}
	g.byID["url"].text = "https://mirror.example"
	next := g.input("demo")
	if next.Choices != nil || version.decl.Type != fieldText || version.text != "" || !slices.Equal(items.selected(), []string{"common"}) {
		t.Fatal("old catalog survived a server change or compatible selections were lost")
	}
}

func TestNewProjectOptionPageTranslatesThePackageAndSurvivesAnUnavailableBackend(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(generatorFixtures(), "project-generator-options.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "l10n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const text = `{"projectGenerators":{"starter":{"fields":{"features":{"title":"Available features","options":{"base":{"title":"Shared utility"}}}}}}}`
	if err := os.WriteFile(filepath.Join(root, "l10n", "en.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin := pluginservice.GeneratorPlugin{PluginID: "dev.lithe.fixture.project-options", Version: "1.0.0", Enabled: true, Path: root, Manifest: data}
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, plugin)
	// The test has a catalog but no installed backend. No network is used.
	h.app.plugins = nil
	h.openNewProjectSheet()
	h.chooseGenerator("Example Starter", plugin.PluginID+"/starter")
	g := h.app.newProject.form()
	if g == nil || g.options.loading || g.options.failed {
		t.Fatal("metadata requested before opening the option page")
	}
	h.clickNamed(h.shared("desktop.newProject.next"))
	h.await("editable packaged options after failure", func() bool { return g.options.failed && g.ready() && h.shows("Available features") })
	if !h.shows("Shared utility") || g.byID["version"].decl.Type != fieldText {
		t.Fatal("missing editable fallback")
	}
	h.clickNamed("Shared utility")
	h.await("checked packaged feature", func() bool { return g.ready() && slices.Equal(g.byID["features"].selected(), []string{"base"}) })
	h.clickNamed(h.shared("desktop.newProject.optionRefresh"))
	h.await("another failed refresh", func() bool { return !g.options.loading && g.options.failed && g.ready() })
	if !slices.Equal(g.byID["features"].selected(), []string{"base"}) {
		t.Fatal("retry lost the user's selection")
	}
}
