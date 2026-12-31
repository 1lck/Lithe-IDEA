package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const testPluginSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="#2e8b57"/></svg>`

func multiPluginBuildInstances(t *testing.T) []buildInstance {
	t.Helper()
	pkgDir := t.TempDir()
	iconsDir := filepath.Join(pkgDir, "icons")
	if err := os.MkdirAll(iconsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.svg", "make.svg"} {
		if err := os.WriteFile(filepath.Join(iconsDir, name), []byte(testPluginSVG), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	makeInst := func(pluginID, sysID, displayName, iconFile, root, projectName string) buildInstance {
		inst := buildInstance{
			BuildInstance:    core.BuildInstance{ID: sysID + "@" + root, PluginID: pluginID, BuildSystemID: sysID, Root: root, ModelSource: "provider"},
			PluginID:         pluginID,
			PackageDirectory: pkgDir,
			System: pluginservice.BuildSystemDeclaration{
				DisplayName: displayName,
				Icon:        core.ContributedIcon{Path: "icons/" + iconFile, Mode: pluginicons.ModeOriginal},
				Runs:        []pluginservice.BuildRunDeclaration{{ID: "run", Name: "Run", Tags: []string{"app"}}},
				Tasks: []pluginservice.BuildTaskDeclaration{
					{ID: "build", DisplayName: "build", Group: "build", Scopes: []string{"workspace", "project"}, Source: "provider"},
				},
			},
			Model: core.BuildModel{
				Projects: []core.BuildProject{{ID: "root", Path: ".", Name: projectName}},
				Targets:  []core.BuildTarget{{ID: "app", ProjectID: "root", Name: projectName, Path: ".", Tags: []string{"app"}}},
			},
			modelLoaded: true,
		}
		inst.Manifest = buildTestManifest(&inst)
		return inst
	}

	return []buildInstance{
		makeInst("dev.lithe.go", "go", "Go Modules", "go.svg", "desktop", "github.com/1lck/Lithe-IDEA/desktop"),
		makeInst("dev.lithe.go", "go", "Go Modules", "go.svg", "module/agent-manager", "github.com/1lck/Lithe-IDEA/desktop/module/agent-manager"),
		makeInst("dev.lithe.make", "make", "Makefile", "make.svg", ".", "Lithe-IDEA"),
		makeInst("dev.lithe.make", "make", "Makefile", "make.svg", "module/agent-manager", "agent-manager"),
	}
}

func TestShortBuildGroupLabel(t *testing.T) {
	cases := []struct {
		label, detail, want string
	}{
		{"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager", "module/agent-manager", "agent-manager"},
		{"github.com/1lck/Lithe-IDEA/desktop", "desktop", "desktop"},
		{"dev.lithe/dependencies", "module/dependencies", "dependencies"},
		{"lithe.local/mottyterminal", "module/terminal-motty", "mottyterminal"},
		{"shop", "alpha", "shop"},
		{"Lithe-IDEA", "", "Lithe-IDEA"},
	}
	for _, tc := range cases {
		if got := shortBuildGroupLabel(tc.label, tc.detail); got != tc.want {
			t.Errorf("shortBuildGroupLabel(%q, %q) = %q, want %q", tc.label, tc.detail, got, tc.want)
		}
	}
}

func TestMultiPluginBuildTreeGroupsByPluginAndFilters(t *testing.T) {
	instances := multiPluginBuildInstances(t)
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, instances)

	// Default: selected plugin (Go Modules) is expanded; secondary plugin (Makefile) starts collapsed.
	rows := laidOutBuildRows(t, h, p)
	var kinds []string
	for _, r := range rows {
		if r.kind == buildRowSystem || r.kind == buildRowGroup {
			kinds = append(kinds, fmt.Sprintf("%d:%d:%s", r.level, r.kind, buildRowName(r)))
		}
	}
	wantDefault := []string{
		fmt.Sprintf("0:%d:Go Modules", buildRowSystem),
		fmt.Sprintf("1:%d:github.com/1lck/Lithe-IDEA/desktop", buildRowGroup),
		fmt.Sprintf("1:%d:github.com/1lck/Lithe-IDEA/desktop/module/agent-manager", buildRowGroup),
		fmt.Sprintf("0:%d:Makefile", buildRowSystem),
	}
	if !slices.Equal(kinds, wantDefault) {
		t.Fatalf("multi-plugin default rows = %v, want %v", kinds, wantDefault)
	}

	// Expanding Makefile reveals its roots under the Makefile section.
	makeKey := buildSystemFilterKey("dev.lithe.make", "make")
	goKey := buildSystemFilterKey("dev.lithe.go", "go")
	p.setBuildSystemSectionOpen(makeKey, true)
	rows = laidOutBuildRows(t, h, p)
	foundMakeRoot := false
	for _, r := range rows {
		if r.kind == buildRowGroup && r.level == 1 && buildRowName(r) == "Lithe-IDEA" {
			foundMakeRoot = true
		}
	}
	if !foundMakeRoot {
		t.Fatalf("expected Makefile root under expanded system section, got %v", buildTreeShape(rows))
	}

	// Hiding Go Modules via the plugin filter omits Go Modules from the tree and reports 1/2 active.
	p.toggleBuildSystemFilter(goKey)
	if !p.buildPluginFilterActive() {
		t.Fatal("expected buildPluginFilterActive() to be true after hiding Go Modules")
	}
	if shown, total := p.buildPluginFilterCounts(); shown != 1 || total != 2 {
		t.Fatalf("filter counts = (%d, %d), want (1, 2)", shown, total)
	}
	rows = laidOutBuildRows(t, h, p)
	for _, r := range rows {
		if r.kind == buildRowSystem && r.label == "Go Modules" {
			t.Fatalf("hidden plugin Go Modules still appeared in tree: %v", buildTreeShape(rows))
		}
	}

	// Reset restores all plugins.
	p.resetBuildSystemFilter()
	if p.buildPluginFilterActive() {
		t.Fatal("expected buildPluginFilterActive() to be false after reset")
	}

	// Search query opens matching collapsed system section and hides non-matching plugin.
	p.setBuildSystemSectionOpen(makeKey, false)
	p.panels.buildFilter = "Lithe-IDEA"
	rows = laidOutBuildRows(t, h, p)
	hasMake := false
	for _, r := range rows {
		if r.kind == buildRowSystem && r.label == "Makefile" && r.open && r.fixed {
			hasMake = true
		}
	}
	if !hasMake {
		t.Fatalf("search did not auto-open matching Makefile plugin section: %v", buildTreeShape(rows))
	}
}

func TestBuildHeaderPluginFilterMenuLoadsPluginSVGIconsAndSyncsRunConfigs(t *testing.T) {
	instances := multiPluginBuildInstances(t)
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, instances)
	if err := h.driver.Resize(1280, 1000); err != nil {
		t.Fatal(err)
	}
	openBuildWindow(t, h, p)

	// Wait for the async plugin SVG icon reads triggered by the Build tree/filter to finish.
	goDecl := pluginicons.Declaration{Path: "icons/go.svg", Mode: pluginicons.ModeOriginal}
	makeDecl := pluginicons.Declaration{Path: "icons/make.svg", Mode: pluginicons.ModeOriginal}
	awaitStateWithin(t, h, 5*time.Second, "plugin SVG icons cached", func() bool {
		_, okGo := h.app.pluginIcons.Lookup("dev.lithe.go", goDecl)
		_, okMake := h.app.pluginIcons.Lookup("dev.lithe.make", makeDecl)
		return okGo && okMake
	})
	h.settle()

	// Verify the menu helper resolves the plugin's actual SVG layers (not fallback Wrench).
	groups := buildPluginGroups(p)
	if len(groups) != 2 {
		t.Fatalf("expected 2 plugin groups, got %d", len(groups))
	}
	goIcon := h.app.buildPluginGroupMenuIcon(p, groups[0])
	if len(goIcon.Layers) == 0 {
		t.Fatalf("expected Go Modules menu icon to use plugin SVG layers, got %+v", goIcon)
	}

	// Open the top-bar plugin filter menu via its accessible label.
	lang := h.app.language()
	filterLabel := i18n.Shared(lang, "desktop.build.filterPlugins")
	h.clickNamed(filterLabel)
	h.settle()
	if !p.panels.buildFilterMenuOpen {
		t.Fatal("clicking header filter button did not open plugin filter menu")
	}

	// Toggle "Go Modules (2)" off from the menu.
	goItemLabel := i18n.SharedFormat(lang, "desktop.build.filterPluginsItem", map[string]string{"name": "Go Modules", "count": "2"})
	h.click(center(h.menuItemHit(goItemLabel)))
	h.settle()
	if !p.buildSystemHidden(buildSystemFilterKey("dev.lithe.go", "go")) {
		t.Fatal("clicking Go Modules in filter menu did not hide it")
	}

	// The header button label now reflects 1/2 active, and the active-filter bar offers Show All.
	activeLabel := i18n.SharedFormat(lang, "desktop.build.filterPluginsActive", map[string]string{"shown": "1", "total": "2"})
	if !h.hasControlNamed(activeLabel) {
		t.Fatalf("expected active header filter button %q", activeLabel)
	}
	h.clickNamed(i18n.Shared(lang, "desktop.build.filterPluginsShowAll"))
	h.settle()
	if p.buildPluginFilterActive() {
		t.Fatal("clicking Show All did not clear the plugin filter")
	}
}

func (h *harness) hasControlNamed(label string) bool {
	for _, hit := range h.driver.Snapshot().Hits {
		if !hit.IsLabel && hit.Label == label && !hit.ID.IsZero() {
			return true
		}
	}
	return false
}

func TestRunConfigBrowserAutoCollapsesOversizedGroupsAndRespectsPluginFilter(t *testing.T) {
	p := &project{}
	b := &p.runConfigs.browser
	buildExt := func(pluginID, sysID, root, run string) map[string]json.RawMessage {
		raw, err := json.Marshal(core.RunProviderReference{PluginID: pluginID, BuildSystemID: sysID, Root: root, Run: run})
		if err != nil {
			t.Fatal(err)
		}
		return map[string]json.RawMessage{"build": raw}
	}
	for i := range 20 {
		p.runConfigs.list = append(p.runConfigs.list, core.RunConfiguration{
			ID:         fmt.Sprintf("make:%d", i),
			Name:       fmt.Sprintf("target-%02d", i),
			Provider:   "build.provider",
			Execution:  "task",
			Extensions: buildExt("dev.lithe.make", "make", ".", "task"),
		})
	}
	p.runConfigs.list = append(p.runConfigs.list, core.RunConfiguration{
		ID:         "go:app",
		Name:       "desktop",
		Provider:   "build.provider",
		Execution:  "application",
		Extensions: buildExt("dev.lithe.go", "go", "desktop", "run"),
	})

	b.collectRunConfigRows(p, i18n.English)
	// Go group (1 item) stays open; oversized Make group (20 items > 12) starts collapsed.
	makeKey := buildSystemFilterKey("dev.lithe.make", "make")
	goKey := buildSystemFilterKey("dev.lithe.go", "go")
	if len(b.rows) != 3 { // [go group, desktop, make group]
		t.Fatalf("expected oversized group collapsed (3 rows total), got %d rows", len(b.rows))
	}
	if _, ok := b.configRows["go:app"]; !ok {
		t.Fatal("expected normal-sized Go group to remain expanded")
	}
	if _, ok := b.configRows["make:0"]; ok {
		t.Fatal("expected oversized Makefile group to start collapsed")
	}

	// Toggling the oversized group opens it.
	b.toggleRunConfigGroup("", makeKey)
	b.collectRunConfigRows(p, i18n.English)
	if _, ok := b.configRows["make:0"]; !ok {
		t.Fatal("expected toggling oversized Makefile group to expand it")
	}

	// Hiding Makefile via plugin filter removes it from run config rows too.
	p.toggleBuildSystemFilter(makeKey)
	b.collectRunConfigRows(p, i18n.English)
	if _, ok := b.groupRows[makeKey]; ok {
		t.Fatal("expected hidden Makefile plugin to be excluded from Run Configurations")
	}
	if _, ok := b.groupRows[goKey]; !ok {
		t.Fatal("expected visible Go plugin to remain in Run Configurations")
	}
}
