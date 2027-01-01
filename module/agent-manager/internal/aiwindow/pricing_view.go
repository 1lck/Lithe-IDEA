package aiwindow

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	// pricesDialogWidth is the width of the dialog of the models' prices.
	pricesDialogWidth = 560
	// priceRowHeight and pricesListMaxHeight bound the virtualized model list inside pricesDialog.
	priceRowHeight      = 56
	pricesListMaxHeight = 360
	// currencyMenuWidth is the width of the menu of the currencies.
	currencyMenuWidth = 260
)

// currencySign is what an amount in the currency is written with: the sign of the currencies the
// window asks rates of, and the code of any other.
func currencySign(code string) string {
	switch code {
	case "", "USD":
		return "$"
	case "CNY":
		return "¥"
	case "JPY":
		return "JP¥"
	case "EUR":
		return "€"
	case "GBP":
		return "£"
	case "HKD":
		return "HK$"
	case "TWD":
		return "NT$"
	case "KRW":
		return "₩"
	case "SGD":
		return "S$"
	case "AUD":
		return "A$"
	case "CAD":
		return "CA$"
	case "INR":
		return "₹"
	}
	return code + " "
}

// wholeCurrency says amounts in the currency are written without decimals.
func wholeCurrency(code string) bool { return code == "JPY" || code == "KRW" }

// moneyText is an amount in the currency of code: whole units from a hundred on, else to the cent,
// or "under a cent"; a currency written without decimals stays whole.
func moneyText(v float64, code string) string {
	sign := currencySign(code)
	switch {
	case v == 0:
		return sign + "0"
	case wholeCurrency(code) && v < 1:
		return "<" + sign + "1"
	case wholeCurrency(code) && v < 100:
		return sign + strconv.FormatFloat(math.Round(v), 'f', 0, 64)
	case v < 0.01:
		return "<" + sign + "0.01"
	case v < 100:
		return sign + strconv.FormatFloat(v, 'f', 2, 64)
	}
	return sign + count(uint64(math.Round(v)))
}

// of is an amount in US dollars in the currency.
func (m money) of(usd float64) float64 {
	if m.code == "" {
		return usd
	}
	return usd * m.perUSD
}

// text is an amount in US dollars written in the currency.
func (m money) text(usd float64) string { return moneyText(m.of(usd), m.code) }

// money is a cost Core answered, in US dollars, written in the currency the user chose.
func (w *window) money(usd float64) string { return w.model.pricing.money().text(usd) }

// currencyMenu is the menu of the currency the costs are shown in: US dollars and every currency a
// plugin reported a rate of, with the rate, and the action that asks for the rates.
func (w *window) currencyMenu() {
	m := w.model
	p := &w.pal
	pr := &m.pricing
	current := pr.money().code
	label := "USD"
	if current != "" {
		label = current
	}
	w.dropdown(dropdownSpec{
		which: menuCurrency, label: label, icon: icons.ArrowLeftRight, active: current != "", end: true, width: currencyMenuWidth,
		tooltip: i18n.Shared(w.lang, "desktop.aiWindow.usage.currencyTip"),
	}, func() {
		ui.Column().FillWidth().Gap(1).Children(func() {
			ui.Part("usd")
			if w.menuRow("USD", current == "", nil, i18n.Shared(w.lang, "desktop.aiWindow.usage.currencyUSD")) {
				ui.After(func() {
					m.chooseCurrency("USD")
					w.controls.menu = menuNone
				})
			}
			rates := slices.Clone(pr.settings.ExchangeRates)
			slices.SortFunc(rates, func(a, b agents.ExchangeRate) int { return strings.Compare(a.Currency, b.Currency) })
			for _, rate := range rates {
				code := rate.Currency
				note := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.currencyRate", map[string]string{
					"rate": strconv.FormatFloat(rate.PerUSD, 'g', 6, 64), "time": w.relativeTime(rate.AtMs),
				})
				ui.Key("rate\x00" + code)
				if w.menuRow(code, current == code, nil, note) {
					ui.After(func() {
						m.chooseCurrency(code)
						w.controls.menu = menuNone
					})
				}
			}
			if len(rates) == 0 {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.currencyNoRates")).FontSize(11.5).Color(p.muted).LineHeight(16).
					PadSides(4, 8, 4, 8).FillWidth()
			}
			ui.Part("rule")
			w.rule()
			name := i18n.Shared(w.lang, "desktop.aiWindow.usage.fetchRates")
			if pr.fetching {
				name = i18n.Shared(w.lang, "desktop.aiWindow.usage.fetchingRates")
			}
			lead := func() { ui.Icon(icons.RefreshCw).Size(12, 12).Color(p.muted).Shrink(0) }
			ui.Part("fetch")
			if w.menuRow(name, false, lead, "") && !pr.fetching {
				ui.After(func() {
					m.fetchRates()
					w.controls.menu = menuNone
				})
			}
		})
	})
}

