package workbench

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file holds the Build tool window's list of run configurations: the scope it shows (every
// configuration, the pinned ones, or those of one execution kind), the configurations of the
// scope under the build system that provides them, and what a row does. Drawing is in
// runconfig_view.go.

// runConfigPinsFile is the data-store file of the pinned run configurations: the sorted
// configuration ids of each project, keyed by its root. The pins are the client's own state
// and are never written into the project.
const runConfigPinsFile = "run-configuration-pins.json"

// runScopePinned is the scope of the pinned configurations. The empty scope is every
// configuration, and any other one the execution kind Core gives a configuration.
const runScopePinned = ":pinned"

// runExecutions are the execution kinds that have a scope of their own, in the order the
// scopes show. A configuration of a kind not listed shows under every configuration only.
var runExecutions = []string{"service", "application", "task", "group"}

// runExecutionTitle is the title of the scope of an execution kind, "" for a kind without one.
func runExecutionTitle(language i18n.Language, execution string) string {
	switch execution {
	case "service":
		return i18n.Shared(language, "native.services")
	case "application":
		return i18n.Shared(language, "native.applications")
	case "task":
		return i18n.Shared(language, "native.tasks")
	case "group":
		return i18n.Shared(language, "native.groups")
	}
	return ""
}

// Heights of the list in the Build window: as it first shows, and the least of it and of the
// build tree under it, its filter field and a few rows.
const (
	runConfigListHeight = 168
	runConfigListMin    = 72
	runConfigRestMin    = buildRowHeight + 96
)

// runConfigAutoCollapseThreshold collapses oversized auto-discovered run configuration groups
// (such as a monorepo with dozens of Makefile targets) by default until the user opens them,
// keeping the Build tree below reachable without hiding normal-sized groups.
const runConfigAutoCollapseThreshold = 12

// runConfigBrowser is the state of the list of run configurations. Only the window thread
// reads or writes it.
type runConfigBrowser struct {
	collapsed bool
	// scope is the scope the list shows; see runScopePinned.
	scope string
	// pins are the pinned configuration ids, read from the data store once the first
	// configurations resolve. An id stays pinned while its configuration is not listed, so a
	// configuration that comes back with its build model keeps its pin.
	pins       map[string]bool
	pinsLoaded bool
	// closed and opened are the groups the user explicitly closed or opened, by key, and
	// group is the key of the selected group while a group's row rather than a configuration
	// is selected.
	closed map[string]bool
	opened map[string]bool
	// hiddenSystems mirrors the Build header's plugin filter for the Build window's list so
	// hiding a plugin hides its configurations alongside its build tree. Nil for Services.
	hiddenSystems map[string]bool
	group         string
	// Sorting depends on the resolved model and scope. Expanding a group
	// only changes the visible row indices, not the sorted groups.
	sorted                bool
	sortedScope           string
	language              i18n.Language
	groups                []runConfigGroup
	rowsDirty             bool
	rows                  []runConfigRow
	groupRows, configRows map[string]int
	view                  ui.ListState
	split                 ui.SplitterState
}

// runConfigGroup is the configurations of one build system in the scope, as indexes into the
// resolved list, sorted by name.
type runConfigGroup struct {
	key, title     string
	configurations []int
}

// runConfigRow is one row of the list: a group's, with configuration -1, or a configuration
// under it, at its index in the resolved list.
type runConfigRow struct {
	group, configuration int
}

// runProcessGroupKey is the group of the built-in process runs. It starts with the separator
// no plugin ID holds, so it never names a build system.
const runProcessGroupKey = "\x00process"

// runConfigGroupKey names the group of a configuration: the built-in runs, or the build
// system that provides it or declares its kind, by its plugin and build system whatever root
// the system was detected at, or the plugin a run that cannot resolve needs.
func runConfigGroupKey(configuration *core.RunConfiguration) string {
	if configuration.IsProcess() {
		return runProcessGroupKey
	}
	if key, ok := configuration.RunTypeReference(); ok {
		return key.PluginID + "\x00" + key.BuildSystemID
	}
	reference, ok := configuration.BuildReference()
	if !ok && configuration.Plugin != nil {
		return configuration.Plugin.ID + "\x00"
	}
	return reference.PluginID + "\x00" + reference.BuildSystemID
}

// inScope reports whether configuration shows in scope (and is not hidden by the plugin filter).
func (b *runConfigBrowser) inScope(configuration *core.RunConfiguration, scope string) bool {
	if len(b.hiddenSystems) > 0 && b.hiddenSystems[runConfigGroupKey(configuration)] {
		return false
	}
	switch scope {
	case "":
		return true
	case runScopePinned:
		return b.pins[configuration.ID]
	}
	return configuration.Execution == scope
}

