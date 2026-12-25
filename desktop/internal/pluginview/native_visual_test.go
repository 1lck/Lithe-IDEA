//go:build vivahead && lithevisual

package pluginview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

type visualConsentHost struct{}

func (visualConsentHost) NativeCandidate(pluginservice.NativeSource) bool { return false }
func (visualConsentHost) ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error) {
	return pluginservice.NativeAdmission{}, nil
}
func (visualConsentHost) RecordOperation(context.Context, core.PluginOperation) {}

// TestVisualNativeConsent captures the unified consent dialog in every state and
// language, over a plain surface the way a tool window or settings region shows it.
// Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualNativeConsent(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the native consent dialog")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	source := pluginservice.NativeSource{
		PluginID: "dev.lithe.test.panel", Version: "0.1.0",
		Package: "/Users/example/Library/Application Support/Lithe Desktop/lithe-plugins/dev.lithe.test.panel/0.1.0",
		View:    core.PluginNativeView{Library: "lib/panel.dylib", SHA256: strings.Repeat("b0261686454c9049724ef23e3717174", 2)},
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, dark := range []bool{true, false} {
			for _, state := range []string{"consent", "failed", "isolated", "unsupported", "crashing", "dismissed", "paused"} {
				name := "native-consent-" + state + "-" + map[bool]string{true: "dark", false: "light"}[dark] + "-" + language.Code()
				t.Run(name, func(t *testing.T) {
					theme := ui.LightTheme()
					if dark {
						theme = ui.DarkTheme()
					}
					background := theme.Background
					inv := &app.Invalidator{}
					v := NewNative(NativeOptions{Host: visualConsentHost{}, Source: source, Language: language, Wake: inv.Invalidate, Failed: func(error) {}, Resume: func() error { return nil }})
					t.Cleanup(v.Close)
					switch state {
					case "failed", "isolated", "unsupported", "crashing":
						v.failed = "desktop.nativeView." + state
					case "dismissed":
						v.dismissed, v.consentOpen = true, false
					case "paused":
						v.paused = true
					}
					page := ui.NewPage(ui.PageConfig{
						View: func() {
							ui.Column().Fill().Background(theme.Background).Children(func() {
								v.Draw(visualPalette(theme, dark), true)
							})
						},
						Theme: &theme, Background: &background, Invalidator: inv,
						EllipsisTooltips: true,
					})
					session, err := headless.Open(desktop.Configure(page, app.Config{Width: 980, Height: 700, Invalidator: inv}), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					if err := session.Advance(time.Second); err != nil { // let the dialog's fade-in settle
						t.Fatal(err)
					}
					if err := session.Screenshot(filepath.Join(out, name+".png")); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
