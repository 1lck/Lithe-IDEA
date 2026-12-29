//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualGenerationWorkspaceExports(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	offered := []string{"dev.lithe.test.first", "dev.lithe.test.second"}
	for _, look := range []struct {
		theme string
		lang  i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		for _, mode := range []string{"selected", "missing", "none"} {
			t.Run(look.theme+"-"+mode, func(t *testing.T) {
				stored := AIGenerationSettings{}
				if mode == "selected" {
					stored.InlineEditPluginID = offered[0]
				} else if mode == "missing" {
					stored.InlineEditPluginID = "dev.lithe.test.removed"
				}
				o := Options{
					Language:         func() i18n.Language { return look.lang },
					Text:             func() *i18n.Messages { return i18n.For(look.lang) },
					SystemLanguage:   look.lang,
					AIGeneration:     func() AIGenerationSettings { return stored },
					SetAIGeneration:  func(AIGenerationSettings) {},
					InlineGenerators: func() []string { return offered },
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
				d.until("inline edit plugin selection", func() bool { return d.has(w.text.Keymap.InlineEdit) })
				if err := session.Screenshot(filepath.Join(out, look.theme+"-"+mode+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
