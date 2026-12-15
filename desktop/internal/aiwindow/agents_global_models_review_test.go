package aiwindow

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// A global model is offered to an agent only over a wire protocol the provider has an endpoint of
// its own for: EndpointFor's fallback to the base URL would offer a model Core refuses to select.
func TestMatchedGlobalWireNeedsAnEndpointOfItsOwn(t *testing.T) {
	owner := agents.ProvidersAgent{
		Agent:        alphaKey,
		MayConfigure: true,
		Operations:   []string{agents.ProviderOpAdd},
		Presets: []agents.ProviderPreset{
			{ID: "preset-responses", Protocol: "openai-responses", Wire: agents.WireProtocolResponses},
			{ID: "preset-chat", Protocol: "openai-chat", Wire: agents.WireProtocolChatCompletions},
		},
	}
	provider := agents.GlobalProvider{
		ID:       "relay",
		Name:     "Relay",
		BaseURL:  "https://api.example.com/v1",
		Protocol: agents.WireProtocolResponses,
		Models: []agents.GlobalModel{
			{ID: "gpt-5", Protocol: agents.WireProtocolResponses},
			// Marked chat while the provider has no chat endpoint of its own: EndpointFor falls
			// back to the responses base URL, Core does not.
			{ID: "deepseek", Protocol: agents.WireProtocolChatCompletions},
			{ID: "claude", Protocol: agents.WireProtocolAnthropicMessages},
		},
	}
	if got := matchedGlobalWire(owner, provider, "gpt-5"); got != agents.WireProtocolResponses {
		t.Fatalf("matchedGlobalWire(gpt-5) = %q, want %q", got, agents.WireProtocolResponses)
	}
	if got := matchedGlobalWire(owner, provider, "deepseek"); got != "" {
		t.Fatalf("matchedGlobalWire(deepseek) = %q, want no wire: the provider has no chat endpoint", got)
	}
	if got := matchedGlobalWire(owner, provider, "claude"); got != "" {
		t.Fatalf("matchedGlobalWire(claude) = %q, want no wire", got)
	}

	// The same model is compatible once the provider has an endpoint of that protocol.
	provider.Endpoints = []agents.GlobalEndpoint{{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1"}}
	if got := matchedGlobalWire(owner, provider, "deepseek"); got != agents.WireProtocolChatCompletions {
		t.Fatalf("matchedGlobalWire(deepseek) with a chat endpoint = %q, want %q", got, agents.WireProtocolChatCompletions)
	}

	// A provider with only models Core cannot reach offers the agent nothing at all.
	unreachable := agents.GlobalProvider{
		ID:       "chat-only",
		Name:     "Chat Only",
		BaseURL:  "https://chat.example.org/v1",
		Protocol: agents.WireProtocolChatCompletions,
		Models: []agents.GlobalModel{
			{ID: "deepseek", Protocol: agents.WireProtocolChatCompletions},
			{ID: "claude", Protocol: agents.WireProtocolAnthropicMessages},
		},
	}
	anthropicOnly := owner
	anthropicOnly.Presets = []agents.ProviderPreset{
		{ID: "preset-anthropic", Protocol: "anthropic", Wire: agents.WireProtocolAnthropicMessages},
	}
	if hasCompatibleGlobalModels(anthropicOnly, []agents.GlobalProvider{unreachable}) {
		t.Fatal("a provider with no endpoint for the agent's protocol offered it a model")
	}
}

// An account the user scoped to another protocol never goes with an endpoint of a different one,
// and without an account that fits, no key is sent at all.
func TestActiveGlobalAccountForWireDoesNotCrossProtocols(t *testing.T) {
	p := agents.GlobalProvider{
		ID: "relay",
		Accounts: []agents.GlobalAccount{
			{ID: "openai", Label: "OpenAI", Protocol: agents.WireProtocolResponses},
			{ID: "anthropic", Label: "Anthropic", Protocol: agents.WireProtocolAnthropicMessages},
		},
		ActiveAccount: "openai",
	}
	cases := []struct {
		wire string
		want string
	}{
		{agents.WireProtocolResponses, "openai"},
		{agents.WireProtocolAnthropicMessages, "anthropic"},
		{agents.WireProtocolChatCompletions, ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := activeGlobalAccountForWire(p, c.wire); got != c.want {
			t.Errorf("activeGlobalAccountForWire(%q) = %q, want %q", c.wire, got, c.want)
		}
	}

	// An account scoped to no protocol fits every endpoint, but the account in use still wins.
	shared := p
	shared.Accounts = append(append([]agents.GlobalAccount(nil), p.Accounts...), agents.GlobalAccount{ID: "shared"})
	if got := activeGlobalAccountForWire(shared, agents.WireProtocolChatCompletions); got != "shared" {
		t.Errorf("activeGlobalAccountForWire over a shared account = %q, want shared", got)
	}
	if got := activeGlobalAccountForWire(shared, agents.WireProtocolResponses); got != "openai" {
		t.Errorf("activeGlobalAccountForWire over the account in use = %q, want openai", got)
	}

	// An empty account list has no key for any endpoint.
	if got := activeGlobalAccountForWire(agents.GlobalProvider{ID: "empty"}, agents.WireProtocolResponses); got != "" {
		t.Errorf("activeGlobalAccountForWire with no accounts = %q, want no key", got)
	}
}

// A built-in model of a provider the agent is not on is another choice even when it has the id of
// the model in use: the pick sends the provider with the model, so the agent leaves the global
// relay it was on instead of keeping it silently.
func TestPickingABuiltInRowSwitchesBackFromTheGlobalProvider(t *testing.T) {
	w, source, _, _ := newAgentsStage3Window(t, i18n.English, false)
	m := w.model

	// Alpha is on lithe-relay/gpt-5 and lists a built-in model with the same id.
	source.mu.Lock()
	source.providers.Agents[0].Models = append(source.providers.Agents[0].Models, agents.ListedModel{
		ID: "gpt-5", Name: "GPT-5 Built-in", Provider: "builtin", ContextWindow: 400000, Shown: true,
	})
	source.mu.Unlock()
	m.rereadProviders()
	settle(t, m)

	if problem := m.chooseBuiltinModel(alphaKey, agents.ListedModel{ID: "gpt-5", Provider: "builtin"}, "gpt-5"); problem != "" {
		t.Fatalf("choosing the built-in row was refused: %q", problem)
	}
	settle(t, m)
	want := []appliedProviderChange{
		{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, ProviderID: "builtin", Model: "gpt-5"}},
	}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("Core was sent %+v, want one combined selection %+v", got, want)
	}

	// A built-in model of the provider the agent is already on sends the model alone, and the
	// model in use sends nothing.
	source.mu.Lock()
	source.providers.Agents[0].Provider = &agents.CurrentProvider{ID: "builtin"}
	source.mu.Unlock()
	m.rereadProviders()
	settle(t, m)
	before := len(providerChangesOf(source))
	if problem := m.chooseBuiltinModel(alphaKey, agents.ListedModel{ID: "alpha-builtin-fast", Provider: "builtin"}, "gpt-5"); problem != "" {
		t.Fatalf("choosing another model of the same provider was refused: %q", problem)
	}
	settle(t, m)
	got := providerChangesOf(source)
	if len(got) != before+1 || got[before] != (appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "alpha-builtin-fast"}}) {
		t.Fatalf("Core was sent %+v, want one setModel", got[before:])
	}
	before = len(providerChangesOf(source))
	if problem := m.chooseBuiltinModel(alphaKey, agents.ListedModel{ID: "alpha-builtin-fast", Provider: "builtin"}, "alpha-builtin-fast"); problem != "" {
		t.Fatalf("choosing the model in use was refused: %q", problem)
	}
	settle(t, m)
	if len(providerChangesOf(source)) != before {
		t.Fatalf("choosing the model in use sent %+v", providerChangesOf(source)[before:])
	}
}

