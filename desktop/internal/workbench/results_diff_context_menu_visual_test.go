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

// TestVisualResultsAndDiffContextMenus captures the results panel (Problems, Find Usages,
// Find in Files) and Diff tab context menus in dark/zh-Hans and light/en themes.
func TestVisualResultsAndDiffContextMenus(t *testing.T) {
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
			{"problems-menu", func(t *testing.T, h *harness, dir string) {
				p := h.openTree(t, dir)
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				h.app.pluginDiagnostics = map[string]*plugindiag.Set{"demo": problemSet(t,
					plugindiag.Diagnostic{
						FileKey: filepath.Join(dir, "Helper.go"), DisplayPath: "Helper.go",
						Line: 2, Column: 1, Severity: plugindiag.SeverityError, Message: "undefined symbol helperCall",
					},
				)}
				h.app.markProblemsChanged()
				openProblemsPanel(t, h)
				h.clickNamed(problemsTab(h, true, 1))
				awaitProblems(t, h)
				diagKey := problemsDiagnosticRow(t, h, "undefined symbol helperCall")
				h.rightClickNamed(problemsRowNamed(t, h, diagKey))
			}},
			{"references-menu", func(t *testing.T, h *harness, dir string) {
				p := h.openTree(t, dir)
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
			{"search-menu", func(t *testing.T, h *harness, dir string) {
				h.app.searchView.delay = 0
				p := h.openTree(t, dir)
				h.click(center(h.button(itemFind)))
				if err := h.driver.Click(center(h.hit(searchQueryID)).X, center(h.hit(searchQueryID)).Y); err != nil {
					t.Fatal(err)
				}
				if err := h.driver.Type("helperCall"); err != nil {
					t.Fatal(err)
				}
				awaitDocumentState(t, h, func() bool {
					return !p.search.loading && len(p.search.matches) >= 2 && len(p.search.presentation.Rows) > 0
				})
				h.settle()
				matchLabel := searchMatchLabel(p.search.matches[0])
				rightClickOption(t, h, matchLabel)
			}},
			{"diff-menu", func(t *testing.T, h *harness, dir string) {
				filePath := filepath.Join(dir, "Helper.go")
				if err := os.WriteFile(filePath, []byte("package main\n\nfunc helperCall() { println(\"updated\") }\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				p := h.openCommit(dir)
				d := openDiffTab(t, h, p, "Helper.go")
				h.app.setDiffMode(p, d, true, true)
				h.redraw()
				h.settle()
				if d.after == nil || d.after.view == nil {
					t.Fatal("missing split after editor")
				}
				d.after.view.SetSelection(0, len("package main"))
				d.lastFocused = d.after
				h.redraw()
				h.settle()
				rightClickDiffPane(t, h, d.after)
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
