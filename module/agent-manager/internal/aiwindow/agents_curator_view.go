package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Use Dialog's header slot for the grouping switch, retaining Viva's modal
// keyboard scope, scrim dismissal and focus restoration.
func (w *window) modelsDialog() {
	m, p := w.model, &w.pal
	d := &m.agentsUI.models
	owner, _ := m.providers.providersAgent(d.agent)
	name := m.agentName(d.agent)
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.manageTitle", map[string]string{"agent": name})
	width := min(float32(modelsDialogWidth), ui.PageBounds().Width-32)
	if lines := ui.Canvas().WrapLinesCached(nil, title, 17, gfx.WeightMedium, width-280, 1, nil); len(lines) > 0 {
		title = lines[0]
	}
	spec := ui.DialogSpec{Title: title, Width: width, Height: min(float32(702), ui.PageBounds().Height-32), NoClose: true, Scope: ui.ID(), DismissID: ui.ID()}
	spec.Header.TitleSize, spec.Header.TitleHeight = 17, 32
	dialog := ui.Dialog(spec)
	dialog.Header(func() {
		ui.Row().Fill().Items(ui.Center).Justify(ui.End).Children(func() {
			options := []segment{{label: i18n.Shared(w.lang, "desktop.aiWindow.models.byProvider")}, {label: i18n.Shared(w.lang, "desktop.aiWindow.models.byVendor")}}
			chosen := 0
			if d.byVendor {
				chosen = 1
			}
			if next, changed := w.curatorSegments(options, chosen); changed {
				ui.After(func() { d.byVendor = next == 1; d.selectedGroup = ""; d.leftList.ScrollTo(0, ui.ListStart) })
			}
		})
	})
	builtin := m.providers.switchOn(hideBuiltinItem(d.agent), !owner.HideBuiltinModels)
	busy := m.providers.busy(showModelsItem(d.agent)) || m.providers.loading
	var c *curatorCatalog
	dialog.Body(func() {
		ui.Column().Fill().Gap(9).MinHeight(0).Children(func() {
			ui.Row().FillWidth().Shrink(0).Gap(4).Items(ui.Center).Children(func() {
				hint := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.perAgentScopeHint", map[string]string{"agent": name})
				ui.Text(hint).FontSize(14).Color(p.ctlFg).Ellipsis().Shrink(1).MinWidth(0).Hit(ui.ID(), hint).Tooltip(hint)
				if owner.Supports(agents.ProviderOpSetModelMenu) {
					w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.models.menuFollows"))
				}
			})
			if m.providers.notice != "" {
				ui.Part("notice")
				w.noticeBanner(m.providers.notice, func() { m.providers.notice = "" })
			}
			ui.Part("bar")
			ui.Row().FillWidth().Height(34).Shrink(0).Gap(9).Items(ui.Center).Children(func() {
				w.searchBox(&d.query, searchBoxSpec{label: i18n.Shared(w.lang, "desktop.aiWindow.models.search"), height: 34, filled: true})
				chosen := 0
				if d.filterShown {
					chosen = 1
				}
				if d.sortNames {
					chosen = 2
				}
				options := []segment{{label: i18n.Shared(w.lang, "desktop.aiWindow.models.filterAll")}, {label: i18n.Shared(w.lang, "desktop.aiWindow.models.filterShown")}, {label: i18n.Shared(w.lang, "desktop.aiWindow.models.sort")}}
				if next, changed := w.curatorSegments(options, chosen); changed {
					ui.After(func() {
						d.filterShown, d.sortNames = next == 1, next == 2
						if !d.filterShown {
							d.includeSelected = false
						}
					})
				}
			})
			c = w.curatorRows(d, owner, builtin)
			ui.Part("panes")
			ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
				ui.Part("left")
				ui.Column().Width(width*0.31 - 20).Shrink(0).FillHeight().PadRight(7).Gap(4).Children(func() {
					ui.List(&d.leftList, len(c.groups)+1, func(r ui.ListRow) { w.curatorNav(r, d, c, busy) }).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadTop(4).Label(i18n.Shared(w.lang, "desktop.aiWindow.models.tableProvider"))
					// Keep the restore control reachable even when hiding built-ins removes their group.
					if modelListed(owner) {
						label := i18n.Shared(w.lang, "desktop.aiWindow.models.showBuiltin")
						ui.Part("builtin")
						if w.curatorSwitch(&builtin, label, busy || m.providers.busy(hideBuiltinItem(d.agent))) {
							ui.After(func() { m.setHideBuiltinModels(d.agent, !builtin) })
						}
					}
				})
				ui.Column().Width(1).FillHeight().Shrink(0).Background(p.line)
				ui.Part("right")
				ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
					if len(c.rows) == 0 {
						w.modelEmptyState(d.query)
						return
					}
					d.list.Header = func(i int) bool { return i >= 0 && i < len(c.rows) && c.rows[i].isHead }
					d.list.Label = func(i int) string {
						if i < 0 || i >= len(c.rows) || c.rows[i].isHead {
							return ""
						}
						return modelTitle(c.rows[i].model)
					}
					ui.Part("models")
					ui.List(&d.list, len(c.rows), func(r ui.ListRow) {
						row := c.rows[r.Index]
						if row.isHead {
							w.curatorHeading(r, d, row)
							return
						}
						w.curatorModel(r, d, row, busy)
					}).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).PadSides(4, 10, 4, 12).Label(i18n.Shared(w.lang, "desktop.aiWindow.providers.model"))
				})
			})
			w.rule()
			ui.Row().FillWidth().Height(25).Shrink(0).Items(ui.Center).Gap(7).Children(func() {
				ui.Part("onlyShown")
				if w.curatorSwitch(&d.filterShown, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.onlySelectedModels"), false) {
					d.sortNames = false
					if !d.filterShown {
						d.includeSelected = false
					}
				}
				ui.Spacer()
				w.curatorAction(i18n.Shared(w.lang, "desktop.aiWindow.models.hideAll"), busy || c.scopeShown == 0, func() { m.setGroupsModelsShown(d.agent, c.scope, false) })
				ui.Text("·").Color(p.ctlFg)
				w.curatorAction(i18n.Shared(w.lang, "desktop.aiWindow.models.showAll"), busy || c.scopeShown == c.scopeTotal, func() { m.setGroupsModelsShown(d.agent, c.scope, true) })
			})
			if c.hasGlobal {
				ui.Part("includeSelected")
				ui.Row().FillWidth().Height(25).Shrink(0).Items(ui.Center).Gap(5).Children(func() {
					if w.curatorSwitch(&d.includeSelected, i18n.Shared(w.lang, "desktop.aiWindow.models.includeSelected"), false) && d.includeSelected {
						d.filterShown, d.sortNames = true, false
					}
					w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.models.previewHint"))
				})
			}
		})
	})
	if dialog.Dismissed() {
		*d = modelsDialog{}
	}
}

