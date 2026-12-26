package aiwindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// pricingOf is the fake's usage settings part, read under its lock.
func pricingOf(source *fakeSource, read func(p *pricingFake)) {
	source.mu.Lock()
	defer source.mu.Unlock()
	read(&source.pricingFake)
}

// withRatesFromAlpha makes Alpha's plugin report exchange rates.
func withRatesFromAlpha(m *Model) {
	m.opts.Agents = func() []Agent {
		list := testAgents()
		list[0].Usage.ExchangeRates = true
		return list
	}
}

// An amount is written in the currency with its sign: to the cent under a hundred and whole above,
// whole in a currency without decimals, and with its code in a currency without a sign.
func TestMoneyIsWrittenInTheCurrency(t *testing.T) {
	cases := []struct {
		v    float64
		code string
		want string
	}{
		{0, "", "$0"},
		{0.004, "", "<$0.01"},
		{12.5, "", "$12.50"},
		{1234.4, "", "$1,234"},
		{12.5, "CNY", "¥12.50"},
		{0.4, "JPY", "<JP¥1"},
		{41.6, "JPY", "JP¥42"},
		{12345.6, "KRW", "₩12,346"},
		{5, "CHF", "CHF 5.00"},
		{5, "XYZ", "XYZ 5.00"},
	}
	for _, c := range cases {
		if got := moneyText(c.v, c.code); got != c.want {
			t.Errorf("moneyText(%v, %q) = %q, want %q", c.v, c.code, got, c.want)
		}
	}
	if got := (money{code: "CNY", perUSD: 7.2}).text(10); got != "¥72.00" {
		t.Errorf("10 US dollars in yuan at 7.2: %q", got)
	}
}