// groupClosed reports whether group starts or stays collapsed. Oversized groups collapse by
// default outside Pinned until the user opens them.
func (b *runConfigBrowser) groupClosed(group runConfigGroup) bool {
	if b.closed[group.key] {
		return true
	}
	if b.opened[group.key] {
		return false
	}
	return b.scope != runScopePinned && len(group.configurations) > runConfigAutoCollapseThreshold
}

// scopes are the scopes the picker offers: every configuration, the pinned ones, and each
// execution kind with a scope that some configuration has.
func (s *runConfigState) scopes() []string {
	scopes := []string{"", runScopePinned}
	for _, execution := range runExecutions {
		if slices.ContainsFunc(s.list, func(c core.RunConfiguration) bool { return c.Execution == execution }) {
			scopes = append(scopes, execution)
		}
	}
	return scopes
}

// scopeCount is how many configurations show in scope.
func (s *runConfigState) scopeCount(scope string) int {
	count := 0
	for index := range s.list {
		if s.browser.inScope(&s.list[index], scope) {
			count++
		}
	}
	return count
}

// runScopeLabel is the picker's text of a scope: its title and how many configurations it
// shows.
func (a *App) runScopeLabel(s *runConfigState, scope string) string {
	language := a.language()
	title := runExecutionTitle(language, scope)
	switch scope {
	case "":
		title = i18n.Shared(language, "native.allConfigurations")
	case runScopePinned:
		title = i18n.Shared(language, "native.pinned")
	}
	return i18n.SharedFormat(language, "native.lld.variant2", map[string]string{"arg1": title, "arg2": strconv.Itoa(s.scopeCount(scope))})
}

// Both trees depend on the resolved configurations and build system titles.
func (p *project) invalidateRunConfigGroups() {
	p.runConfigs.browser.sorted = false
	p.panels.services.browser.sorted = false
}

// collectRunConfigRows reuses the previous projection during paint and scroll.
func (b *runConfigBrowser) collectRunConfigRows(p *project, language i18n.Language) {
	if !b.sorted || b.sortedScope != b.scope || b.language != language {
		b.sortRunConfigGroups(p, language)
		b.sorted, b.sortedScope, b.language = true, b.scope, language
		b.rowsDirty = true
	}
	if !b.rowsDirty {
		return
	}
	b.rowsDirty = false
	b.rows = b.rows[:0]
	b.groupRows = make(map[string]int, len(b.groups))
	b.configRows = make(map[string]int)
	for g, group := range b.groups {
		b.groupRows[group.key] = len(b.rows)
		b.rows = append(b.rows, runConfigRow{group: g, configuration: -1})
		if b.groupClosed(group) {
			continue
		}
		for _, index := range group.configurations {
			b.configRows[p.runConfigs.list[index].ID] = len(b.rows)
			b.rows = append(b.rows, runConfigRow{group: g, configuration: index})
		}
	}
}

func (b *runConfigBrowser) sortRunConfigGroups(p *project, language i18n.Language) {
	s := &p.runConfigs
	b.groups = nil
	byKey := make(map[string]int)
	for index := range s.list {
		configuration := &s.list[index]
		if !b.inScope(configuration, b.scope) {
			continue
		}
		key := s.treeGroup(configuration)
		g, ok := byKey[key]
		if !ok {
			g = len(b.groups)
			byKey[key] = g
			b.groups = append(b.groups, runConfigGroup{key: key, title: p.runConfigGroupTitle(language, configuration)})
		}
		b.groups[g].configurations = append(b.groups[g].configurations, index)
	}
	slices.SortStableFunc(b.groups, func(x, y runConfigGroup) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.title), strings.ToLower(y.title)), strings.Compare(x.key, y.key))
	})
	for g := range b.groups {
		group := &b.groups[g]
		slices.SortStableFunc(group.configurations, func(x, y int) int {
			return cmp.Or(strings.Compare(strings.ToLower(s.list[x].Name), strings.ToLower(s.list[y].Name)), strings.Compare(s.list[x].ID, s.list[y].ID))
		})
	}
}

