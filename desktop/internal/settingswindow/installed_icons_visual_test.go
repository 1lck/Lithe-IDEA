//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualInstalledPluginIcons renders the production Installed tab with synthetic, offline SVG
// bytes: one plugin whose index listing names an icon, one listed without an icon and one the
// index does not list. Every row and the header start as initials; once the read finishes, only
// the first becomes the SVG. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualInstalledPluginIcons(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Installed tab icons")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(language.Code()+"-"+theme, func(t *testing.T) {
				release := make(chan struct{})
				var once sync.Once
				t.Cleanup(func() { once.Do(func() { close(release) }) })
				w := installedIconWindow(func(ctx context.Context, address string) (gfx.Icon, error) {
					select {
					case <-release:
						return compileTestIcon(address)
					case <-ctx.Done():
						return gfx.Icon{}, ctx.Err()
					}
				})
				w.ctrl.opts.Language = func() i18n.Language { return language }
				w.ctrl.opts.Text = func() *i18n.Messages { return i18n.For(language) }
				w.sess.values.Theme = theme
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.pump()
				name := "installed-icons-" + language.Code() + "-" + theme
				if err := session.Screenshot(filepath.Join(out, name+"-loading.png")); err != nil {
					t.Fatal(err)
				}
				once.Do(func() { close(release) })
				waitForMarketIconFrame(d, "the SVG replacing the installed plugin's initials", func() bool { return !d.text("BI") })
				if !d.text("PP") || !d.text("LP") {
					t.Fatal("a plugin without an index icon lost its initials")
				}
				if err := session.Screenshot(filepath.Join(out, name+"-loaded.png")); err != nil {
					t.Fatal(err)
				}
				session.Close()

				// Capture the very first view of the next window, before its index returns.
				w.ctrl.opts.Marketplace = func(ctx context.Context) (marketplace.Snapshot, error) {
					ctx, cancel := context.WithTimeout(ctx, marketIconTimeout)
					defer cancel()
					<-ctx.Done()
					return marketplace.Snapshot{}, ctx.Err()
				}
				next := newWindow(w.ctrl, Values{Theme: theme})
				next.sess.page = pagePlugins
				reopened, err := headless.Open(next.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(reopened.Close)
				if err := reopened.Screenshot(filepath.Join(out, name+"-reopened.png")); err != nil {
					t.Fatal(err)
				}
				first := &windowDriver{t: t, w: next, driver: reopened.Driver()}
				if !first.text("Brand Icon") || first.text("BI") || !first.text("PP") || !first.text("LP") {
					t.Fatal("reopening before the index arrives should keep the loaded icon and both fallbacks")
				}
			})
		}
	}
}
