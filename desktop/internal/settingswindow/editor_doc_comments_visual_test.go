//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualEditorDocCommentsSettingsWrap captures the Editor settings page at minimum and
// default widths across English/Chinese and light/dark themes to verify the doc-comment switches
// wrap cleanly inside the card when narrow and stay side by side when there is room.
func TestVisualEditorDocCommentsSettingsWrap(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture editor doc comment settings")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	scenes := []struct {
		name     string
		language i18n.Language
		theme    string
		width    int
		height   int
	}{
		{name: "en-light-min", language: i18n.English, theme: "light", width: windowMinWidth, height: 1200},
		{name: "en-dark-min", language: i18n.English, theme: "dark", width: windowMinWidth, height: 1200},
		{name: "zh-light-min", language: i18n.Chinese, theme: "light", width: windowMinWidth, height: 1200},
		{name: "zh-dark-min", language: i18n.Chinese, theme: "dark", width: windowMinWidth, height: 1200},
		{name: "en-light-default", language: i18n.English, theme: "light", width: windowWidth, height: 900},
	}
	for _, scene := range scenes {
		t.Run(scene.name, func(t *testing.T) {
			lang := scene.language
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(lang) },
				Language:       func() i18n.Language { return lang },
				SystemLanguage: lang,
				SystemDark:     func() bool { return scene.theme == "dark" },
			}), Values{
				Theme:    scene.theme,
				Language: lang.Code(),
				Window:   WindowState{Width: scene.width, Height: scene.height},
			})
			w.sess.page = pageEditor
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			if err := session.Screenshot(filepath.Join(out, scene.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
