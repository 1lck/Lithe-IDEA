//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualEditorFoldingSettings shows the editor page tall enough to hold the code folding
// card with its resolved defaults: imports on, the other three off.
func TestVisualEditorFoldingSettings(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		t.Run(look.theme, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(look.language) },
				Language:       func() i18n.Language { return look.language },
				SystemLanguage: look.language,
				SystemDark:     func() bool { return look.theme == "dark" },
			}), Values{Language: look.language.Code(), Theme: look.theme, Window: WindowState{Width: windowMinWidth, Height: 1200}})
			w.sess.page = pageEditor
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			if err = session.Driver().Pump(); err != nil {
				t.Fatal(err)
			}
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			if !d.hit(i18n.Shared(look.language, "desktop.editorPrefs.folding.imports")).Checked {
				t.Fatal("the imports switch is not on by default")
			}
			if err = session.Screenshot(filepath.Join(out, "editor-folding-settings-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