func (w *window) curatorSegments(options []segment, chosen int) (int, bool) {
	p := &w.pal
	picked := chosen
	ui.Row().Pad(2).Radius(9).Background(p.segTrack).Shrink(0).Children(func() {
		for i, option := range options {
			ui.KeyInt(i)
			button := ui.ButtonBase(option.label).Height(30).PadX(12).Radius(7).Center().Focus(w.focusRing())
			ink := p.ctlFg
			if i == chosen {
				button = button.Background(p.segThumb).Shadow(gfx.ShadowXS)
				ink = p.fg
			} else {
				button = button.Hover(ui.Look{}.Background(p.pillHover))
			}
			button.Children(func() { ui.Text(option.label).FontSize(14).Color(ink) })
			if button.Clicked() {
				picked = i
			}
		}
	})
	return picked, picked != chosen
}

func (w *window) curatorSwitch(value *bool, label string, disabled bool) bool {
	changed := false
	ui.Row().Items(ui.Center).Gap(7).Shrink(1).MinWidth(0).Children(func() {
		changed = w.toggle(value, label, disabled)
		ui.Text(label).FontSize(13.5).Color(w.pal.fg2).Ellipsis().Shrink(1).MinWidth(0)
	})
	return changed
}

func (w *window) curatorAction(label string, disabled bool, action func()) {
	p := &w.pal
	button := ui.ButtonBase(label).Height(26).Shrink(0).PadX(6).Center().Radius(6).Disabled(disabled).Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
	ink := p.fg2
	if disabled {
		ink = p.faint
	}
	button.Children(func() { ui.Text(label).FontSize(13.5).Color(ink) })
	if button.Clicked() {
		ui.After(action)
	}
}

func (w *window) curatorNav(r ui.ListRow, d *modelsDialog, c *curatorCatalog, busy bool) {
	p := &w.pal
	g := providerGroup{shown: c.shown, total: c.total, name: i18n.Shared(w.lang, "desktop.aiWindow.models.allProviders")}
	if d.byVendor {
		g.name = i18n.Shared(w.lang, "desktop.aiWindow.models.allVendors")
	}
	groups := c.groups
	label := i18n.Shared(w.lang, "desktop.aiWindow.models.toggleAllProviders")
	if r.Index > 0 {
		groups = c.groups[r.Index-1 : r.Index]
		g = groups[0]
		g.name = w.groupDisplayName(g)
		label = i18n.SharedFormat(w.lang, "desktop.aiWindow.models.toggleProvider", map[string]string{"provider": g.name})
	}
	count := strconv.Itoa(g.shown) + "/" + strconv.Itoa(g.total)
	r.Element.Height(37).Items(ui.Center).Gap(5).Children(func() {
		ui.Part("select")
		button := ui.ButtonBase(g.name).Grow(1).Shrink(1).MinWidth(0).Height(36).PadX(8).Gap(8).Radius(8).Items(ui.Center).Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing()).Tooltip(g.name)
		ink := p.fg2
		if d.selectedGroup == g.key {
			button = button.Background(p.sel)
			ink = p.fg
		}
		button.Children(func() {
			if r.Index == 0 {
				ui.Icon(icons.ListFilter).Size(16, 16).Color(p.ctlFg).Shrink(0)
			} else {
				w.curatorIcon(g.name, g.icon, g.iconPath)
			}
			ui.Text(g.name).FontSize(14).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Text(count).FontSize(13).Color(p.ctlFg).Shrink(0)
		})
		if button.Clicked() {
			ui.After(func() { d.selectedGroup = g.key })
		}
		checked := g.total > 0 && g.shown == g.total
		ui.Part("toggle")
		box := ui.CheckboxBase(&checked, label).Size(22, 26).Radius(5).Center().Shrink(0).HitOutset(0, 0, 0, 0).Disabled(busy || g.total == 0).Focus(w.focusRing())
		box.Children(func() {
			mark := ui.Row().Size(16, 16).Radius(4).Center()
			if g.shown == 0 {
				mark.Border(1.5, p.ctlFg)
				return
			}
			mark.Background(p.accent).Children(func() {
				glyph := icons.Minus
				if g.shown == g.total {
					glyph = icons.Check
				}
				ui.Icon(glyph).Size(13, 13).Color(p.accentFg)
			})
		})
		if box.Changed() {
			ui.After(func() { w.model.setGroupsModelsShown(d.agent, groups, checked) })
		}
	})
}

