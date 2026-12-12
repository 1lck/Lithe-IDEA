//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

// TestVisualProjectTreeBatchFindAndCommitMenus captures the project tree batch context menu
// with Find in Selected Scope and the Git submenu's Commit N Files entry, plus the resulting
// Find in Files panel scoped to the multi-selection, across dark zh-Hans and light en looks.
func TestVisualProjectTreeBatchFindAndCommitMenus(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			for rel, content := range map[string]string{
				"a.txt":            "first needle\n",
				"sub/b.txt":        "second needle\n",
				"sub/nested/d.txt": "third needle\n",
				"other/c.txt":      "outside needle\n",
			} {
				full := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			gitRun(t, dir, "add", ".")
			gitRun(t, dir, "commit", "-m", "second")
			if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed first needle\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "sub", "b.txt"), []byte("changed second needle\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "sub", "nested", "d.txt"), []byte("changed third needle\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.app.searchView.delay = 0
			p := h.openTree(t, dir)
			h.settleUntil("initial git status", func() bool {
				return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) >= 3
			})

			h.app.treeModifiedClick(p, p.tree.find("a.txt"), ui.Primary)
			h.app.treeModifiedClick(p, p.tree.find("sub"), ui.Primary)
			h.settle()

			rightClickProjectTreePath(t, h, p, "sub")
			findLabel := h.shared("desktop.contextMenu.findInSelectedScope")
			if !h.hasPopupItem(findLabel) {
				t.Fatalf("missing %q in batch menu", findLabel)
			}
			h.popupClick(h.shared("desktop.files.gitSubmenu"))
			commitLabel := i18n.SharedFormat(h.app.language(), "desktop.contextMenu.commitFiles", map[string]string{"count": "3"})
			if !h.hasPopupItem(commitLabel) {
				t.Fatalf("missing %q in batch Git submenu", commitLabel)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "batch-menu-git-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// Re-open the batch menu, trigger Find in Selected Scope, and capture scoped results.
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
			rightClickProjectTreePath(t, h, p, "sub")
			h.popupClick(findLabel)
			h.settleChain()
			h.app.searchView.query.SetText("needle")
			h.app.invalidator.Invalidate()
			h.settleChain()
			awaitStateWithin(t, h, 10*time.Second, "scoped search results", func() bool {
				return !p.search.loading && !p.search.running && len(p.search.matches) == 3
			})
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "batch-find-scoped-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestVisualProjectTreeBatchGitSubmenuStates captures the project tree batch Git submenu in two
// edge states: while Commit is busy (Commit N Files…, Stage, and Unstage all disabled) and when
// the selected items only include non-toggleable unstaged changes (Stage and leading separator omitted).
func TestVisualProjectTreeBatchGitSubmenuStates(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	requireTestGit(t)
	openVisualHarness := func(t *testing.T, theme, language string) (*harness, *headless.Session) {
		t.Helper()
		prefs := store.At(t.TempDir())
		if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
			t.Fatal(err)
		}
		var session *headless.Session
		h := newHarnessWithDriver(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
			config.Width, config.Height = 1280, 800
			var err error
			session, err = headless.Open(config, nil, headless.Options{Scale: 1})
			if err != nil {
				return nil, nil, err
			}
			return session.Driver(), session.Close, nil
		})
		return h, session
	}
	for _, look := range []struct{ theme, language string }{
		{"dark", "zh-Hans"},
		{"light", "en-US"},
		{"dark", "en-US"},
		{"light", "zh-Hans"},
	} {
		t.Run("busy-"+look.theme+"-"+look.language, func(t *testing.T) {
			dir := newTestRepository(t)
			writeTreeFiles(t, dir, "dirty.txt", "staged.txt")
			gitRun(t, dir, "add", ".")
			gitRun(t, dir, "commit", "-m", "second")
			if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("dirty\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("staged\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", "staged.txt")

			h, session := openVisualHarness(t, look.theme, look.language)
			p := h.openTree(t, dir)
			h.settleUntil("initial git status", func() bool {
				return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) >= 2
			})

			h.app.treeModifiedClick(p, p.tree.find("dirty.txt"), ui.Primary)
			h.app.treeModifiedClick(p, p.tree.find("staged.txt"), ui.Primary)
			p.commit.busy = true
			h.settle()

			rightClickProjectTreePath(t, h, p, "staged.txt")
			h.popupClick(h.shared("desktop.files.gitSubmenu"))
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "busy-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
			commitLabel := i18n.SharedFormat(h.app.language(), "desktop.contextMenu.commitFiles", map[string]string{"count": "2"})
			for _, label := range []string{commitLabel, h.shared("git.diff.stage"), h.shared("git.diff.unstage")} {
				if hit, ok := h.popupHitEntry(label); !ok || !hit.Disabled {
					t.Fatalf("busy %q hit = (%v, %+v), want disabled", label, ok, hit)
				}
			}
		})

		t.Run("nontoggleable-"+look.theme+"-"+look.language, func(t *testing.T) {
			base := t.TempDir()
			upstream := filepath.Join(base, "upstream-submod")
			initNestedTestRepo(t, upstream, "submod.txt", "initial submod")
			gitRun(t, upstream, "checkout", "--", "submod.txt")

			parent := filepath.Join(base, "parent")
			initNestedTestRepo(t, parent, "clean.txt", "initial parent")
			gitRun(t, parent, "checkout", "--", "clean.txt")
			gitRun(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", "-q", upstream, "submod")
			gitRun(t, parent, "commit", "-m", "add submodule")
			if err := os.WriteFile(filepath.Join(parent, "submod", "submod.txt"), []byte("dirty submod\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			h, session := openVisualHarness(t, look.theme, look.language)
			p := h.openTree(t, parent)
			h.settleUntil("submodule git status", func() bool {
				return p.git.loaded && p.git.isRepository() && len(p.git.status.Changes) == 1
			})

			h.app.treeModifiedClick(p, p.tree.find("clean.txt"), ui.Primary)
			h.app.treeModifiedClick(p, p.tree.find("submod"), ui.Primary)
			h.settle()

			rightClickProjectTreePath(t, h, p, "submod")
			h.popupClick(h.shared("desktop.files.gitSubmenu"))
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "nontoggleable-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
			want := []string{h.shared("git.rollback"), h.shared("native.moveToChangeList")}
			if got := h.topMenuItems(); !slices.Equal(got, want) {
				t.Fatalf("non-toggleable Git submenu items = %q, want %q", got, want)
			}
		})
	}
}
