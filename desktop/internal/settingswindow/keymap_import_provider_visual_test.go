//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/headless"
)

func TestVisualPluginKeymapImport(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	provider := KeymapImportProvider{PluginID: "dev.lithe.test.keymap", ProviderID: "fixture", DisplayName: "Fixture Keymap"}
	sourceDir := filepath.Join(t.TempDir(), "FixtureEditor", "User")
	for _, look := range []struct {
		theme    string
		language i18n.Language
		suffix   string
	}{
		{"light", i18n.English, "light-en"},
		{"dark", i18n.English, "dark-en"},
		{"light", i18n.Chinese, "light-zh"},
		{"dark", i18n.Chinese, "dark-zh"},
	} {
		t.Run(look.suffix, func(t *testing.T) {
			opts := Options{
				Language: func() i18n.Language { return look.language },
				Text:     func() *i18n.Messages { return i18n.For(look.language) },
				KeymapImportProviders: func(context.Context) ([]KeymapImportProvider, error) {
					return []KeymapImportProvider{provider}, nil
				},
				ImportKeymapFromProvider: func(context.Context, string, string, string, []string) (PluginKeymapImportResult, error) {
					return PluginKeymapImportResult{
						Path: sourceDir,
						Incoming: core.KeymapImportIncoming{
							Bindings: []core.KeymapImportCommandBindings{
								{CommandID: shortcuts.GoToLine, Keys: []core.KeymapImportShortcut{{Key: "g", Modifiers: []string{"control", "alt"}}}},
								{CommandID: shortcuts.FindAction, Keys: []core.KeymapImportShortcut{{Key: "a", Modifiers: []string{"meta", "shift"}}}},
							},
						},
						Revalidate: func(context.Context) error { return nil },
					}, nil
				},
			}
			w := newWindow(NewController(opts), Values{Language: look.language.Code(), Theme: look.theme})
			w.sess.page = pageKeymap
			if !w.reduceScheme(core.KeymapSchemeRequest{}) {
				t.Fatal(w.scheme.failure)
			}
			w.openKeymapImport()
			w.keyImport.providers = []KeymapImportProvider{provider}
			w.keyImport.providersLoaded = true
			w.keyImport.format = pluginKeymapSource(provider.PluginID, provider.ProviderID)
			w.keyImport.name.SetText("Fixture Keys")
			state, current := w.keymapImportInputs()
			work := &keymapImportWork{
				Path:           sourceDir,
				Format:         w.keyImport.format,
				PluginID:       provider.PluginID,
				ProviderID:     provider.ProviderID,
				ImportProvider: opts.ImportKeymapFromProvider,
				State:          state,
				Current:        current,
			}
			result, err := runKeymapImport(t.Context(), work)
			if err != nil {
				t.Fatal(err)
			}
			w.keyImport.request = work
			w.finishKeymapImport(result, nil)
			session, err := headless.Open(w.config(), nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			if err = session.Driver().Pump(); err != nil {
				t.Fatal(err)
			}
			if err = session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			if err = session.Screenshot(filepath.Join(out, "keymap-import-plugin-"+look.suffix+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
