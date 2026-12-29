//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

// TestVisualContextMenus captures the regrouped context menus with a submenu of each open: the
// editor's Go To, the gutter's menu of a line, a tree row's Copy Path/Reference, the same for
// two marked rows, a tab's Split, and a commit's Copy in the Git log. Each scene is its own
// session over a repository of two commits.
func TestVisualContextMenus(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const java = "package com.example;\n\npublic class DemoClass {\n    void goHome(String city, Integer count) {\n        System.out.println(city);\n    }\n}\n"
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []struct {
			id   string
			show func(t *testing.T, h *harness, p *project, dir string)
		}{
			{"editor-goto", func(t *testing.T, h *harness, p *project, dir string) {
				d := openVisualDocument(t, h, p, filepath.Join(dir, "DemoClass.java"))
				d.view.GoToLine(4)
				h.app.focusDocument(d.id)
				h.settleChain()
				h.rightClickAt(h.topHit(d.hit))
				h.popupClick(h.shared("desktop.contextMenu.goTo"))
			}},
			{"gutter", func(t *testing.T, h *harness, p *project, dir string) {
				d := openVisualDocument(t, h, p, filepath.Join(dir, "DemoClass.java"))
				d.view.GoToNavigation(3, 0, false)
				h.settleChain()
				cell, ok := d.view.CaretRect()
				if !ok {
					t.Fatal("the editor has not painted")
				}
				h.rightClickAt(gfx.Rect{X: cell.X - 30, Y: cell.Y, Width: 12, Height: cell.Height})
			}},
			{"tree-copy-path", func(t *testing.T, h *harness, p *project, dir string) {
				h.rightClickNamed("DemoClass.java")
				h.popupClick(h.shared("native.copyPathReference"))
			}},
			{"tree-batch-copy-path", func(t *testing.T, h *harness, p *project, dir string) {
				h.app.treeModifiedClick(p, p.tree.find("DemoClass.java"), ui.Primary)
				h.app.treeModifiedClick(p, p.tree.find("README.md"), ui.Primary)
				h.settle()
				h.rightClickNamed("README.md")
				h.popupClick(h.shared("native.copyPathReference"))
			}},
			{"tab-split", func(t *testing.T, h *harness, p *project, dir string) {
				openVisualDocument(t, h, p, filepath.Join(dir, "README.md"))
				d := openVisualDocument(t, h, p, filepath.Join(dir, "DemoClass.java"))
				h.frames()
				h.rightClickAt(h.tabHit(d.name))
				h.popupClick(h.shared("desktop.contextMenu.split"))
			}},
			{"log-commit-copy", func(t *testing.T, h *harness, p *project, dir string) {
				h.openLog(t, dir)
				h.logRowMenu("initial")
				h.popupClick(h.shared("menu.copy"))
			}},
		} {
			t.Run(scene.id+"-"+look.theme, func(t *testing.T) {
				dir := newTestRepository(t)
				for name, text := range map[string]string{"DemoClass.java": java, "README.md": "# Demo\n"} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				gitRun(t, dir, "add", ".")
				gitRun(t, dir, "commit", "-m", "second")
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

// openVisualDocument opens path in the editor and waits for its document.
func openVisualDocument(t *testing.T, h *harness, p *project, path string) *document {
	t.Helper()
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatalf("%s did not open", path)
	}
	return d
}

// TestVisualEditorDebugAddToWatchesMenu captures the editor's More Run/Debug submenu with
// Add to Watches during a paused debug session and the resulting Debug tool window with the
// evaluated watch across dark zh-Hans and light en looks.
func TestVisualEditorDebugAddToWatchesMenu(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const code = "package tests\n\nfunc main() {\n    count := 42\n    missing := 0\n    _ = count + missing\n}\n"
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(root, "tests", "debug_source.go")
			if err := os.WriteFile(source, []byte(code), 0o600); err != nil {
				t.Fatal(err)
			}
			opts := debugFixtureOptions(t, debugFixtureManifest)
			opts.Languages = []string{look.language}
			if err := opts.Store.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, opts, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := openDebugPanel(t, h, root)
			defer releaseLaunchedDebug(h, p)

			d := openVisualDocument(t, h, p, source)
			h.clickNamed(h.app.text.Debug.Start)
			awaitStateWithin(t, h, 30*time.Second, "the paused debuggee", func() bool {
				if p.debug.failure != "" {
					t.Fatalf("debug start failed: %s", p.debug.failure)
				}
				return p.debug.state == "paused" && len(p.debug.frames) == 2
			})

			// Close the Debug panel first so the editor context menu + submenu have full vertical
			// space and clicking Add to Watches demonstrates opening Threads & Variables.
			p.debug.section = debugSectionConsole
			if h.app.chrome.isOpen(catalogIndex[itemDebug]) {
				h.app.reduceChrome(core.ToggleChrome(itemDebug))
				h.settle()
			}
			h.click(center(h.topHit(d.hit)))
			d.view.GoToNavigation(3, 4, false)
			h.redraw()
			for range len("count") {
				if err := h.driver.Key(gfx.KeyRight, gfx.ModifierShift); err != nil {
					t.Fatal(err)
				}
			}
			h.settle()
			cell, ok := d.view.CaretRect()
			if !ok {
				t.Fatal("the editor has not painted")
			}
			if err := h.driver.ClickButton(cell.X-cell.Width/2, cell.Y+cell.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			h.settle()
			h.popupClick(h.shared("desktop.contextMenu.moreRunDebug"))
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "editor-debug-add-watch-menu-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.popupClick(h.shared("native.addToWatches"))
			awaitStateWithin(t, h, 20*time.Second, "the added watch to evaluate", func() bool {
				return len(p.debug.watch.entries) == 1 && p.debug.watch.entries[0].value == "42"
			})
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "editor-debug-add-watch-added-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestVisualGutterLineNumbersMenu captures the editor gutter context menu with Show Line Numbers
// checked while line numbers are visible and unchecked after toggling them off, across dark zh-Hans
// and light en looks.
func TestVisualGutterLineNumbersMenu(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const java = "package com.example;\n\npublic class DemoClass {\n    void goHome(String city, Integer count) {\n        System.out.println(city);\n    }\n}\n"
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			if err := os.WriteFile(filepath.Join(dir, "DemoClass.java"), []byte(java), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", ".")
			gitRun(t, dir, "commit", "-m", "second")
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := h.openTree(t, dir)
			d := openVisualDocument(t, h, p, filepath.Join(dir, "DemoClass.java"))
			d.view.GoToNavigation(3, 0, false)
			h.settleChain()
			before, ok := d.view.CaretRect()
			if !ok {
				t.Fatal("the editor has not painted")
			}

			label := h.shared("desktop.contextMenu.showLineNumbers")
			h.rightClickAt(gfx.Rect{X: before.X - 30, Y: before.Y, Width: 12, Height: before.Height})
			h.settleChain()
			hit, ok := h.popupHitEntry(label)
			if !ok || !hit.Checked {
				t.Fatalf("shown %q hit = (%v, %+v), want checked", label, ok, hit)
			}
			if err := session.Screenshot(filepath.Join(out, "gutter-line-numbers-shown-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.click(center(hit.Bounds))
			h.settleChain()
			if h.app.editorPreferences.LineNumbers {
				t.Fatal("LineNumbers stayed true after unchecking Show Line Numbers")
			}
			after, ok := d.view.CaretRect()
			if !ok || after.X >= before.X {
				t.Fatalf("after CaretRect = (%v, %+v), want X < %v", ok, after, before.X)
			}

			h.rightClickAt(gfx.Rect{X: d.lastArea.X + 6, Y: after.Y, Width: 12, Height: after.Height})
			h.settleChain()
			hit, ok = h.popupHitEntry(label)
			if !ok || hit.Checked {
				t.Fatalf("hidden %q hit = (%v, %+v), want unchecked", label, ok, hit)
			}
			if err := session.Screenshot(filepath.Join(out, "gutter-line-numbers-hidden-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
