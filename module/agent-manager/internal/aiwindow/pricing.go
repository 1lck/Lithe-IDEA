package aiwindow

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// commonCurrencies are the currencies the window asks a plugin for the rates of: the ones costs are
// most often shown in. Core takes from one to 32 of them, US dollars excluded.
var commonCurrencies = []string{"CNY", "EUR", "JPY", "GBP", "HKD", "TWD", "KRW", "SGD", "AUD", "CAD", "CHF", "INR"}

const (
	// maxPricePerMillion is the highest price Core takes, in US dollars per million tokens.
	maxPricePerMillion = 100000
	// maxModelNameBytes is the longest model name Core takes a price for.
	maxModelNameBytes = 256
)

// money is the currency costs are shown in: its ISO 4217 code and how many of it make a US dollar.
// The zero value is US dollars.
type money struct {
	code   string
	perUSD float64
}

// pricingModel is what the user set for the costs the window shows, as Core keeps it: the currency
// they are shown in, the exchange rates the plugins reported and the prices of the agents' models.
// It holds the dialog that edits the prices too.
type pricingModel struct {
	loadState
	settings agents.UsageSettings
	catalog  *sessions.ModelCatalog
	// choosing says a currency is being chosen, fetching that rates are being asked for, and
	// marking that a provider is being marked as a gateway or unmarked.
	choosing, fetching, marking bool
	prices                      pricesDialog
}

// pricesTab selects between custom prices and requested-to-official model mappings inside pricesDialog.
type pricesTab uint8

const (
	pricesTabPrices pricesTab = iota
	pricesTabAliases
)

// pricesDialog edits the prices the user set for an agent's models: the agent, the models its
// requests used, with what they cost so far, and the price or model mapping being edited.
type pricesDialog struct {
	open  bool
	tab   pricesTab
	agent string
	// The read of the agent's models: their requests of all time, grouped by model.
	loadState
	models []agents.Summary
	// edit is the price being edited, nil while the dialog lists the models.
	edit *priceEdit
	// aliasEdit is the model mapping being edited, nil while listing mappings.
	aliasEdit *aliasEdit
	// Virtualized scroll state for the dialog's price list, mapping list, and official catalog picker.
	priceList   ui.ListState
	aliasList   ui.ListState
	catalogList ui.ListState
	// detecting tracks custom requested models currently running auto-detection.
	detecting map[string]bool
	saving    bool
	// err is the code of the change that failed, shown in the dialog.
	err string
}

// priceField is a price of a model the dialog edits.
type priceField uint8

const (
	priceInput priceField = iota
	priceOutput
	priceCacheRead
	priceCacheWrite
	priceReasoning
	priceFieldCount
)

// priceEdit is the price of one model as the user types it, in US dollars per million tokens. added
// says the user names the model, which the agent's requests have not used yet.
type priceEdit struct {
	model  string
	added  bool
	fields [priceFieldCount]string
}

// money is the currency the costs are shown in: the one the user chose, with the rate Core keeps of
// it, or US dollars when there is no rate.
func (p *pricingModel) money() money {
	code := p.settings.Currency
	if code == "" || code == "USD" {
		return money{}
	}
	for _, rate := range p.settings.ExchangeRates {
		if rate.Currency == code && rate.PerUSD > 0 {
			return money{code: code, perUSD: rate.PerUSD}
		}
	}
	return money{}
}

// rate is the rate Core keeps of code, false when no plugin reported one.
func (p *pricingModel) rate(code string) (agents.ExchangeRate, bool) {
	for _, rate := range p.settings.ExchangeRates {
		if rate.Currency == code {
			return rate, true
		}
	}
	return agents.ExchangeRate{}, false
}

// userPrices are the prices the user set for the agent's models, by model.
func (p *pricingModel) userPrices(key string) map[string]agents.Price {
	for _, agent := range p.settings.Agents {
		if agent.PluginID+"/"+agent.AgentID != key {
			continue
		}
		prices := make(map[string]agents.Price, len(agent.Prices))
		for _, price := range agent.Prices {
			prices[price.Model] = price.Price
		}
		return prices
	}
	return nil
}

