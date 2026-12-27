package workbench

import (
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolicons"
	"github.com/vivaui/viva/ui"
)

// A linked build system can have several roots. Its tool window shares the
// loaded models, selection and sync operations with Build. It owns a list and
// row buffer so the two windows can also be docked side by side.
type buildToolWindow struct {
	owner  buildToolOwner
	list   ui.ListState
	rows   []buildRow
	filter string
}

type buildToolOwner struct {
	plugin, system, version, title string
	icon                           pluginicons.Declaration
}

func (w *buildToolWindow) matches(instance *buildInstance) bool {
	return w == nil || instance != nil && w.owner.plugin == instance.PluginID && w.owner.system == instance.BuildSystemID
}

func (w *buildToolWindow) filterText(p *project) *string {
	if w == nil {
		return &p.panels.buildFilter
	}
	return &w.filter
}

func (w *buildToolWindow) query(p *project) string {
	return strings.ToLower(strings.TrimSpace(*w.filterText(p)))
}

func (w *buildToolWindow) instanceIndex(p *project) int {
	if p == nil {
		return -1
	}
	if instance := p.selectedBuildInstance(); instance != nil && w.matches(instance) {
		return p.build.selected
	}
	if w == nil {
		return -1
	}
	return slices.IndexFunc(p.build.instances, func(b buildInstance) bool { return w.matches(&b) })
}

// Keep tool windows last in the catalog. The other items may be replaced by
// plugin discovery independently of build detection, in either order.
func (a *App) reconcileBuildTools(p *project) {
	if a.chrome == nil {
		return
	}
	old := a.chrome.catalog
	base := len(old)
	for base > len(catalog) && old[base-1].build != nil {
		base--
	}
	if p == nil || p.remote != nil || p.standalone || len(p.build.instances) == 0 {
		if base < len(old) {
			a.setToolCatalog(slices.Clone(old[:base]))
		}
		return
	}
	var items []item
	for i := range p.build.instances {
		b := &p.build.instances[i]
		icon := b.System.Icon
		if icon.Path == "" || b.BuildSystemID == "" || b.PluginID == "" {
			continue
		}
		id := "build:" + b.PluginID + ":" + b.BuildSystemID
		if slices.ContainsFunc(items, func(it item) bool { return it.id == id }) {
			continue
		}
		owner := buildToolOwner{plugin: b.PluginID, system: b.BuildSystemID, version: b.Version, title: buildSystemName(b),
			icon: pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}}
		window := &buildToolWindow{owner: owner}
		if at, ok := a.chrome.index[id]; ok && old[at].build != nil && old[at].build.owner == owner {
			window = old[at].build
		}
		items = append(items, item{id: id, zone: zoneRightTop, icon: &toolicons.Build,
			label: func(*i18n.Messages) string { return owner.title }, panel: true, local: true, build: window})
		a.readBuildToolbarIcon(p, b.PluginID, b.PackageDirectory, owner.icon)
	}
	if len(items) == 0 && base == len(old) {
		return
	}
	a.setToolCatalog(append(slices.Clone(old[:base]), items...))
}

func (a *App) togglePanel(id string) {
	a.reduceChrome(core.ToggleChrome(id))
	index, ok := a.chrome.index[id]
	if !ok || !a.chrome.isOpen(index) {
		return
	}
	if id == itemFind {
		a.searchView.focus = true
	}
	if tool := a.chrome.catalog[index].build; tool != nil {
		if at := tool.instanceIndex(a.project); at >= 0 {
			a.chooseBuildInstance(a.project, at)
		}
	}
}

func (a *App) buildSystemTool(p *project, tool *buildToolWindow) {
	ui.Column().Fill().Children(func() { a.buildSystemsPane(p, tool) })
	if b := &p.build; b.loaded && b.failed == "" && !b.loading {
		a.loadBuildWindowModels(p, tool)
	}
}
