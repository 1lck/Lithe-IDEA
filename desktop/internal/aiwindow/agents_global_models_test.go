package aiwindow

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

func newAgentsStage3Window(t *testing.T, lang i18n.Language, dark bool) (*window, *fakeSource, *fakeGlobalProviders, *credentials.ProviderKeyStore) {
	t.Helper()
	source := newFakeSource()
	source.mu.Lock()
	alpha := &source.providers.Agents[0]
	alpha.Operations = append(alpha.Operations, agents.ProviderOpSetSetting)
	alpha.Presets = []agents.ProviderPreset{
		{ID: "preset-responses", Name: "Responses", Protocol: "openai-responses", Wire: agents.WireProtocolResponses, KeyVariable: "RELAY_KEY"},
	}
	// Simulate CLI currently pointing at lithe-relay with a drifted endpoint URL so the drift
	// banner shows in Agent details.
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
	}
	source.mu.Unlock()

	gp := &fakeGlobalProviders{providers: sampleGlobalProviders()}
	keyStore := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "ai-provider-keys.json"), nil, credentials.ProviderKeyStorageFile)
	_ = keyStore.Set(context.Background(), "lithe-relay", "primary", "sk-stage3-secret-9999")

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

	// Only compatible global models appear: lithe-relay's Responses models match alpha's preset wire;
	// Team Gateway (chatCompletions) and Claude Sonnet 4.5 (anthropicMessages) are filtered out.
	onlySelected := globalModelRows(alpha, m.globalProviders.providers, "", true)
	if len(onlySelected) != 3 { // 1 heading + GPT-5 + GPT-4.1
		t.Fatalf("onlySelected global rows = %d, want 3 (%+v)", len(onlySelected), onlySelected)
	}
	if !onlySelected[0].isGlobalHead || onlySelected[0].heading != "Lithe Relay" {
		t.Fatalf("first row = %+v, want Lithe Relay global heading", onlySelected[0])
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
	// both the drift warning and plugin-declared agent-specific settings.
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

	// Editing a plugin-declared agent setting sends setSetting via ApplyProviders.
	m.applyAgentSetting(alphaKey, "autoApprove", "true")
	settle(t, m)
	source.mu.Lock()
	changes := append([]appliedProviderChange(nil), source.providerChanges...)
	source.mu.Unlock()
	if len(changes) == 0 || changes[len(changes)-1].change.Op != agents.ProviderOpSetSetting ||
		changes[len(changes)-1].change.ID != "autoApprove" || changes[len(changes)-1].change.Value != "true" {
		t.Fatalf("setSetting change = %+v", changes)
	}

	// Open the unified model picker popover and confirm it paints cleanly in dev mode.
	m.agentsUI.picking = fieldKey(alphaKey, agents.ProviderOpSetModel)
	m.agentsUI.picker = modelPicker{onlySelectedGlobal: true}
	paint(t, driver)
	if !paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.onlySelectedModels")) || !paints(driver, "GPT-5") {
		t.Fatal("global model picker did not paint onlySelectedModels toggle and global model")
	}
}
