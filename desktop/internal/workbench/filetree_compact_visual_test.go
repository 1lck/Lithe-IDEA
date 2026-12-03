//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// compactVisualFiles is a project in which src/main/java/com/lithe and src/test/java/com/lithe
// are chains of folders that hold one folder each.
var compactVisualFiles = []string{
	"src/main/java/com/lithe/App.java",
	"src/main/java/com/lithe/util/Strings.java",
	"src/main/resources/app.properties",
	"src/test/java/com/lithe/AppTest.java",
	"build.gradle",
	"README.md",
}

// TestVisualCompactFolders captures the project tree with compact folders on, its view
// options open, and off, and the Commit window's directory tree with compact folders on.
func TestVisualCompactFolders(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	open := func(t *testing.T, kernel Kernel, theme, language string) (*harness, *headless.Session) {
		prefs := store.At(t.TempDir())
		if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language}); err != nil {
			t.Fatal(err)
		}
		var session *headless.Session
		h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
			config.Width, config.Height = 1000, 640
			var err error
			session, err = headless.Open(config, nil, headless.Options{Scale: 1})
			if err != nil {
				return nil, nil, err
			}
			return session.Driver(), session.Close, nil
		})
		return h, session
	}
	shot := func(t *testing.T, h *harness, session *headless.Session, name string) {
		t.Helper()
		h.settle()
		if err := session.Screenshot(filepath.Join(out, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			suffix := "-" + theme + "-" + language + ".png"
			t.Run("tree-"+theme+"-"+language, func(t *testing.T) {
				root := t.TempDir()
				writeTreeFiles(t, root, compactVisualFiles...)
				h, session := open(t, &testKernel{Client: core.NewClient()}, theme, language)
				p := h.openTree(t, root)
				// src/main/java is marked as sources, so it keeps its own row above com/lithe,
				// while the unmarked test/java/com/lithe shares one.
				ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
				defer cancel()
				_, rules, err := core.NewClient().SetDirectoryRole(ctx, "src/main/java", "sources", false, core.EmptyDirectoryRules())
				if err != nil {
					t.Fatal(err)
				}
				// The project's stored rules are read once in the background; the mark goes in after.
				h.await("the project's directory rules", func() bool { return p.indexing.loaded })
				h.app.post(func(*App) { p.indexing.rules = rules })
				h.settle()
				h.click(center(h.treeAction(treeActionExpand).Bounds))
				h.await("the expanded compact tree", func() bool {
					n := p.tree.find("src/test/java/com/lithe")
					lithe := p.tree.find("src/main/java/com/lithe")
					return treeIdle(p) && !p.tree.rowsDirty && n != nil && n.listed && lithe != nil && lithe.head == p.tree.find("src/main/java/com")
				})
				h.click(center(h.treeAction(treeActionOptions).Bounds))
				shot(t, h, session, "compact-folders-tree-on"+suffix)
				h.popupClick(h.shared("desktop.files.compactFolders"))
				h.await("the tree without compact folders", func() bool {
					return treeIdle(p) && !p.tree.rowsDirty && !h.app.compactFolders()
				})
				shot(t, h, session, "compact-folders-tree-off"+suffix)
			})
			t.Run("commit-"+theme+"-"+language, func(t *testing.T) {
				root := newTestRepository(t)
				writeTreeFiles(t, root, compactVisualFiles...)
				gitRun(t, root, "add", "src", "build.gradle")
				h, session := open(t, &gitKernel{Client: core.NewClient()}, theme, language)
				h.openCommit(root)
				h.clickNamed(h.shared("git.viewOptions"))
				h.clickNamed(h.shared("git.groupByDirectory"))
				h.clickNamed(h.shared("git.viewOptions"))
				shot(t, h, session, "compact-folders-commit"+suffix)
			})
		}
	}
}
