package aiwindow

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/app"
)

func paintedWindowOver(t *testing.T, source Source, page Page) (*window, *app.Driver) {
	t.Helper()
	w, _ := openScenarioOver(t, source, i18n.English, false, page)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	paint(t, driver)
	return w, driver
}

func TestModelDisplayModeToggleAndPersistence(t *testing.T) {
	source := newFakeSource()
	source.pricingFake.settings.Catalog = []agents.CatalogModel{
		{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"},
	}
	source.calls = []agents.CallRow{{
		Agent: alphaKey,
		Call: agents.CallRecord{
			Key: "c1", SessionID: "s1", StartedAtMs: testNow.UnixMilli(),
			RequestedModel: "group/astra", Model: "gpt-6.3-astra",
			Tokens: agents.CallTokens{Input: tokens(100), Output: tokens(20)},
		},
		Cost: &agents.CallCost{USD: 0.05},
	}}

	w, driver := paintedWindowOver(t, source, PageUsage)
	w.model.showUsageTab(usageRequests)
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	// Default mode displays the official name under Served while keeping the custom Requested name.
	if !paints(driver, "GPT-6.3 Astra") {
		t.Fatalf("official display name not painted; texts=%v", paintedTexts(driver))
	}
	if !paints(driver, "group/astra") {
		t.Fatalf("requested model not painted; texts=%v", paintedTexts(driver))
	}

	// Click the Standard ID toggle to switch actual models to canonical IDs.
	idHit := mustHit(t, driver, i18n.Shared(w.lang, "desktop.aiWindow.usage.modelNameID"))
	if err := driver.Click(idHit.Bounds.X+idHit.Bounds.Width/2, idHit.Bounds.Y+idHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)

	if !w.model.usage.showModelID {
		t.Fatal("showModelID did not turn on")
	}
	if !paints(driver, "gpt-6.3-astra") {
		t.Fatalf("standard ID not painted after toggle; texts=%v", paintedTexts(driver))
	}
	if !paints(driver, "group/astra") {
		t.Fatalf("requested model disappeared after toggle; texts=%v", paintedTexts(driver))
	}

	// Layout persists ShowModelID and restores it cleanly.
	kept := w.model.keptUsageLayout()
	if !kept.ShowModelID {
		t.Fatal("keptUsageLayout did not persist ShowModelID")
	}
	w.model.restoreUsageLayout(usageLayout{})
	if w.model.usage.showModelID {
		t.Fatal("default layout did not reset ShowModelID")
	}
	w.model.restoreUsageLayout(kept)
	if !w.model.usage.showModelID {
		t.Fatal("restoreUsageLayout did not restore ShowModelID")
	}
}

func TestAutoDetectModelAliasMetadataAndProbe(t *testing.T) {
	newModelWithKeys := func(t *testing.T, source *fakeSource, keys *credentials.ProviderKeyStore) *Model {
		t.Helper()
		log := &hostLog{}
		opts := testOptions(source, log)
		opts.ProviderKeys = keys
		m := newModel(opts, PageUsage, func() {})
		t.Cleanup(func() {
			m.close()
			m.running.Wait()
		})
		return m
	}

	t.Run("matches /v1/models metadata first without probing", func(t *testing.T) {
		origFetch, origProbe := fetchProviderModelsFn, probeServedModelFn
		t.Cleanup(func() { fetchProviderModelsFn, probeServedModelFn = origFetch, origProbe })

		probed := false
		fetchProviderModelsFn = func(_ context.Context, _, _, _ string, _ bool) (ai.ProviderModels, error) {
			return ai.ProviderModels{
				Result: ai.ProbeOutcome{Category: "ok"},
				Models: []ai.ProbedProviderModel{
					{ID: "group/astra", Name: "GPT-6.3 Astra", CanonicalID: "openai/gpt-6.3-astra"},
				},
			}, nil
		}
		probeServedModelFn = func(_ context.Context, _, _, _, _ string, _ bool) (ai.ProbeOutcome, error) {
			probed = true
			return ai.ProbeOutcome{Category: "ok", ServedModel: "should-not-run"}, nil
		}

		source := newFakeSource()
		source.pricingFake.settings.Catalog = []agents.CatalogModel{
			{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"},
		}
		keys := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "keys.json"), nil, credentials.ProviderKeyStorageFile)
		if err := keys.Set(t.Context(), "codez", "acct-1", "sk-test"); err != nil {
			t.Fatal(err)
		}

		m := newModelWithKeys(t, source, keys)
		m.globalProviders.providers = []agents.GlobalProvider{{
			ID: "codez", Name: "Codez", BaseURL: "https://codez.example/v1", Protocol: agents.WireProtocolResponses,
			Accounts: []agents.GlobalAccount{{ID: "acct-1"}}, ActiveAccount: "acct-1",
			Models: []agents.GlobalModel{{ID: "group/astra"}},
		}}
		m.loadPricing()
		settle(t, m)

		m.autoDetectModelAlias("group/astra")
		settle(t, m)

		if probed {
			t.Fatal("expected metadata match to skip inference probe")
		}
		if len(source.pricingFake.aliasSets) != 1 || source.pricingFake.aliasSets[0] != (agents.ModelAlias{Requested: "group/astra", Model: "gpt-6.3-astra"}) {
			t.Fatalf("aliasSets = %+v", source.pricingFake.aliasSets)
		}
	})

	t.Run("falls back to single lightweight probe when /v1/models has no metadata", func(t *testing.T) {
		origFetch, origProbe := fetchProviderModelsFn, probeServedModelFn
		t.Cleanup(func() { fetchProviderModelsFn, probeServedModelFn = origFetch, origProbe })

		fetchProviderModelsFn = func(_ context.Context, _, _, _ string, _ bool) (ai.ProviderModels, error) {
			return ai.ProviderModels{
				Result: ai.ProbeOutcome{Category: "ok"},
				Models: []ai.ProbedProviderModel{{ID: "group/astra"}},
			}, nil
		}
		probeServedModelFn = func(_ context.Context, _, _, model, _ string, _ bool) (ai.ProbeOutcome, error) {
			if model != "group/astra" {
				t.Errorf("probed model = %q, want group/astra", model)
			}
			return ai.ProbeOutcome{Category: "ok", ServedModel: "GPT-6.3 Astra"}, nil
		}

		source := newFakeSource()
		source.pricingFake.settings.Catalog = []agents.CatalogModel{
			{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"},
		}
		keys := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "keys.json"), nil, credentials.ProviderKeyStorageFile)
		if err := keys.Set(t.Context(), "codez", "acct-1", "sk-test"); err != nil {
			t.Fatal(err)
		}

		m := newModelWithKeys(t, source, keys)
		m.globalProviders.providers = []agents.GlobalProvider{{
			ID: "codez", Name: "Codez", BaseURL: "https://codez.example/v1", Protocol: agents.WireProtocolResponses,
			Accounts: []agents.GlobalAccount{{ID: "acct-1"}}, ActiveAccount: "acct-1",
			Models: []agents.GlobalModel{{ID: "group/astra"}},
		}}
		m.loadPricing()
		settle(t, m)

		m.autoDetectModelAlias("group/astra")
		settle(t, m)

		if len(source.pricingFake.aliasSets) != 1 || source.pricingFake.aliasSets[0] != (agents.ModelAlias{Requested: "group/astra", Model: "gpt-6.3-astra"}) {
			t.Fatalf("aliasSets = %+v", source.pricingFake.aliasSets)
		}
	})
}

