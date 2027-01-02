package aiwindow

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	aliasHeadingHeight   = 32
	aliasRowHeight       = 56
	aliasesListMaxHeight = 360
	catalogRowHeight     = 32
	aliasPickerHeight    = 200
)

type aliasItemKind uint8

const (
	aliasItemConfiguredHead aliasItemKind = iota
	aliasItemConfigured
	aliasItemUnmappedHead
	aliasItemUnmapped
)

type aliasListItem struct {
	kind    aliasItemKind
	entry   agents.ModelAlias
	model   string
	divider bool
}

// aliasesBody renders the Model Mapping tab inside pricesDialog: either the inline form or the
// virtualized list of configured mappings and unrecognized custom models.
func (w *window) aliasesBody() {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesHelp")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
	if d.aliasEdit != nil {
		ui.Part("aliasForm")
		w.aliasForm(d.aliasEdit)
		return
	}
	ui.Part("agents")
	w.pricesAgents()
	ui.Part("aliasList")
	w.aliasList()
}

func (w *window) aliasListItems(aliases []agents.ModelAlias, unmapped []string) ([]aliasListItem, float32) {
	items := make([]aliasListItem, 0, len(aliases)+len(unmapped)+2)
	var totalH float32
	if len(aliases) > 0 {
		items = append(items, aliasListItem{kind: aliasItemConfiguredHead})
		totalH += aliasHeadingHeight
		for i, entry := range aliases {
			items = append(items, aliasListItem{kind: aliasItemConfigured, entry: entry, divider: i > 0})
			totalH += aliasRowHeight
		}
	}
	if len(unmapped) > 0 {
		items = append(items, aliasListItem{kind: aliasItemUnmappedHead, divider: len(aliases) > 0})
		totalH += aliasHeadingHeight
		for i, model := range unmapped {
			items = append(items, aliasListItem{kind: aliasItemUnmapped, model: model, divider: i > 0})
			totalH += aliasRowHeight
		}
	}
	return items, totalH
}

func (w *window) aliasList() {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	aliases := m.pricing.settings.ModelAliases
	unmapped := m.unmappedModels()
	items, totalH := w.aliasListItems(aliases, unmapped)

	ui.Column().FillWidth().Gap(10).Children(func() {
		if len(items) == 0 {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesEmpty")).FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
		} else {
			d.aliasList.Header = func(i int) bool {
				if i < 0 || i >= len(items) {
					return false
				}
				k := items[i].kind
				return k == aliasItemConfiguredHead || k == aliasItemUnmappedHead
			}
			d.aliasList.Label = func(i int) string {
				if i < 0 || i >= len(items) {
					return ""
				}
				switch items[i].kind {
				case aliasItemConfigured:
					return items[i].entry.Requested
				case aliasItemUnmapped:
					return items[i].model
				}
				return ""
			}
			ui.Part("items")
			w.cardBox(ui.Column()).Children(func() {
				ui.List(&d.aliasList, len(items), func(r ui.ListRow) {
					item := items[r.Index]
					switch item.kind {
					case aliasItemConfiguredHead:
						r.Element.Height(aliasHeadingHeight).FillWidth().Background(p.card2).Children(func() {
							ui.Row().FillWidth().Height(aliasHeadingHeight).PadX(12).Items(ui.Center).Children(func() {
								ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesConfigured")).FontSize(11.5).Weight(gfx.WeightSemibold).Color(p.muted)
							})
						})
					case aliasItemUnmappedHead:
						r.Element.Height(aliasHeadingHeight).FillWidth().Background(p.card2).Children(func() {
							ui.Column().FillWidth().Children(func() {
								if item.divider {
									ui.Part("rule")
									w.rule()
								}
								ui.Part("head")
								ui.Row().FillWidth().Height(aliasHeadingHeight).PadX(12).Gap(6).Items(ui.Center).Children(func() {
									ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesUnmapped")).FontSize(11.5).Weight(gfx.WeightSemibold).Color(p.muted)
									ui.Part("tip")
									w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasDetectTip"))
								})
							})
						})
					case aliasItemConfigured:
						r.Element.Height(aliasRowHeight).FillWidth().Children(func() {
							ui.Column().FillWidth().Children(func() {
								if item.divider {
									ui.Part("rule")
									w.rule()
								}
								ui.Part("row")
								w.aliasRow(item.entry)
							})
						})
					case aliasItemUnmapped:
						r.Element.Height(aliasRowHeight).FillWidth().Children(func() {
							ui.Column().FillWidth().Children(func() {
								if item.divider {
									ui.Part("rule")
									w.rule()
								}
								ui.Part("row")
								w.unmappedModelRow(item.model)
							})
						})
					}
				}).Scrollbars().FillWidth().Height(min(totalH, aliasesListMaxHeight)).Label(i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTabAliases"))
			})
		}
		ui.Part("add")
		ui.Row().FillWidth().Children(func() {
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasAdd"), icons.Plus, buttonGhost, d.saving) {
				ui.After(func() { m.editAlias("") })
			}
		})
	})
}

