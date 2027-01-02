package agents

import (
	"context"
	"slices"
	"testing"
)

// Refreshing the allowance names the agent and decodes the snapshot Core kept, with the alert of
// each window and the threshold its use reached.
func TestRefreshRateLimitsDecodesTheSnapshotWithItsAlerts(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.refreshRateLimits": `{"rateLimits": {
		"pluginID": "dev.lithe.test.agent", "agentID": "sample", "atMs": 1764806400000, "plan": "Team",
		"windows": [
			{"id": "primary", "usedPercent": 57, "windowMinutes": 300, "resetsAtMs": 1764817200000, "alert": {"thresholds": [50, 90], "reached": 50}},
			{"id": "secondary", "usedPercent": 18, "windowMinutes": 10080}
		]}}`}}
	got, err := NewClient(core).RefreshRateLimits(context.Background(), "dev.lithe.test.agent", "sample")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agentID":"sample","pluginID":"dev.lithe.test.agent"}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	if got.AgentID != "sample" || got.AtMs != 1764806400000 || got.Plan != "Team" || len(got.Windows) != 2 {
		t.Fatalf("snapshot = %+v", got)
	}
	alert := got.Windows[0].Alert
	if alert == nil || !slices.Equal(alert.Thresholds, []uint8{50, 90}) || alert.Reached != 50 {
		t.Fatalf("alert = %+v", alert)
	}
	if got.Windows[1].Alert != nil {
		t.Fatalf("a window without alerts has %+v", got.Windows[1].Alert)
	}
}

// The thresholds go to Core as numbers, not as the base64 text encoding/json writes for a []uint8,
// and removing an alert sends an empty list.
func TestSetRateAlertSendsTheThresholdsAsNumbers(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.setAlert": `{}`}}
	client := NewClient(core)
	if err := client.SetRateAlert(context.Background(), "dev.lithe.test.agent", "sample", "primary", []uint8{50, 90}); err != nil {
		t.Fatal(err)
	}
	if err := client.SetRateAlert(context.Background(), "dev.lithe.test.agent", "sample", "primary", nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"agentID":"sample","pluginID":"dev.lithe.test.agent","thresholds":[50,90],"window":"primary"}`,
		`{"agentID":"sample","pluginID":"dev.lithe.test.agent","thresholds":[],"window":"primary"}`,
	}
	if !slices.Equal(core.payloads, want) {
		t.Fatalf("payloads = %v\nwant       %v", core.payloads, want)
	}
}

