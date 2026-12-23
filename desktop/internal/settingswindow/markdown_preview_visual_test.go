//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualMarkdownSettings(t *testing.T) {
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
		tag      string
	}{
		{"light", i18n.English, "en-US"},
		{"dark", i18n.English, "en-US"},
		{"light", i18n.Chinese, "zh-Hans"},
		{"dark", i18n.Chinese, "zh-Hans"},
	} {
		t.Run(look.theme+"-"+look.tag, func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(look.language) },
				Language:       func() i18n.Language { return look.language },
				SystemLanguage: look.language,
				SystemDark:     func() bool { return look.theme == "dark" },
			}), Values{Theme: look.theme, Language: look.language.Code()})
			w.sess.page = pageGeneral
			cfg := w.config()
			cfg.Height = 680
			session, err := headless.Open(cfg, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.selectTab(i18n.Shared(look.language, "desktop.settings.tabs.markdown"))
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "markdown-settings-"+look.theme+"-"+look.tag+".png")); err != nil {
				t.Fatal(err)
			}
			helpText := i18n.Shared(look.language, "settings.editor.markdownLoadRemoteImagesHelp")
			infoHit := d.hintHit(helpText)
			ix, iy := infoHit.Bounds.X+infoHit.Bounds.Width/2, infoHit.Bounds.Y+infoHit.Bounds.Height/2
			if err := d.driver.Move(ix, iy); err != nil {
				t.Fatal(err)
			}
			// Move the frame clock past the tooltip hover/fade delay so the screenshot shows it.
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if !d.showsHelp(helpText) {
				t.Fatalf("hovering info button did not display help text %q", helpText)
			}
			if err := session.Screenshot(filepath.Join(out, "markdown-settings-info-"+look.theme+"-"+look.tag+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