// The window reads the currency once it starts, and shows the costs in it when Core keeps a rate of
// it; without the rate they stay in US dollars, as Core's answers do.
func TestCostsAreShownInTheCurrencyCoreKeeps(t *testing.T) {
	source := newFakeSource()
	source.pricingFake.settings = agents.UsageSettings{
		Currency:      "CNY",
		ExchangeRates: []agents.ExchangeRate{{Currency: "CNY", PerUSD: 7.2, AtMs: testNow.UnixMilli(), PluginID: testPlugin, AgentID: "alpha"}},
	}
	m, log := startedModel(t, source, PageUsage)
	pricingOf(source, func(p *pricingFake) {
		if p.usageReads != 1 {
			t.Fatalf("usage reads %d, want one at the start", p.usageReads)
		}
	})
	if got := m.pricing.money(); got != (money{code: "CNY", perUSD: 7.2}) {
		t.Fatalf("currency %+v", got)
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
	m.pricing.settings.ExchangeRates = nil
	if got := m.pricing.money(); got != (money{}) {
		t.Fatalf("without a rate the currency is %+v, want US dollars", got)
	}
}

// A failed read leaves the costs in US dollars and is only logged.
func TestAFailedUsageReadLeavesUSDollars(t *testing.T) {
	source := newFakeSource()
	source.fail["ReadUsage"] = refusal("agentUsage.notConfigured")
	m, log := startedModel(t, source, PageUsage)
	if got := m.pricing.money(); got != (money{}) || m.toaster.Len() != 0 {
		t.Fatalf("currency %+v, toasts %d", got, m.toaster.Len())
	}
	if want := [2]string{"agentUsage.read", "agentUsage.notConfigured"}; !slices.Contains(log.failures, want) {
		t.Fatalf("failures %v, want %v", log.failures, want)
	}
}

// Choosing a currency sends it as the user, and once Core keeps it the charts are laid out again in
// it; US dollars are sent as none.
func TestChoosingACurrencyRedrawsTheCharts(t *testing.T) {
	source := newFakeSource()
	source.pricingFake.settings.ExchangeRates = []agents.ExchangeRate{{Currency: "EUR", PerUSD: 0.9, AtMs: testNow.UnixMilli()}}
	m, _ := startedModel(t, source, PageUsage)
	version := m.usage.overview.version
	m.chooseCurrency("EUR")
	m.chooseCurrency("USD")
	settle(t, m)
	if got := m.pricing.money(); got != (money{code: "EUR", perUSD: 0.9}) {
		t.Fatalf("currency %+v", got)
	}
	if m.usage.overview.version == version {
		t.Fatal("the charts were not laid out again")
	}
	m.chooseCurrency("USD")
	settle(t, m)
	pricingOf(source, func(p *pricingFake) {
		if !slices.Equal(p.currencySets, []string{"EUR", ""}) {
			t.Fatalf("currencies sent %q, want EUR, then US dollars once EUR was kept", p.currencySets)
		}
	})
	if got := m.pricing.money(); got != (money{}) {
		t.Fatalf("currency %+v", got)
	}
}

// A refused currency stays as it was and says why.
func TestARefusedCurrencySaysWhy(t *testing.T) {
	source := newFakeSource()
	source.fail["SetCurrency"] = refusal("agentUsage.noExchangeRate")
	m, log := startedModel(t, source, PageUsage)
	m.chooseCurrency("EUR")
	settle(t, m)
	if m.pricing.money() != (money{}) || m.toaster.Len() != 1 {
		t.Fatalf("currency %+v, toasts %d", m.pricing.money(), m.toaster.Len())
	}
	if want := [2]string{"agentUsage.setCurrency", "agentUsage.noExchangeRate"}; !slices.Contains(log.failures, want) {
		t.Fatalf("failures %v, want %v", log.failures, want)
	}
}

// Asking for rates asks the first agent whose plugin reports them, for the common currencies, and
// keeps what it answered; without such a plugin the user is told and Core is not asked.
func TestFetchingRatesAsksAPluginThatReportsThem(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.fetchRates()
	settle(t, m)
	pricingOf(source, func(p *pricingFake) {
		if len(p.rateRefreshes) != 0 {
			t.Fatalf("rates asked %v without a plugin that reports them", p.rateRefreshes)
		}
	})
	if m.toaster.Len() != 1 {
		t.Fatalf("toasts %d, want the note", m.toaster.Len())
	}

	source.pricingFake.rates = map[string]float64{"CNY": 7.2, "EUR": 0.9}
	withRatesFromAlpha(m)
	m.fetchRates()
	m.fetchRates()
	settle(t, m)
	pricingOf(source, func(p *pricingFake) {
		if len(p.rateRefreshes) != 1 || p.rateRefreshes[0].agent != alphaKey || !slices.Equal(p.rateRefreshes[0].currencies, commonCurrencies) {
			t.Fatalf("rates asked %+v", p.rateRefreshes)
		}
	})
	if _, ok := m.pricing.rate("CNY"); !ok || len(m.pricing.settings.ExchangeRates) != 2 || m.pricing.fetching {
		t.Fatalf("rates %+v, fetching %v", m.pricing.settings.ExchangeRates, m.pricing.fetching)
	}
}

// The prices dialog opens on an agent whose plugin takes prices and lists the models its requests
// used, of all time, the most used first.
func TestThePricesDialogListsTheAgentsModels(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	before := len(source.statsQueries)
	m.openPrices()
	settle(t, m)
	d := &m.pricing.prices
	if !d.open || d.agent != alphaKey || !d.answered {
		t.Fatalf("dialog %+v", d)
	}
	query := source.statsQueries[len(source.statsQueries)-1]
	if len(source.statsQueries) != before+1 || !slices.Equal(query.Agents, []string{alphaKey}) || query.GroupBy != "model" || query.SinceMs != 0 {
		t.Fatalf("queries %d after %d, last %+v", len(source.statsQueries), before, query)
	}
	models := m.priceModels()
	if len(models) == 0 {
		t.Fatal("no models listed")
	}
	for i := 1; i < len(d.models); i++ {
		if d.models[i-1].Calls < d.models[i].Calls {
			t.Fatalf("models not by requests: %+v", d.models)
		}
	}
}

// Saving a price sends it as the user, lists it as the user's, and reads every cost again: Core
// prices the requests as it reads them.
func TestSavingAPriceReadsTheCostsAgain(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	m.openPrices()
	settle(t, m)
	model := m.priceModels()[0]
	m.editPrice(model)
	e := m.pricing.prices.edit
	if e == nil || e.added || e.model != model {
		t.Fatalf("form %+v", e)
	}
	e.fields[priceInput], e.fields[priceOutput], e.fields[priceCacheRead] = "3", "$15", "0.3"
	overviews := len(source.statsQueries)
	// The pages not shown read again when they show next.
	m.agentsPage.loaded, m.sessions.loaded, m.providers.byModel.loaded = true, true, true
	m.savePrice()
	settle(t, m)
	pricingOf(source, func(p *pricingFake) {
		if len(p.priceSets) != 1 || p.priceSets[0].agent != alphaKey || p.priceSets[0].model != model || p.priceSets[0].price == nil {
			t.Fatalf("prices sent %+v", p.priceSets)
		}
		price := p.priceSets[0].price
		if price.Input != 3 || price.Output != 15 || price.CacheRead == nil || *price.CacheRead != 0.3 || price.CacheWrite != nil || price.Reasoning != nil {
			t.Fatalf("price %+v", price)
		}
	})
	if got, ok := m.pricing.userPrices(alphaKey)[model]; !ok || got.Input != 3 {
		t.Fatalf("user prices %+v", m.pricing.userPrices(alphaKey))
	}
	if m.pricing.prices.edit != nil || m.pricing.prices.saving || m.toaster.Len() != 1 || len(log.failures) != 0 {
		t.Fatalf("edit %+v, saving %v, toasts %d, failures %v", m.pricing.prices.edit, m.pricing.prices.saving, m.toaster.Len(), log.failures)
	}
	// The overview and the dialog's list read again.
	if len(source.statsQueries) < overviews+2 {
		t.Fatalf("stats reads %d after %d, want the overview and the dialog read again", len(source.statsQueries), overviews)
	}
	if m.agentsPage.loaded || m.sessions.loaded || m.providers.byModel.loaded {
		t.Fatal("the other pages were not marked to read again")
	}

	m.removePrice(model)
	settle(t, m)
	pricingOf(source, func(p *pricingFake) {
		if len(p.priceSets) != 2 || p.priceSets[1].price != nil {
			t.Fatalf("prices sent %+v, want the removal", p.priceSets)
		}
	})
	if _, ok := m.pricing.userPrices(alphaKey)[model]; ok {
		t.Fatalf("the removed price is still listed: %+v", m.pricing.userPrices(alphaKey))
	}
}

// A model the user names is priced by the name they typed, and listed after the ones the requests
// used.
func TestPricingAModelTheRequestsDidNotUse(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.openPrices()
	settle(t, m)
	m.editPrice("")
	e := m.pricing.prices.edit
	if e == nil || !e.added {
		t.Fatalf("form %+v", e)
	}
	e.model, e.fields[priceInput], e.fields[priceOutput] = "  future-model  ", "1", "2"
	m.savePrice()
	settle(t, m)
	models := m.priceModels()
	if models[len(models)-1] != "future-model" {
		t.Fatalf("models %q", models)
	}
}

// The form takes prices from 0 to 100000, input and output always, and a model name of at most 256
// bytes.
func TestThePriceFormTakesWhatCoreTakes(t *testing.T) {
	e := priceEdit{model: "m"}
	if _, ok := e.price(); ok {
		t.Fatal("a form without input and output is taken")
	}
	e.fields[priceInput], e.fields[priceOutput] = "0", "100000"
	if _, ok := e.price(); !ok {
		t.Fatal("the bounds are refused")
	}
	for _, text := range []string{"-1", "100000.5", "abc", "NaN", "Inf"} {
		e.fields[priceReasoning] = text
		if _, ok := e.price(); ok {
			t.Errorf("reasoning %q is taken", text)
		}
	}
	e.fields[priceReasoning] = ""
	e.model = string(make([]byte, maxModelNameBytes+1))
	if _, ok := e.price(); ok {
		t.Fatal("a name of 257 bytes is taken")
	}
	e.model = "   "
	if _, ok := e.price(); ok {
		t.Fatal("a blank name is taken")
	}
}

// An agent whose plugin does not take prices is said not to when the user edits one, and Core is
// not asked; a refused price stays in the form with the reason.
func TestPricesThePluginRefusesAreNotSent(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageUsage)
	m.openPrices()
	settle(t, m)
	m.choosePricesAgent(betaKey)
	settle(t, m)
	m.editPrice("")
	if m.pricing.prices.edit != nil || m.toaster.Len() != 1 {
		t.Fatalf("form %+v, toasts %d", m.pricing.prices.edit, m.toaster.Len())
	}

	m.choosePricesAgent(alphaKey)
	settle(t, m)
	source.fail["SetPrice"] = refusal("agentUsage.invalidPrice")
	m.editPrice("")
	e := m.pricing.prices.edit
	e.model, e.fields[priceInput], e.fields[priceOutput] = "x", "1", "2"
	m.savePrice()
	settle(t, m)
	if m.pricing.prices.edit == nil || m.pricing.prices.err != "agentUsage.invalidPrice" {
		t.Fatalf("form %+v, err %q", m.pricing.prices.edit, m.pricing.prices.err)
	}
	if want := [2]string{"agentUsage.setPrice", "agentUsage.invalidPrice"}; !slices.Contains(log.failures, want) {
		t.Fatalf("failures %v, want %v", log.failures, want)
	}
}

