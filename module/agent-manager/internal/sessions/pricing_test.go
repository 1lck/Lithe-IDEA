package sessions

import (
	"math"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

func readPrices(t *testing.T, table string) *PriceTable {
	t.Helper()
	prices, err := ReadPrices([]byte(table))
	if err != nil {
		t.Fatal(err)
	}
	return prices
}

const testPrices = `{
	"openai": {"models": {
		"gpt-5.1": {"cost": {"input": 1, "output": 10, "cache_read": 0.1}},
		"tiered": {"cost": {"input": 1, "output": 2, "context_over_200k": {"input": 3, "output": 4},
			"tiers": [{"input": 5, "output": 6, "tier": {"type": "context", "size": 500000}}, {"input": 9, "output": 9, "tier": {"type": "speed", "size": 1}}]}}
	}},
	"anthropic": {"models": {"claude": {"cost": {"input": 3, "output": 15, "reasoning": 20, "cache_read": 0.3, "cache_write": 4}}}},
	"reseller": {"models": {
		"openai/gpt-5.1": {"cost": {"input": 2, "output": 20}},
		"shared": {"cost": {"input": 7, "output": 7}}, "disputed": {"cost": {"input": 7, "output": 7}},
		"alias": {"canonical_model_id": "reseller/Canonical-1.0", "cost": {"input": 8, "output": 8}}
	}},
	"second": {"models": {"x/shared": {"cost": {"input": 7, "output": 7}}, "disputed": {"cost": {"input": 6, "output": 7}}, "alias": {"cost": {"input": 1, "output": 1}}}},
	"odd": {"models": {"negative": {"cost": {"input": -1, "output": 1}}, "half": {"cost": {"input": 1}}, "text": {"cost": {"input": "1", "output": 1}}, "none": {}, "string": "x"}},
	"empty": {}, "wrong": 3
}`

func TestPricesAreFoundByTheNamesCallersUse(t *testing.T) {
	prices := readPrices(t, testPrices)
	expect(t, "models", prices.Models(), 10)
	for _, test := range []struct {
		provider, model string
		input           float64
	}{
		{"openai", "gpt-5.1", 1},
		{"reseller", "openai/gpt-5.1", 2},
		{"reseller", "gpt-5.1", 2},
		// The maker counts before a reseller, and a provider the table does not know is none.
		{"", "gpt-5.1", 1},
		{"my-proxy", "gpt-5.1", 1},
		{"", "openrouter/openai/GPT-5-1-high", 1},
		{"openai", "gpt-5.1:free", 1},
		{"openai", "gpt-5.1(preview)", 1},
		{"", "shared", 7},
		{"", "canonical-1.0", 8},
		{"", "alias", 8},
		{"", "disputed", -1},
		{"openai", "claude", -1},
		{"odd", "negative", -1},
		{"", "half", -1},
		{"", "text", -1},
		{"", "", -1},
		{"", "/", -1},
	} {
		input := -1.0
		if price := prices.find("agent", test.provider, test.model); price != nil {
			input = price.Input
		}
		if input != test.input {
			t.Errorf("%q of %q costs %v, want %v", test.model, test.provider, input, test.input)
		}
	}
}

func TestCosts(t *testing.T) {
	prices := readPrices(t, testPrices)
	n := func(count uint64) *uint64 { return &count }
	for _, test := range []struct {
		model  string
		tokens Tokens
		cost   Cost
	}{
		{"claude", Tokens{Input: n(1000), Output: n(100)}, Cost{0.0045, false}},
		{"claude", Tokens{Input: n(1000), Output: n(100), CacheRead: n(1000), CacheWrite5m: n(1000)}, Cost{0.0088, false}},
		{"claude", Tokens{Input: n(1000), Output: n(100), Reasoning: n(40)}, Cost{0.0047, false}},
		// The table has one price for cache writes, and none at all for some models.
		{"claude", Tokens{Input: n(0), Output: n(0), CacheWrite1h: n(1000)}, Cost{0.004, true}},
		{"gpt-5.1", Tokens{Input: n(0), Output: n(0), CacheWrite5m: n(1000)}, Cost{0.001, true}},
		{"gpt-5.1", Tokens{Input: n(1000), Output: n(100), Reasoning: n(40)}, Cost{0.002, false}},
		{"tiered", Tokens{Input: n(200_000), Output: n(0)}, Cost{0.2, false}},
		{"tiered", Tokens{Input: n(1), Output: n(0), CacheRead: n(200_000)}, Cost{0.600003, true}},
		{"tiered", Tokens{Input: n(500_001), Output: n(0)}, Cost{2.500005, false}},
	} {
		cost, ok := prices.CostOf(CallEntry{Call: CallRecord{Model: test.model, Tokens: test.tokens}})
		if !ok || math.Abs(cost.USD-test.cost.USD) > 1e-12 || cost.Approximate != test.cost.Approximate {
			t.Errorf("%s costs %+v, want %+v", test.model, cost, test.cost)
		}
	}
	for _, call := range []CallRecord{{Model: "claude", Tokens: Tokens{Input: n(1)}}, {Model: "claude", Tokens: Tokens{Output: n(1)}}, {Tokens: Tokens{Input: n(1), Output: n(1)}}} {
		if cost, ok := prices.CostOf(CallEntry{Call: call}); ok {
			t.Errorf("%+v costs %+v", call, cost)
		}
	}
}

func TestThePricesOfTheUserComeFirst(t *testing.T) {
	n := uint64(1_000_000)
	entry := CallEntry{Agent: "a", Call: CallRecord{Provider: "openai", RequestedModel: "gpt-5.1", Tokens: Tokens{Input: &n, Output: &n}}}
	custom := map[string]map[string]Rates{"a": {"gpt-5.1": {Input: 100, Output: 200}}}
	for _, table := range []*PriceTable{nil, readPrices(t, testPrices)} {
		if cost, ok := table.WithCustom(custom).CostOf(entry); !ok || cost.USD != 300 {
			t.Errorf("cost %+v, %v", cost, ok)
		}
	}
	entry.Agent = "b"
	if cost, _ := readPrices(t, testPrices).WithCustom(custom).CostOf(entry); cost.USD != 11 {
		t.Errorf("the calls of another agent cost %+v", cost)
	}
	if table := (*PriceTable)(nil).WithCustom(nil); table != nil {
		t.Error("no prices make a table")
	}
}

func TestUnreadablePriceTables(t *testing.T) {
	for table, code := range map[string]coreapi.ErrorCode{"": coreapi.CodeParseFailed, "[]": coreapi.CodeParseFailed, "null": coreapi.CodeParseFailed, strings.Repeat(" ", MaxPriceTableBytes+1): coreapi.CodeInvalidRequest} {
		if _, err := ReadPrices([]byte(table)); !hasCode(err, code) {
			t.Errorf("%.10q: %v", table, err)
		}
	}
}