// The history leaves out a bound that is zero and decodes each window's points.
func TestRateLimitHistoryLeavesOpenBoundsOut(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.rateLimitHistory": `{"windows": [
		{"window": "primary", "label": "5h", "windowMinutes": 300, "points": [
			{"atMs": 1764806400000, "usedPercent": 12.5, "resetsAtMs": 1764817200000},
			{"atMs": 1764806700000, "usedPercent": 20}
		]}]}`}}
	got, err := NewClient(core).RateLimitHistory(context.Background(), "dev.lithe.test.agent", "sample", 1764806000000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agentID":"sample","pluginID":"dev.lithe.test.agent","sinceMs":1764806000000}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	if len(got) != 1 || got[0].Window != "primary" || got[0].Label != "5h" || got[0].WindowMinutes != 300 || len(got[0].Points) != 2 {
		t.Fatalf("history = %+v", got)
	}
	if p := got[0].Points[0]; p.AtMs != 1764806400000 || p.UsedPercent != 12.5 || p.ResetsAtMs != 1764817200000 {
		t.Fatalf("first point = %+v", p)
	}
}

// The read decodes the currency, the rates and each agent's prices, whose prices sit beside the
// model's name.
func TestReadUsageDecodesThePrices(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.read": `{"currency": "CNY",
		"exchangeRates": [{"currency": "CNY", "perUSD": 7.2, "atMs": 1764806400000, "pluginID": "dev.lithe.test.agent", "agentID": "sample"}],
		"agents": [{"pluginID": "dev.lithe.test.agent", "agentID": "sample",
			"prices": [{"model": "m1", "input": 3, "output": 15, "cacheRead": 0.3}],
			"alerts": [{"window": "primary", "thresholds": [50, 90]}]}]}`}}
	got, err := NewClient(core).ReadUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if core.payloads[0] != `{}` {
		t.Fatalf("payload = %s", core.payloads[0])
	}
	if got.Currency != "CNY" || len(got.ExchangeRates) != 1 || got.ExchangeRates[0].PerUSD != 7.2 || got.ExchangeRates[0].AgentID != "sample" {
		t.Fatalf("settings = %+v", got)
	}
	agent := got.Agents[0]
	price := agent.Prices[0]
	if price.Model != "m1" || price.Input != 3 || price.Output != 15 || price.CacheRead == nil || *price.CacheRead != 0.3 || price.CacheWrite != nil {
		t.Fatalf("price = %+v", price)
	}
	if !slices.Equal(agent.Alerts[0].Thresholds, []uint8{50, 90}) {
		t.Fatalf("alerts = %+v", agent.Alerts)
	}
}

// A price goes with the optional prices it has, and removing one sends null; US dollars are sent as
// no currency.
func TestPriceAndCurrencyPayloads(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.setPrice": `{}`, "agentUsage.setCurrency": `{}`}}
	client := NewClient(core)
	reasoning := 20.0
	if err := client.SetPrice(context.Background(), "dev.lithe.test.agent", "sample", "m1", &Price{Input: 3, Output: 15, Reasoning: &reasoning}); err != nil {
		t.Fatal(err)
	}
	if err := client.SetPrice(context.Background(), "dev.lithe.test.agent", "sample", "m1", nil); err != nil {
		t.Fatal(err)
	}
	if err := client.SetCurrency(context.Background(), "EUR"); err != nil {
		t.Fatal(err)
	}
	if err := client.SetCurrency(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"agentID":"sample","model":"m1","pluginID":"dev.lithe.test.agent","price":{"input":3,"output":15,"reasoning":20}}`,
		`{"agentID":"sample","model":"m1","pluginID":"dev.lithe.test.agent","price":null}`,
		`{"currency":"EUR"}`,
		`{"currency":null}`,
	}
	if !slices.Equal(core.payloads, want) {
		t.Fatalf("payloads = %v\nwant       %v", core.payloads, want)
	}
}

// Marking a gateway names the provider and says whether it is one.
func TestSetGatewayPayload(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.setGateway": `{}`}}
	client := NewClient(core)
	if err := client.SetGateway(context.Background(), "openrouter", true); err != nil {
		t.Fatal(err)
	}
	if err := client.SetGateway(context.Background(), "openrouter", false); err != nil {
		t.Fatal(err)
	}
	want := []string{`{"gateway":true,"provider":"openrouter"}`, `{"gateway":false,"provider":"openrouter"}`}
	if !slices.Equal(core.payloads, want) {
		t.Fatalf("payloads = %v\nwant       %v", core.payloads, want)
	}
}

func TestSetModelAliasPayload(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.setModelAlias": `{}`}}
	client := NewClient(core)
	if err := client.SetModelAlias(context.Background(), "group/astra", "gpt-6.3-astra"); err != nil {
		t.Fatal(err)
	}
	if err := client.SetModelAlias(context.Background(), "group/astra", ""); err != nil {
		t.Fatal(err)
	}
	want := []string{`{"model":"gpt-6.3-astra","requested":"group/astra"}`, `{"model":null,"requested":"group/astra"}`}
	if !slices.Equal(core.payloads, want) {
		t.Fatalf("payloads = %v\nwant       %v", core.payloads, want)
	}
}

// Asking for rates names the currencies and answers every rate Core keeps.
func TestRefreshExchangeRatesAnswersTheKeptRates(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentUsage.refreshExchangeRates": `{"exchangeRates": [
		{"currency": "CNY", "perUSD": 7.2, "atMs": 1764806400000, "pluginID": "dev.lithe.test.agent", "agentID": "sample"},
		{"currency": "EUR", "perUSD": 0.9, "atMs": 1764806400000, "pluginID": "dev.lithe.test.agent", "agentID": "sample"}]}`}}
	got, err := NewClient(core).RefreshExchangeRates(context.Background(), "dev.lithe.test.agent", "sample", []string{"CNY", "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agentID":"sample","currencies":["CNY","EUR"],"pluginID":"dev.lithe.test.agent"}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	if len(got) != 2 || got[1].Currency != "EUR" || got[1].PerUSD != 0.9 {
		t.Fatalf("rates = %+v", got)
	}
}
