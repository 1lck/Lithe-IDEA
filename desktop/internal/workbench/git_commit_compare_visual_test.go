//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualLogCommitCompareWithLocal captures the Git Log commit context menu with Compare with
// Local and the resulting read-only commit-vs-working-tree Diff tab in dark/zh-Hans and light/en.
func TestVisualLogCommitCompareWithLocal(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []struct {
			id   string
			show func(t *testing.T, h *harness, p *project)
		}{
			{"commit-menu", func(t *testing.T, h *harness, p *project) {
				h.logRowMenu("initial")
			}},
			{"commit-compare-diff", func(t *testing.T, h *harness, p *project) {
				h.logRowMenu("initial")
				h.click(center(h.popupHit(h.shared("desktop.contextMenu.compareWithLocal"))))
				h.await("commit comparison diff tab ready", func() bool {
					return !p.log.comparing && len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil
				})
				h.app.setDiffMode(p, p.diffs.list[0], true, true)
				h.redraw()
				h.settle()
			}},
		} {
			t.Run(scene.id+"-"+look.theme, func(t *testing.T) {
				dir := newCommitCompareRepository(t)
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1200, 760
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				p := h.openLog(t, dir)
				scene.show(t, h, p)
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, scene.id+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