// loadPricing reads what the user set for the costs. A failure leaves the costs in US dollars and
// is only logged: the window shows them as Core answers them.
func (m *Model) loadPricing() {
	p := &m.pricing
	source := m.opts.Source
	p.begin()
	load(m, &p.seq, "agentUsage.read", func(ctx context.Context) (agents.UsageSettings, error) {
		return source.ReadUsage(ctx)
	}, func(settings agents.UsageSettings, err error) {
		before := p.money()
		p.finish(err)
		if err != nil {
			return
		}
		p.settings = settings
		p.rebuildCatalog()
		if p.money() != before {
			m.currencyChanged()
		}
	})
}

// currencyChanged lays the charts out again in the new currency: the overview's and the requests'
// scales are written in it.
func (m *Model) currencyChanged() {
	m.usage.overview.version++
	m.usage.requests.version++
}

// chooseCurrency shows the costs in code, "USD" for US dollars, once Core keeps the choice.
func (m *Model) chooseCurrency(code string) {
	p := &m.pricing
	if p.choosing {
		return
	}
	if code == "USD" {
		code = ""
	}
	if code == p.money().code {
		return
	}
	p.choosing = true
	parent, source := userAction(m.ctx, "agentUsage.setCurrency"), m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		err := source.SetCurrency(ctx, code)
		cancel()
		m.post(func() {
			p.choosing = false
			if err != nil {
				m.failed("agentUsage.setCurrency", err)
				m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.usage.currencyFailed"), failureTextIn(m.lang(), errorCode(err)), ui.ToastError)
				return
			}
			before := p.money()
			p.settings.Currency = code
			if p.money() != before {
				m.currencyChanged()
			}
		})
	})
}

// markGateway marks provider as a gateway, or unmarks it, once Core keeps the mark. Every
// statistic counts the gateway's calls anew, so the window drops what it holds of them and the
// filters of models and providers, whose names changed.
func (m *Model) markGateway(provider string, gateway bool) {
	p := &m.pricing
	if p.marking {
		return
	}
	p.marking = true
	parent, source := userAction(m.ctx, "agentUsage.setGateway"), m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		err := source.SetGateway(ctx, provider, gateway)
		cancel()
		m.post(func() {
			p.marking = false
			if err != nil {
				m.failed("agentUsage.setGateway", err)
				m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.usage.gatewayFailed"), failureTextIn(m.lang(), errorCode(err)), ui.ToastError)
				return
			}
			gateways := slices.DeleteFunc(slices.Clone(p.settings.Gateways), func(name string) bool { return name == provider })
			if gateway {
				gateways = append(gateways, provider)
				slices.Sort(gateways)
			}
			p.settings.Gateways = gateways
			m.usage.filter.models, m.usage.filter.providers = nil, nil
			m.recordsForgotten()
			m.loadOptions()
		})
	})
}

// fetchRates asks the first agent whose plugin reports exchange rates for those of the common
// currencies, and keeps them. When no plugin reports rates the user is told, and nothing is asked.
func (m *Model) fetchRates() {
	p := &m.pricing
	if p.fetching {
		return
	}
	var agent Agent
	found := false
	for _, one := range m.agents() {
		if one.Usage.ExchangeRates {
			agent, found = one, true
			break
		}
	}
	if !found {
		m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.usage.ratesUnsupported"), "", ui.ToastInfo)
		return
	}
	p.fetching = true
	parent, source := userAction(m.ctx, "agentUsage.refreshExchangeRates"), m.opts.Source
	pluginID, agentID, key := agent.PluginID, agent.AgentID, agent.Key
	currencies := slices.Clone(commonCurrencies)
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		rates, err := source.RefreshExchangeRates(ctx, pluginID, agentID, currencies)
		cancel()
		m.post(func() {
			p.fetching = false
			if err != nil {
				m.failed("agentUsage.refreshExchangeRates", err)
				m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.ratesFailed", map[string]string{"agent": m.agentName(key)}),
					failureTextIn(m.lang(), errorCode(err)), ui.ToastError)
				return
			}
			before := p.money()
			p.settings.ExchangeRates = rates
			if p.money() != before {
				m.currencyChanged()
			}
			m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.ratesFetched", map[string]string{
				"agent": m.agentName(key), "count": strconv.Itoa(len(rates)),
			}), "", ui.ToastSuccess)
		})
	})
}

