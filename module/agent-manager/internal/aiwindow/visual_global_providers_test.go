//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/headless"
)

// TestVisualGlobalProviders renders the new Global Providers list page, Add custom provider
// modal, and Edit provider modal (with protocol detection results, multi-key accounts and
// model chips) in light/dark and zh-CN/en-US.
// Opt in with -tags 'dev vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualGlobalProviders(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture Global Providers screenshots")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	scenarios := []struct {
		id    string
		setup func(m *Model)
	}{
		{
			id: "global-providers-list",
			setup: func(m *Model) {
				m.globalProviders.disabledOpen = true
				for i := range m.providers.view.Agents {
					if owner := &m.providers.view.Agents[i]; owner.Agent == alphaKey {
						owner.Provider = &agents.CurrentProvider{ID: "lithe-relay"}
					}
				}
			},
		},
		{
			id: "global-providers-add",
			setup: func(m *Model) {
				m.openNewGlobalProvider()
			},
		},
		{
			id: "global-providers-edit",
			setup: func(m *Model) {
				m.openEditGlobalProvider("lithe-relay")
				m.globalProviders.edit.detectionRows = []ai.ProtocolDetectionRow{
					{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1", Result: ai.ProbeOutcome{Category: "noKey"}},
					{Protocol: agents.WireProtocolResponses, BaseURL: "https://api.example.com/v1", Result: ai.ProbeOutcome{Category: "ok", DurationMs: 2100}},
					{Protocol: agents.WireProtocolAnthropicMessages, BaseURL: "https://api.example.com", Result: ai.ProbeOutcome{Category: "noKey"}},
					{Protocol: agents.WireProtocolGeminiGenerateContent, BaseURL: "https://gemini.example.com/v1beta", Result: ai.ProbeOutcome{Category: "noKey"}},
				}
				m.globalProviders.edit.modelResults = map[string]ai.ProbeOutcome{
					"gpt-5":   {Category: "ok", DurationMs: 420},
					"gpt-4.1": {Category: "ok", DurationMs: 510},
				}
				m.globalProviders.edit.modelsSummary = "all:2"
				m.globalProviders.edit.fetched = &modelsFetched{total: 3, added: 1, gone: 2}
			},
		},
	}

	for _, lang := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"light", "dark"} {
			for _, sc := range scenarios {
				t.Run(sc.id+"-"+theme+"-"+lang.Code(), func(t *testing.T) {
					w, _, _, _ := newGlobalProvidersWindow(t, lang, theme == "dark", sampleGlobalProviders())
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					if err := session.Resize(windowWidth, 1040); err != nil {
						t.Fatal(err)
					}
					if sc.setup != nil {
						sc.setup(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					name := sc.id + "-" + theme + "-" + lang.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

// TestVisualAgentGlobalModelsAndSettings renders the Agents page with the unified Global Model
// Picker open and with the Agent detail panel expanded showing CLI drift warning and
// plugin-declared agent-specific settings in light/dark and zh-CN/en-US.
func TestVisualAgentGlobalModelsAndSettings(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture Agent global model & settings screenshots")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	scenarios := []struct {
		id    string
		setup func(m *Model)
	}{
		{
			id: "agents-renamed-relay",
			setup: func(m *Model) {
				// The agent keeps the pre-rename ID and lists a built-in namesake.
				for i := range m.providers.view.Agents {
					agent := &m.providers.view.Agents[i]
					if agent.Agent != alphaKey {
						continue
					}
					agent.Provider = &agents.CurrentProvider{ID: "old-relay", Name: "Lithe Relay"}
					agent.GlobalEntries = map[string]string{"lithe-relay": "old-relay"}
					agent.Models = append(agent.Models, agents.ListedModel{ID: "gpt-5", Name: "GPT-5 Built-in", Provider: "builtin", Shown: true})
					for j := range agent.Providers {
						if agent.Providers[j].ID == "lithe-relay" {
							agent.Providers[j].ID = "old-relay"
						}
					}
				}
				m.agentsUI.picking = fieldKey(alphaKey, agents.ProviderOpSetModel)
				m.agentsUI.picker = modelPicker{}
			},
		},
		{
			id: "agents-global-model-picker",
			setup: func(m *Model) {
				m.agentsUI.picking = fieldKey(alphaKey, agents.ProviderOpSetModel)
				m.agentsUI.picker = modelPicker{}
			},
		},
		{
			id: "agents-model-list-curator",
			setup: func(m *Model) {
				m.toggleAgentDetail(alphaKey)
				m.openModels(alphaKey)
			},
		},
		{
			id: "agents-model-list-vendor",
			setup: func(m *Model) {
				agent := &m.providers.view.Agents[0]
				agent.Presets = append(agent.Presets, curatorPresets()...)
				m.openModels(alphaKey)
				m.agentsUI.models.byVendor = true
			},
		},
		{
			id: "agents-model-list-narrow",
			setup: func(m *Model) {
				m.openModels(alphaKey)
				m.agentsUI.models.filterShown = true
				m.agentsUI.models.collapsed = map[string]bool{groupKeyForGlobal("lithe-relay"): true}
			},
		},
		{
			id: "agents-drift-and-plugin-settings",
			setup: func(m *Model) {
				m.toggleAgentDetail(alphaKey)
			},
		},
	}

	for _, lang := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"light", "dark"} {
			for _, sc := range scenarios {
				t.Run(sc.id+"-"+theme+"-"+lang.Code(), func(t *testing.T) {
					w, _, _, _ := newAgentsStage3Window(t, lang, theme == "dark")
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					width, height := windowWidth, 960
					if sc.id == "agents-model-list-narrow" {
						width, height = windowMinWidth, windowMinHeight
					}
					if err := session.Resize(width, height); err != nil {
						t.Fatal(err)
					}
					if sc.setup != nil {
						sc.setup(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					name := sc.id + "-" + theme + "-" + lang.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
