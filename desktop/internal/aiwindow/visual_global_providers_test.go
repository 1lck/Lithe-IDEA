//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
