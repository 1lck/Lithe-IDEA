//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/vivaui/viva/headless"
)

// TestVisualUnreviewedPlugin renders an unreviewed plugin in the marketplace, in both install
// steps and on the Installed tab. Opt in with -tags 'vivahead lithevisual' and
// LITHE_VISUAL_OUTPUT_DIR.
func TestVisualUnreviewedPlugin(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the unreviewed plugin")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.English}, {"light", i18n.Chinese}} {
		t.Run(look.theme, func(t *testing.T) {
			var feedback PluginInstallFeedback
			w := unreviewedWindow(look.language, func(_ core.MarketplacePlugin, install PluginInstallFeedback) { feedback = install })
			w.sess.values.Theme = look.theme
			config := w.config()
			config.Width, config.Height = 1100, 720
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			shot := func(name string) {
				t.Helper()
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				d.pump()
				if err := session.Screenshot(filepath.Join(out, "unreviewed-"+name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			d.until("the listings", func() bool { return w.market.status == marketReady && !w.market.active })
			w.market.selected = unreviewedPlugin
			shot("detail")
			d.installSelected(look.language)
			shot("download")
			d.click(i18n.Shared(look.language, "native.download"))
			decision := pluginReviewDecision(t, w, feedback, plugintrust.Review{Permissions: []string{"backend.run", "network.connect"}}, false)
			d.until("the permissions", func() bool { return w.install.review.Load() != nil })
			shot("review")
			d.click(i18n.Shared(look.language, "desktop.marketplace.confirmInstall"))
			expectPluginDecision(t, decision, true)
			feedback.Finish(false)
			d.pump()
			w.dismissPluginInstall()
			w.pluginTab = pluginTabInstalled
			shot("installed")
		})
	}
}
