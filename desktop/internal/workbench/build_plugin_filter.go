package workbench

import (
	"path"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Multi-plugin organization and header plugin filter for the Build tool window:
//
// When a workspace uses multiple build systems (e.g., Go Modules + Makefile + Cargo + Bun),
// the unified Build tree groups roots under collapsible per-plugin sections marked with each
// plugin's SVG icon, and the Build header offers a filter button (defaulting to showing every
// plugin) whose menu displays each plugin's SVG icon so the user can toggle plugins on/off.

// buildPluginGroup aggregates every detected build instance belonging to one build system
// plugin, in first-seen order.
type buildPluginGroup struct {
	key           string
	pluginID      string
	buildSystemID string
	displayName   string
	icon          pluginicons.Declaration
	packageDir    string
	instances     []int
	hasWarning    bool
	hasLoading    bool
}

// buildSystemFilterKey uniquely identifies a build system provided by a plugin, matching the
// key format used by runConfigGroupKey so the plugin filter applies consistently to both the
// Build tree and the Run Configurations list.
func buildSystemFilterKey(pluginID, buildSystemID string) string {
	return pluginID + "\x00" + buildSystemID
}

// buildSystemInstanceKey is the plugin/system key of instance.
func buildSystemInstanceKey(instance *buildInstance) string {
	if instance == nil {
		return ""
	}
	return buildSystemFilterKey(instance.PluginID, instance.BuildSystemID)
}

func buildInstanceIconDecl(instance *buildInstance) pluginicons.Declaration {
	if instance == nil || instance.System.Icon.Path == "" {
		return pluginicons.Declaration{}
	}
	icon := instance.System.Icon
	return pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}
}

// buildPluginGroups returns the distinct build systems detected in p, preserving their first
// detection order.
func buildPluginGroups(p *project) []buildPluginGroup {
	if p == nil || len(p.build.instances) == 0 {
		return nil
	}
	var groups []buildPluginGroup
	byKey := make(map[string]int)
	for index := range p.build.instances {
		instance := &p.build.instances[index]
		key := buildSystemInstanceKey(instance)
		at, ok := byKey[key]
		if !ok {
			at = len(groups)
			byKey[key] = at
			groups = append(groups, buildPluginGroup{
				key:           key,
				pluginID:      instance.PluginID,
				buildSystemID: instance.BuildSystemID,
				displayName:   buildSystemName(instance),
				icon:          buildInstanceIconDecl(instance),
				packageDir:    instance.PackageDirectory,
			})
		}
		g := &groups[at]
		g.instances = append(g.instances, index)
		if g.icon.Path == "" && instance.System.Icon.Path != "" {
			g.icon = buildInstanceIconDecl(instance)
			g.packageDir = instance.PackageDirectory
		}
		if instance.modelError != "" && !instance.modelStopped {
			g.hasWarning = true
		}
		if instance.modelLoading {
			g.hasLoading = true
		}
	}
	return groups
}

// buildSystemHidden reports whether key is hidden by the Build header's plugin filter.
func (p *project) buildSystemHidden(key string) bool {
	if p == nil || key == "" || len(p.panels.buildHiddenSystems) == 0 {
		return false
	}
	return p.panels.buildHiddenSystems[key]
}

// buildPluginFilterCounts reports how many of the currently detected build plugins are visible
// and how many exist in total.
func (p *project) buildPluginFilterCounts() (shown, total int) {
	groups := buildPluginGroups(p)
	total = len(groups)
	for _, group := range groups {
		if !p.buildSystemHidden(group.key) {
			shown++
		}
	}
	return shown, total
}

// buildPluginFilterActive reports whether at least one detected build plugin is hidden.
func (p *project) buildPluginFilterActive() bool {
	shown, total := p.buildPluginFilterCounts()
	return total > 1 && shown < total
}

