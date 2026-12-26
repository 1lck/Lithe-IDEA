package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// sceneModelAgent is Alpha as an agent whose plugin lists seven synthetic models over three of its
// providers, two of them hidden by the user, with the efforts and speeds the CLI offers and the model
// in use as current says. declared says whether the plugin
// declares the changes of the effort, the speed and the CLI's own menu.
func sceneModelAgent(alpha agents.ProvidersAgent, current string, declared bool) agents.ProvidersAgent {
	user := &agents.ValueSource{Layer: agents.LayerUser, File: "config", Path: testHome + "/.alpha/config.toml"}
	alpha.Models = []agents.ListedModel{
		{ID: "test-model-large", Name: "Atlas Large", Provider: "test-provider", Shown: true, ContextWindow: 400000,
			Efforts: []string{"low", "medium", "high", "max"}, DefaultEffort: "medium", Speeds: []string{"standard", "fast"}, DefaultSpeed: "standard",
			Description: "The strongest reasoning, for long multi-step tasks and large refactors that touch many files."},
		{ID: "test-model-small", Name: "Atlas Small", Provider: "test-provider", Shown: true, ContextWindow: 128000,
			Efforts: []string{"low", "medium"}, DefaultEffort: "low", Speeds: []string{"standard"},
			Description: "Quick answers and small edits at a lower cost."},
		{ID: "test-model-mini", Name: "Atlas Mini", Provider: "test-provider", Shown: true, ContextWindow: 64000},
		{ID: "relay-pro", Name: "Relay Pro", Provider: "relay", Shown: true, ContextWindow: 200000,
			Efforts: []string{"low", "medium", "high"}, DefaultEffort: "high", Speeds: []string{"standard", "fast"}, DefaultSpeed: "fast",
			Description: "Goes to the fastest healthy upstream and falls back by itself when one is down."},
		{ID: "relay-lite", Name: "Relay Lite", Provider: "relay", ContextWindow: 32000, Description: "A small model for simple tasks."},
		{ID: "default-chat", Name: "Default Chat", Provider: "default-provider", Shown: true, ContextWindow: 16000,
			Description: "The provider's general chat model."},
		{ID: "legacy-model-2024-03", Provider: "default-provider", ContextWindow: 8000},
	}
	alpha.Efforts = []agents.ModelOption{{ID: "low", Name: "Low"}, {ID: "medium", Name: "Medium"}, {ID: "high", Name: "High"}, {ID: "max", Name: "Max"}}
	alpha.Speeds = []agents.ModelOption{{ID: "standard", Name: "Standard"}, {ID: "fast", Name: "Fast"}}
	alpha.Model = &agents.CurrentModel{ID: current, Source: user}
	alpha.Effort = &agents.CurrentOption{ID: "high", Source: user}
	alpha.Speed = &agents.CurrentOption{ID: "standard", Source: &agents.ValueSource{Layer: agents.LayerDefault}}
	if declared {
		alpha.Operations = append(slices.Clone(alpha.Operations), agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed, agents.ProviderOpSetModelMenu)
		alpha.Targets = &agents.ProviderTargets{Providers: "config", Model: "config", Provider: "config", Profile: "config", ModelMenu: "config"}
	}
	return alpha
}

// withModelCatalog gives Alpha a model list as sceneModelAgent says and reads the providers again.
func withModelCatalog(current string, declared bool) func(m *Model) {
	return func(m *Model) {
		source := m.opts.Source.(*fakeSource)
		source.mu.Lock()
		source.providers.Agents[0] = sceneModelAgent(source.providers.Agents[0], current, declared)
		source.mu.Unlock()
		m.refresh()
		m.wait()
	}
}

// modelScenes are the states the model catalog brought to the Agents page: the row with its model,
// effort and speed, the model picker (open, searched, empty, over a hidden model in use), the effort
// and speed menus, the dialog that shows or hides models, a refusal of Core and the line of the
// details. TestEveryPagePaints paints them; TestVisualModels saves each as a screenshot, so none is
// marked captured for the general capture.
func modelScenes() []pageScenario {
	catalog := withModelCatalog("test-model-large", true)
	picking := func(op string) func(m *Model) {
		return func(m *Model) {
			catalog(m)
			m.agentsUI.picking = fieldKey(alphaKey, op)
		}
	}
	return []pageScenario{
		{id: "models-agents", page: PageAgents, setUp: catalog},
		// A plugin that does not declare the changes of the effort and the speed: their values are text.
		{id: "models-fixed-options", page: PageAgents, setUp: withModelCatalog("test-model-large", false)},
		{id: "models-picker", page: PageAgents, setUp: picking(agents.ProviderOpSetModel)},
		{id: "models-picker-search", page: PageAgents, setUp: func(m *Model) {
			picking(agents.ProviderOpSetModel)(m)
			m.agentsUI.picker.query = "atlas"
		}},
		{id: "models-picker-empty", page: PageAgents, setUp: func(m *Model) {
			picking(agents.ProviderOpSetModel)(m)
			m.agentsUI.picker.query = "zzz"
		}},
		// The model in use is one the user hid: it stays in the picker, tagged.
		{id: "models-picker-hidden-current", page: PageAgents, setUp: func(m *Model) {
			withModelCatalog("relay-lite", true)(m)
			m.agentsUI.picking = fieldKey(alphaKey, agents.ProviderOpSetModel)
		}},
		{id: "models-effort-menu", page: PageAgents, setUp: picking(agents.ProviderOpSetEffort)},
		{id: "models-speed-menu", page: PageAgents, setUp: picking(agents.ProviderOpSetSpeed)},
		// The details open: in a narrow window they hold the controls of the profile, the speed and the
		// effort, which the row has no room for, and here the effort's list is open under its control.
		{id: "models-folded", page: PageAgents, setUp: func(m *Model) {
			catalog(m)
			m.agentsUI.detail = alphaKey
		}},
		{id: "models-folded-menu", page: PageAgents, setUp: func(m *Model) {
			picking(agents.ProviderOpSetEffort)(m)
			m.agentsUI.detail = alphaKey
		}},
		{id: "models-dialog", page: PageAgents, setUp: func(m *Model) {
			catalog(m)
			m.openModels(alphaKey)
		}},
		{id: "models-dialog-refused", page: PageAgents, setUp: func(m *Model) {
			catalog(m)
			m.openModels(alphaKey)
			m.providers.notice = "agentProviders.unknownModel"
		}},
		{id: "models-refused", page: PageAgents, setUp: func(m *Model) {
			catalog(m)
			m.providers.notice = "agentProviders.unsupportedCombination"
		}},
		{id: "models-details", page: PageAgents, setUp: func(m *Model) {
			catalog(m)
			m.toggleAgentDetail(alphaKey)
		}},
		// A change of the model that Core answered with the effort and the speed it replaced.
		{id: "models-replaced", page: PageAgents, setUp: func(m *Model) {
			catalog(m)
			m.showReplaced(alphaKey, &agents.ProvidersReplaced{
				Effort: &agents.OptionReplaced{From: "max", To: "high"},
				Speed:  &agents.OptionReplaced{From: "fast", To: "standard"},
			})
		}},
	}
}
