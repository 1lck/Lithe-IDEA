package aiwindow

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const aliasPickerHeight = 200

// aliasesBody renders the Model Mapping tab inside pricesDialog: either the inline form or the
// list of configured mappings and unrecognized custom models.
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
	ui.Part("aliasList")
	w.aliasList()
}

func (w *window) aliasList() {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	aliases := m.pricing.settings.ModelAliases
	unmapped := m.unmappedModels()

	ui.Column().FillWidth().Gap(10).Children(func() {
		if len(aliases) == 0 && len(unmapped) == 0 {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesEmpty")).FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
		}
		if len(aliases) > 0 {
			ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesConfigured")).FontSize(11.5).Weight(gfx.WeightSemibold).Color(p.muted)
			ui.Part("configured")
			w.cardBox(ui.Column()).Children(func() {
				var keys rowkey.Keys
				for i, entry := range aliases {
					if i > 0 {
						ui.KeyInt(i)
						w.rule()
					}
					ui.Key(keys.Next("alias\x00" + entry.Requested))
					w.aliasRow(entry)
				}
			})
		}
		if len(unmapped) > 0 {
			ui.Part("unmappedHead")
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasesUnmapped")).FontSize(11.5).Weight(gfx.WeightSemibold).Color(p.muted)
				ui.Part("tip")
				w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.aliasDetectTip"))
			})
			ui.Part("unmapped")
			w.cardBox(ui.Column()).Children(func() {
				var keys rowkey.Keys
				for i, model := range unmapped {
					if i > 0 {
						ui.KeyInt(i)
						w.rule()
					}
					ui.Key(keys.Next("unmapped\x00" + model))
					w.unmappedModelRow(model)
				}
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
				ui.Scroll().Scrollbars().FillWidth().MaxHeight(aliasPickerHeight).Gap(1).Children(func() {
					var keys rowkey.Keys
					for _, item := range matches {
						selected := strings.EqualFold(strings.TrimSpace(e.target), item.ID)
						ui.Key(keys.Next("cat\x00" + item.ID))
						w.catalogPickRow(item, selected, saving, func(id string) {
							e.target = id
						})
					}
				})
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
