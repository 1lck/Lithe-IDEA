//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualModels renders each of modelScenes over the synthetic data, in the light palette in
// Chinese and the dark one in English, with the host's commands given as the app gives them (so a
// row has the button that updates its CLI), and the scenes that depend on the width again at the
// narrowest the window goes. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualModels(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the model catalog")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	// narrow are the scenes captured again at the window's minimum width.
	// There the effort is in the details, so its list is captured from them.
	narrow := map[string]bool{"models-agents": true, "models-picker": true, "models-folded": true, "models-folded-menu": true}
	looks := []struct {
		language i18n.Language
		theme    string
	}{{i18n.Chinese, "light"}, {i18n.English, "dark"}}
	for _, look := range looks {
		for _, scene := range modelScenes() {
			widths := []struct {
				suffix string
				width  int
			}{{"", windowWidth}}
			if narrow[scene.id] {
				widths = append(widths, struct {
					suffix string
					width  int
				}{"-narrow", windowMinWidth})
			}
			for _, size := range widths {
				t.Run(scene.id+size.suffix+"-"+look.theme+"-"+look.language.Code(), func(t *testing.T) {
					w, log := openAgentsWindow(t, look.language, look.theme == "dark", &agentsHost{}, nil)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					scene.setUp(w.model)
					settle(t, w.model)
					if err := session.Resize(size.width, windowHeight); err != nil {
						t.Fatal(err)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 && !scene.logged {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := scene.id + size.suffix + "-" + look.theme + "-" + look.language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