// openPrices opens the dialog of the prices on the first agent whose plugin takes them, or on the
// first agent when none does, and reads the models its requests used.
func (m *Model) openPrices() {
	if m.pricing.prices.saving {
		return
	}
	list := m.agents()
	if len(list) == 0 {
		return
	}
	key := list[0].Key
	for _, agent := range list {
		if agent.Usage.CustomPrices {
			key = agent.Key
			break
		}
	}
	d := &m.pricing.prices
	seq := d.seq
	*d = pricesDialog{open: true}
	d.seq = seq
	m.choosePricesAgent(key)
}

// choosePricesAgent shows the prices of the agent's models in the dialog, and reads the models its
// requests used: all of them, of all time.
func (m *Model) choosePricesAgent(key string) {
	d := &m.pricing.prices
	if d.saving {
		return
	}
	d.agent, d.edit, d.err, d.models = key, nil, "", nil
	d.priceList, d.aliasList = ui.ListState{}, ui.ListState{}
	d.reset()
	source := m.opts.Source
	query := agents.StatsQuery{Agents: []string{key}, GroupBy: "model", UTCOffsetSeconds: utcOffset(m.now())}
	d.begin()
	load(m, &d.seq, "agentSessions.stats", func(ctx context.Context) (agents.Stats, error) {
		return source.Stats(ctx, query)
	}, func(stats agents.Stats, err error) {
		d.finish(err)
		if err != nil {
			return
		}
		models := slices.Clone(stats.Summaries)
		slices.SortStableFunc(models, func(a, b agents.Summary) int {
			switch {
			case a.Calls != b.Calls:
				return int(b.Calls) - int(a.Calls)
			}
			return strings.Compare(a.Key.Model, b.Key.Model)
		})
		d.models = models
	})
}

// priceModels are the models the dialog lists for its agent: those its requests used, then those
// the user priced that it did not use, by name.
func (m *Model) priceModels() []string {
	d := &m.pricing.prices
	var names []string
	for _, s := range d.models {
		if s.Key.Model != "" && !slices.Contains(names, s.Key.Model) {
			names = append(names, s.Key.Model)
		}
	}
	var others []string
	for model := range m.pricing.userPrices(d.agent) {
		if !slices.Contains(names, model) {
			others = append(others, model)
		}
	}
	slices.Sort(others)
	return append(names, others...)
}

// editPrice opens the form of the model's price, with the price the user set for it, or empty. An
// empty model is a model the user names. A plugin that does not take prices is said not to.
func (m *Model) editPrice(model string) {
	d := &m.pricing.prices
	if d.saving {
		return
	}
	if agent, ok := m.agent(d.agent); !ok || !agent.Usage.CustomPrices {
		m.unsupported(d.agent, featurePrices)
		return
	}
	edit := &priceEdit{model: model, added: model == ""}
	if price, ok := m.pricing.userPrices(d.agent)[model]; ok {
		edit.fields = priceTexts(price)
	}
	d.edit, d.err = edit, ""
}

// priceTexts are the fields of a price as the form shows them.
func priceTexts(price agents.Price) [priceFieldCount]string {
	optional := func(v *float64) string {
		if v == nil {
			return ""
		}
		return priceText(*v)
	}
	return [priceFieldCount]string{
		priceInput: priceText(price.Input), priceOutput: priceText(price.Output),
		priceCacheRead: optional(price.CacheRead), priceCacheWrite: optional(price.CacheWrite), priceReasoning: optional(price.Reasoning),
	}
}

// priceText is a price per million tokens without trailing zeros: "3", "0.075".
func priceText(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// parsePriceField reads one field of the form: a price from 0 to the highest Core takes. Empty is
// no price, which ok allows for the fields that may stay empty.
func parsePriceField(text string) (value float64, empty, ok bool) {
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "$"))
	if text == "" {
		return 0, true, true
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > maxPricePerMillion {
		return 0, false, false
	}
	return v, false, true
}