func (w *window) aliasRow(entry agents.ModelAlias) {
	p := &w.pal
	m := w.model
	saving := m.pricing.prices.saving
	targetLabel := entry.Model
	if m.pricing.catalog != nil {
		if info, ok := m.pricing.catalog.Resolve(entry.Model); ok && info.Name != "" && info.Name != info.ID {
			targetLabel = info.Name + " (" + info.ID + ")"
		}
	}
	ui.Row().FillWidth().PadSides(9, 12, 9, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(entry.Requested).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Mono().Ellipsis().FillWidth()
			ui.Text("→ " + targetLabel).FontSize(11.5).Color(p.accent).Ellipsis().FillWidth()
		})
		ui.Part("edit")
		if w.iconButton(icons.Pencil, i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasEdit"), saving) {
			req := entry.Requested
			ui.After(func() { m.editAlias(req) })
		}
		ui.Part("remove")
		if w.iconButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasRemove"), saving) {
			req := entry.Requested
			ui.After(func() { m.removeAlias(req) })
		}
	})
}

func (w *window) unmappedModelRow(model string) {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	detecting := d.detecting[model]
	ui.Row().FillWidth().PadSides(9, 12, 9, 12).Gap(8).Items(ui.Center).Children(func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(model).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Mono().Ellipsis().FillWidth()
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasUnmatched")).FontSize(11.5).Color(p.amber).Ellipsis().FillWidth()
		})
		detectLabel := i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasDetect")
		if detecting {
			detectLabel = i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasDetecting")
		}
		ui.Part("detect")
		if w.textButton(detectLabel, icons.Sparkles, buttonAction, d.saving || detecting) {
			req := model
			ui.After(func() { m.autoDetectModelAlias(req) })
		}
		ui.Part("link")
		if w.iconButton(icons.Link2, i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasEdit"), d.saving || detecting) {
			req := model
			ui.After(func() { m.editAlias(req) })
		}
	})
}

func (w *window) aliasForm(e *aliasEdit) {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	saving := d.saving
	req := strings.TrimSpace(e.requested)
	detecting := req != "" && d.detecting[req]

	ui.Column().FillWidth().Gap(12).Children(func() {
		if e.added {
			ui.Part("requested")
			w.field(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasRequested"), func() {
				label := i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasRequested")
				ui.Part("input")
				ui.TextField(&e.requested, label, i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasRequestedHint")).Disabled(saving).FillWidth().Mono()
			})
		} else {
			ui.Part("header")
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(e.requested).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg).Mono().Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				detectLabel := i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasDetect")
				if detecting {
					detectLabel = i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasDetecting")
				}
				ui.Part("detect")
				if w.textButton(detectLabel, icons.Sparkles, buttonAction, saving || detecting) {
					ui.After(func() { m.autoDetectModelAlias(req) })
				}
			})
		}
		ui.Part("target")
		w.field(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasTarget"), func() {
			label := i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasTarget")
			ui.Part("input")
			ui.TextField(&e.target, label, i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasTargetHint")).Disabled(saving).FillWidth().Mono()
		})
		if len(m.pricing.settings.Catalog) > 0 {
			matches := filterCatalogModels(m.pricing.settings.Catalog, e.target)
			ui.Part("catalog")
			w.cardBox(ui.Column()).Children(func() {
				if len(matches) == 0 {
					ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasCatalogEmpty")).FontSize(11.5).Color(p.muted).PadSides(10, 12, 10, 12)
					return
				}
				d.catalogList.Label = func(i int) string {
					if i < 0 || i >= len(matches) {
						return ""
					}
					return matches[i].Name + " " + matches[i].ID
				}
				listHeight := min(float32(len(matches))*catalogRowHeight+8, aliasPickerHeight)
				ui.List(&d.catalogList, len(matches), func(r ui.ListRow) {
					item := matches[r.Index]
					selected := strings.EqualFold(strings.TrimSpace(e.target), item.ID)
					r.Element.Height(catalogRowHeight).FillWidth().PadSides(1, 4, 1, 4).Children(func() {
						w.catalogPickRow(item, selected, saving, func(id string) {
							e.target = id
						})
					})
				}).Scrollbars().FillWidth().Height(listHeight).PadY(4).Label(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasTarget"))
			})
		}
	})
}

func (w *window) catalogPickRow(item agents.CatalogModel, selected, disabled bool, pick func(id string)) {
	p := &w.pal
	row := ui.ButtonBase(item.Name + " " + item.ID).FillWidth().Height(30).Shrink(0).PadX(10).Gap(8).Radius(6).Items(ui.Center).
		Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover)).Focus(w.focusRing()).Disabled(disabled)
	if selected {
		row = row.Background(p.accentSoft)
	}
	row.Children(func() {
		ui.Text(item.Name).FontSize(12).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		ui.Text(item.ID).FontSize(11).Color(p.muted).Mono().Shrink(0)
	})
	if row.Clicked() {
		id := item.ID
		ui.After(func() { pick(id) })
	}
}

func (w *window) aliasFooter(e *aliasEdit) {
	m := w.model
	d := &m.pricing.prices
	ui.Part("back")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.saving) {
		ui.After(func() {
			if !d.saving {
				d.aliasEdit, d.err = nil, ""
			}
		})
	}
	ui.Part("save")
	if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, d.saving || !e.valid()) {
		ui.After(m.saveAlias)
	}
}
