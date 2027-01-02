//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualExperimentalLabel(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the experimental label")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		for _, tab := range []string{"installed", "marketplace"} {
			t.Run(look.theme+"/"+tab, func(t *testing.T) {
				w := describedWindow(look.language, func(string) {})
				w.ctrl.opts.SystemDark = func() bool { return look.theme == "dark" }
				w.installed.selected = describedPlugin
				if tab == "marketplace" {
					w.pluginTab = pluginTabMarketplace
					w.market.chooseSource(1)
				}
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.until("the plugins", func() bool { return w.market.status == marketReady && !w.market.active })
				d.click("Described Tools")
				d.pump()
				if err := session.Screenshot(filepath.Join(out, "experimental-"+tab+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
