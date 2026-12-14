//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualCommitAPI(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme string
		lang  i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		for _, mode := range []string{"cli", "custom"} {
			t.Run(look.theme+"-"+mode, func(t *testing.T) {
				o := Options{
					Language:       func() i18n.Language { return look.lang },
					Text:           func() *i18n.Messages { return i18n.For(look.lang) },
					SystemLanguage: look.lang,
				}
				if mode == "custom" {
					o.CommitAPI = func() ai.CommitAPI {
						return ai.CommitAPI{Endpoint: "https://example.test/v1", Protocol: "responses", Model: "example-model"}
					}
					o.SaveCommitAPI = func(ai.CommitAPI, ai.CommitAPI, string, func(error)) { t.Error("unexpected save") }
				}
				w := newWindow(NewController(o), Values{Language: look.lang.Code(), Theme: look.theme})
				w.sess.page = pageAIGeneration
				w.sess.open[pageAI] = true
				w.generation.read.loaded = true
				cfg := w.config()
				cfg.Width, cfg.Height = 1040, 860
				session, err := headless.Open(cfg, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.pump()
				if err := session.Screenshot(filepath.Join(out, look.theme+"-"+mode+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
