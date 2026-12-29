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

func TestVisualToolchainConsumerPreferences(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR for visual evidence")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
			t.Run(theme+"-"+lang.Code(), func(t *testing.T) {
				loader := newFakeConsumerPrefsLoader("", "")
				w := newWindow(NewController(Options{
					Text:           func() *i18n.Messages { return i18n.For(lang) },
					Language:       func() i18n.Language { return lang },
					SystemLanguage: lang,
					SystemDark:     func() bool { return theme == "dark" },
					Toolchains:     loader,
				}), Values{Theme: theme, Language: lang.Code()})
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
				d.until("consumer overrides loaded", func() bool {
					return w.toolchains.current().loaded && w.toolchains.view.ready && w.toolchains.consumerPrefs.loaded && !w.toolchains.busy()
				})
				capture("consumer-inherited")

				selectLabel := i18n.SharedFormat(lang, "desktop.toolchains.consumerChoiceLabel", map[string]string{
					"consumer": "Synthetic Engine",
				})
				d.click(selectLabel)
				d.pump()
				d.click("2.0.0 · /fixture/compiler-2")
				d.until("consumer override drafted", func() bool {
					return w.toolchains.consumerPrefs.drafts() == 1
				})
				capture("consumer-modified")
			})
		}
	}
}
