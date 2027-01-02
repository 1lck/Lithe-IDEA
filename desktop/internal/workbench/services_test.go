package workbench

import (
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

func TestServicesWindowFollowsTheResolvedConfigurations(t *testing.T) {
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, twoEngines())
	a := h.app
	resolve := func(configurations ...core.RunConfiguration) {
		t.Helper()
		a.post(func(a *App) {
			a.finishRunConfigurations(p, p.runConfigs.generation, core.RunConfigResolution{Configurations: configurations}, nil)
		})
		h.settle()
	}
	plain := core.RunConfiguration{ID: "tool", Name: "Utility", Execution: "application", Provider: "process.program"}
	service := core.RunConfiguration{ID: "website", Name: "Website", Execution: "service", Provider: "process.program"}
	resolve(plain)
	if _, ok := a.chrome.index["services"]; ok {
		t.Fatal("ordinary application exposed a services tool window")
	}
	resolve(plain, service)
	i, ok := a.chrome.index["services"]
	if !ok || a.chrome.catalog[i].zone != zoneBottomLeft {
		t.Fatal("a service requires a bottom tool window")
	}
	a.post(func(a *App) {
		a.setPluginTools(nil, nil)
	})
	h.settle()
	action, ok := shortcuts.Find("tool.services")
	if !ok {
		t.Fatal("Services has no shortcut action")
	}
	chords := a.settings.Keymap.Effective(action)
	if len(chords) != 1 || chords[0].Char != '8' {
		t.Fatalf("unexpected Services shortcut %v", chords)
	}
	if _, err := h.driver.ShortcutChord(chords[0].Modifiers, '8'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !a.chrome.isOpen(a.chrome.index["services"]) || !h.shows(service.Name) {
		t.Fatal("opening Services did not reveal the resolved service")
	}
	if p.runConfigs.selected != plain.ID || p.runConfigs.browser.scope != "" {
		t.Fatal("merely opening Services changed the run target or the Build browser")
	}
	a.post(func(a *App) {
		a.chooseTitleConfiguration(p, "")
		a.showService(p, p.runConfigs.configuration(service.ID))
	})
	h.settle()
	if p.runConfigs.selected != service.ID || p.runConfigs.currentFile {
		t.Fatal("running a service left a different target selected in the title")
	}
	// A refresh may replace the selected service without changing the list size.
	replacement := service
	replacement.ID, replacement.Name = "worker", "Background Worker"
	resolve(replacement, plain)
	if !h.shows(replacement.Name) || p.panels.services.selected != replacement.ID || p.runConfigs.configuration(service.ID) != nil {
		t.Fatal("Services kept the old rows or selection after a same-size refresh")
	}
	resolve(plain)
	if _, ok := a.chrome.index["services"]; ok {
		t.Fatal("a removed service still owns a stripe button")
	}
}

func largeServiceGroup() []core.RunConfiguration {
	configs := make([]core.RunConfiguration, runConfigAutoCollapseThreshold+1)
	for i := range configs {
		id := fmt.Sprintf("service%04d", i)
		configs[i] = core.RunConfiguration{ID: id, Name: id, Execution: "service", Provider: "process.program"}
	}
	return configs
}

// Launching from the title can precede the first Services frame. The browser
// has neither collected the groups nor recorded a manual collapse yet.
func TestServicesRevealBeforeFirstPaint(t *testing.T) {
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, twoEngines())
	configs := largeServiceGroup()
	target := configs[1].ID
	h.app.post(func(a *App) {
		a.finishRunConfigurations(p, p.runConfigs.generation, core.RunConfigResolution{Configurations: configs}, nil)
		a.showService(p, p.runConfigs.configuration(target))
	})
	h.settle()
	panel := &p.panels.services
	if got := len(panel.browser.configRows); got != len(configs) {
		t.Fatalf("first launch revealed %d services, want %d", got, len(configs))
	}
	if panel.selected != target || panel.browser.selectedRunConfigRow(target) != 2 || p.runConfigs.selected != target {
		t.Fatal("first launch did not select the requested service in both the panel and the title")
	}
}

// A newly discovered large service group is folded without a manual close.
// The toolbar must set the requested state even on the very first click.
func TestServicesLargeGroupActions(t *testing.T) {
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, twoEngines())
	configs := largeServiceGroup()
	h.app.post(func(a *App) {
		a.finishRunConfigurations(p, p.runConfigs.generation, core.RunConfigResolution{Configurations: configs}, nil)
		a.openToolWindow(itemServices)
	})
	h.settle()
	b := &p.panels.services.browser
	check := func(action string, want int) {
		t.Helper()
		if len(b.groups) != 1 || len(b.configRows) != want {
			t.Fatalf("%s: got %d groups and %d service rows, want one group and %d rows", action, len(b.groups), len(b.configRows), want)
		}
	}
	check("initial", 0)
	h.clickShared("outline.collapseAll")
	h.settle()
	check("collapse already folded", 0)
	for range 2 {
		h.clickShared("outline.expandAll")
		h.settle()
		check("expand all", len(configs))
	}
	h.clickShared("outline.collapseAll")
	h.settle()
	check("collapse all", 0)
	h.app.post(func(a *App) {
		a.showService(p, p.runConfigs.configuration(configs[1].ID))
	})
	h.settle()
	check("reveal", len(configs))
	if p.panels.services.selected != configs[1].ID || b.selectedRunConfigRow(configs[1].ID) != 2 {
		t.Fatal("the requested service did not become the selected row")
	}
}

func TestServicesFindLastOutputByConfiguration(t *testing.T) {
	p := &project{}
	p.build.runs = []*runEntry{
		{id: "1", configuration: "a", label: "API"},
		{id: "2", configuration: "a", label: "API"},
		{id: "3", configuration: "b", label: "API"},
	}
	if p.serviceRun("a") != p.build.runs[1] || p.serviceRun("b") != p.build.runs[2] || p.serviceRun("c") != nil {
		t.Fatal("service output followed a duplicate label instead of its configuration")
	}
}