// Marking a gateway sends it as the user and, once Core keeps the mark, drops the filters of
// models and providers, whose names changed, and reads the usage again.
func TestMarkingAGatewayReadsTheUsageAgain(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.usage.filter.models, m.usage.filter.providers = []string{"openrouter-model"}, []string{"openrouter"}
	version := m.usage.overview.version
	m.markGateway("openrouter", true)
	m.markGateway("openrouter", false)
	settle(t, m)
	if !slices.Equal(m.pricing.settings.Gateways, []string{"openrouter"}) {
		t.Fatalf("gateways %q", m.pricing.settings.Gateways)
	}
	if m.usage.filter.models != nil || m.usage.filter.providers != nil {
		t.Fatalf("filters kept: %q %q", m.usage.filter.models, m.usage.filter.providers)
	}
	if m.usage.overview.version == version {
		t.Fatal("the usage was not read again")
	}
	m.markGateway("openrouter", false)
	settle(t, m)
	if len(m.pricing.settings.Gateways) != 0 {
		t.Fatalf("gateways %q after unmarking", m.pricing.settings.Gateways)
	}
	pricingOf(source, func(p *pricingFake) {
		want := []gatewaySetCall{{"openrouter", true}, {"openrouter", false}}
		if !slices.Equal(p.gatewaySets, want) {
			t.Fatalf("marks sent %+v, want %+v", p.gatewaySets, want)
		}
	})
}

// A mark Core refuses changes nothing and says so in a toast.
func TestARefusedGatewayMarkIsToasted(t *testing.T) {
	source := newFakeSource()
	source.fail["SetGateway"] = refusal("agentUsage.invalidGateway")
	m, _ := startedModel(t, source, PageUsage)
	m.markGateway("a/b", true)
	settle(t, m)
	if len(m.pricing.settings.Gateways) != 0 || m.toaster.Len() != 1 {
		t.Fatalf("gateways %q, toasts %d", m.pricing.settings.Gateways, m.toaster.Len())
	}
}
