//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualCLI renders each of cliScenes over the synthetic data, in the light palette in Chinese and
// the dark one in English, and the scenes that depend on the width again at the narrowest the window
// goes. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualCLI(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the CLI versions and the install area")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []struct {
		language i18n.Language
		theme    string
	}{{i18n.Chinese, "light"}, {i18n.English, "dark"}}
	type size struct {
		suffix string
		width  int
	}
	for _, look := range looks {
		for _, scene := range cliScenes() {
			sizes := []size{{"", windowWidth}}
			if scene.narrow {
				sizes = append(sizes, size{"-narrow", windowMinWidth})
			}
			for _, size := range sizes {
				name := scene.id + size.suffix + "-" + look.theme + "-" + look.language.Code()
				t.Run(name, func(t *testing.T) {
					h := newCLIHarness(t, look.language, look.theme == "dark", scene.setUp)
					session, err := headless.Open(h.w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, h.w.model)
					if scene.act != nil {
						scene.act(t, h)
						settle(t, h.w.model)
					}
					if err := session.Resize(size.width, windowHeight); err != nil {
						t.Fatal(err)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(h.log.failures) != 0 && !scene.logged {
						t.Fatalf("calls failed: %v", h.log.failures)
					}
					if err := session.Screenshot(filepath.Join(out, name+".png")); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
