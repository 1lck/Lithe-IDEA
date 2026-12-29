//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualTreeNameSettings(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(theme+"-"+language.Code(), func(t *testing.T) {
				w := newWindow(NewController(Options{
					Text:           func() *i18n.Messages { return i18n.For(language) },
					Language:       func() i18n.Language { return language },
					SystemLanguage: language, SystemDark: func() bool { return theme == "dark" },
				}), Values{Theme: theme, Language: language.Code()})
				config := w.config()
				config.Width, config.Height = 1080, 900
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.pump()
				if err := session.Screenshot(filepath.Join(out, "tree-name-"+theme+"-"+language.Code()+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
