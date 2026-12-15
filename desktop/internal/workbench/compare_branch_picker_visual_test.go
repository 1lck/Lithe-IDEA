//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func newVisualManyBranchesRepo(t *testing.T) string {
	t.Helper()
	requireTestGit(t)
	dir := filepath.Join(t.TempDir(), "DemoRepo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init")
	gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	write := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Main.go", "package main\n\nfunc main() {\n\tprintln(\"base\")\n}\n")
	write("README.md", "# DemoRepo\n")
	gitRun(t, dir, "add", "Main.go", "README.md")
	gitRun(t, dir, "commit", "-m", "initial")

	for i := 1; i <= 35; i++ {
		name := fmt.Sprintf("branch-%02d", i)
		if i == 35 {
			gitRun(t, dir, "checkout", "-b", name)
			write("Main.go", "package main\n\nfunc main() {\n\tprintln(\"branch-35\")\n}\n")
			gitRun(t, dir, "commit", "-am", "update Main.go on "+name)
			gitRun(t, dir, "checkout", "main")
		} else {
			gitRun(t, dir, "branch", name)
		}
	}
	return dir
}

// TestVisualCompareBranchPicker captures the Other Branches… submenu item and the searchable
// Compare with Branch picker modal (full list and filtered list) in dark/zh-Hans and light/en.
func TestVisualCompareBranchPicker(t *testing.T) {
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
			{"compare-other-branches-submenu", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				openCompareWithBranchSubmenuFromTreeFile(t, h, "Main.go")
			}},
			{"compare-branch-picker-modal", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				openCompareBranchPickerFromTreeFile(t, h, p, "Main.go")
			}},
			{"compare-branch-picker-filtered", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				openCompareBranchPickerFromTreeFile(t, h, p, "Main.go")
				h.typeText("branch-35")
				h.await("filtered branch-35", func() bool {
					return !p.comparePicker.loading && len(p.comparePicker.indices) == 1
				})
			}},
			{"compare-branch-picker-hovered-selection", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "Main.go"))
				openCompareBranchPickerFromTreeFile(t, h, p, "Main.go")
				if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
					t.Fatal(err)
				}
				h.settle()
				var target gfx.Rect
				for _, hit := range h.driver.Snapshot().Hits {
					if hit.Role == gfx.RoleOption && hit.Selected {
						target = hit.Bounds
						break
					}
				}
				if target == (gfx.Rect{}) {
					t.Fatal("missing selected branch row hit")
				}
				pt := center(target)
				if err := h.driver.Move(pt.X, pt.Y); err != nil {
					t.Fatal(err)
				}
			}},
		} {
			t.Run(scene.id+"-"+look.theme, func(t *testing.T) {
				dir := newVisualManyBranchesRepo(t)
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
				p := h.openTree(t, dir)
				h.settleUntil("all local branches loaded", func() bool {
					return p.git.isRepository() && !p.log.loading && len(localCompareBranches(p.log.refs.References)) == 36
				})
				scene.show(t, h, p, dir)
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, scene.id+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
