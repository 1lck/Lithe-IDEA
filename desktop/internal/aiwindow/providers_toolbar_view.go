package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// providersToolbar is the line at the head of the Providers page: the field that narrows the
// providers by name, address, model or agent, and the switch that shows accounts masked.
func (w *window) providersToolbar() {
	ui.Row().FillWidth().Height(28).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		ui.Part("search")
		w.providersSearch()
		ui.Spacer()
		ui.Part("mask")
		w.maskSwitch()
	})
}

// providersSearch is the field whose text narrows the providers the page lists, with a button that
// clears it. It filters what the page read; it asks Core for nothing.
func (w *window) providersSearch() {
	w.searchBox(&w.model.providers.query, searchBoxSpec{
		label: i18n.Shared(w.lang, "desktop.aiWindow.providers.search"), minWidth: filterSearchMin, maxWidth: filterSearchMax + 60,
	})
}

// maskSwitch is the switch that shows each account with only its first and last characters, with
// a note that keys are never shown.
func (w *window) maskSwitch() {
	m := w.model
	label := i18n.Shared(w.lang, "desktop.aiWindow.providers.maskAccounts")
	ui.Row().Shrink(0).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(12).Color(w.pal.fg2).Shrink(0)
		ui.Part("help")
		w.infoButton(i18n.Shared(w.lang, "desktop.aiWindow.providers.maskAccountsHelp"))
		on := m.maskAccounts
		ui.Part("switch")
		if w.toggle(&on, label, false) {
			ui.After(func() { m.setMaskAccounts(on) })
		}
	})
}

// providersPickHead is the line over the list: the box that ticks every provider the page draws that
// can be removed, or clears the ticks, in line with the rows' boxes under it. It is a dash while only
// some are ticked.
func (w *window) providersPickHead(pickable []providerRef) {
	m := w.model
	ticked := len(m.tickedProviders())
	all := len(pickable) > 0 && ticked == len(pickable)
	on := all
	label := i18n.Shared(w.lang, "desktop.aiWindow.library.pick.all")
	ui.Row().FillWidth().Height(24).Shrink(0).PadSides(0, 0, 0, providerPickInset).Gap(10).Items(ui.Center).Children(func() {
		ui.Part("all")
		ui.Row().Size(pickSlot, pickSlot).Shrink(0).Center().Children(func() {
			ui.Part("box")
			box := ui.Checkbox(&on, "").Label(label).Mixed(ticked > 0 && !all).Tooltip(label)
			if box.Changed() {
				want := on
				ui.After(func() { m.tickAllProviders(want) })
			}
		})
		ui.Text(label).FontSize(12).Color(w.pal.muted).Shrink(0)
	})
}

// providersPickBar floats over the bottom of the Providers page while providers are ticked: how
// many, and the buttons that remove them and clear the ticks.
func (w *window) providersPickBar() {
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
	ui.Part("pickbar")
	ui.Row().Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).Children(func() {
		ui.Row().Shrink(0).PadSides(7, 8, 7, 12).Gap(8).Radius(11).Background(p.pop).Border(1, p.line).Shadow(gfx.ShadowMD).
			Items(ui.Center).Children(func() {
			on := len(ticked) == len(pickable)
			ui.Part("all")
			box := ui.Checkbox(&on, "").Label(i18n.Shared(w.lang, "desktop.aiWindow.library.pick.all")).Mixed(len(ticked) < len(pickable))
			if box.Changed() {
				want := on
				ui.After(func() { m.tickAllProviders(want) })
			}
			ui.Text(w.pickCountText(len(ticked))).FontSize(12).Weight(gfx.WeightMedium).Color(p.fg)
			ui.Part("remove")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.library.remove"), icons.Trash2, buttonDanger, busy) {
				ui.After(m.askRemoveTicked)
			}
			ui.Part("rule")
			ui.Row().Width(1).Height(16).Shrink(0).Background(p.line)
			ui.Part("clear")
			if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.library.pick.clear"), false) {
				ui.After(m.providers.clearTicks)
			}
		})
	})
}