// runConfigGroupTitle is the title of the group of a configuration: the built-in runs', the
// name its detected build system gives itself, else the build system's identity, or the name
// of the plugin a run that cannot resolve needs.
func (p *project) runConfigGroupTitle(language i18n.Language, configuration *core.RunConfiguration) string {
	if meta, ok := p.runConfigs.presentations[configuration.ID]; ok {
		return meta.editor.DisplayName
	}
	if configuration.IsProcess() {
		return i18n.Shared(language, "desktop.runConfig.builtInGroup")
	}
	if key, ok := configuration.RunTypeReference(); ok {
		if instances := p.runTypeInstances(key); len(instances) > 0 && instances[0].System.DisplayName != "" {
			return instances[0].System.DisplayName
		}
		if plugin := configuration.Plugin; plugin != nil && plugin.Name != "" {
			return plugin.Name
		}
		return key.BuildSystemID
	}
	reference, ok := configuration.BuildReference()
	if plugin := configuration.Plugin; !ok && plugin != nil {
		return cmp.Or(plugin.Name, plugin.ID)
	}
	if index := p.buildInstanceIndex(reference); index >= 0 && p.build.instances[index].System.DisplayName != "" {
		return p.build.instances[index].System.DisplayName
	}
	return reference.BuildSystemID
}

// selectedRunConfigRow is the index of the selected row among the rows as they show, -1 when
// the selection is hidden in a closed group or outside the scope.
func (b *runConfigBrowser) selectedRunConfigRow(id string) int {
	index, ok := b.configRows[id]
	if b.group != "" {
		index, ok = b.groupRows[b.group]
	}
	if !ok {
		return -1
	}
	return index
}

// toggleRunConfigGroup closes the group key when it is open and opens it when it is closed.
// Closing the group of the selected configuration leaves the selection on the group's row.
func (b *runConfigBrowser) toggleRunConfigGroup(selectedGroup, key string) {
	closed := b.closed[key]
	if !closed && !b.opened[key] {
		for _, group := range b.groups {
			if group.key == key {
				closed = b.groupClosed(group)
				break
			}
		}
	}
	b.setRunConfigGroupOpen(selectedGroup, key, closed)
}

// A group may be folded by size without an entry in closed. A reveal or
// toolbar command sets the requested state directly, even before the first
// paint has populated groups.
func (b *runConfigBrowser) setRunConfigGroupOpen(selectedGroup, key string, open bool) {
	b.rowsDirty = true
	if open {
		delete(b.closed, key)
		if b.opened == nil {
			b.opened = map[string]bool{}
		}
		b.opened[key] = true
		return
	}
	delete(b.opened, key)
	if b.closed == nil {
		b.closed = map[string]bool{}
	}
	b.closed[key] = true
	if b.group == "" && selectedGroup == key {
		b.group = key
	}
}

// loadRunConfigPins reads the pinned configurations of the project the first time its
// configurations resolve. A store that cannot be read leaves nothing pinned and says why.
func (a *App) loadRunConfigPins(p *project) {
	b := &p.runConfigs.browser
	if b.pinsLoaded {
		return
	}
	b.pinsLoaded, b.pins = true, map[string]bool{}
	if a.store == nil {
		return
	}
	all := map[string][]string{}
	if _, err := a.store.Load(runConfigPinsFile, &all); err != nil {
		a.operationFailed("run_configuration_pins_load", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.runConfig.loadFailed", map[string]string{"reason": err.Error()}))
		return
	}
	for _, id := range all[filepath.Clean(p.root)] {
		b.pins[id] = true
	}
}

// toggleRunConfigPin pins configuration id when it is not pinned and unpins it when it is, and
// writes the project's pins into the data store. A failed write keeps the pins as they were.
func (a *App) toggleRunConfigPin(p *project, id string) {
	b := &p.runConfigs.browser
	pins := maps.Clone(b.pins)
	if pins == nil {
		pins = map[string]bool{}
	}
	if pins[id] {
		delete(pins, id)
	} else {
		pins[id] = true
	}
	if err := a.storeRunConfigPins(p.root, pins); err != nil {
		a.operationFailed("run_configuration_pins_save", documentLogError(err))
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.runConfig.saveFailed", map[string]string{"reason": err.Error()}))
		return
	}
	b.pins = pins
	if b.scope == runScopePinned {
		b.sorted = false
	}
}

// storeRunConfigPins writes the pins of the project at root, dropping the project from the
// file when none is pinned.
func (a *App) storeRunConfigPins(root string, pins map[string]bool) error {
	if a.store == nil {
		return nil
	}
	all := map[string][]string{}
	if _, err := a.store.Load(runConfigPinsFile, &all); err != nil {
		return err
	}
	key := filepath.Clean(root)
	if len(pins) == 0 {
		delete(all, key)
	} else {
		all[key] = slices.Sorted(maps.Keys(pins))
	}
	return a.store.Save(runConfigPinsFile, all)
}

// runExecutionIcon is the icon of a configuration's execution kind.
func runExecutionIcon(execution string) gfx.Icon {
	switch execution {
	case "service":
		return icons.Server
	case "application":
		return icons.SquareTerminal
	case "task":
		return icons.Wrench
	case "group":
		return icons.LayoutGrid
	}
	return icons.Play
}
