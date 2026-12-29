//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualBuiltinKeymapSchemes captures the Keymap settings page with the built-in
// IDEA and VS Code schemes selected across dark/light themes and en-US/zh-Hans.
func TestVisualBuiltinKeymapSchemes(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		schemeID   string
		schemeName string
		theme      string
		language   i18n.Language
	}{
		{name: "idea-dark-zh-Hans", schemeID: "builtin:idea", schemeName: "IDEA", theme: "dark", language: i18n.Chinese},
		{name: "idea-light-en-US", schemeID: "builtin:idea", schemeName: "IDEA", theme: "light", language: i18n.English},
		{name: "vscode-dark-en-US", schemeID: "builtin:vscode", schemeName: "VS Code", theme: "dark", language: i18n.English},
		{name: "vscode-light-zh-Hans", schemeID: "builtin:vscode", schemeName: "VS Code", theme: "light", language: i18n.Chinese},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			language := tc.language
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(language) },
				Language:       func() i18n.Language { return language },
				SystemLanguage: language,
				SystemDark:     func() bool { return tc.theme == "dark" },
			}), Values{Language: language.Code(), Theme: tc.theme})
			w.sess.page = pageKeymap
			config := w.config()
			config.Width, config.Height = 1120, 860
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			label := func(key string) string { return i18n.Shared(language, "desktop.keymapSchemes."+key) }
			d.click(label("scheme"))
			d.pump()
			d.click(tc.schemeName)
			d.pump()
			if got := w.sess.values.KeymapSchemes.Active; got != tc.schemeID {
				t.Fatalf("active scheme = %q, want %q", got, tc.schemeID)
			}
			if !d.hit(label("rename")).Disabled || !d.hit(label("delete")).Disabled || d.hit(label("saveAs")).Disabled {
				t.Fatalf("built-in scheme button states wrong for %s", tc.schemeID)
			}
			if err := session.Screenshot(filepath.Join(out, "keymap-schemes-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
