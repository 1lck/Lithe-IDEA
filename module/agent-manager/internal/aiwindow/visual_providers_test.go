//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// providersShotHeight is the height of the window the Providers page is captured in: taller than the
// default one, so a screenshot shows an agent's whole card and the bar over the foot.
const providersShotHeight = 1480

// TestVisualAIWindowProviders renders the Providers page over the synthetic data in a tall window,
// for each captured scenario of the page, in both palettes and both languages. Opt in with
// -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualAIWindowProviders(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Providers page")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			for _, scenario := range pageScenarios() {
				if !scenario.captured || scenario.page != PageProviders {
					continue
				}
				t.Run(scenario.id+"-"+theme+"-"+language.Code(), func(t *testing.T) {
					w, log := openScenario(t, language, theme == "dark", scenario.page)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					if err := session.Resize(windowWidth, providersShotHeight); err != nil {
						t.Fatal(err)
					}
					settle(t, w.model)
					if scenario.setUp != nil {
						scenario.setUp(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := "ai-window-" + scenario.id + "-" + theme + "-" + language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
