package aiwindow

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
)

const (
	// pricesDialogWidth is the width of the dialog of the models' prices.
	pricesDialogWidth = 560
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
func (w *window) currencyMenu(c ui.C) {
	m := w.model
	p := &w.pal
	pr := &m.pricing
	current := pr.money().code
	label := "USD"
	if current != "" {
		label = current
	}
	w.dropdown(c, dropdownSpec{
		which: menuCurrency, label: label, icon: icons.ArrowLeftRight, active: current != "", end: true, width: currencyMenuWidth,
		tooltip: i18n.Shared(w.lang, "desktop.aiWindow.usage.currencyTip"),
	}, func() {
		ui.Column(c).FillWidth().Gap(1).Children(func() {
			if w.menuRow(c.Part("usd"), "USD", current == "", nil, i18n.Shared(w.lang, "desktop.aiWindow.usage.currencyUSD")) {
				c.After(func() {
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
				if w.menuRow(c.Key("rate\x00"+code), code, current == code, nil, note) {
					c.After(func() {
						m.chooseCurrency(code)
						w.controls.menu = menuNone
					})
				}
			}
			if len(rates) == 0 {
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.currencyNoRates")).FontSize(11.5).Color(p.muted).LineHeight(16).
					PadSides(4, 8, 4, 8).FillWidth()
			}
			w.rule(c.Part("rule"))
			name := i18n.Shared(w.lang, "desktop.aiWindow.usage.fetchRates")
			if pr.fetching {
				name = i18n.Shared(w.lang, "desktop.aiWindow.usage.fetchingRates")
			}
			lead := func() { ui.Icon(c, icons.RefreshCw).Size(12, 12).Color(p.muted).Shrink(0) }
			if w.menuRow(c.Part("fetch"), name, false, lead, "") && !pr.fetching {
				c.After(func() {
					m.fetchRates()
					w.controls.menu = menuNone
				})
			}
		})
	})
}

// pricesDialog edits the prices the user set for an agent's models: the agent, the models its
// requests used with what they cost, and the form of one model's price.
func (w *window) pricesDialog(c ui.C) {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	agent, _ := m.agent(d.agent)
	open := true
	closed := ui.Modal(c, &open, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTitle"), ui.ModalSpec{Width: pricesDialogWidth, NoClose: d.saving}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesHelp")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
			if d.edit == nil {
				w.pricesAgents(c.Part("agents"))
			}
			if !agent.Usage.CustomPrices {
				ui.Wrap(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.pricesUnsupported", map[string]string{"agent": m.agentName(d.agent)})).
					FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
			}
			if d.edit != nil {
				w.priceForm(c.Part("form"), d.edit)
			} else {
				w.priceList(c.Part("list"), agent)
			}
			if d.err != "" {
				w.noticeBanner(c.Part("error"), d.err, func() { d.err = "" })
			}
		})
	}, func() {
		if d.edit == nil {
			if w.textButton(c.Part("close"), i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesClose"), gfx.Icon{}, buttonGhost, d.saving) {
				c.After(func() {
					if !d.saving {
						d.open = false
					}
				})
			}
			return
		}
		if w.textButton(c.Part("back"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.saving) {
			c.After(func() {
				if !d.saving {
					d.edit, d.err = nil, ""
				}
			})
		}
		_, valid := d.edit.price()
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, d.saving || !valid) {
			c.After(m.savePrice)
		}
	})
	if closed && !d.saving {
		c.After(func() {
			if !d.saving {
				d.open = false
			}
		})
	}
}

// pricesAgents are the agents the dialog can show the prices of.
func (w *window) pricesAgents(c ui.C) {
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
	if picked, changed := w.segmentedDisabled(c, options, chosen, d.saving); changed {
		key := list[picked].Key
		c.After(func() { m.choosePricesAgent(key) })
	}
}

