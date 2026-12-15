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
	"github.com/vivaui/viva/ui"
)

// TestVisualCompareContextMenusAndDiffs captures the Compare with Clipboard, Compare With…,
// Compare Files context menus and their opened comparison diff tabs in dark/zh-Hans and light/en.
func TestVisualCompareContextMenusAndDiffs(t *testing.T) {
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
			show func(t *testing.T, h *harness, dir string)
		}{
			{"editor-compare-menu", func(t *testing.T, h *harness, dir string) {
				p := h.openTree(t, dir)
				mainPath := filepath.Join(dir, "Main.go")
				openVisualDocument(t, h, p, mainPath)
				d := p.docs.byPath(mainPath)
				if d == nil {
					t.Fatal("missing Main.go document")
				}
				d.view.GoToNavigation(0, 0, false)
				h.redraw()
				rightClickEditorDocument(t, h, d)
			}},
			{"tree-compare-files-menu", func(t *testing.T, h *harness, dir string) {
				p := h.openTree(t, dir)
				h.app.treeModifiedClick(p, p.tree.find("Main.go"), ui.Primary)
				h.app.treeModifiedClick(p, p.tree.find("Helper.go"), ui.Primary)
				h.settle()
				rightClickProjectTreePath(t, h, p, "Helper.go")
			}},
			{"compare-clipboard-diff", func(t *testing.T, h *harness, dir string) {
				p := h.openTree(t, dir)
				mainPath := filepath.Join(dir, "Main.go")
				openVisualDocument(t, h, p, mainPath)
				d := p.docs.byPath(mainPath)
				if d == nil {
					t.Fatal("missing Main.go document")
				}
				h.driver.SetClipboard("package main\n\nfunc main() {\n\tprintln(\"clipboard\")\n}\n")
				h.app.compareDocumentWithClipboard(p, d, surfaceContextMenu)
				h.await("clipboard comparison diff tab ready", func() bool {
					return len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil
				})
				h.app.setDiffMode(p, p.diffs.list[0], true, true)
				h.redraw()
				h.settle()
			}},
			{"compare-two-files-diff", func(t *testing.T, h *harness, dir string) {
				p := h.openTree(t, dir)
				h.app.compareTwoPaths(p, filepath.Join(dir, "Main.go"), filepath.Join(dir, "Helper.go"), surfaceContextMenu)
				h.await("two-file comparison diff tab ready", func() bool {
					return len(p.diffs.list) == 1 && !p.diffs.list[0].loading && p.diffs.list[0].file != nil
				})
				h.app.setDiffMode(p, p.diffs.list[0], true, true)
				h.redraw()
				h.settle()
			}},
		} {
			t.Run(scene.id+"-"+look.theme, func(t *testing.T) {
				dir := newTestRepository(t)
				writeSplitOpenTestFiles(t, dir, map[string]string{
					"Main.go":   "package main\n\nfunc main() {\n\thelperCall()\n}\n",
					"Helper.go": "package main\n\nfunc helperCall() {}\n",
				})
				gitRun(t, dir, "add", "Main.go", "Helper.go")
				gitRun(t, dir, "commit", "-m", "initial")

				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 780
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				scene.show(t, h, dir)
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, scene.id+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