func (w *window) curatorIcon(name string, icon *agents.GlobalIcon, path string) {
	if icon != nil || path != "" {
		w.renderProviderIcon(name, icon, path, gfx.Icon{}, 18, false)
		return
	}
	ui.Icon(icons.Layers).Size(17, 17).Color(w.pal.ctlFg).Shrink(0)
}

func (w *window) curatorHeading(r ui.ListRow, d *modelsDialog, row modelRow) {
	p := &w.pal
	name := row.heading
	if row.unnamed {
		name = i18n.Shared(w.lang, "desktop.aiWindow.models.noProvider")
	}
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.foldGroup", map[string]string{"name": name})
	collapsed := d.collapsed[row.groupKey]
	r.Element.Height(39).Background(p.card).Items(ui.Center).Children(func() {
		button := ui.ButtonBase(label).FillWidth().Height(34).PadX(8).Gap(9).Items(ui.Center).Justify(ui.Start).Radius(7).Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
		button.Children(func() {
			arrow := icons.ChevronDown
			if collapsed {
				arrow = icons.ChevronRight
			}
			ui.Icon(arrow).Size(11, 11).Color(p.ctlFg).Shrink(0)
			w.curatorIcon(name, row.providerIcon, row.iconPath)
			ui.Text(name).FontSize(14).Weight(gfx.WeightSemibold).Color(p.fg2).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(strconv.Itoa(row.shownCount) + " / " + strconv.Itoa(row.totalCount)).FontSize(13.5).Color(p.ctlFg).Shrink(0)
		})
		if button.Clicked() {
			ui.After(func() {
				if d.collapsed == nil {
					d.collapsed = map[string]bool{}
				}
				d.collapsed[row.groupKey] = !collapsed
				d.catalog = nil
			})
		}
	})
}

func (w *window) curatorModel(r ui.ListRow, d *modelsDialog, row modelRow, busy bool) {
	p, pr := &w.pal, &w.model.providers
	id := row.model.ID
	item := modelItem(d.agent, id)
	source := w.agentName(d.agent)
	if row.globalProviderID != "" {
		item = globalModelItem(d.agent, globalModelKey(row.globalProviderID, id))
		source = row.providerName
	}
	on := pr.switchOn(item, row.model.Shown)
	name := modelTitle(row.model)
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.models.toggle", map[string]string{"name": name})
	r.Element.Height(39).Items(ui.Center).Children(func() {
		ui.Part("model")
		box := ui.CheckboxBase(&on, label).FillWidth().Height(38).Radius(7).PadSides(0, 9, 0, 28).Gap(10).Items(ui.Center).HitOutset(0, 0, 0, 0).Disabled(busy || pr.busy(item)).Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing()).Tooltip(source + " · " + id)
		box.Children(func() {
			ink := p.ctlFg
			if on {
				ink = p.fg
			}
			if row.globalProviderID != "" {
				w.renderProviderIcon(source, row.providerIcon, row.iconPath, gfx.Icon{}, 20, !on)
			} else {
				w.agentIcon(d.agent, 20)
			}
			ui.Text(name).FontSize(15).Color(ink).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			ui.Text(source).FontSize(13).Color(p.ctlFg).Ellipsis().MaxWidth(102).Shrink(1).MinWidth(0)
			ui.Row().Width(46).Shrink(0).Justify(ui.End).Items(ui.Center).Children(func() {
				if row.model.ContextWindow > 0 {
					ui.Text(strings.ToUpper(compact(uint64(row.model.ContextWindow)))).FontSize(13.5).Color(p.ctlFg)
				}
			})
			ui.Row().Size(16, 16).Shrink(0).Center().Children(func() {
				if on {
					ui.Icon(icons.Check).Size(14, 14).Color(p.accent)
				}
			})
		})
		if box.Changed() {
			ui.After(func() {
				if row.globalProviderID != "" {
					w.model.activateGlobalModel(d.agent, row.globalProviderID, id, on)
				} else {
					w.model.showModel(d.agent, id, on)
				}
			})
		}
	})
}
