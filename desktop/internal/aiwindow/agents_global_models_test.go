package aiwindow

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func multiProviderSampleGlobals() []agents.GlobalProvider {
	base := sampleGlobalProviders()
	// Enrich Team Gateway with multiple models and add a third compatible provider (Moonshot Relay)
	// plus an incompatible Gemini-only provider so multi-provider filtering and two-pane navigation
	// are exercised thoroughly.
	for i := range base {
		if base[i].ID == "lithe-relay" {
			base[i].Models = append(base[i].Models, agents.GlobalModel{
				ID: "o3-mini", Name: "o3-mini", ContextWindow: 200000, Protocol: agents.WireProtocolResponses, Selected: false,
			})
		}
		if base[i].ID == "multi-key-relay" {
			base[i].Models = []agents.GlobalModel{
				{ID: "deepseek-v4.1-flash", Name: "DeepSeek V4.1 Flash", ContextWindow: 1000000, Protocol: agents.WireProtocolChatCompletions, Selected: true},
				{ID: "deepseek-r1", Name: "DeepSeek R1", ContextWindow: 200000, Protocol: agents.WireProtocolChatCompletions, Selected: true},
				{ID: "qwen3-coder", Name: "Qwen3 Coder", ContextWindow: 256000, Protocol: agents.WireProtocolChatCompletions, Selected: true},
			}
		}
	}
	base = append(base,
		agents.GlobalProvider{
			ID:            "moonshot-relay",
			Name:          "Moonshot",
			BaseURL:       "https://moonshot.example.com/v1",
			Protocol:      agents.WireProtocolResponses,
			Icon:          &agents.GlobalIcon{Kind: "builtin", Name: "sparkles"},
			Accounts:      []agents.GlobalAccount{{ID: "primary", Label: "Main"}},
			ActiveAccount: "primary",
			Models: []agents.GlobalModel{
				{ID: "kimi-k2", Name: "Kimi K2", ContextWindow: 256000, Protocol: agents.WireProtocolResponses, Selected: true},
				{ID: "kimi-k2-thinking", Name: "Kimi K2 Thinking", ContextWindow: 256000, Protocol: agents.WireProtocolResponses, Selected: false},
			},
		},
		agents.GlobalProvider{
			ID:       "gemini-direct",
			Name:     "Gemini Direct",
			BaseURL:  "https://gemini.example.com/v1beta",
			Protocol: agents.WireProtocolGeminiGenerateContent,
			Models: []agents.GlobalModel{
				{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", ContextWindow: 1000000, Protocol: agents.WireProtocolGeminiGenerateContent, Selected: true},
			},
		},
	)
	return base
}

// stage3TeamKey is the key the stage-3 fixture keeps for Team Gateway's account in use, so that a
// test can tell which account's key an activation carried to Core.
const stage3TeamKey = "sk-stage3-team-one"

func newAgentsStage3Window(t *testing.T, lang i18n.Language, dark bool) (*window, *fakeSource, *fakeGlobalProviders, *credentials.ProviderKeyStore) {
	t.Helper()
	source := newFakeSource()
	source.mu.Lock()
	alpha := &source.providers.Agents[0]
	alpha.Operations = append(alpha.Operations, agents.ProviderOpSetSetting)
	alpha.Presets = []agents.ProviderPreset{
		{ID: "preset-responses", Name: "Responses", Protocol: "openai-responses", Wire: agents.WireProtocolResponses, KeyVariable: "RELAY_KEY"},
		{ID: "preset-chat", Name: "Chat", Protocol: "openai-chat", Wire: agents.WireProtocolChatCompletions, KeyVariable: "GATEWAY_KEY"},
	}
	alpha.Models = []agents.ListedModel{
		{ID: "alpha-builtin-pro", Name: "Alpha Built-in Pro", Provider: "builtin", ContextWindow: 400000, Shown: true},
		{ID: "alpha-builtin-fast", Name: "Alpha Built-in Fast", Provider: "builtin", ContextWindow: 128000, Shown: true},
	}
	alpha.ActiveGlobalModels = []string{"lithe-relay/gpt-5", "multi-key-relay/deepseek-v4.1-flash", "moonshot-relay/kimi-k2"}
	// Simulate CLI currently pointing at lithe-relay with a drifted endpoint URL so the drift
	// banner shows in Agent details.
	alpha.Model = &agents.CurrentModel{ID: "gpt-5", Source: &agents.ValueSource{Layer: agents.LayerUser}}
	alpha.Provider = &agents.CurrentProvider{ID: "lithe-relay", Name: "Lithe Relay", Source: &agents.ValueSource{Layer: agents.LayerUser}}
	alpha.Providers = append(alpha.Providers, agents.ModelProvider{
		ID: "lithe-relay", Name: "Lithe Relay", BaseURL: "https://old-drifted.example.com/v1", Protocol: "openai-responses",
	})
	alpha.Settings = []agents.AgentSetting{
		{
			ID:          "sandboxMode",
			Label:       "Sandbox mode",
			Description: "Controls CLI filesystem isolation.",
			Kind:        agents.AgentSettingSelect,
			Value:       "workspace-write",
			Options: []agents.ModelOption{
				{ID: "read-only", Name: "Read only"},
				{ID: "workspace-write", Name: "Workspace write"},
			},
			Source: &agents.ValueSource{Layer: agents.LayerUser},
		},
		{
			ID:     "autoApprove",
			Label:  "Auto approve",
			Kind:   agents.AgentSettingToggle,
			Value:  "false",
			Source: &agents.ValueSource{Layer: agents.LayerUser},
		},
		{
			ID:     "envLocked",
			Label:  "Locked mode",
			Kind:   agents.AgentSettingText,
			Value:  "strict",
			Source: &agents.ValueSource{Layer: agents.LayerEnvironment, Variable: "ALPHA_LOCKED"},
		},
		{
			ID:     "notes",
			Label:  "Notes",
			Kind:   agents.AgentSettingText,
			Value:  "",
			Source: &agents.ValueSource{Layer: agents.LayerUser},
		},
	}
	source.mu.Unlock()

	gp := &fakeGlobalProviders{providers: multiProviderSampleGlobals(), agents: source}
	keyStore := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "ai-provider-keys.json"), nil, credentials.ProviderKeyStorageFile)
	_ = keyStore.Set(context.Background(), "lithe-relay", "primary", "sk-stage3-secret-9999")
	_ = keyStore.Set(context.Background(), "multi-key-relay", "a1", stage3TeamKey)
	_ = keyStore.Set(context.Background(), "multi-key-relay", "a2", "sk-stage3-team-two")

	w := &window{ctrl: NewController(WindowOptions{
		Source:          source,
		GlobalProviders: gp,
		ProviderKeys:    keyStore,
		Language:        func() i18n.Language { return lang },
		Dark:            func() bool { return dark },
		Agents:          func() []Agent { return testAgents() },
	})}
	w.model = newModel(w.ctrl.opts, PageAgents, func() { w.inv.Invalidate() })
	w.model.start()
	settle(t, w.model)
	return w, source, gp, keyStore
}