// toggleBuildSystemFilter hides or reveals key in the Build panel and refreshes run configs.
func (p *project) toggleBuildSystemFilter(key string) {
	if p == nil || key == "" {
		return
	}
	if p.panels.buildHiddenSystems == nil {
		p.panels.buildHiddenSystems = map[string]bool{}
	}
	if p.panels.buildHiddenSystems[key] {
		delete(p.panels.buildHiddenSystems, key)
	} else {
		p.panels.buildHiddenSystems[key] = true
	}
	p.runConfigs.browser.hiddenSystems = p.panels.buildHiddenSystems
	p.invalidateRunConfigGroups()
}

// resetBuildSystemFilter clears every hidden build plugin so all detected plugins show again.
func (p *project) resetBuildSystemFilter() {
	if p == nil || len(p.panels.buildHiddenSystems) == 0 {
		return
	}
	clear(p.panels.buildHiddenSystems)
	p.runConfigs.browser.hiddenSystems = p.panels.buildHiddenSystems
	p.invalidateRunConfigGroups()
}

// buildSystemSectionOpen reports whether the top-level plugin section for group is expanded:
// as the user left it, else open when it holds the selected build instance.
func (p *project) buildSystemSectionOpen(group buildPluginGroup) bool {
	if state, ok := p.panels.buildSystemOpen[group.key]; ok {
		return state
	}
	for _, index := range group.instances {
		if index == p.build.selected {
			return true
		}
	}
	return false
}

// setBuildSystemSectionOpen stores whether the top-level plugin section key is expanded.
func (p *project) setBuildSystemSectionOpen(key string, open bool) {
	if p == nil || key == "" {
		return
	}
	if p.panels.buildSystemOpen == nil {
		p.panels.buildSystemOpen = map[string]bool{}
	}
	p.panels.buildSystemOpen[key] = open
}

// buildSystemSVGIcon looks up a build plugin's declared SVG icon from the package icon cache
// and starts an asynchronous read once when it has not been loaded yet.
func (a *App) buildSystemSVGIcon(p *project, pluginID, packageDir string, decl pluginicons.Declaration) (gfx.Icon, bool) {
	if pluginID == "" || decl.Path == "" {
		return gfx.Icon{}, false
	}
	if found, ok := a.pluginIcons.Lookup(pluginID, decl); ok {
		return found.For(a.colors.Dark), true
	}
	if p != nil && packageDir != "" {
		a.readBuildToolbarIcon(p, pluginID, packageDir, decl)
	}
	return gfx.Icon{}, false
}

// buildPluginGroupMenuIcon returns the SVG icon to show for group inside menus (such as the
// top-bar plugin filter menu), falling back to a generic wrench when the plugin declares none.
func (a *App) buildPluginGroupMenuIcon(p *project, group buildPluginGroup) gfx.Icon {
	if icon, ok := a.buildSystemSVGIcon(p, group.pluginID, group.packageDir, group.icon); ok {
		return icon
	}
	return icons.Wrench
}

// buildConfigPluginIcon returns the build plugin's declared SVG icon for a run configuration
// when one is available, so build-backed configurations display their plugin's mark instead of
// a generic Play triangle.
func (a *App) buildConfigPluginIcon(p *project, cfg *core.RunConfiguration) (gfx.Icon, bool) {
	if p == nil || cfg == nil {
		return gfx.Icon{}, false
	}
	if ref, ok := cfg.BuildReference(); ok {
		if index := p.buildInstanceIndex(ref); index >= 0 {
			inst := &p.build.instances[index]
			return a.buildSystemSVGIcon(p, inst.PluginID, inst.PackageDirectory, buildInstanceIconDecl(inst))
		}
	}
	if key, ok := cfg.RunTypeReference(); ok {
		instances := p.runTypeInstances(key)
		for i := range instances {
			inst := &instances[i]
			if icon, ok := a.buildSystemSVGIcon(p, inst.PluginID, inst.PackageDirectory, buildInstanceIconDecl(inst)); ok {
				return icon, true
			}
		}
	}
	return gfx.Icon{}, false
}

