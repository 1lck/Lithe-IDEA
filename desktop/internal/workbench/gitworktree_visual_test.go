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

// TestVisualWorktreeMultiSelect captures the Worktrees tab of a repository with three linked
// worktrees: the open checkout selected, two more rows added with Cmd (Ctrl elsewhere), the
// context menu of a chosen row, and every row chosen with Cmd+A after a filter was typed and
// cleared.
func TestVisualWorktreeMultiSelect(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"light", "zh-Hans"}, {"light", "en-US"}, {"dark", "zh-Hans"}, {"dark", "en-US"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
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
			shot := func(scene string) {
				t.Helper()
				h.app.invalidator.Invalidate()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "worktree-multiselect-"+scene+"-"+look.theme+"-"+look.language+".png")); err != nil {
					t.Fatal(err)
				}
			}
			dir := newTestRepository(t)
			parent := t.TempDir()
			for _, name := range []string{"feature-login", "feature-search", "hotfix-crash"} {
				gitRun(t, dir, "worktree", "add", "-b", name, filepath.Join(parent, name))
			}
			w := h.openWorktrees(t, dir)
			if len(w.list) != 4 {
				t.Fatalf("worktrees = %+v, want the primary and three linked ones", w.list)
			}
			shot("single")

			h.clickWorktreeRowsWith(primaryKey(), "feature-login", "hotfix-crash")
			shot("multi")

			h.rightClickAt(h.worktreeRow("hotfix-crash"))
			shot("menu")
			if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()

			h.app.worktreeView.search.SetText("feature")
			h.app.invalidator.Invalidate()
			h.settleChain()
			shot("filtered")
			h.app.worktreeView.search.SetText("")
			h.app.invalidator.Invalidate()
			h.settleChain()
			h.sendClick(center(h.worktreeRow("feature-search")))
			h.settleChain()
			if _, err := h.driver.ShortcutChord(primaryModifier(), 'a'); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			shot("all")
			h.clickNamed(h.shared("desktop.worktree.batchRemove"))
			shot("remove")
		})
	}
}

// TestVisualWorktreeBatchSingularPrompt captures the batch removal modal when two worktrees are
// selected (the primary protected checkout and one clean linked checkout) so only one worktree is
// removable.
func TestVisualWorktreeBatchSingularPrompt(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"light", "zh-Hans"}, {"light", "en-US"}, {"dark", "zh-Hans"}, {"dark", "en-US"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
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
			dir := newTestRepository(t)
			parent := t.TempDir()
			gitRun(t, dir, "worktree", "add", "-b", "feature-login", filepath.Join(parent, "feature-login"))
			w := h.openWorktrees(t, dir)
			if len(w.list) != 2 {
				t.Fatalf("worktrees = %+v, want the primary and one linked checkout", w.list)
			}
			h.sendClick(center(h.worktreeRow("feature-login")))
			h.settleChain()
			h.clickWorktreeRowsWith(primaryKey(), filepath.Base(dir))
			h.clickNamed(h.shared("desktop.worktree.batchRemove"))
			h.app.invalidator.Invalidate()
			h.settleChain()
			if w.dialog != worktreeDialogBatchRemove || w.batch == nil || w.batch.count != 1 {
				t.Fatalf("unexpected batch review state: dialog=%v batch=%+v", w.dialog, w.batch)
			}
			if err := session.Screenshot(filepath.Join(out, "worktree-batch-singular-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
