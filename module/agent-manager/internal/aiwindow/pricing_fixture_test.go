package aiwindow

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// pricingFake is the usage settings part of fakeSource: what Core keeps of the currency, the
// exchange rates and the prices, what a plugin answers when asked for rates, and every request the
// window made.
type pricingFake struct {
	settings agents.UsageSettings
	// rates is what a plugin answers when asked for exchange rates, by currency.
	rates map[string]float64

	usageReads    int
	priceSets     []priceSetCall
	currencySets  []string
	gatewaySets   []gatewaySetCall
	aliasSets     []agents.ModelAlias
	rateRefreshes []rateRefreshCall
}

type gatewaySetCall struct {
	provider string
	gateway  bool
}

type priceSetCall struct {
	agent, model string
	price        *agents.Price
}

type rateRefreshCall struct {
	agent      string
	currencies []string
}

// ReadUsage answers what Core keeps.
func (f *fakeSource) ReadUsage(ctx context.Context) (agents.UsageSettings, error) {
	if err := f.held(ctx, "ReadUsage"); err != nil {
		return agents.UsageSettings{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pricingFake.usageReads++
	if err := f.failure("ReadUsage"); err != nil {
		return agents.UsageSettings{}, err
	}
	settings := f.pricingFake.settings
	settings.ExchangeRates = slices.Clone(settings.ExchangeRates)
	settings.Gateways = slices.Clone(settings.Gateways)
	settings.ModelAliases = slices.Clone(settings.ModelAliases)
	settings.Catalog = slices.Clone(settings.Catalog)
	settings.Agents = slices.Clone(settings.Agents)
	return settings, nil
}

// SetPrice keeps the price of the agent's model, or removes it when price is nil, as Core does.
func (f *fakeSource) SetPrice(ctx context.Context, pluginID, agentID, model string, price *agents.Price) error {
	if err := userOnly(ctx); err != nil {
		return err
	}
	if err := f.held(ctx, "SetPrice"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pricingFake.priceSets = append(f.pricingFake.priceSets, priceSetCall{pluginID + "/" + agentID, model, price})
	if err := f.failure("SetPrice"); err != nil {
		return err
	}
	f.pricingFake.settings.Agents = withPrice(f.pricingFake.settings.Agents, pluginID, agentID, model, price)
	return nil
}

// SetCurrency keeps the currency, which needs a rate Core keeps; "" is US dollars.
func (f *fakeSource) SetCurrency(ctx context.Context, currency string) error {
	if err := userOnly(ctx); err != nil {
		return err
	}
	if err := f.held(ctx, "SetCurrency"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pricingFake.currencySets = append(f.pricingFake.currencySets, currency)
	if err := f.failure("SetCurrency"); err != nil {
		return err
	}
	f.pricingFake.settings.Currency = currency
	return nil
}

// SetGateway marks or unmarks the provider as a gateway, as Core does.
func (f *fakeSource) SetGateway(ctx context.Context, provider string, gateway bool) error {
	if err := userOnly(ctx); err != nil {
		return err
	}
	if err := f.held(ctx, "SetGateway"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pricingFake.gatewaySets = append(f.pricingFake.gatewaySets, gatewaySetCall{provider, gateway})
	if err := f.failure("SetGateway"); err != nil {
		return err
	}
	gateways := slices.DeleteFunc(slices.Clone(f.pricingFake.settings.Gateways), func(name string) bool { return name == provider })
	if gateway {
		gateways = append(gateways, provider)
		slices.Sort(gateways)
	}
	f.pricingFake.settings.Gateways = gateways
	return nil
}

// SetModelAlias maps requested to model, or removes the mapping when model is empty, as Core does.
func (f *fakeSource) SetModelAlias(ctx context.Context, requested, model string) error {
	if err := userOnly(ctx); err != nil {
		return err
	}
	if err := f.held(ctx, "SetModelAlias"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pricingFake.aliasSets = append(f.pricingFake.aliasSets, agents.ModelAlias{Requested: requested, Model: model})
	if err := f.failure("SetModelAlias"); err != nil {
		return err
	}
	aliases := slices.DeleteFunc(slices.Clone(f.pricingFake.settings.ModelAliases), func(a agents.ModelAlias) bool { return a.Requested == requested })
	if model != "" {
		aliases = append(aliases, agents.ModelAlias{Requested: requested, Model: model})
		slices.SortFunc(aliases, func(a, b agents.ModelAlias) int {
			if a.Requested < b.Requested {
				return -1
			}
			if a.Requested > b.Requested {
				return 1
			}
			return 0
		})
	}
	f.pricingFake.settings.ModelAliases = aliases
	return nil
}

// RefreshExchangeRates answers the rates the plugin reports of currencies and keeps them, as Core
// does: every rate it keeps, those of other currencies included.
func (f *fakeSource) RefreshExchangeRates(ctx context.Context, pluginID, agentID string, currencies []string) ([]agents.ExchangeRate, error) {
	if err := userOnly(ctx); err != nil {
		return nil, err
	}
	if err := f.held(ctx, "RefreshExchangeRates"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pricingFake.rateRefreshes = append(f.pricingFake.rateRefreshes, rateRefreshCall{pluginID + "/" + agentID, slices.Clone(currencies)})
	if err := f.failure("RefreshExchangeRates"); err != nil {
		return nil, err
	}
	kept := slices.Clone(f.pricingFake.settings.ExchangeRates)
	for _, code := range currencies {
		perUSD, ok := f.pricingFake.rates[code]
		if !ok {
			continue
		}
		kept = slices.DeleteFunc(kept, func(r agents.ExchangeRate) bool { return r.Currency == code })
		kept = append(kept, agents.ExchangeRate{Currency: code, PerUSD: perUSD, AtMs: testNow.UnixMilli(), PluginID: pluginID, AgentID: agentID})
	}
	f.pricingFake.settings.ExchangeRates = kept
	return slices.Clone(kept), nil
}
