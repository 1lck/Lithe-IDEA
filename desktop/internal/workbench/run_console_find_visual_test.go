//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

const findVisualOutput = "[INFO] +- io.quarkus:quarkus-resteasy-reactive-jackson:3.40.1 (compile)\n" +
	"[INFO] |  +- io.quarkus:quarkus-rest-jackson-common:3.40.1 (compile)\n" +
	"[INFO] |  |  \\- io.quarkus.resteasy.reactive:resteasy-reactive-jackson:3.40.1 (compile)\n" +
	"[INFO] +- org.apache.httpcomponents:httpclient:4.5.14 (compile)\n" +
	"[INFO] +- software.amazon.awssdk:sqs:2.31.59 (compile)\n" +
	"[INFO] |  \\- software.amazon.awssdk:third-party-jackson-core:2.31.59 (compile)\n" +
	"[INFO] ok see https://example.test/builds/2026-12-08/resteasy-report.html\n"

// TestVisualRunConsoleFind captures the Run console find bar with highlighted matches in both
// dark (zh-Hans) and light (en) themes.
func TestVisualRunConsoleFind(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(t.TempDir())
			p := h.app.project
			run := &runEntry{id: "run-1", label: "Maven: quarkus:dependency-tree", output: newOutputBuffer(runOutputMaxLines, runOutputBytes)}
			run.find.debounce = -1
			chunk, err := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy()).decode(findVisualOutput)
			if err != nil {
				t.Fatal(err)
			}
			run.output.apply(chunk)
			p.build.runs = append(p.build.runs, run)
			p.build.view = run.id
			if !h.app.chrome.isOpen(catalogIndex[itemRun]) {
				h.app.reduceChrome(core.SetChromeOpen(itemRun, true))
			}
			h.settleChain()
			h.click(consolePoint(t, run, 2, 10))
			h.settleChain()
			if _, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			if err := h.driver.Type("resteasy"); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			h.await("visual find matches", func() bool { return !run.find.pending && len(run.find.matches) == 4 })
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-console-find-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
