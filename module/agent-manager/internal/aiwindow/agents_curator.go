package aiwindow

import (
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// The dialog owns one layout snapshot. Scrolling or hovering must not rebuild the
// catalog. Reads replace the source slices; a change of either invalidates it.
type curatorKey struct {
	agents                                               *agents.ProvidersAgent
	globals                                              *agents.GlobalProvider
	query, selected                                      string
	byVendor, sortNames, shown, includeSelected, builtin bool
	language                                             i18n.Language
}

type curatorCatalog struct {
	key                                  curatorKey
	groups, scope                        []providerGroup
	rows                                 []modelRow
	shown, total, scopeShown, scopeTotal int
	hasGlobal                            bool
}

func (w *window) curatorRows(d *modelsDialog, owner agents.ProvidersAgent, builtin bool) *curatorCatalog {
	m := w.model
	globals := m.globalProviders.providers
	key := curatorKey{query: d.query, selected: d.selectedGroup, byVendor: d.byVendor, sortNames: d.sortNames,
		shown: d.filterShown, includeSelected: d.includeSelected, builtin: builtin, language: w.lang}
	if len(m.providers.view.Agents) != 0 {
		key.agents = &m.providers.view.Agents[0]
	}
	if len(globals) != 0 {
		key.globals = &globals[0]
	}
	if old := d.catalog; old != nil {
		if old.key == key {
			return old
		}
		if old.key.query != key.query || old.key.selected != key.selected || old.key.shown != key.shown || old.key.byVendor != key.byVendor || old.key.sortNames != key.sortNames || old.key.includeSelected != key.includeSelected {
			d.list.ScrollTo(0, ui.ListStart)
		}
	}
	c := &curatorCatalog{key: key}
	c.groups, c.shown, c.total = agentProviderGroups(owner, globals, modelBrowserFilter{query: d.query, includeBuiltin: builtin})
	for i := range c.groups {
		g := &c.groups[i]
		c.hasGlobal = c.hasGlobal || g.isGlobal
		if d.filterShown {
			g.rows = slices.DeleteFunc(g.rows, func(row modelRow) bool {
				return !row.model.Shown && !(d.includeSelected && row.providerSelected)
			})
		}
	}
	if d.byVendor {
		c.groups = w.vendorSections(owner.Presets, c.groups)
	}
	if d.sortNames {
		for _, g := range c.groups {
			slices.SortStableFunc(g.rows, func(a, b modelRow) int {
				return strings.Compare(modelTitle(a.model), modelTitle(b.model))
			})
		}
	}
	c.scope, c.scopeShown, c.scopeTotal = c.groups, c.shown, c.total
	if d.selectedGroup != "" {
		d.selectedGroup = ""
		for i, g := range c.groups {
			if g.key == key.selected {
				d.selectedGroup = g.key
				c.scope, c.scopeShown, c.scopeTotal = c.groups[i:i+1], g.shown, g.total
				break
			}
		}
		c.key.selected = d.selectedGroup
	}
	c.rows = flattenProviderGroups(c.groups, d.selectedGroup, d.collapsed)
	d.catalog = c
	return c
}

// Vendor sections are visual headings, never activation targets. Only an
// explicitly typed preset identifies a vendor or relay; the wire, endpoint and
// a model's marketing name say nothing about its maker. Keep the original rows
// (including the source provider ID) even when two sources list the same ID.
func (w *window) vendorSections(presets []agents.ProviderPreset, groups []providerGroup) []providerGroup {
	labels := make(map[string]agents.ProviderPreset, len(presets))
	for _, preset := range presets {
		if preset.ID != "" {
			labels[preset.ID] = preset
		}
	}
	var sections []providerGroup
	index := make(map[string]int)
	for _, g := range groups {
		preset := labels[g.id]
		key, name := "unspecified", i18n.Shared(w.lang, "desktop.aiWindow.models.unknownVendor")
		switch preset.Kind {
		case agents.PresetVendor:
			key, name = "vendor:"+preset.ID, preset.Name
			if name == "" {
				name = preset.ID
			}
		case agents.PresetRelay:
			key, name = "relay", i18n.Shared(w.lang, "desktop.aiWindow.models.routing")
		}
		i, ok := index[key]
		if !ok {
			i = len(sections)
			index[key] = i
			section := providerGroup{key: key, name: name}
			if preset.Kind == agents.PresetVendor {
				section.icon, section.iconPath = g.icon, g.iconPath
			}
			sections = append(sections, section)
		}
		s := &sections[i]
		s.shown += g.shown
		s.total += g.total
		s.rows = append(s.rows, g.rows...)
		s.allRows = append(s.allRows, g.allRows...)
	}
	return sections
}
