package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// menuLibraryScope is the menu of the batch bar that picks the agents its buttons change. It is
// numbered clear of the usage menus, which share the one open menu.
const menuLibraryScope usageMenu = 100

// pickBox is the checkbox at the start of an item's row that selects it. found says the row is of
// an item agents hold outside the library.
func (w *window) pickBox(tab libraryTab, key, name string, found bool) {
	l := &w.model.library
	on := l.picked(tab, key)
	if found {
		on = l.foundPicked(tab, key)
	}
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.pick.row", map[string]string{"name": name})
	ui.Part("pick")
	ui.Row().Size(pickSlot, pickSlot).Shrink(0).Center().Children(func() {
		ui.Part("box")
		box := ui.Checkbox(&on, "").Label(label)
		if box.Changed() {
			want := on
			ui.After(func() {
				if found {
					l.setFoundPicked(tab, key, want)
				} else {
					l.setPicked(tab, key, want)
				}
			})
		}
	})
}

// itemsHead is the head of a tab's list of items: the checkbox that selects every item shown, or
// clears the selection, in line with the rows' checkboxes under it, then the title with how many
// items there are, and what trailing declares.
func (w *window) itemsHead(tab libraryTab, title, note string, trailing func()) {
	p := &w.pal
	l := &w.model.library
	keys := l.shownKeys(tab)
	picked := len(l.pick.rows[tab])
	all := len(keys) > 0 && picked == len(keys)
	ui.Row().FillWidth().Height(30).Shrink(0).PadTop(6).Gap(10).Items(ui.Center).Children(func() {
		on := all
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.pick.all")
		ui.Part("all")
		ui.Row().Size(pickSlot, pickSlot).Shrink(0).Center().MarginLeft(itemInset + 1).Children(func() {
			ui.Part("box")
			box := ui.Checkbox(&on, "").Label(label).Mixed(picked > 0 && !all).Tooltip(label)
			if box.Changed() {
				want := on
				ui.After(func() { l.pickAll(tab, want) })
			}
		})
		ui.Text(title).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
		if note != "" {
			ui.Text(note).FontSize(11.5).Color(p.faint).Ellipsis().Shrink(1).MinWidth(0)
		}
		ui.Spacer()
		if trailing != nil {
			trailing()
		}
	})
}

// pickCountText says how many items are selected.
func (w *window) pickCountText(n int) string {
	return plural(n, i18n.Shared(w.lang, "desktop.aiWindow.library.pick.countOne"),
		i18n.SharedFormat(w.lang, "desktop.aiWindow.library.pick.count", map[string]string{"count": count(uint64(n))}))
}

// libraryPickBar floats over the bottom of the Library page while items of the shown tab are
// selected: how many, the agents its buttons change, and the buttons that turn the items on or off
// there and remove them; for selected items agents hold outside the library, the button that
// brings them in. It sits over the bar of unsaved instructions when that shows too.
func (w *window) libraryPickBar() {
	p := &w.pal
	l := &w.model.library
	tab := l.tab
	if tab == libraryInstructions || !l.answered || l.pickCount(tab) == 0 {
		return
	}
	bottom := float32(16)
	if l.dirty() || l.saving {
		bottom += 52
	}
	found := len(l.pick.found[tab]) > 0
	var keys []string
	var shown int
	if found {
		keys = l.importableKeys(tab)
		for _, key := range keys {
			if l.foundPicked(tab, key) {
				shown++
			}
		}
	} else {
		keys = l.pickedKeys(tab)
		shown = len(keys)
	}
	total := len(l.shownKeys(tab))
	if found {
		total = len(keys)
	}
	ui.Part("pickbar")
	ui.Row().Absolute().Left(0).Right(0).Bottom(bottom).Justify(ui.Center).Children(func() {
		ui.Row().Shrink(0).PadSides(7, 8, 7, 12).Gap(8).Radius(11).Background(p.pop).Border(1, p.line).Shadow(gfx.ShadowMD).
			Items(ui.Center).Children(func() {
			on := shown == total
			ui.Part("all")
			box := ui.Checkbox(&on, "").Label(i18n.Shared(w.lang, "desktop.aiWindow.library.pick.all")).Mixed(shown > 0 && shown < total)
			if box.Changed() {
				want := on
				ui.After(func() {
					if found {
						l.pickFoundAll(tab, want)
					} else {
						l.pickAll(tab, want)
					}
				})
			}
			ui.Text(w.pickCountText(shown)).FontSize(12).Weight(gfx.WeightMedium).Color(p.fg)
			if found {
				busy := l.libraryFull(tab) || l.busy(tabBusyKey(tab)) || shown == 0
				ui.Part("import")
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.pick.import"), icons.Download, buttonPrimary, busy) {
					picked := make([]string, 0, shown)
					for _, key := range keys {
						if l.foundPicked(tab, key) {
							picked = append(picked, key)
						}
					}
					ui.After(func() { w.model.importFound(tab, picked) })
				}
			} else {
				w.batchButtons(tab, keys)
			}
			ui.Part("rule")
			ui.Row().Width(1).Height(16).Shrink(0).Background(p.line)
			ui.Part("clear")
			if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.library.pick.clear"), false) {
				ui.After(func() { l.pickAll(tab, false) })
			}
		})
	})
}

