//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualRunConfigLaunchOptions captures the Before launch behavior checkboxes
// directly below the Before launch list in dark/zh-Hans and light/en-US, for both
// the default enabled state and activateToolWindow=false with focusToolWindow=true
// (disabled while preserving its checked value).
func TestVisualRunConfigLaunchOptions(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en-US"}} {
		theme, language := look.theme, look.language
		t.Run(theme, func(t *testing.T) {
			temporary := t.TempDir()
			for _, variable := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(variable, temporary)
			}
			root := filepath.Join(t.TempDir(), "LaunchOptionsVisual")
			server := map[string]any{
				"id": "user:server", "name": "Server", "provider": "process.executable", "confidence": "declared",
				"args":         []string{"server", "started"},
				"extensions":   map[string]any{"process": map[string]any{"program": "echo"}},
				"beforeLaunch": []map[string]string{{"configuration": "user:generate"}},
			}
			writeBeforeLaunchDocument(t, root, "local.yaml",
				beforeLaunchEcho("user:generate", "generated-sources"),
				server,
			)
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 820
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			shot := func(scene string) {
				t.Helper()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "runconfig-launch-options-"+scene+"-"+theme+".png")); err != nil {
					t.Fatal(err)
				}
			}

			p := h.openTree(t, root)
			h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
			awaitStateWithin(t, h, 10*time.Second, "the configurations", func() bool {
				s := &p.runConfigs
				return s.generation > 0 && !s.loading && s.configuration("user:server") != nil
			})
			d := &p.runConfigs.dialog
			h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:server") })
			awaitStateWithin(t, h, 10*time.Second, "the editor", func() bool {
				draft := d.drafts["user:server"]
				return draft != nil && draft.form != nil && draft.form.ready() && draft.form.beforeLaunch != nil
			})
			h.settleChain()
			lang := h.app.language()
			beforeHit := h.pageHit(i18n.Shared(lang, "native.collapseSection") + " " + i18n.Shared(lang, "desktop.runConfig.fieldBeforeLaunch"))
			if err := h.driver.Scroll(gfx.ScrollEvent{X: beforeHit.Bounds.X + 20, Y: beforeHit.Bounds.Y, DeltaY: 2000, Precise: true}); err != nil {
				t.Fatal(err)
			}
			shot("default")

			f := d.drafts["user:server"].form
			h.app.post(func(a *App) {
				*f.flags["showSettingsBeforeLaunch"] = true
				*f.flags["focusToolWindow"] = true
				*f.flags["activateToolWindow"] = false
				a.runConfigFormEdited(p, f)
			})
			shot("focus-disabled")
			h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
		})
	}
}
