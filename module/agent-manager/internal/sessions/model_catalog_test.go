package sessions

import (
	"testing"
)

func TestModelCatalogResolutionAndFormatting(t *testing.T) {
	const raw = `{
		"openai": {"models": {
			"gpt-5.4": {"name": "GPT-5.4", "cost": {"input": 2.5, "output": 15}},
			"gpt-6.3-astra": {"name": "GPT-6.3 Astra", "cost": {"input": 2.0, "output": 12}}
		}},
		"anthropic": {"models": {
			"claude-sonnet-4-6": {"name": "Claude Sonnet 4.6", "cost": {"input": 3, "output": 15}}
		}},
		"deepseek": {"models": {
			"deepseek-v4.1-flash": {"name": "DeepSeek V4.1 Flash"}
		}},
		"reseller": {"models": {
			"openai/gpt-5.4": {"name": "Reseller GPT 5.4", "canonical_model_id": "openai/gpt-5.4", "cost": {"input": 3, "output": 18}}
		}}
	}`
	prices := readPrices(t, raw)
	cat := prices.Catalog()
	if cat == nil {
		t.Fatal("expected non-nil catalog")
	}

	for _, tc := range []struct {
		in           string
		wantOfficial string
		wantID       string
	}{
		{"gpt-5.4", "GPT-5.4", "gpt-5.4"},
		{"openrouter/openai/gpt-5.4-high", "GPT-5.4", "gpt-5.4"},
		{"gpt-5.4-2026-08-07", "GPT-5.4", "gpt-5.4"},
		{"GPT-6.3 Astra", "GPT-6.3 Astra", "gpt-6.3-astra"},
		{"us.anthropic.claude-sonnet-4-6-20260501[1m]", "Claude Sonnet 4.6", "claude-sonnet-4-6"},
		{"claude-sonnet-4.6@500k", "Claude Sonnet 4.6", "claude-sonnet-4-6"},
		{"deepseek-v4p1-flash-260910", "DeepSeek V4.1 Flash", "deepseek-v4.1-flash"},
		{"group/unknown", "group/unknown", "group/unknown"},
	} {
		if got := cat.Format(tc.in, false); got != tc.wantOfficial {
			t.Errorf("Format(%q, official) = %q, want %q", tc.in, got, tc.wantOfficial)
		}
		if got := cat.Format(tc.in, true); got != tc.wantID {
			t.Errorf("Format(%q, id) = %q, want %q", tc.in, got, tc.wantID)
		}
	}

	if info, ok := cat.MatchProviderModel("group/astra", "GPT-6.3 Astra", ""); !ok || info.ID != "gpt-6.3-astra" || info.Name != "GPT-6.3 Astra" {
		t.Fatalf("MatchProviderModel by displayName = (%+v, %v)", info, ok)
	}
	if price := prices.find("agent", "", "us.anthropic.claude-sonnet-4-6-20260501[1m]"); price == nil || price.Input != 3 {
		t.Fatalf("normalized price lookup failed: %+v", price)
	}
}

func TestModelAliasesPreserveRequestedAndPriceMappedModel(t *testing.T) {
	f := newFixture(t)
	n := uint64(1_000_000)
	f.sync(f.file("a.jsonl",
		sessionLine("s", "/w", 1),
		line{Type: "call", Key: "c1", At: ptr(int64(1)), Model: "group/astra", Input: &n, Output: &n}.String(),
		line{Type: "call", Key: "c2", At: ptr(int64(2)), Requested: "custom-req", Model: "group/astra", Input: &n, Output: &n}.String(),
	))

	// Before alias: model is group/astra, requested is empty on c1.
	before := f.calls(CallFilter{})
	expect(t, "before c1 model", before[0].Call.Model, "group/astra")
	expect(t, "before c1 requested", before[0].Call.RequestedModel, "")

	f.SetModelAliases(map[string]string{"group/astra": "gpt-6.3-astra"})

	after := f.calls(CallFilter{})
	expect(t, "after c1 model", after[0].Call.Model, "gpt-6.3-astra")
	expect(t, "after c1 requested", after[0].Call.RequestedModel, "group/astra")
	expect(t, "after c2 model", after[1].Call.Model, "gpt-6.3-astra")
	expect(t, "after c2 requested preserved", after[1].Call.RequestedModel, "custom-req")

	prices := readPrices(t, `{"openai":{"models":{"gpt-6.3-astra":{"name":"GPT-6.3 Astra","cost":{"input":2,"output":10}}}}}`)
	cost, ok := prices.CostOf(after[0])
	if !ok || cost.USD != 12 {
		t.Fatalf("CostOf aliased call = (%+v, %v), want $12", cost, ok)
	}
}

func TestModelAliasesInvalidateOverviewCache(t *testing.T) {
	f := newFixture(t)
	n := uint64(1000)
	day := int64(24 * 60 * 60 * 1000)
	f.sync(f.file("a.jsonl", sessionLine("s", "/w", day), line{Type: "call", Key: "c1", At: ptr(day), Model: "group/astra", Input: &n, Output: &n}.String()))

	q := OverviewQuery{
		Split:    ByModel,
		Calendar: &Calendar{TodayMs: day * 3},
	}
	first := f.overview(q)
	expect(t, "first model group", first.Groups[0].Key.Model, "group/astra")

	f.SetModelAliases(map[string]string{"group/astra": "gpt-6.3-astra"})
	second := f.overview(q)
	expect(t, "aliased model group", second.Groups[0].Key.Model, "gpt-6.3-astra")
}