func TestModelMappingDialogTabAndPicker(t *testing.T) {
	source := newFakeSource()
	source.pricingFake.settings.Catalog = []agents.CatalogModel{
		{ID: "claude-opus-4-6", Name: "Claude Opus 4.6"},
		{ID: "gpt-6.3-astra", Name: "GPT-6.3 Astra"},
	}
	source.calls = []agents.CallRow{{
		Agent: alphaKey,
		Call:  agents.CallRecord{Key: "c1", SessionID: "s1", StartedAtMs: testNow.UnixMilli(), Model: "group/astra", Tokens: agents.CallTokens{Input: tokens(10), Output: tokens(5)}},
	}}

	w, driver := paintedWindowOver(t, source, PageUsage)
	settle(t, w.model)
	w.model.openPrices()
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	// Switch to Model mapping tab.
	tabHit := mustHit(t, driver, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTabAliases"))
	if err := driver.Click(tabHit.Bounds.X+tabHit.Bounds.Width/2, tabHit.Bounds.Y+tabHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)

	if !paints(driver, "group/astra") {
		t.Fatalf("unmapped model group/astra not listed; texts=%v", paintedTexts(driver))
	}

	// Open the inline mapping form for group/astra and pick GPT-6.3 Astra from the catalog list.
	w.model.editAlias("group/astra")
	paint(t, driver)
	paint(t, driver)

	pickHit := mustHit(t, driver, "GPT-6.3 Astra gpt-6.3-astra")
	if err := driver.Click(pickHit.Bounds.X+pickHit.Bounds.Width/2, pickHit.Bounds.Y+pickHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)

	saveHit := mustHit(t, driver, i18n.Shared(w.lang, "desktop.aiWindow.save"))
	if err := driver.Click(saveHit.Bounds.X+saveHit.Bounds.Width/2, saveHit.Bounds.Y+saveHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	settle(t, w.model)
	paint(t, driver)

	if !slices.Contains(source.pricingFake.aliasSets, agents.ModelAlias{Requested: "group/astra", Model: "gpt-6.3-astra"}) {
		t.Fatalf("aliasSets = %+v", source.pricingFake.aliasSets)
	}
}

func TestPricesDialogVirtualizesLongListsAndDistinguishesTokenlessCalls(t *testing.T) {
	source := newFakeSource()
	source.pricingFake.settings.Catalog = []agents.CatalogModel{
		{ID: "gemini-4-neon", Name: "Gemini 4 Neon"},
	}
	// Populate 30 distinct models so both the Prices and Model Mapping lists overflow the viewport.
	calls := make([]agents.CallRow, 0, 30)
	for i := range 30 {
		model := "custom/model-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
		if i == 0 {
			model = "gemini-4-neon-medium"
		}
		calls = append(calls, agents.CallRow{
			Agent: alphaKey,
			Call: agents.CallRecord{
				Key: "c" + string(rune('0'+i%10)) + model, SessionID: "s1", StartedAtMs: testNow.UnixMilli() - int64(i)*1000,
				Model:  model,
				Tokens: agents.CallTokens{Input: tokens(100), Output: tokens(20)},
			},
			Cost: &agents.CallCost{USD: 1.5},
		})
	}
	source.calls = calls

	w, driver := paintedWindowOver(t, source, PageUsage)
	w.model.openPrices()
	settle(t, w.model)
	paint(t, driver)
	paint(t, driver)

	// Virtualized list should NOT paint the 30th off-screen model while scrolled at the top.
	lastModel := calls[len(calls)-1].Call.Model
	if paints(driver, lastModel) {
		t.Fatalf("off-screen price row %q was eagerly painted without virtualization", lastModel)
	}
	// The modal footer Close button must remain cleanly clickable and below the list.
	closeHit := mustHit(t, driver, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesClose"))
	if closeHit.Bounds.Y <= 0 || closeHit.Bounds.Height <= 0 {
		t.Fatalf("Close button bounds invalid: %+v", closeHit.Bounds)
	}

	// Switch to Model Mapping tab and verify the 29 unmapped models are also virtualized.
	tabHit := mustHit(t, driver, i18n.Shared(w.lang, "desktop.aiWindow.usage.pricesTabAliases"))
	if err := driver.Click(tabHit.Bounds.X+tabHit.Bounds.Width/2, tabHit.Bounds.Y+tabHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
	if paints(driver, lastModel) {
		t.Fatalf("off-screen unmapped row %q was eagerly painted without virtualization", lastModel)
	}

	// Verify priceSource distinguishes tokenless calls on priced models from genuinely unpriced calls.
	tokenlessPriced := &agents.Summary{Cost: &agents.CostTotal{USD: 295, PricedCalls: 500, UnpricedCalls: 1, NoTokenCalls: 1}}
	line, _ := w.priceSource(tokenlessPriced, agents.Price{}, false)
	if want := i18n.Shared(w.lang, "desktop.aiWindow.usage.priceTable"); line != want {
		t.Fatalf("priceSource(tokenless priced) = %q, want %q", line, want)
	}
	partialPriced := &agents.Summary{Cost: &agents.CostTotal{USD: 13.65, PricedCalls: 10, UnpricedCalls: 25, NoTokenCalls: 0}}
	line, _ = w.priceSource(partialPriced, agents.Price{}, false)
	wantTable := i18n.Shared(w.lang, "desktop.aiWindow.usage.priceTable")
	wantMissing := i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.priceMissing", map[string]string{"count": "25"})
	if line != wantTable+" · "+wantMissing {
		t.Fatalf("priceSource(partial priced) = %q, want %q", line, wantTable+" · "+wantMissing)
	}
}
