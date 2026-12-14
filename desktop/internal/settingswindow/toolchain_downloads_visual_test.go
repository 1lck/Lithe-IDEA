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

func TestVisualToolchainDownloads(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR for visual evidence")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
			t.Run(theme+lang.Code(), func(t *testing.T) {
				loader := downloadLoader()
				offers := loader.snapshot.Tools[0].Downloads
				loader.snapshot.Tools[0].Downloads = nil
				w := newWindow(NewController(Options{Text: func() *i18n.Messages { return i18n.For(lang) }, Language: func() i18n.Language { return lang }, SystemLanguage: lang, SystemDark: func() bool { return theme == "dark" }, Toolchains: loader}), Values{Theme: theme, Language: lang.Code()})
				w.sess.page = pageToolchains
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				capture := func(state string) {
					t.Helper()
					if err := session.Advance(time.Second); err != nil {
						t.Fatal(err)
					}
					if err := session.Screenshot(filepath.Join(out, state+"-"+theme+"-"+lang.Code()+".png")); err != nil {
						t.Fatal(err)
					}
				}
				button := i18n.SharedFormat(lang, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(&loader.snapshot.Tools[0])})
				d.until("no offers", func() bool { return d.has("/fixture/compiler") && !w.toolchains.busy() })
				capture("no-offers")
				scope := w.toolchains.current()
				scope.snapshot.Tools[0].Downloads = offers
				d.until("available releases", func() bool { return d.has(button) && !w.toolchains.busy() })
				capture("entry")
				d.click(button)
				install := i18n.Shared(lang, "desktop.toolDownloads.download")
				d.until("download dialog", func() bool { return d.has(install) })
				capture("dialog")
				d.click(i18n.Shared(lang, "desktop.toolDownloads.vendor"))
				d.pump()
				capture("vendors")
				d.click(toolDownloadVendorLabel(&offers[1]))
				d.until("second vendor", func() bool { return d.wrapped(offers[1].URL) })
				d.click(i18n.Shared(lang, "desktop.toolDownloads.locationOptions"))
				d.pump()
				capture("location-options")
				d.click(i18n.Shared(lang, "desktop.toolDownloads.locationManaged"))
				d.until("managed location", func() bool { return w.toolchains.review != nil && w.toolchains.review.managed })
				capture("location-managed")
				d.click(install)
				d.until("installed version", func() bool { return d.has("/managed/compiler-3") })
				d.chooseToolchain("/managed/compiler-3")
				capture("selection")
			})
		}
	}
}
