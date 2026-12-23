//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualInstalledInterfaceFilter renders the Installed list with the filter menu open, with
// the declarative filter chosen and with the help of the interface filters shown. Opt in with
// -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualInstalledInterfaceFilter(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the interface filters")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.English}, {"light", i18n.Chinese}} {
		t.Run(look.theme, func(t *testing.T) {
			w := interfaceFilterWindow(look.language, look.theme)
			config := w.config()
			config.Width, config.Height = 1100, 720
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			shoot := func(name string) {
				if err := session.Screenshot(filepath.Join(out, "interface-filter-"+name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.pump()
			d.click(i18n.Shared(look.language, "native.filterResults"))
			if err := d.driver.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			shoot("menu")
			d.click(i18n.Shared(look.language, "desktop.plugins.interfaceDeclarative"))
			d.pump()
			if want := []string{"Mixed Panels", "Settings Page"}; !slices.Equal(w.installed.listed(), want) {
				t.Fatalf("the declarative filter lists %q, want %q", w.installed.listed(), want)
			}
			shoot("chosen")
			help := i18n.Shared(look.language, "desktop.plugins.interfaceHelp")
			info := d.hintHit(help).Bounds
			if err := d.driver.Move(info.X+info.Width/2, info.Y+info.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := d.driver.Advance(2 * time.Second); err != nil {
				t.Fatal(err)
			}
			if !d.showsHelp(help) {
				t.Fatal("the help of the interface filters is not shown")
			}
			shoot("help")
		})
	}
}
