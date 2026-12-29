//go:build vivahead && lithevisual

package logwindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualExportSheetDisabledInputs captures enabled and busy-locked states of the
// diagnostic export sheet across dark/light themes and zh-Hans/en locales.
func TestVisualExportSheetDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, dark := range []bool{true, false} {
			look := map[bool]string{true: "dark", false: "light"}[dark] + "-" + language.Code()
			t.Run(look, func(t *testing.T) {
				fx := newExportFixture(t)
				fx.model.started = true
				fx.model.follows = false
				fillRecords(fx.model, 20)
				w := newWindow(NewController(WindowOptions{
					Text: func() *i18n.Messages { return i18n.For(language) },
					Dark: func() bool { return dark },
				}), fx.model)
				woke := make(chan struct{}, 1)
				fx.model.opts.Wake = func() {
					w.inv.Invalidate()
					select {
					case woke <- struct{}{}:
					default:
					}
				}
				session, err := headless.Open(w.config(), nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				driver := session.Driver()
				settleWindow(t, driver)

				clickLabeled(t, driver, w.text.Logs.ExportLabel)
				waitExportState(t, driver, woke, "staged export preview", func() bool {
					return fx.model.export.phase == exportAwaiting
				})
				settleWindow(t, driver)
				if err := session.Screenshot(filepath.Join(out, "log-export-enabled-"+look+".png")); err != nil {
					t.Fatal(err)
				}

				savedPhase := fx.model.export.phase
				fx.model.export.phase = exportExporting
				t.Cleanup(func() {
					if fx.model.export.phase == exportExporting {
						fx.model.export.phase = savedPhase
					}
				})
				w.inv.Invalidate()
				settleWindow(t, driver)
				if err := session.Advance(100 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(out, "log-export-busy-"+look+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
