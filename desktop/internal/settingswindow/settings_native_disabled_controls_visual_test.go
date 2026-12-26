//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualSettingsNativeDisabledControls(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("plugin-settings", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				w, src := pluginSettingsNativeControlsFixture(t, tc.theme, tc.language)
				config := w.config()
				config.Width, config.Height = 1100, 900
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(src.Release)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				waitSettingsEffect(t, d, "plugin settings load", func() bool {
					if w.pluginSettings.failed != nil {
						t.Fatalf("plugin settings load failed: %v", w.pluginSettings.failed)
					}
					return w.pluginSettings.loaded && !w.pluginSettings.running
				})
				scopeLabel := i18n.Shared(tc.language, "desktop.pluginSettings.scope")
				scopeHit, ok := findRoleHit(d, scopeLabel, gfx.RoleCombobox)
				if !ok {
					t.Fatalf("scope combobox %q not found", scopeLabel)
				}
				d.clickHit(scopeHit)
				d.click(i18n.Shared(tc.language, "desktop.pluginSettings.project"))
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "plugin-settings-enabled-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				w.pluginSettings.running = true
				w.inv.Invalidate()
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "plugin-settings-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})

	t.Run("source-entries", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				source := newBlockingNativeFormFixture(moduleFormSource(t))
				w := nativeFormWindow(t, source.nativeFormFixture, tc.language, tc.theme)
				w.ctrl.opts.PluginSettings = source
				config := w.config()
				config.Width, config.Height = 1120, 960
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				t.Cleanup(source.Release)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				openNativeForm(t, w, d)
				d.click("app")
				d.pump()
				d.click("Dependencies")
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "source-entries-enabled-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}

				w.pluginSettings.sources.busy = true
				w.inv.Invalidate()
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "source-entries-busy-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})

	t.Run("command-install-radio", func(t *testing.T) {
		for _, tc := range visualLooks() {
			t.Run(tc.name, func(t *testing.T) {
				f := newFakeCommandInstaller()
				w := commandInstallWindow(f)
				lang := tc.language
				w.ctrl.opts.Language = func() i18n.Language { return lang }
				w.ctrl.opts.Text = func() *i18n.Messages { return i18n.For(lang) }
				w.ctrl.opts.SystemLanguage = lang
				w.ctrl.opts.SystemDark = func() bool { return tc.theme == "dark" }
				w.sess.values.Language = lang.Code()
				w.sess.values.Theme = tc.theme
				config := w.config()
				config.Width, config.Height = 1100, 860
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				missing := i18n.SharedFormat(lang, "desktop.plugins.commandMissing", map[string]string{"commands": "fixture-ls"})
				d.until("missing launch", func() bool { return d.text(missing) })
				d.click(i18n.Shared(lang, "desktop.marketplace.install"))
				prompt := i18n.SharedFormat(lang, "desktop.plugins.commandInstallPrompt", map[string]string{"tool": "Builder", "commands": "fixture-ls"})
				d.until("offer loaded", func() bool { return d.text(prompt) })
				settleVisualTransitions(t, d)
				if err := session.Screenshot(filepath.Join(out, "command-install-radio-"+tc.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	})
}
