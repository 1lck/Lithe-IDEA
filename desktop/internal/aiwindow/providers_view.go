package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// providerRowHeight is the height of a provider's row on the Providers page, modelRowHeight of a
// model's row under it.
const (
	providerRowHeight = 58
	modelRowHeight    = 40
)

// providersPage lists the providers the recorded requests of the last 30 days went to, each with
// its models. It only reads: the providers configured in the agents, their keys and their prices
// need typed methods Core does not have yet (#2511).
func (w *window) providersPage(c ui.C) {
	m := w.model
	s := &m.providers
	w.intro(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.intro"))
	if s.err != "" {
		w.errorBanner(c.Part("error"), s.err, func() { m.loadProviders(true) })
	}
	if !s.answered {
		if s.loading {
			w.skeleton(c, 3, providerRowHeight)
		}
		return
	}
	groups := providerGroups(s.summaries)
	if len(groups) == 0 {
		w.empty(c.Part("empty"), i18n.Shared(w.lang, "desktop.aiWindow.providers.empty"),
			i18n.Shared(w.lang, "desktop.aiWindow.providers.emptyText"), nil)
		w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.note"))
		return
	}
	w.sectionHead(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.used"),
		i18n.Shared(w.lang, "desktop.aiWindow.agents.period"), nil)
	w.card(c.Part("list")).Children(func() {
		for i, group := range groups {
			if i > 0 {
				w.rule(c.KeyInt(i))
			}
			w.providerRow(c.Key("p:"+group.name), group)
		}
	})
	w.aside(c, i18n.Shared(w.lang, "desktop.aiWindow.providers.note"))
}

// providerRow is a provider and, once opened, its models.
func (w *window) providerRow(c ui.C, group providerGroup) {
	open := w.model.providers.open[group.name]
	name := group.name
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.providers.unknown")
	}
	chevron := icons.ChevronRight
	if open {
		chevron = icons.ChevronDown
	}
	ui.Column(c).FillWidth().Children(func() { w.providerRowBody(c, group, name, open, chevron) })
}

// providerRowBody is what providerRow holds, in a column of its own so that the keys of its parts
// stay apart from another provider's.
func (w *window) providerRowBody(c ui.C, group providerGroup, name string, open bool, chevron gfx.Icon) {
	p := &w.pal
	s := &w.model.providers
	head := ui.ButtonBase(c.Part("head"), name).FillWidth().Height(providerRowHeight).PadX(14).Gap(12).
		Items(ui.Center).Hover(ui.Look{}.Background(p.card2)).Focus(w.focusRing()).Transition()
	head.Children(func() {
		ui.Icon(c, chevron).Size(14, 14).Color(p.faint).Shrink(0)
		ui.Row(c).Size(32, 32).Shrink(0).Radius(8).Background(p.pill).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, icons.Cpu).Size(16, 16).Color(p.muted)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, name).FontSize(14).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().FillWidth()
			ui.Text(c, plural(len(group.models), i18n.Shared(w.lang, "desktop.aiWindow.providers.modelsOne"), i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.models", map[string]string{"count": strconv.Itoa(len(group.models))}))).
				FontSize(12).Color(p.muted).Ellipsis().FillWidth()
		})
		w.figures(c, group.calls, group.tokens.total(), group.cost, group.priced, group.last, 13)
	})
	if head.Clicked() {
		s.toggleProvider(group.name)
	}
	if !open {
		return
	}
	ui.Column(c.Part("models")).FillWidth().Background(p.card2).Children(func() {
		for i, model := range group.models {
			w.rule(c.KeyInt(i))
			w.modelRow(c.Key("m:"+model.Key.Model), model)
		}
	})
}

// modelRow is a model under its provider.
func (w *window) modelRow(c ui.C, model agents.Summary) {
	p := &w.pal
	name := model.Key.Model
	if name == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.providers.unknownModel")
	}
	cost, priced := 0.0, false
	if model.Cost != nil && model.Cost.PricedCalls > 0 {
		cost, priced = model.Cost.USD, true
	}
	ui.Row(c).FillWidth().Height(modelRowHeight).PadSides(0, 14, 0, 72).Gap(12).Items(ui.Center).Children(func() {
		ui.Text(c, name).Mono().FontSize(12).Color(p.fg2).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		w.figures(c, model.Calls, sums(model.Tokens).total(), cost, priced, model.LastStartedAt, 12)
	})
}

// figures are the requests, tokens, cost and last request of a provider or a model, in columns
// of fixed width so that the rows line up.
func (w *window) figures(c ui.C, calls, tokens uint64, cost float64, priced bool, last int64, size float32) {
	p := &w.pal
	cell := func(text string, width float32, color gfx.Color) {
		ui.Text(c, text).FontSize(size).Color(color).Width(width).Shrink(0).TextEnd().Ellipsis()
	}
	cell(w.requestsText(calls), 96, p.fg2)
	tokensText := i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.tokens", map[string]string{"count": compact(tokens)})
	if tokens == 1 {
		tokensText = i18n.Shared(w.lang, "desktop.aiWindow.providers.tokensOne")
	}
	cell(tokensText, 96, p.fg2)
	price := "—"
	if priced {
		price = usd(cost)
	}
	cell(price, 72, p.fg2)
	cell(w.relativeTime(last), 116, p.muted)
}
