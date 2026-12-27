package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestBuildToolWindowFollowsLinkedInstancesAndKeepsTheOriginalIndexes(t *testing.T) {
	instances := twoEngines()
	other := nestedEngine("gamma")
	other.BuildSystemID = "other"
	other.System.DisplayName = "Other"
	instances = append(instances, other)
	for i := range instances {
		instances[i].System.Icon = core.ContributedIcon{Path: "icons/tool.svg"}
	}
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, instances)
	a := h.app
	a.reconcileBuildTools(p)
	if len(a.chrome.catalog) != len(catalog)+2 {
		t.Fatalf("expected one button per build system for three roots, got %d buttons", len(a.chrome.catalog)-len(catalog))
	}
	first := a.chrome.catalog[len(catalog)]
	second := a.chrome.catalog[len(catalog)+1]
	if first.label(a.text) != "Engine" || second.label(a.text) != "Other" || first.zone != zoneRightTop || first.id == second.id {
		t.Fatal("wrong labels, IDs or placement")
	}
	a.post(func(a *App) { a.activate(a.chrome.index[second.id]) })
	h.settle()
	if !a.chrome.isOpen(a.chrome.index[second.id]) || p.build.selected != 2 {
		t.Fatalf("selected build is %d", p.build.selected)
	}
	if len(second.build.rows) == 0 {
		t.Fatal("the tool window did not show its project")
	}
	for _, row := range second.build.rows {
		if row.instance != 2 {
			t.Fatalf("showed an unrelated instance: %+v", row)
		}
	}
	p.setBuildGroupOpen(0, true)
	p.setBuildGroupOpen(2, true)
	p.foldBuildTools(second.build, false)
	if !p.buildGroupOpen(0) || p.buildGroupOpen(2) {
		t.Fatal("collapsing one tool changed another")
	}
	a.setPluginTools(nil, nil)
	if !a.chrome.isOpen(a.chrome.index[second.id]) {
		t.Fatal("refreshing other plugin windows dropped the active tool")
	}
	p.build.instances = p.build.instances[:2]
	a.reconcileBuildTools(p)
	if _, found := a.chrome.index[second.id]; found {
		t.Fatal("unlinked build left a stale button")
	}
	a.reconcileBuildTools(nil)
	if len(a.chrome.catalog) != len(catalog) {
		t.Fatal("project windows survived detachment")
	}
}

func TestBuildToolWindowDoesNotAdvertiseAnUnlinkedOrIconlessProvider(t *testing.T) {
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, twoEngines())
	h.app.reconcileBuildTools(p)
	if len(h.app.chrome.catalog) != len(catalog) {
		t.Fatal("generic build view must stay unchanged without a contributed icon")
	}
}

func TestBuildToolWindowKeepsSearchIndependentFromBuild(t *testing.T) {
	instances := twoEngines()
	for i := range instances {
		instances[i].System.Icon = core.ContributedIcon{Path: "icons/tool.svg"}
	}
	h, p := openBuildTree(t, &testKernel{Client: core.NewClient()}, instances)
	a := h.app
	a.post(func(a *App) {
		a.reconcileBuildTools(p)
		it := a.chrome.catalog[len(catalog)]
		a.reduceChrome(core.MoveChrome(itemBuild, core.ZoneBottomLeft, ""))
		a.openToolWindow(itemBuild)
		a.openToolWindow(it.id)
		p.panels.buildFilter = "clean"
		it.build.filter = "shop-core"
	})
	h.settle()
	button := a.chrome.catalog[len(catalog)]
	if !a.chrome.isOpen(a.chrome.index[button.id]) || !a.chrome.isOpen(a.chrome.index[itemBuild]) {
		t.Fatal("both build windows should be visible")
	}
	h.await("independent filtered trees", func() bool {
		trees := &p.build.instances[0].trees
		return trees.filtered.shown != nil && trees.filtered.shown.query == "clean" &&
			trees.dedicated.shown != nil && trees.dedicated.shown.query == "shop-core" && len(button.build.rows) > 1 && len(p.panels.buildRows) > 1
	})
	tool := a.chrome.catalog[len(catalog)].build
	if tool.query(p) != "shop-core" || p.panels.buildFilter != "clean" {
		t.Fatal("search leaked between windows")
	}
}