// buildGroupPluginIconByKey looks up the SVG icon for a run-configuration group key
// (pluginID\x00buildSystemID) if a matching build instance provides one.
func (a *App) buildGroupPluginIconByKey(p *project, key string) (gfx.Icon, bool) {
	if p == nil || key == "" || key == runProcessGroupKey {
		return gfx.Icon{}, false
	}
	for index := range p.build.instances {
		inst := &p.build.instances[index]
		if buildSystemInstanceKey(inst) == key {
			return a.buildSystemSVGIcon(p, inst.PluginID, inst.PackageDirectory, buildInstanceIconDecl(inst))
		}
	}
	return gfx.Icon{}, false
}

// buildSystemBadgeOrIcon draws the build plugin's declared SVG icon when available, falling
// back to the tinted letter square badge when the plugin declares no icon or is still loading.
func (a *App) buildSystemBadgeOrIcon(p *project, instance *buildInstance) {
	if instance != nil {
		if icon, ok := a.buildSystemSVGIcon(p, instance.PluginID, instance.PackageDirectory, buildInstanceIconDecl(instance)); ok {
			ui.Row().Size(treelist.Icon, treelist.Icon).Shrink(0).Center().Children(func() {
				ui.Icon(icon).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(treelist.Text(a.colors.Dark))
			})
			return
		}
	}
	a.buildSystemBadge(instance)
}

// shortBuildGroupLabel keeps narrow sidebars legible when a build root's project name is a
// long slash-delimited import path (such as a Go module path "github.com/org/repo/module/foo"
// beside detail "module/foo"). Non-path names are returned unchanged, and callers always keep
// the full original name in the row's tooltip.
func shortBuildGroupLabel(label, detail string) string {
	cleanLabel := strings.TrimSuffix(strings.TrimSpace(label), "/")
	if !strings.Contains(cleanLabel, "/") {
		return label
	}
	cleanDetail := strings.TrimSuffix(strings.TrimSpace(detail), "/")
	if cleanDetail != "" {
		if strings.HasSuffix(cleanLabel, "/"+cleanDetail) {
			if base := path.Base(cleanDetail); base != "" && base != "." && base != "/" {
				return base
			}
		}
		if base := path.Base(cleanDetail); base != "" && base != "." && base != "/" && strings.HasSuffix(cleanLabel, "/"+base) {
			return base
		}
	}
	// A host-prefixed module path like "github.com/org/repo" or "lithe.local/mottyterminal"
	// has a dot in its first segment; display its final path element cleanly.
	first, _, ok := strings.Cut(cleanLabel, "/")
	if ok && strings.Contains(first, ".") {
		if base := path.Base(cleanLabel); base != "" && base != "." && base != "/" {
			return base
		}
	}
	return label
}

// buildPluginFilterButton declares the Build header's plugin filter button and its dropdown
// menu listing every detected build plugin with its SVG icon. Hidden when fewer than two build
// plugins are detected so single-plugin workspaces keep a minimal header.
func (a *App) buildPluginFilterButton(p *project) {
	groups := buildPluginGroups(p)
	if len(groups) < 2 {
		p.panels.buildFilterMenuOpen = false
		return
	}
	language := a.language()
	shown, total := p.buildPluginFilterCounts()
	active := shown < total
	label := i18n.Shared(language, "desktop.build.filterPlugins")
	if active {
		label = i18n.SharedFormat(language, "desktop.build.filterPluginsActive", map[string]string{
			"shown": strconv.Itoa(shown),
			"total": strconv.Itoa(total),
		})
	}
	ui.Part("plugin-filter")
	anchor, clicked := a.toolIconButton(label, icons.Filter, active || p.panels.buildFilterMenuOpen, false)
	if clicked {
		ui.After(func() {
			if a.project != p {
				return
			}
			a.performed("build.pluginFilter.open", surfaceButton)
			p.panels.buildFilterMenuOpen = !p.panels.buildFilterMenuOpen
		})
	}
	ui.Menu(anchor, &p.panels.buildFilterMenuOpen, func(menu *ui.MenuItems) {
		menu.WidthRange(200, 280)
		menu.Label(i18n.Shared(language, "desktop.build.filterPluginsHeading"))
		for _, group := range groups {
			key := group.key
			itemLabel := i18n.SharedFormat(language, "desktop.build.filterPluginsItem", map[string]string{
				"name":  group.displayName,
				"count": strconv.Itoa(len(group.instances)),
			})
			icon := a.buildPluginGroupMenuIcon(p, group)
			visible := !p.buildSystemHidden(key)
			if menu.Item(itemLabel).Icon(icon).Checked(visible).Clicked() {
				ui.After(func() {
					if a.project != p {
						return
					}
					a.performed("build.pluginFilter.toggle", surfaceButton)
					p.toggleBuildSystemFilter(key)
				})
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(language, "desktop.build.filterPluginsShowAll")).Disabled(!active).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("build.pluginFilter.reset", surfaceButton)
				p.resetBuildSystemFilter()
			})
		}
	})
}

