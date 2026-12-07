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

// TestVisualCommitDirectoryTreeAndDiffFind renders the Commit tool window's grouped directory
// tree (aligned folder/file checkboxes, expand/collapse all toolbar buttons) alongside a Diff
// tab whose find bar is opened via Primary+F, across light/dark themes and zh-Hans/en-US locales.
func TestVisualCommitDirectoryTreeAndDiffFind(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				pref := t.TempDir()
				if err := os.WriteFile(filepath.Join(pref, settingsFile), []byte(`{"theme":"`+theme+`","gitChangesFolderView":true}`), 0o600); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: store.At(pref), Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 760
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := newTestRepository(t)
				writeTreeFiles(t, root,
					"docs/README.md",
					"src/main/java/base/dao/impl/BaseDaoImpl.java",
					"src/main/java/base/dao/IBaseDao.java",
					"src/main/java/base/service/UserService.java",
					"pom.xml",
				)
				gitRun(t, root, "add", "docs/README.md")
				p := h.openCommit(root)
				awaitDocumentState(t, h, func() bool { _, ok := h.findPageHit("src/main/java/base/dao/IBaseDao.java"); return ok })
				tab := openDiffTab(t, h, p, "changed.txt")
				if handled, err := h.driver.ShortcutChord(primaryModifier(), 'f'); err != nil || !handled {
					t.Fatalf("Primary+F handled=%v err=%v", handled, err)
				}
				h.settle()
				if !tab.find.open {
					t.Fatal("Primary+F did not open diff find bar")
				}
				if err := session.Screenshot(filepath.Join(out, "commit-tree-diff-find-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