// batchButtons are the buttons of the bar over selected library items: the agents they change, turn
// on, turn off, and remove.
func (w *window) batchButtons(tab libraryTab, keys []string) {
	l := &w.model.library
	m := w.model
	busy := m.batchBusy(tab)
	ui.Part("scope")
	w.scopeMenu(tab)
	_, on := m.batchChanges(tab, keys, true)
	ui.Part("on")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.pick.turnOn"), icons.Check, buttonAction, busy || len(on) == 0) {
		ui.After(func() { m.batchApply(tab, true) })
	}
	_, off := m.batchChanges(tab, keys, false)
	ui.Part("off")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.pick.turnOff"), icons.X, buttonAction, busy || len(off) == 0) {
		ui.After(func() { m.batchApply(tab, false) })
	}
	ui.Part("remove")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), icons.Trash2, buttonDanger, busy || l.saving) {
		ui.After(func() { w.batchRemoveAsk(tab, keys) })
	}
}

// scopeMenu is the button and the menu that pick the agents the batch buttons change: every agent
// that can take the tab's items, or one of them.
func (w *window) scopeMenu(tab libraryTab) {
	l := &w.model.library
	category := tabCategory(tab)
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.filter.allAgents")
	if l.pick.scope != "" {
		label = w.agentLabel(l.pick.scope)
	}
	spec := dropdownSpec{
		which: menuLibraryScope, label: label, icon: icons.Bot, active: l.pick.scope != "",
		tooltip: i18n.Shared(w.lang, "desktop.aiWindow.library.pick.scope"), width: menuWidth,
	}
	w.dropdown(spec, func() {
		ui.Column().FillWidth().Gap(1).Children(func() {
			ui.Part("all")
			if w.menuRow(i18n.Shared(w.lang, "desktop.aiWindow.library.filter.allAgents"), l.pick.scope == "", nil, "") {
				ui.After(func() {
					w.controls.menu = menuNone
					l.pick.scope = ""
				})
			}
			for _, agent := range l.view.Agents {
				if !chipShown(category, agent) {
					continue
				}
				key := agent.Agent
				lead := func() { w.agentIcon(key, 14) }
				ui.Key(key)
				if w.menuRow(w.libraryName(agent), l.pick.scope == key, lead, "") {
					ui.After(func() {
						w.controls.menu = menuNone
						l.pick.scope = key
					})
				}
			}
		})
	})
}

// giveField is the choice, in the dialog that adds a server, of the agents it is also turned on
// for once saved: one button for each agent that takes servers, lit while ticked, and dimmed with
// why in its tooltip while the agent cannot take this one.
func (w *window) giveField() {
	p := &w.pal
	l := &w.model.library
	d := &l.server
	var shown []agents.LibraryAgent
	for _, agent := range l.view.Agents {
		if chipShown(categoryServers, agent) {
			shown = append(shown, agent)
		}
	}
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Part("head")
		ui.Row().FillWidth().Gap(4).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.give")).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
			ui.Part("note")
			w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.giveNote"))
		})
		if len(shown) == 0 {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.library.servers.giveNone")).FontSize(12).Color(p.faint)
			return
		}
		ui.Part("agents")
		ui.Flow().FillWidth().Gap(6).LineGap(6).Children(func() {
			for i, agent := range shown {
				key := agent.Agent
				tip, usable := w.chipTip(categoryServers, agent, agents.ItemOff, "")
				if usable && slices.ContainsFunc(d.giveNames(), func(name string) bool { return holdsServer(agent, name) }) {
					tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.library.servers.giveClash", map[string]string{"agent": w.libraryName(agent)})
					usable = false
				}
				ticked := d.give[key] && usable
				ui.KeyInt(i)
				button := ui.ButtonBase(w.libraryName(agent)).Height(28).Shrink(0).PadX(9).Gap(6).Radius(7).Items(ui.Center).
					Focus(w.focusRing()).Disabled(!usable)
				ink := p.fg2
				switch {
				case ticked:
					ink = p.accent
					button = button.Background(p.accentSoft).Border(1, p.accent)
				case usable:
					button = button.Background(p.card).Border(1, p.line).Hover(ui.Look{}.Background(p.pill))
				default:
					button = button.Background(p.pill).Tooltip(tip)
				}
				button.Children(func() {
					ui.Icon(w.agentGlyph(key)).Size(14, 14).Color(ink).Shrink(0)
					ui.Text(w.libraryName(agent)).FontSize(12).Color(ink)
					if ticked {
						ui.Icon(icons.Check).Size(12, 12).Color(ink).Shrink(0)
					}
				})
				if button.Clicked() {
					ui.After(func() {
						if d.give == nil {
							d.give = map[string]bool{}
						}
						d.give[key] = !d.give[key]
					})
				}
			}
		})
	})
}