// fieldValid says the field holds a price Core takes: input and output must be there, the others
// may stay empty.
func (e *priceEdit) fieldValid(field priceField) bool {
	_, empty, ok := parsePriceField(e.fields[field])
	return ok && !(empty && (field == priceInput || field == priceOutput))
}

// modelName is the model the form prices, trimmed.
func (e *priceEdit) modelName() string { return strings.TrimSpace(e.model) }

// modelValid says the model's name is one Core takes a price for.
func (e *priceEdit) modelValid() bool {
	name := e.modelName()
	return name != "" && len(name) <= maxModelNameBytes
}

// price is the price the form holds, false when a field holds anything Core does not take.
func (e *priceEdit) price() (agents.Price, bool) {
	if !e.modelValid() {
		return agents.Price{}, false
	}
	for field := range priceFieldCount {
		if !e.fieldValid(field) {
			return agents.Price{}, false
		}
	}
	value := func(field priceField) float64 {
		v, _, _ := parsePriceField(e.fields[field])
		return v
	}
	optional := func(field priceField) *float64 {
		v, empty, _ := parsePriceField(e.fields[field])
		if empty {
			return nil
		}
		return &v
	}
	return agents.Price{
		Input: value(priceInput), Output: value(priceOutput),
		CacheRead: optional(priceCacheRead), CacheWrite: optional(priceCacheWrite), Reasoning: optional(priceReasoning),
	}, true
}

// savePrice sends Core the price of the form, and lists the models again once Core keeps it.
func (m *Model) savePrice() {
	d := &m.pricing.prices
	if d.saving || d.edit == nil {
		return
	}
	price, ok := d.edit.price()
	if !ok {
		return
	}
	m.changePrice(d.edit.modelName(), &price)
}

// removePrice removes the price the user set for the model: its requests cost what the price table
// says again.
func (m *Model) removePrice(model string) {
	if m.pricing.prices.saving {
		return
	}
	m.changePrice(model, nil)
}

// changePrice sets the model's price, or removes it when price is nil. Once Core keeps it, every
// cost the window holds is dropped and the shown page reads again, since Core prices the requests
// as it reads them.
func (m *Model) changePrice(model string, price *agents.Price) {
	d := &m.pricing.prices
	if d.saving {
		return
	}
	agent, ok := m.agent(d.agent)
	if !ok {
		return
	}
	d.saving, d.err = true, ""
	parent, source := userAction(m.ctx, "agentUsage.setPrice"), m.opts.Source
	pluginID, agentID, key := agent.PluginID, agent.AgentID, agent.Key
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		err := source.SetPrice(ctx, pluginID, agentID, model, price)
		cancel()
		m.post(func() {
			mine := d.open && d.agent == key
			if mine {
				d.saving = false
			}
			if err != nil {
				m.failed("agentUsage.setPrice", err)
				if mine {
					d.err = errorCode(err)
				}
				return
			}
			m.pricing.settings.Agents = withPrice(m.pricing.settings.Agents, pluginID, agentID, model, price)
			if price == nil {
				m.written(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.priceRemoved", map[string]string{"model": model}))
			} else {
				m.written(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.priceSaved", map[string]string{"model": model}))
			}
			if mine {
				d.edit = nil
				m.choosePricesAgent(key)
			}
			m.clearUsageSnapshotAsync()
			m.recordsChanged()
		})
	})
}

// withPrice is the agents' settings with the price of the agent's model set, or removed when price
// is nil, as Core keeps them after the change. The slices are copied.
func withPrice(list []agents.AgentUsageSettings, pluginID, agentID, model string, price *agents.Price) []agents.AgentUsageSettings {
	out := slices.Clone(list)
	i := slices.IndexFunc(out, func(a agents.AgentUsageSettings) bool { return a.PluginID == pluginID && a.AgentID == agentID })
	if i < 0 {
		out = append(out, agents.AgentUsageSettings{PluginID: pluginID, AgentID: agentID})
		i = len(out) - 1
	}
	prices := slices.DeleteFunc(slices.Clone(out[i].Prices), func(p agents.ModelPrice) bool { return p.Model == model })
	if price != nil {
		prices = append(prices, agents.ModelPrice{Model: model, Price: *price})
	}
	out[i].Prices = prices
	return out
}
