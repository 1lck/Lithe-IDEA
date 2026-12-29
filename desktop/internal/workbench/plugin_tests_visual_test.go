//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualNativeTestRunner captures the actual panel and gutter after each backend report.
func TestVisualNativeTestRunner(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []struct{ theme, lang string }{{"light", "en-US"}, {"dark", "zh-Hans"}} {
		t.Run(spec.theme, func(t *testing.T) {
			var session *headless.Session
			exerciseRunnerMarkers(t, func(options Options) *harness {
				options.Store = themedTestStore(t, spec.theme)
				options.Languages = []string{spec.lang}
				return newHarnessWithDriver(t, options, func(cfg app.Config) (*app.Driver, func(), error) {
					cfg.Width, cfg.Height = 1100, 720
					var err error
					session, err = headless.Open(cfg, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
			}, func(scene string) {
				if err := session.Screenshot(filepath.Join(out, "native-tests-"+spec.theme+"-"+scene+".png")); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}
