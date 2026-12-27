package workbench

import (
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func wizardGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	plugin := describedGeneratorPlugin(t)
	var m map[string]any
	if err := json.Unmarshal(plugin.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	steps := m["projectGenerators"].([]any)[0].(map[string]any)["steps"]
	options := []map[string]string{}
	for i, title := range []string{"Web", "Templates", "Routing", "Authentication", "Database", "Messaging", "Caching", "Metrics"} {
		group := "Application"
		if i >= 4 {
			group = "Infrastructure"
		}
		options = append(options, map[string]string{"value": title, "title": title, "group": group})
	}
	projects := []map[string]any{
		{"id": "features", "displayName": "Web application", "section": "generator", "steps": steps, "fields": []map[string]any{
			{"id": "artifact", "type": "text", "title": "Artifact", "default": "demo"},
			{"id": "version", "type": "text", "title": "Version", "optional": true},
			{"id": "features", "type": "multiSelect", "title": "Dependencies", "options": options},
		}},
	}
	for _, build := range []string{"native", "one", "two"} {
		name := "Sample"
		requirements := []map[string]string{{"languageID": "sample"}}
		if build != "native" {
			name = "Build " + build
			requirements = append(requirements, map[string]string{"buildSystemID": build})
		}
		projects = append(projects, map[string]any{"id": build, "section": "project", "displayName": name, "requirements": requirements, "steps": steps,
			"fields": []map[string]any{{"id": "sample", "type": "boolean", "title": "Add sample code", "default": true}}})
	}
	m["projectGenerators"] = projects
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	plugin.Manifest = data
	return plugin
}

func TestProjectWizardOptionsRetainSelectionAcrossFilteringAndBack(t *testing.T) {
	plugin := wizardGeneratorPlugin(t)
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, plugin)
	h.openNewProjectSheet()
	h.chooseGenerator("Web application", plugin.PluginID+"/features")
	if h.shows("Version") || h.shows("Dependencies") {
		t.Fatal("second-page controls on project page")
	}
	h.clickNamed("Next")
	h.await("dependency list", func() bool { return h.shows("Version") && h.shows("Database") })
	h.clickNamed("Database")
	h.await("removable selection", func() bool { _, ok := h.findPageHit("Remove Database"); return ok })
	g := h.app.newProject.form()
	g.picker.search = "Routing"
	h.app.invalidator.Invalidate()
	h.await("only matching rows", func() bool { return !h.shows("Caching") && h.shows("Routing") })
	h.clickNamed("Back")
	h.await("first page", func() bool { return h.shows("Artifact") })
	h.clickNamed("Next")
	h.await("retained selection", func() bool { _, ok := h.findPageHit("Remove Database"); return ok })
	h.clickNamed("Remove Database")
	h.await("removed", func() bool { _, ok := h.findPageHit("Remove Database"); return !ok })
	if *g.fields[2].chosen["Database"] || h.app.newProject.busy {
		t.Fatal("removal changed the wrong field or started creation")
	}
}

func TestProjectWizardBuildSelectionKeepsSeparateForms(t *testing.T) {
	plugin := wizardGeneratorPlugin(t)
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, plugin)
	h.openNewProjectSheet()
	h.chooseGenerator("Sample", plugin.PluginID+"/native")
	h.clickNamed("Add sample code")
	h.chooseGenerator("Build one", plugin.PluginID+"/one")
	h.chooseGenerator("Lithe", plugin.PluginID+"/native")
	n := &h.app.newProject
	if n.forms[plugin.PluginID+"/one"] == n.form() {
		t.Fatal("variants share the same form")
	}
	n.search = "Build two"
	h.app.invalidator.Invalidate()
	h.await("matching build choice in sidebar", func() bool {
		rows := n.sidebarRows(h.app.language())
		return len(rows) == 2 && rows[1].key == plugin.PluginID+"/two"
	})
}