func TestAgentGlobalModelPickerDriftAndPluginSettings(t *testing.T) {
	w, source, gp, _ := newAgentsStage3Window(t, i18n.English, false)
	m := w.model
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(windowWidth, 960); err != nil {
		t.Fatal(err)
	}

	alpha, ok := m.providers.providersAgent(alphaKey)
	if !ok {
		t.Fatal("alpha agent missing")
	}

	// Only compatible enabled global providers appear (Lithe Relay, Team Gateway, Moonshot);
	// Gemini Direct (incompatible wire) and Claude Sonnet 4.5 (anthropicMessages) are filtered out.
	// Hidden global model team-gateway/qwen3-coder is also excluded from picker rows.
	groups, shownAll, totalAll := agentProviderGroups(alpha, m.globalProviders.providers, modelBrowserFilter{
		onlyShown:                true,
		includeCurrentWhenHidden: true,
		onlyTickedGlobal:         true,
		includeBuiltin:           false,
	})
	if len(groups) != 3 {
		t.Fatalf("compatible global provider groups = %d, want 3 (%+v)", len(groups), groups)
	}
	if shownAll != 3 || totalAll != 6 {
		t.Fatalf("shownAll/totalAll = %d/%d, want 3/6 (qwen3-coder hidden)", shownAll, totalAll)
	}

	// Beta declares no preset wire protocols -> zero global models offered (never guessed by ID).
	beta, _ := m.providers.providersAgent(betaKey)
	if rows := globalModelRows(beta, m.globalProviders.providers, "", false); len(rows) != 0 {
		t.Fatalf("agent without preset wire got %d global rows, want 0", len(rows))
	}

	// Selecting a global model passes the active key from ProviderKeyStore to Core UseGlobalModel
	// without leaking the key into notices.
	m.applyGlobalModel(alphaKey, "lithe-relay", "gpt-5")
	settle(t, m)
	gp.mu.Lock()
	calls := append([]usedGlobalModelCall(nil), gp.usedModels...)
	gp.mu.Unlock()
	if len(calls) != 1 || calls[0].agent != alphaKey || calls[0].providerID != "lithe-relay" || calls[0].modelID != "gpt-5" || calls[0].key != "sk-stage3-secret-9999" {
		t.Fatalf("UseGlobalModel calls = %+v", calls)
	}
	if strings.Contains(m.providers.notice, "sk-") {
		t.Fatalf("secret leaked into notice: %q", m.providers.notice)
	}

	// Drift detection flags CLI endpoint differing from global list; expanding detail paints
	// provider summary chips, hidden count, drift warning and plugin-declared agent-specific settings.
	if _, drifted := globalProviderDrift(alpha, m.globalProviders.providers); !drifted {
		t.Fatal("expected CLI endpoint drift to be detected")
	}
	m.toggleAgentDetail(alphaKey)
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.driftWarning")) {
		t.Fatal("drift warning did not paint in agent detail")
	}
	if !paints(driver, "Sandbox mode") || !paints(driver, "Auto approve") {
		t.Fatal("plugin-declared agent settings did not paint in agent detail")
	}
	if !paints(driver, "Lithe Relay") || !paints(driver, "Hidden: 5") {
		t.Fatal("model list provider chips and hidden count did not paint in agent detail")
	}

	// Editing a plugin-declared agent setting sends setSetting via ApplyProviders.
	m.applyAgentSetting(alphaKey, "autoApprove", "true", nil)
	settle(t, m)
	source.mu.Lock()
	changes := append([]appliedProviderChange(nil), source.providerChanges...)
	source.mu.Unlock()
	if len(changes) == 0 || changes[len(changes)-1].change.Op != agents.ProviderOpSetSetting ||
		changes[len(changes)-1].change.ID != "autoApprove" || changes[len(changes)-1].change.Value == nil ||
		*changes[len(changes)-1].change.Value != "true" {
		t.Fatalf("setSetting change = %+v", changes)
	}

	// Open the two-pane model picker popover and confirm left provider nav + right table paint cleanly.
	m.agentsUI.picking = fieldKey(alphaKey, agents.ProviderOpSetModel)
	m.agentsUI.picker = modelPicker{}
	paint(t, driver)
	for _, want := range []string{"All providers", "Lithe Relay", "Team Gateway", "Moonshot", "GPT-5", "DeepSeek V4.1 Flash", "Kimi K2"} {
		if !paints(driver, want) {
			t.Fatalf("two-pane model picker did not paint %q", want)
		}
	}
	if paints(driver, "Gemini Direct") || paints(driver, "Qwen3 Coder") {
		t.Fatal("two-pane model picker painted an incompatible or per-agent hidden model")
	}

	// Clicking Moonshot in the left provider nav narrows the right table to ONLY Moonshot models.
	m.agentsUI.picker.selectedGroup = groupKeyForGlobal("moonshot-relay")
	paint(t, driver)
	if !paints(driver, "Kimi K2") {
		t.Fatal("Moonshot filter did not keep Kimi K2 visible")
	}
	if paints(driver, "DeepSeek V4.1 Flash") {
		t.Fatal("Moonshot filter still painted Team Gateway models in the right table")
	}
}

