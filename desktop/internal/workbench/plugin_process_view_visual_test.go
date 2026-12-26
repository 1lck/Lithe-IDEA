//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualPluginProcessView captures a tool window whose plugin draws it in its own process:
// with a menu that reaches past the tool window, and after that process ended. Then the plugin draws
// in two editor tabs.
func TestVisualPluginProcessView(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, variant := range []struct{ theme, language, title string }{{"light", "zh-Hans", "调色板"}, {"dark", "en-US", "Palette"}} {
		t.Run(variant.theme, func(t *testing.T) {
			kernel := newWorkbenchPluginViewKernel()
			started := drawnByAProcess(t, kernel, 200)
			var session *headless.Session
			h := newHarnessWithDriver(t, processViewOptions(t, kernel, variant.theme, variant.language, variant.title), func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1100, 720
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			openUIPlugin(h)
			screenshot := func(scene string) {
				t.Helper()
				if err := session.Screenshot(filepath.Join(out, "process-view-"+scene+"-"+variant.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			showProcessView(h, true)
			h.awaitWithin(20*time.Second, "the plugin's picture", func() bool { return h.shows("Amber 100") })
			h.click(center(h.pageHit("Sort").Bounds))
			h.awaitWithin(20*time.Second, "the plugin's menu", func() bool { return h.shows("By brightness") })
			screenshot("menu")
			stopped := i18n.SharedFormat(h.app.language(), "desktop.processView.stopped", map[string]string{"title": variant.title})
			(<-started)()
			h.awaitWithin(20*time.Second, "the notice", func() bool { return h.shows(stopped) })
			screenshot("stopped")

			showProcessView(h, false)
			for _, key := range []string{"first", "second"} {
				if err := openView(h, pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID, Key: key, Title: variant.title}); err != nil {
					t.Fatal(err)
				}
				h.awaitWithin(20*time.Second, "the plugin's picture in a tab", func() bool { return h.shows("Amber 100") })
			}
			screenshot("tabs")
		})
	}
}
