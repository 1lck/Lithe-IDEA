package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// librarySorts are the orders the sort of the item tabs offers, in its order: the library's own,
// by name, and by how many agents have the item.
var librarySorts = [...]string{"", agents.SortByName, agents.SortByAgents}

// libraryFilterBar is the row over the items of the servers, skills and hooks tabs: the search
// field, the agent filter and the order. The filter is the page's, so it holds from tab to tab;
// Core keeps and orders the items.
func (w *window) libraryFilterBar(c ui.C) {
	w.model.typedLibraryQuery()
	ui.Row(c.Part("filter")).FillWidth().Height(28).Shrink(0).Gap(8).Items(ui.Center).Children(func() {
		w.librarySearch(c)
		w.libraryAgentFilter(c.Part("agent"))
		ui.Spacer(c)
		w.librarySort(c.Part("sort"))
	})
}

// librarySearch is the field whose text narrows the items, with a button that clears it.
func (w *window) librarySearch(c ui.C) {
	p := &w.pal
	f := &w.model.library.filter
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.filter.search")
	ui.Row(c.Part("field")).Grow(1).Basis(0).MinWidth(filterSearchMin).MaxWidth(filterSearchMax).Height(28).PadX(8).Gap(6).
		Radius(7).Background(p.card).Border(1, p.line).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.Search).Size(13, 13).Color(p.faint).Shrink(0)
		ui.TextFieldBase(c.Part("text"), &f.query, label, label).Grow(1).Shrink(1).MinWidth(0).FontSize(12)
		if f.query != "" && w.iconButton(c.Part("clear"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.sessions.clearSearch"), false) {
			// An emptied field reads the whole library again on the next paint, see typedLibraryQuery.
			c.After(func() { f.query = "" })
		}
	})
}

// libraryAgentFilter is the button and the menu that keep the items an agent has, or those it
// lacks. Only agents the user lets Lithe configure are offered: Core knows nothing of the others'
// items.
func (w *window) libraryAgentFilter(c ui.C) {
	l := &w.model.library
	f := &l.filter
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.filter.allAgents")
	if f.agent != "" {
		label = w.presenceLabel(f.agent, f.presence)
	}
	spec := dropdownSpec{which: menuLibraryAgent, label: label, icon: icons.ListFilter, active: f.agent != "", width: menuWidth}
	w.dropdown(c, spec, func() {
		ui.Column(c).FillWidth().Gap(1).Children(func() {
			if w.menuRow(c.Part("all"), i18n.Shared(w.lang, "desktop.aiWindow.library.filter.allAgents"), f.agent == "", nil, "") {
				c.After(func() {
					w.controls.menu = menuNone
					w.model.filterLibrary("", "")
				})
			}
			for _, agent := range l.view.Agents {
				if !agent.MayConfigure {
					continue
				}
				key := agent.Agent
				for _, presence := range [...]string{agents.PresencePresent, agents.PresenceMissing} {
					lead := func() { w.agentIcon(c, key, 14) }
					chosen := f.agent == key && f.presence == presence
					if w.menuRow(c.Key(key+"\x00"+presence), w.presenceLabel(key, presence), chosen, lead, "") {
						c.After(func() {
							w.controls.menu = menuNone
							w.model.filterLibrary(key, presence)
						})
					}
				}
			}
		})
	})
}

// presenceLabel says which items the agent filter keeps: those the agent of key has, or those it
// lacks.
func (w *window) presenceLabel(key, presence string) string {
	if presence == agents.PresenceMissing {
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.filter.missing", map[string]string{"name": w.agentLabel(key)})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.filter.present", map[string]string{"name": w.agentLabel(key)})
}

// librarySort is the choice of the items' order.
func (w *window) librarySort(c ui.C) {
	f := &w.model.library.filter
	options := []segment{
		{label: i18n.Shared(w.lang, "desktop.aiWindow.library.sort.library")},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.library.sort.name"), icon: icons.ArrowDownAZ},
		{label: i18n.Shared(w.lang, "desktop.aiWindow.library.sort.agents")},
	}
	chosen := 0
	for i, sort := range librarySorts {
		if sort == f.sort {
			chosen = i
		}
	}
	if picked, changed := w.segmented(c, options, chosen); changed {
		c.After(func() { w.model.sortLibrary(librarySorts[picked]) })
	}
}

// libraryShown is the part of the item section head that says how many items show: all of them,
// or how many of them the filter keeps. An order alone keeps every item.
func libraryShown(shown, total int, filtered bool) string {
	if !filtered || shown == total {
		return count(uint64(total))
	}
	return count(uint64(shown)) + " / " + count(uint64(total))
}

// noMatches says no item is left by the filter, with a button that clears it.
func (w *window) noMatches(c ui.C) {
	w.empty(c.Part("none"), i18n.Shared(w.lang, "desktop.aiWindow.library.filter.noMatches"), "", func() {
		if w.textButton(c.Part("clear"), i18n.Shared(w.lang, "desktop.aiWindow.library.filter.clear"), icons.X, buttonAction, false) {
			c.After(w.model.clearLibraryFilter)
		}
	})
}

// matched are the items Core's matches name, in their order, when the library read was filtered,
// else every item in the library's order. key is how a match names an item.
func matched[T any](items []T, key func(T) string, matches []string, filtered bool) []T {
	if !filtered {
		return items
	}
	by := make(map[string]T, len(items))
	for _, item := range items {
		by[key(item)] = item
	}
	shown := make([]T, 0, len(matches))
	for _, name := range matches {
		if item, ok := by[name]; ok {
			shown = append(shown, item)
		}
	}
	return shown
}
