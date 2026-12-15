//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualGenerationGlobalProviders captures Settings › AI › Generation choosing a provider of
// AI management: the CLI default with the providers offered, a provider with its model picker,
// and the note shown when AI management has none.
func TestVisualGenerationGlobalProviders(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	offered := []AIGlobalProvider{
		{ID: "relay", Name: "Relay", Usable: true, DefaultModel: "gpt-5.2", Models: []AIGlobalModel{{ID: "gpt-5.2"}, {ID: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5"}}},
		{ID: "team", Name: "Team Anthropic", Usable: true, DefaultModel: "claude-opus-4-1", Models: []AIGlobalModel{{ID: "claude-opus-4-1"}}},
	}
	for _, look := range []struct {
		theme string
		lang  i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		for _, mode := range []string{"cli", "global", "none"} {
			t.Run(look.theme+"-"+mode, func(t *testing.T) {
				stored := AIGenerationSettings{}
				global := offered
				switch mode {
				case "global":
					stored = AIGenerationSettings{Provider: GlobalProviderPrefix + "relay"}
				case "none":
					global = nil
				}
				o := Options{
					Language:          func() i18n.Language { return look.lang },
					Text:              func() *i18n.Messages { return i18n.For(look.lang) },
					SystemLanguage:    look.lang,
					AIGeneration:      func() AIGenerationSettings { return stored },
					SetAIGeneration:   func(AIGenerationSettings) {},
					AIProviders:       func(context.Context) []AIProviderStatus { return nil },
					AIGlobalProviders: func(context.Context) ([]AIGlobalProvider, error) { return global, nil },
					OpenAIProviders:   func() {},
				}
				w := newWindow(NewController(o), Values{Language: look.lang.Code(), Theme: look.theme})
				w.sess.page = pageAIGeneration
				w.sess.open[pageAI] = true
				cfg := w.config()
				cfg.Width, cfg.Height = 1040, 860
				session, err := headless.Open(cfg, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				switch mode {
				case "cli":
					d.until("the CLI providers read", func() bool {
						w.generation.mu.Lock()
						loaded := w.generation.read.loaded
						w.generation.mu.Unlock()
						return loaded && d.has(i18n.Shared(look.lang, "desktop.settings.aiGeneration.sourceCLI"))
					})
				case "global":
					d.until("the global provider and model picker", func() bool {
						return d.has(i18n.Shared(look.lang, "desktop.settings.aiGeneration.model")) &&
							d.has(i18n.Shared(look.lang, "desktop.settings.aiGeneration.manageProviders"))
					})
				case "none":
					d.until("the source switcher", func() bool {
						return d.has(i18n.Shared(look.lang, "desktop.settings.aiGeneration.sourceGlobal"))
					})
					d.click(i18n.Shared(look.lang, "desktop.settings.aiGeneration.sourceGlobal"))
					d.until("the empty AI Management note", func() bool {
						return d.wrapped(i18n.Shared(look.lang, "desktop.settings.aiGeneration.globalNone")) &&
							d.has(i18n.Shared(look.lang, "desktop.settings.aiGeneration.manageProviders"))
					})
				}
				if err := session.Screenshot(filepath.Join(out, look.theme+"-"+mode+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