// An agent whose built-in models are hidden as a whole shows none of them in the compact picker
// either, and its curator offers the switch back without a compatible global provider.
func TestHiddenBuiltinModelsStayOutOfTheCompactPicker(t *testing.T) {
	source := catalogSource(t, func(a *agents.ProvidersAgent) { a.HideBuiltinModels = true })
	w, driver, _ := modelsDriver(t, source, i18n.English, false)
	m := w.model

	if hasCompatibleGlobalModels(mustAgent(t, m, alphaKey), m.globalProviders.providers) {
		t.Fatal("the compact picker's case is an agent with no compatible global provider")
	}
	pressed(t, driver, "Model")
	if hasHit(driver, "Model B") {
		t.Fatal("the compact picker offered a model the agent hides as a whole")
	}
	// The model in use stays: the user must see where the CLI is.
	if !hasHit(driver, "Model A") {
		t.Fatal("the compact picker hid the model in use")
	}

	pressed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.models.manage"))
	label := i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.showBuiltin", map[string]string{"agent": m.agentName(alphaKey)})
	if !hasHit(driver, label) {
		t.Fatal("the curator offered no switch back for built-in models without a compatible global provider")
	}
	pressed(t, driver, label)
	settle(t, m)
	if agentNow := mustAgent(t, m, alphaKey); agentNow.HideBuiltinModels {
		t.Fatal("turning the built-in models back on did not reach Core")
	}
}

// mustAgent is the agent of key as the window last read it, for a test to inspect.
func mustAgent(t *testing.T, m *Model, key string) agents.ProvidersAgent {
	t.Helper()
	owner, ok := m.providers.providersAgent(key)
	if !ok {
		t.Fatalf("agent %q is not among the providers the window read", key)
	}
	return owner
}

