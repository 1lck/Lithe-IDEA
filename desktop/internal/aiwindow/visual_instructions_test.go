//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualInstructions renders each of instructionScenes over the synthetic data, in the light
// palette in Chinese and the dark one in English. Opt in with -tags 'vivahead lithevisual' and
// LITHE_VISUAL_OUTPUT_DIR.
func TestVisualInstructions(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Instructions tab")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []struct {
		language i18n.Language
		theme    string
	}{{i18n.Chinese, "light"}, {i18n.English, "dark"}}
	for _, look := range looks {
		for _, scene := range instructionScenes() {
			t.Run(scene.id+"-"+look.theme+"-"+look.language.Code(), func(t *testing.T) {
				w, log := openScenario(t, look.language, look.theme == "dark", scene.page)
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				settle(t, w.model)
				scene.setUp(w.model)
				settle(t, w.model)
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
				if err := session.Rest(); err != nil {
					t.Fatal(err)
				}
				if len(log.failures) != 0 && !scene.logged {
					t.Fatalf("calls failed: %v", log.failures)
				}
				name := scene.id + "-" + look.theme + "-" + look.language.Code() + ".png"
				if err := session.Screenshot(filepath.Join(out, name)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