func TestTwoPaneModelCuratorPerAgentIsolationAndBulkSwitches(t *testing.T) {
	w, _, globals, _ := newAgentsStage3Window(t, i18n.English, false)
	m := w.model
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(windowWidth, 960); err != nil {
		t.Fatal(err)
	}

	// Open the two-pane curator for Alpha.
	m.openModels(alphaKey)
	paint(t, driver)
	showBuiltinLabel := i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.showBuiltin", map[string]string{"agent": m.agentName(alphaKey)})
	for _, want := range []string{"All providers", "Lithe Relay", "Team Gateway", "Moonshot", showBuiltinLabel, "Hide all", "Show all"} {
		if !paints(driver, want) {
			t.Fatalf("two-pane model curator did not paint %q", want)
		}
	}

	// Hide an entire provider (Team Gateway) for Alpha via its provider group toggle; Beta stays untouched.
	alpha, _ := m.providers.providersAgent(alphaKey)
	groups, _, _ := agentProviderGroups(alpha, m.globalProviders.providers, modelBrowserFilter{includeBuiltin: true})
	var teamGroup providerGroup
	for _, g := range groups {
		if g.id == "multi-key-relay" {
			teamGroup = g
			break
		}
	}
	if teamGroup.total != 3 {
		t.Fatalf("multi-key-relay group total = %d, want 3", teamGroup.total)
	}
	m.setGroupModelsShown(alphaKey, teamGroup, false)
	settle(t, m)

	calls := globals.activations()
	if len(calls) == 0 {
		t.Fatal("turning the multi-key-relay group off asked Core for nothing")
	}
	off := calls[len(calls)-1]
	if off.agent != alphaKey || off.providerID != "multi-key-relay" || len(off.activated) != 0 ||
		!slices.Contains(off.deactivated, "deepseek-v4.1-flash") {
		t.Fatalf("turning the group off on Alpha asked Core for %+v", off)
	}
	if off.key != stage3TeamKey {
		t.Fatalf("turning the group off on Alpha sent the key %q, want the key of the account in use", off.key)
	}
	for _, c := range calls {
		if c.agent != alphaKey {
			t.Fatalf("turning models off on Alpha leaked to %s: %+v", c.agent, c)
		}
	}
	// What Core kept is what the page reads back: Team Gateway is gone from Alpha's activated
	// models, the models of the other providers stay, and Beta is untouched.
	alphaOff, _ := m.providers.providersAgent(alphaKey)
	if want := []string{"lithe-relay/gpt-5", "moonshot-relay/kimi-k2"}; !slices.Equal(alphaOff.ActiveGlobalModels, want) {
		t.Fatalf("Alpha active models after turning Team Gateway off = %v, want %v", alphaOff.ActiveGlobalModels, want)
	}
	if betaOff, _ := m.providers.providersAgent(betaKey); len(betaOff.ActiveGlobalModels) != 0 {
		t.Fatalf("deactivating Team Gateway models on Alpha leaked to Beta: %v", betaOff.ActiveGlobalModels)
	}

	// Toggle built-in models off for Alpha.
	m.setHideBuiltinModels(alphaKey, true)
	settle(t, m)
	alphaAfter, _ := m.providers.providersAgent(alphaKey)
	if !alphaAfter.HideBuiltinModels {
		t.Fatal("expected HideBuiltinModels=true on Alpha")
	}
	betaAfter, _ := m.providers.providersAgent(betaKey)
	if betaAfter.HideBuiltinModels {
		t.Fatal("HideBuiltinModels leaked to Beta")
	}

	// Filter curator to Moonshot and toggle a single model off, then verify "Shown" filter hides it.
	m.activateGlobalModel(alphaKey, "moonshot-relay", "kimi-k2", false)
	settle(t, m)
	alphaKimi, _ := m.providers.providersAgent(alphaKey)
	if slices.Contains(alphaKimi.ActiveGlobalModels, "moonshot-relay/kimi-k2") {
		t.Fatalf("Alpha kept moonshot-relay/kimi-k2 activated: %v", alphaKimi.ActiveGlobalModels)
	}
	if !slices.Contains(alphaKimi.ActiveGlobalModels, "lithe-relay/gpt-5") {
		t.Fatalf("deactivating one Moonshot model dropped Lithe Relay models: %v", alphaKimi.ActiveGlobalModels)
	}
	m.agentsUI.models.selectedGroup = groupKeyForGlobal("moonshot-relay")
	m.agentsUI.models.filterShown = true
	paint(t, driver)
	if paints(driver, "Kimi K2") {
		t.Fatal("a model deactivated for Alpha was painted under the Shown filter")
	}
}
