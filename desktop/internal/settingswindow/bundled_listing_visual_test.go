//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualBundledListing renders a shipped plugin's introduction on both tabs of the plugin
// page. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualBundledListing(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the introduction")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.English}, {"light", i18n.Chinese}} {
		for name, tab := range map[string]int{"market": pluginTabMarketplace, "installed": pluginTabInstalled} {
			t.Run(name+"-"+look.theme, func(t *testing.T) {
				w := describedWindow(look.language, func(string) {})
				w.sess.values.Theme = look.theme
				w.pluginTab, w.installed.selected = tab, describedPlugin
				if tab == pluginTabMarketplace {
					w.market.chooseSource(1)
				}
				config := w.config()
				config.Width, config.Height = 1100, 720
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.until("the listing", func() bool { return w.market.status == marketReady && !w.market.active })
				d.pump()
				if err := session.Screenshot(filepath.Join(out, "bundled-listing-"+name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