// pricesDialog edits the prices the user set for an agent's models: the agent, the models its
// requests used with what they cost, and the form of one model's price.
func (w *window) pricesDialog() {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	agent, _ := m.agent(d.agent)
	open := true
	closed := ui.Modal(&open, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTitle"), ui.ModalSpec{Width: pricesDialogWidth, NoClose: d.saving}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			if d.edit == nil && d.aliasEdit == nil {
				ui.Part("tabs")
				tabs := []segment{
					{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTabPrices")},
					{label: i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTabAliases")},
				}
				if picked, changed := w.segmentedDisabled(tabs, int(d.tab), d.saving); changed {
					tab := pricesTab(picked)
					ui.After(func() { m.setPricesTab(tab) })
				}
			}
			switch {
			case d.tab == pricesTabAliases:
				w.aliasesBody()
			default:
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesHelp")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
				if d.edit == nil {
					ui.Part("agents")
					w.pricesAgents()
				}
				if !agent.Usage.CustomPrices {
					ui.Wrap(i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.pricesUnsupported", map[string]string{"agent": m.agentName(d.agent)})).
						FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
				}
				if d.edit != nil {
					ui.Part("form")
					w.priceForm(d.edit)
				} else {
					ui.Part("list")
					w.priceList(agent)
				}
			}
			if d.err != "" {
				ui.Part("error")
				w.noticeBanner(d.err, func() { d.err = "" })
			}
		})
	}, func() {
		if d.tab == pricesTabAliases && d.aliasEdit != nil {
			w.aliasFooter(d.aliasEdit)
			return
		}
		if d.edit == nil {
			ui.Part("close")
			if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesClose"), gfx.Icon{}, buttonGhost, d.saving) {
				ui.After(func() {
					if !d.saving {
						d.open = false
					}
				})
			}
			return
		}
		ui.Part("back")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.saving) {
			ui.After(func() {
				if !d.saving {
					d.edit, d.err = nil, ""
				}
			})
		}
		_, valid := d.edit.price()
		ui.Part("save")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, d.saving || !valid) {
			ui.After(m.savePrice)
		}
	})
	if closed && !d.saving {
		ui.After(func() {
			if !d.saving {
				d.open = false
			}
		})
	}
}

// pricesAgents are the agents the dialog can show the prices of.
func (w *window) pricesAgents() {
	m := w.model
	d := &m.pricing.prices
	list := m.agents()
	if len(list) < 2 {
		return
	}
	options := make([]segment, len(list))
	chosen := 0
	for i, agent := range list {
		options[i] = segment{label: agent.Name}
		if agent.Key == d.agent {
			chosen = i
		}
	}
	if picked, changed := w.segmentedDisabled(options, chosen, d.saving); changed {
		key := list[picked].Key
		ui.After(func() { m.choosePricesAgent(key) })
	}
}

// priceList lists the models of the dialog's agent: what each cost so far and the price the user
// set for it, with the buttons that edit and remove it, and the one that prices another model.
func (w *window) priceList(agent Agent) {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	switch {
	case d.err != "" && !d.answered:
		key := d.agent
		ui.Part("error")
		w.errorBanner(d.err, func() { m.choosePricesAgent(key) })
		return
	case !d.answered:
		ui.Text(i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesLoading")).FontSize(12).Color(p.muted)
		return
	}
	models := m.priceModels()
	prices := m.pricing.userPrices(d.agent)
	ui.Column().FillWidth().Gap(8).Children(func() {
		if len(models) == 0 {
			ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesEmpty")).FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
		} else {
			d.priceList.Label = func(i int) string {
				if i < 0 || i >= len(models) {
					return ""
				}
				return w.displayModel(models[i])
			}
			listHeight := min(float32(len(models))*priceRowHeight, pricesListMaxHeight)
			ui.Part("models")
			w.cardBox(ui.Column()).Children(func() {
				ui.List(&d.priceList, len(models), func(r ui.ListRow) {
					model := models[r.Index]
					price, set := prices[model]
					r.Element.Height(priceRowHeight).FillWidth().Children(func() {
						ui.Column().FillWidth().Children(func() {
							if r.Index > 0 {
								ui.Part("rule")
								w.rule()
							}
							ui.Part("row")
							w.priceRow(agent, model, w.modelSummary(model), price, set)
						})
					})
				}).Scrollbars().FillWidth().Height(listHeight).Label(i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTitle"))
			})
		}
		if agent.Usage.CustomPrices {
			ui.Part("add")
			ui.Row().FillWidth().Children(func() {
				if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.usage.priceAdd"), icons.Plus, buttonGhost, d.saving) {
					ui.After(func() { m.editPrice("") })
				}
			})
		}
	})
}

// modelSummary is what the dialog's agent's requests of the model used, nil when it made none.
func (w *window) modelSummary(model string) *agents.Summary {
	for i := range w.model.pricing.prices.models {
		if s := &w.model.pricing.prices.models[i]; s.Key.Model == model {
			return s
		}
	}
	return nil
}

// priceRow is one model of the dialog: its name, where its price comes from, what its requests
// cost so far, and the buttons that edit the price and remove the one the user set.
func (w *window) priceRow(agent Agent, model string, s *agents.Summary, price agents.Price, set bool) {
	p := &w.pal
	m := w.model
	saving := m.pricing.prices.saving
	shown := w.displayModel(model)
	ui.Row().FillWidth().PadSides(9, 12, 9, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				title := ui.Text(shown).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
				if shown == model {
					title.Mono()
				}
				if shown != model {
					ui.Text(model).FontSize(11).Color(p.faint).Mono().Ellipsis().Shrink(1).MinWidth(0)
				}
			})
			line, ink := w.priceSource(s, price, set)
			ui.Text(line).FontSize(11.5).Color(ink).Ellipsis().FillWidth()
		})
		if s != nil && s.Cost != nil && s.Cost.PricedCalls > 0 {
			ui.Text(w.money(s.Cost.USD)).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).Shrink(0)
		}
		if !agent.Usage.CustomPrices {
			return
		}
		ui.Part("edit")
		if w.iconButton(icons.Pencil, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceEdit"), saving) {
			ui.After(func() { m.editPrice(model) })
		}
		if set {
			ui.Part("remove")
			if w.iconButton(icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceRemove"), saving) {
				ui.After(func() { m.removePrice(model) })
			}
		}
	})
}