// priceList lists the models of the dialog's agent: what each cost so far and the price the user
// set for it, with the buttons that edit and remove it, and the one that prices another model.
func (w *window) priceList(c ui.C, agent Agent) {
	p := &w.pal
	m := w.model
	d := &m.pricing.prices
	switch {
	case d.err != "" && !d.answered:
		key := d.agent
		w.errorBanner(c.Part("error"), d.err, func() { m.choosePricesAgent(key) })
		return
	case !d.answered:
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesLoading")).FontSize(12).Color(p.muted)
		return
	}
	models := m.priceModels()
	prices := m.pricing.userPrices(d.agent)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if len(models) == 0 {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesEmpty")).FontSize(12).Color(p.fg2).LineHeight(18).FillWidth()
		} else {
			w.card(c.Part("models")).Children(func() {
				var keys rowkey.Keys
				for i, model := range models {
					if i > 0 {
						w.rule(c.KeyInt(i))
					}
					price, set := prices[model]
					w.priceRow(c.Key(keys.Next("model\x00"+model)), agent, model, w.modelSummary(model), price, set)
				}
			})
		}
		if agent.Usage.CustomPrices {
			ui.Row(c.Part("add")).FillWidth().Children(func() {
				if w.textButton(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceAdd"), icons.Plus, buttonGhost, d.saving) {
					c.After(func() { m.editPrice("") })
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
func (w *window) priceRow(c ui.C, agent Agent, model string, s *agents.Summary, price agents.Price, set bool) {
	p := &w.pal
	m := w.model
	saving := m.pricing.prices.saving
	ui.Row(c).FillWidth().PadSides(9, 12, 9, 12).Gap(10).Items(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, model).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Mono().Ellipsis().FillWidth()
			line, ink := w.priceSource(s, price, set)
			ui.Text(c, line).FontSize(11.5).Color(ink).Ellipsis().FillWidth()
		})
		if s != nil && s.Cost != nil && s.Cost.PricedCalls > 0 {
			ui.Text(c, w.money(s.Cost.USD)).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).Shrink(0)
		}
		if !agent.Usage.CustomPrices {
			return
		}
		if w.iconButton(c.Part("edit"), icons.Pencil, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceEdit"), saving) {
			c.After(func() { m.editPrice(model) })
		}
		if set && w.iconButton(c.Part("remove"), icons.Trash2, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceRemove"), saving) {
			c.After(func() { m.removePrice(model) })
		}
	})
}

// priceSource says where a model's price comes from: the price the user set, the price table, or
// none for some of its requests.
func (w *window) priceSource(s *agents.Summary, price agents.Price, set bool) (string, gfx.Color) {
	p := &w.pal
	switch {
	case set:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.priceCustom", map[string]string{"prices": w.priceParts(price)}), p.accent
	case s != nil && s.Cost != nil && s.Cost.UnpricedCalls > 0:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.priceMissing", map[string]string{"count": count(s.Cost.UnpricedCalls)}), p.amber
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
func (w *window) priceForm(c ui.C, e *priceEdit) {
	p := &w.pal
	saving := w.model.pricing.prices.saving
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		if e.added {
			w.field(c.Part("model"), i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModel"), func() {
				label := i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModel")
				ui.TextField(c.Part("name"), &e.model, label, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModelHint")).Disabled(saving).FillWidth().Mono()
				if e.model != "" && !e.modelValid() {
					ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceModelInvalid")).FontSize(11.5).Color(p.red).FillWidth()
				}
			})
		} else {
			ui.Text(c, e.model).FontSize(13).Weight(gfx.WeightSemibold).Color(p.fg).Mono().Ellipsis().FillWidth()
		}
		rows := [][]priceField{{priceInput, priceOutput}, {priceCacheRead, priceCacheWrite}, {priceReasoning}}
		for i, row := range rows {
			ui.Row(c.KeyInt(i)).FillWidth().Gap(12).Items(ui.Start).Children(func() {
				for _, field := range row {
					ui.Column(c.KeyInt(int(field))).Grow(1).Basis(0).MinWidth(0).Children(func() {
						name := w.priceFieldName(field)
						w.field(c, name, func() {
							ui.TextField(c.Part("value"), &e.fields[field], name, w.priceFieldHint(field)).Disabled(saving).FillWidth().Mono()
							if e.fields[field] != "" && !e.fieldValid(field) {
								ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceInvalid")).FontSize(11.5).Color(p.red).FillWidth()
							}
						})
					})
				}
				if len(row) == 1 {
					ui.Column(c.Part("pad")).Grow(1).Basis(0).MinWidth(0)
				}
			})
		}
		ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.usage.priceUnit")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
	})
}
