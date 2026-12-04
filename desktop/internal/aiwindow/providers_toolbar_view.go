package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// providersToolbar is the line at the head of the Providers page: the field that narrows the
// providers by name, address, model or agent, and the switch that shows accounts masked.
func (w *window) providersToolbar(c ui.C) {
	ui.Row(c).FillWidth().Height(28).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		w.providersSearch(c.Part("search"))
		ui.Spacer(c)
		w.maskSwitch(c.Part("mask"))
	})
}

// providersSearch is the field whose text narrows the providers the page lists, with a button that
// clears it. It filters what the page read; it asks Core for nothing.
func (w *window) providersSearch(c ui.C) {
	p := &w.pal
	query := &w.model.providers.query
	label := i18n.Shared(w.lang, "desktop.aiWindow.providers.search")
	ui.Row(c.Part("field")).Grow(1).Basis(0).MinWidth(filterSearchMin).MaxWidth(filterSearchMax+60).Height(28).PadX(8).Gap(6).
		Radius(7).Background(p.card).Border(1, p.line).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.Search).Size(13, 13).Color(p.faint).Shrink(0)
		ui.TextFieldBase(c.Part("text"), query, label, label).Grow(1).Shrink(1).MinWidth(0).FontSize(12)
		if *query != "" && w.iconButton(c.Part("clear"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.sessions.clearSearch"), false) {
			c.After(func() { *query = "" })
		}
	})
}

// maskSwitch is the switch that shows each account with only its first and last characters, with
// a note that keys are never shown.
func (w *window) maskSwitch(c ui.C) {
	m := w.model
	label := i18n.Shared(w.lang, "desktop.aiWindow.providers.maskAccounts")
	ui.Row(c).Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).Color(w.pal.fg2).Shrink(0)
		w.infoButton(c.Part("help"), i18n.Shared(w.lang, "desktop.aiWindow.providers.maskAccountsHelp"))
		on := m.maskAccounts
		if w.toggle(c.Part("switch"), &on, label, false) {
			c.After(func() { m.setMaskAccounts(on) })
		}
	})
}

// providersPickHead is the line over the list: the box that ticks every provider the page draws that
// can be removed, or clears the ticks, in line with the rows' boxes under it. It is a dash while only
// some are ticked.
func (w *window) providersPickHead(c ui.C, pickable []providerRef) {
	m := w.model
	ticked := len(m.tickedProviders())
	all := len(pickable) > 0 && ticked == len(pickable)
	on := all
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.pick.all")
	ui.Row(c).FillWidth().Height(24).Shrink(0).PadSides(0, 0, 0, providerPickInset).Gap(10).Items(ui.Center).Children(func() {
		ui.Row(c.Part("all")).Size(pickSlot, pickSlot).Shrink(0).Center().Children(func() {
			box := ui.Checkbox(c.Part("box"), &on, "").Label(label).Mixed(ticked > 0 && !all).Tooltip(label)
			if box.Changed() {
				want := on
				c.After(func() { m.tickAllProviders(want) })
			}
		})
		ui.Text(c, label).FontSize(12).Color(w.pal.muted).Shrink(0)
	})
}

// providersPickBar floats over the bottom of the Providers page while providers are ticked: how
// many, and the buttons that remove them and clear the ticks.
func (w *window) providersPickBar(c ui.C) {
	p := &w.pal
	m := w.model
	pickable := m.pickableProviders()
	ticked := m.tickedProviders()
	if len(ticked) == 0 {
		return
	}
	busy := false
	for _, ref := range ticked {
		busy = busy || m.providers.busy(providerItem(ref.agent, ref.id))
	}
	ui.Row(c.Part("pickbar")).Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).Children(func() {
		ui.Row(c).Shrink(0).PadSides(7, 8, 7, 12).Gap(8).Radius(11).Background(p.pop).Border(1, p.line).Shadow(gfx.ShadowMD).
			Items(ui.Center).Children(func() {
			on := len(ticked) == len(pickable)
			box := ui.Checkbox(c.Part("all"), &on, "").Label(i18n.Shared(w.lang, "desktop.aiWindow.library.pick.all")).Mixed(len(ticked) < len(pickable))
			if box.Changed() {
				want := on
				c.After(func() { m.tickAllProviders(want) })
			}
			ui.Text(c, w.pickCountText(len(ticked))).FontSize(12).Weight(gfx.WeightMedium).Color(p.fg)
			if w.textButton(c.Part("remove"), i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), icons.Trash2, buttonDanger, busy) {
				c.After(m.askRemoveTicked)
			}
			ui.Row(c.Part("rule")).Width(1).Height(16).Shrink(0).Background(p.line)
			if w.iconButton(c.Part("clear"), icons.X, i18n.Shared(w.lang, "desktop.aiWindow.library.pick.clear"), false) {
				c.After(m.providers.clearTicks)
			}
		})
	})
}
