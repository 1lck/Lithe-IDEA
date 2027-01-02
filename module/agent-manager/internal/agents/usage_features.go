package agents

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// RefreshRateLimits asks the agent's plugin for its rate limits now. Lithe keeps the answer as the
// agent's latest snapshot and answers it as agentSessions.stats gives it, alerts marked. It runs
// only for a context carrying the origin of a user action (coreapi.WithOrigin) and refuses with
// agentUsage.notDeclared when the plugin does not implement it.
func (c *Client) RefreshRateLimits(ctx context.Context, pluginID, agentID string) (RateSnapshot, error) {
	var out struct {
		RateLimits RateSnapshot `json:"rateLimits"`
	}
	err := c.core.Execute(ctx, "agentUsage.refreshRateLimits", map[string]string{"pluginID": pluginID, "agentID": agentID}, &out)
	return out.RateLimits, err
}

// SetRateAlert sets the alert thresholds of one rate-limit window of an agent, at most four
// percentages from 1 to 100; none removes the alert. Lithe keeps them in the data directory and
// takes them only from a user action, and only for a plugin that declares rateLimitAlerts.
func (c *Client) SetRateAlert(ctx context.Context, pluginID, agentID, window string, thresholds []uint8) error {
	// The thresholds go as numbers: encoding/json writes a []uint8 as base64 text. None goes as
	// an empty list, which removes the alert.
	numbers := make([]int, len(thresholds))
	for i, t := range thresholds {
		numbers[i] = int(t)
	}
	payload := map[string]any{"pluginID": pluginID, "agentID": agentID, "window": window, "thresholds": numbers}
	return c.core.Execute(ctx, "agentUsage.setAlert", payload, nil)
}

// RateLimitHistory answers the readings Lithe kept of the agent's rate-limit windows from sinceMs
// (inclusive) to untilMs (exclusive), each window's oldest first; zero leaves a bound open.
func (c *Client) RateLimitHistory(ctx context.Context, pluginID, agentID string, sinceMs, untilMs int64) ([]RateHistory, error) {
	payload := map[string]any{"pluginID": pluginID, "agentID": agentID}
	if sinceMs > 0 {
		payload["sinceMs"] = sinceMs
	}
	if untilMs > 0 {
		payload["untilMs"] = untilMs
	}
	var out struct {
		Windows []RateHistory `json:"windows"`
	}
	err := c.core.Execute(ctx, "agentUsage.rateLimitHistory", payload, &out)
	return out.Windows, err
}

// UsageSettings is what the user set for usage, as agentUsage.read answers it: the currency costs
// are shown in (empty for US dollars), every exchange rate a plugin reported, the providers marked
// as gateways, and the prices and alerts of each installed agent with any.
type UsageSettings struct {
	Currency      string         `json:"currency,omitempty"`
	ExchangeRates []ExchangeRate `json:"exchangeRates"`
	// Gateways are the providers, as calls record them, whose calls count under the provider the
	// model ID names before its first "/", in order.
	Gateways []string `json:"gateways"`
	// ModelAliases map custom or requested model names to standard model IDs, sorted by Requested.
	ModelAliases []ModelAlias `json:"modelAliases,omitempty"`
	// Catalog lists the canonical models and official display names parsed from models.dev.
	Catalog []CatalogModel       `json:"catalog,omitempty"`
	Agents  []AgentUsageSettings `json:"agents"`
}

// ModelAlias maps a custom or requested model name (such as "group/astra") to the standard model
// ID it runs as.
type ModelAlias struct {
	Requested string `json:"requested"`
	Model     string `json:"model"`
}

// CatalogModel is a canonical model from models.dev: its standard ID and official display name.
type CatalogModel = sessions.ModelInfo

// ExchangeRate is the last rate of a currency a plugin reported: units of it per US dollar, when
// Lithe received it and the agent whose plugin gave it.
type ExchangeRate struct {
	Currency string  `json:"currency"`
	PerUSD   float64 `json:"perUSD"`
	AtMs     int64   `json:"atMs"`
	PluginID string  `json:"pluginID"`
	AgentID  string  `json:"agentID"`
}

// AgentUsageSettings is what the user set for one agent: the prices of its models and the alerts
// on its rate-limit windows.
type AgentUsageSettings struct {
	PluginID string        `json:"pluginID"`
	AgentID  string        `json:"agentID"`
	Prices   []ModelPrice  `json:"prices"`
	Alerts   []WindowAlert `json:"alerts"`
}

// ModelPrice is the price the user set for one model, in US dollars per million tokens. Input and
// output are always there. Without a cache price Lithe charges cache tokens at the input price and
// marks the cost approximate; without a reasoning price reasoning is charged as output.
type ModelPrice struct {
	Model string `json:"model"`
	Price
}

// WindowAlert is the thresholds the user set on one rate-limit window.
type WindowAlert struct {
	Window     string  `json:"window"`
	Thresholds []uint8 `json:"thresholds"`
}

// ReadUsage answers what the user set for usage. It needs the data directory of
// agentSessions.configure.
func (c *Client) ReadUsage(ctx context.Context) (UsageSettings, error) {
	var out UsageSettings
	err := c.core.Execute(ctx, "agentUsage.read", map[string]any{}, &out)
	return out, err
}

// SetPrice sets the price of one model for the agent's calls, or with price nil removes it. Costs
// change at once. The plugin must declare
// customPrices.
func (c *Client) SetPrice(ctx context.Context, pluginID, agentID, model string, price *Price) error {
	payload := map[string]any{"pluginID": pluginID, "agentID": agentID, "model": model, "price": price}
	return c.core.Execute(ctx, "agentUsage.setPrice", payload, nil)
}

// SetCurrency chooses the currency costs are shown in: a code with a kept rate, or empty for US
// dollars.
func (c *Client) SetCurrency(ctx context.Context, currency string) error {
	var code any
	if currency != "" {
		code = currency
	}
	return c.core.Execute(ctx, "agentUsage.setCurrency", map[string]any{"currency": code}, nil)
}

// SetGateway marks provider as a gateway, or unmarks it. Calls through a gateway count under the
// provider the model ID names before its first "/", with the rest as the model; every statistic
// changes at once.
func (c *Client) SetGateway(ctx context.Context, provider string, gateway bool) error {
	return c.core.Execute(ctx, "agentUsage.setGateway", map[string]any{"provider": provider, "gateway": gateway}, nil)
}

// SetModelAlias maps requested to the standard model ID model, or removes the mapping when model is
// empty. Calls matching requested keep it as RequestedModel and count under model; every statistic
// and cost changes at once.
func (c *Client) SetModelAlias(ctx context.Context, requested, model string) error {
	var target any
	if model != "" {
		target = model
	}
	return c.core.Execute(ctx, "agentUsage.setModelAlias", map[string]any{"requested": requested, "model": target}, nil)
}

// RefreshExchangeRates asks the agent's plugin for the rates of currencies, 1 to 32 ISO 4217 codes
// other than USD, and answers every rate Lithe keeps. The plugin must declare
// exchangeRates.
func (c *Client) RefreshExchangeRates(ctx context.Context, pluginID, agentID string, currencies []string) ([]ExchangeRate, error) {
	var out struct {
		ExchangeRates []ExchangeRate `json:"exchangeRates"`
	}
	payload := map[string]any{"pluginID": pluginID, "agentID": agentID, "currencies": currencies}
	err := c.core.Execute(ctx, "agentUsage.refreshExchangeRates", payload, &out)
	return out.ExchangeRates, err
}