// priceSource says where a model's price comes from: the price the user set, the price table, or
// none for some of its requests.
func (w *window) priceSource(s *agents.Summary, price agents.Price, set bool) (string, gfx.Color) {
	p := &w.pal
	missing := uint64(0)
	if s != nil && s.Cost != nil {
		missing = s.Cost.MissingPriceCalls()
	}
	switch {
	case set:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.priceCustom", map[string]string{"prices": w.priceParts(price)}), p.accent
	case missing > 0 && s.Cost.PricedCalls > 0:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceTable") + " · " +
			i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.priceMissing", map[string]string{"count": count(missing)}), p.amber
	case missing > 0:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.priceMissing", map[string]string{"count": count(missing)}), p.amber
	case s != nil && s.Cost != nil && s.Cost.PricedCalls > 0:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceTable"), p.muted
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceNone"), p.muted
}

// priceParts are the prices the user set for a model, as one line: "Input $3 · Output $15".
func (w *window) priceParts(price agents.Price) string {
	parts := []string{
		w.pricePart(priceInput, price.Input),
		w.pricePart(priceOutput, price.Output),
	}
	if price.CacheRead != nil {
		parts = append(parts, w.pricePart(priceCacheRead, *price.CacheRead))
	}
	if price.CacheWrite != nil {
		parts = append(parts, w.pricePart(priceCacheWrite, *price.CacheWrite))
	}
	if price.Reasoning != nil {
		parts = append(parts, w.pricePart(priceReasoning, *price.Reasoning))
	}
	return strings.Join(parts, " · ")
}

// pricePart is one price of a model: its name and the price per million tokens.
func (w *window) pricePart(field priceField, v float64) string {
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.pricePart", map[string]string{"field": w.priceFieldName(field), "price": priceText(v)})
}

// priceFieldName is the name of a price of a model.
func (w *window) priceFieldName(field priceField) string {
	switch field {
	case priceOutput:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceOutput")
	case priceCacheRead:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceCacheRead")
	case priceCacheWrite:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceCacheWrite")
	case priceReasoning:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceReasoning")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceInput")
}

// priceFieldHint is what an empty field of the form means.
func (w *window) priceFieldHint(field priceField) string {
	switch field {
	case priceCacheRead, priceCacheWrite:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceCacheHint")
	case priceReasoning:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceReasoningHint")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.usage.priceRequired")
}

// priceForm is the form of one model's price: the model's name when the user names it, and its
// prices in US dollars per million tokens, two to a row.
func (w *window) priceForm(e *priceEdit) {
	p := &w.pal
	saving := w.model.pricing.prices.saving
	ui.Column().FillWidth().Gap(12).Children(func() {
		if e.added {
			ui.Part("model")
			w.field(i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModel"), func() {
				label := i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModel")
				ui.Part("name")
				ui.TextField(&e.model, label, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModelHint")).Disabled(saving).FillWidth().Mono()
				if e.model != "" && !e.modelValid() {
					ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModelInvalid")).FontSize(11.5).Color(p.red).FillWidth()
				}
			})
		} else {
			ui.Text(e.model).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg).Mono().Ellipsis().FillWidth()
		}
		rows := [][]priceField{{priceInput, priceOutput}, {priceCacheRead, priceCacheWrite}, {priceReasoning}}
		for i, row := range rows {
			ui.KeyInt(i)
			ui.Row().FillWidth().Gap(12).Items(ui.Start).Children(func() {
				for _, field := range row {
					ui.KeyInt(int(field))
					ui.Column().Grow(1).Basis(0).MinWidth(0).Children(func() {
						name := w.priceFieldName(field)
						w.field(name, func() {
							ui.Part("value")
							ui.TextField(&e.fields[field], name, w.priceFieldHint(field)).Disabled(saving).FillWidth().Mono()
							if e.fields[field] != "" && !e.fieldValid(field) {
								ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.priceInvalid")).FontSize(11.5).Color(p.red).FillWidth()
							}
						})
					})
				}
				if len(row) == 1 {
					ui.Part("pad")
					ui.Column().Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
		ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.usage.priceUnit")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
	})
}
