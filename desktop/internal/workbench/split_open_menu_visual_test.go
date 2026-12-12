//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualSplitAndRightGroupMenus captures the new context menu items in dark/zh-Hans and
// light/en: editor tab Split -> Move to Right Group, Project tree Open in Right Split, and
// Problems / Find Usages row context menus (Jump to Source and Open in Right Split).
func TestVisualSplitAndRightGroupMenus(t *testing.T) {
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
			show func(t *testing.T, h *harness, p *project, dir string)
		}{
			{"tab-move-right-group", func(t *testing.T, h *harness, p *project, dir string) {
				d1 := openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				d2 := openVisualDocument(t, h, p, filepath.Join(dir, "Helper.go"))
				h.rightClickAt(h.tabHit(d2.name))
				h.clickNamed(h.shared("desktop.contextMenu.split"))
				h.clickNamed(h.shared("desktop.contextMenu.splitMoveRight"))
				h.settleChain()
				h.rightClickAt(h.tabHit(d1.name))
				h.popupClick(h.shared("desktop.contextMenu.split"))
			}},
			{"tree-open-right-split", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				h.rightClickAt(h.treeRowHit("Helper.go").Bounds)
			}},
			{"problems-open-right-split", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				h.app.pluginDiagnostics = map[string]*plugindiag.Set{"demo": problemSet(t,
					plugindiag.Diagnostic{
						FileKey: filepath.Join(dir, "Helper.go"), DisplayPath: "Helper.go",
						Line: 2, Column: 1, Severity: plugindiag.SeverityError, Message: "undefined symbol",
					},
				)}
				h.app.markProblemsChanged()
				openProblemsPanel(t, h)
				h.clickNamed(problemsTab(h, true, 1))
				awaitProblems(t, h)
				diagKey := problemsDiagnosticRow(t, h, "undefined symbol")
				h.rightClickNamed(problemsRowNamed(t, h, diagKey))
			}},
			{"references-open-right-split", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				targets := []core.PluginSemanticLocation{
					locationAt(filepath.Join(dir, "Helper.go"), 2, 5),
				}
				h.app.showReferences(p, targets, referenceQuery{}, "helperCall")
				h.await("references rows and lines loaded", func() bool {
					s := &h.app.editor.refs
					return len(s.lines) == len(s.targets) && len(s.lines) > 0 && s.lines[0].Text != ""
				})
				h.settleChain()
				usageIdx := slices.IndexFunc(h.app.editor.refs.rows, func(r core.ReferenceRow) bool {
					return r.Kind == core.ReferenceRowUsage
				})
				if usageIdx < 0 {
					t.Fatal("missing usage row")
				}
				h.rightClickNamed(h.app.referenceRowLabel(usageIdx))
			}},
		} {
			t.Run(scene.id+"-"+look.theme, func(t *testing.T) {
				dir := t.TempDir()
				writeSplitOpenTestFiles(t, dir, map[string]string{
					"Main.go":   "package main\n\nfunc main() {\n\thelperCall()\n}\n",
					"Helper.go": "package main\n\nfunc helperCall() {}\n",
				})
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 780
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				p := h.openTree(t, dir)
				scene.show(t, h, p, dir)
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, scene.id+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