// A text setting Core refuses keeps the draft the user typed, so a value it will not take can be
// shortened rather than lost; a value Core takes clears it.
func TestRejectedTextSettingKeepsTheDraft(t *testing.T) {
	w, source, _, _ := newAgentsStage3Window(t, i18n.English, false)
	m := w.model
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(windowWidth, 960); err != nil {
		t.Fatal(err)
	}

	m.toggleAgentDetail(alphaKey)
	draft := strings.Repeat("x", 300)
	item := settingItem(alphaKey, "notes")
	if m.agentsUI.settingTexts == nil {
		m.agentsUI.settingTexts = map[string]string{}
	}
	m.agentsUI.settingTexts[item] = draft
	paint(t, driver)

	source.mu.Lock()
	source.fail["ApplyProviders"] = refusal("agentProviders.invalidChange")
	source.mu.Unlock()
	pressed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.save"))
	settle(t, m)
	paint(t, driver)
	if got := m.agentsUI.settingTexts[item]; got != draft {
		t.Fatalf("the draft after Core refused it = %q, want it kept", got)
	}

	source.mu.Lock()
	delete(source.fail, "ApplyProviders")
	source.mu.Unlock()
	pressed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.save"))
	settle(t, m)
	if got, ok := m.agentsUI.settingTexts[item]; ok {
		t.Fatalf("the draft stayed %q after Core took it", got)
	}
}

func TestRenamedGlobalEntryKeepsItsWireAndLeavesForSameNamedBuiltin(t *testing.T) {
	w, source, _, _ := newAgentsStage3Window(t, i18n.English, false)
	m := w.model
	source.mu.Lock()
	alpha := &source.providers.Agents[0]
	alpha.Provider.ID = "old-relay"
	alpha.GlobalEntries = map[string]string{"lithe-relay": "old-relay"}
	alpha.Providers = append(alpha.Providers, agents.ModelProvider{ID: "old-relay", Protocol: "openai-chat"})
	source.mu.Unlock()
	m.rereadProviders()
	settle(t, m)
	owner := mustAgent(t, m, alphaKey)
	gp, _ := m.globalProviderByID("lithe-relay")
	gp.Endpoints = []agents.GlobalEndpoint{{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.test"}}
	if got := globalEntryWire(owner, gp); got != agents.WireProtocolChatCompletions {
		t.Fatalf("retained wire = %q", got)
	}
	groups, _, _ := agentProviderGroups(owner, []agents.GlobalProvider{gp}, modelBrowserFilter{})
	if len(groups) != 1 || !groups[0].allRows[0].current {
		t.Fatal("renamed provider lost the current row")
	}
	if problem := m.chooseBuiltinModel(alphaKey, agents.ListedModel{ID: "gpt-5", Provider: "builtin"}, "gpt-5"); problem != "" {
		t.Fatal(problem)
	}
	settle(t, m)
	want := []appliedProviderChange{{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "gpt-5", ProviderID: "builtin"}}}
	if got := providerChangesOf(source); !reflect.DeepEqual(got, want) {
		t.Fatalf("selection = %+v", got)
	}
}

func TestGlobalActivationBatchesRespectCoreLimits(t *testing.T) {
	for _, tc := range []struct {
		count   int
		cli, on bool
		calls   int
	}{
		{513, false, true, 2}, {513, true, true, 0}, {1025, false, true, 0}, {513, false, false, 2},
	} {
		w, source, globals, _ := newAgentsStage3Window(t, i18n.English, false)
		m := w.model
		source.mu.Lock()
		if tc.cli {
			source.providers.Agents[0].Operations = append(source.providers.Agents[0].Operations, agents.ProviderOpSetProviderModels)
		}
		source.mu.Unlock()
		m.rereadProviders()
		settle(t, m)
		var group providerGroup
		for i := 0; i < tc.count; i++ {
			group.allRows = append(group.allRows, modelRow{globalProviderID: "lithe-relay", globalWire: agents.WireProtocolResponses, model: agents.ListedModel{ID: "model-" + strconv.Itoa(i), Shown: !tc.on}})
		}
		m.setGroupModelsShown(alphaKey, group, tc.on)
		settle(t, m)
		calls := globals.activations()
		if len(calls) != tc.calls {
			t.Fatalf("%+v: got %d calls", tc, len(calls))
		}
		if tc.calls == 0 && m.providers.notice == "" {
			t.Fatal("capacity refusal was silent")
		}
		var ids []string
		for _, call := range calls {
			if len(call.activated) > 512 || len(call.deactivated) > 512 {
				t.Fatal("oversized activation request")
			}
			if tc.on {
				ids = append(ids, call.activated...)
			} else {
				ids = append(ids, call.deactivated...)
			}
		}
		if tc.calls != 0 && (len(ids) != tc.count || ids[512] != "model-512") {
			t.Fatal("batch lost or reordered IDs")
		}
	}
}