// buildActivePluginFilterBar renders a slim summary row below the search field ONLY while one
// or more build plugins are hidden, showing the visible plugins' SVG icons and a one-click
// reset button. Nothing is rendered in the default "show all" state.
func (a *App) buildActivePluginFilterBar(p *project) {
	if !p.buildPluginFilterActive() {
		return
	}
	language := a.language()
	groups := buildPluginGroups(p)
	shown, total := p.buildPluginFilterCounts()
	summary := i18n.SharedFormat(language, "desktop.build.filterPluginsSummary", map[string]string{
		"shown": strconv.Itoa(shown),
		"total": strconv.Itoa(total),
	})
	ui.Part("active-plugin-filter")
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadSides(2, 8, 4, 10).Children(func() {
		for _, group := range groups {
			if p.buildSystemHidden(group.key) {
				continue
			}
			if icon, ok := a.buildSystemSVGIcon(p, group.pluginID, group.packageDir, group.icon); ok {
				ui.Icon(icon).Size(14, 14).Shrink(0).Color(treelist.Text(a.colors.Dark))
			}
		}
		ui.Text(summary).FontSize(treeFontSize - 1).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
		ui.Spacer()
		ui.Part("show-all")
		if ui.Button(i18n.Shared(language, "desktop.build.filterPluginsShowAll")).Small().Ghost().Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("build.pluginFilter.reset", surfaceButton)
				p.resetBuildSystemFilter()
			})
		}
	})
}

// buildSystemRow declares a top-level collapsible build-plugin section row in multi-plugin
// workspaces: its disclosure arrow, the plugin's SVG icon (or fallback badge), its display
// name, detected root count, and loading/warning status.
func (a *App) buildSystemRow(row ui.ListRow, p *project, instance *buildInstance, spec buildRow) {
	element := a.buildTreeRowElement(row, spec)
	toggled := a.buildArrow(spec.label, !spec.fixed, spec.open)
	ui.Part("badge")
	a.buildSystemBadgeOrIcon(p, instance)
	name := a.sidebarName(row.ID, spec.selected)
	name.Style.Weight, name.Style.Color = gfx.WeightSemibold, treelist.Text(a.colors.Dark)
	sidebarNameSlot().Children(func() { name.Label(spec.label) })
	if spec.count > 0 {
		ui.Text(strconv.Itoa(spec.count)).FontSize(treeFontSize - 1).Color(a.colors.Subtle).Shrink(0)
	}
	switch {
	case spec.loading:
		ui.Spinner().Size(12, 12)
	case spec.warning:
		ui.Icon(icons.CircleAlert).Size(14, 14).Shrink(0).Color(a.colors.Warning)
	}
	ui.Spacer()
	if !spec.fixed && (toggled || element.Clicked()) {
		key, open := spec.systemKey, spec.open
		ui.After(func() {
			if a.project != p {
				return
			}
			a.performed("build.systemSection.toggle", surfaceButton)
			p.setBuildSystemSectionOpen(key, !open)
		})
	}
}
