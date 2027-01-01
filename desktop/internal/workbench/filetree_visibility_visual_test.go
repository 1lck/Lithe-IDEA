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
	"github.com/vivaui/viva/headless"
)

// TestVisualProjectTreeVisibilityAndNestedWorktrees captures the project tree showing
// `.claude/worktrees [excluded]` with an expanded nested linked worktree (`worktree` badge
// and GitBranch icon), the View Options menu with Show Excluded Directories & Show Hidden Files,
// the nested worktree context menu ("Open Worktree in New Tab"), and hidden metadata rows.
func TestVisualProjectTreeVisibilityAndNestedWorktrees(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"light", "zh-Hans"},
		{"dark", "zh-Hans"},
		{"light", "en-US"},
		{"dark", "en-US"},
	} {
		suffix := "-" + look.theme + "-" + look.language + ".png"
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			repoRoot, _ := makeNestedWorktreeRepo(t)
			writeTreeFiles(t, repoRoot,
				".worktrees/scratch/notes.md",
				"docs/guide.md",
			)
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &testKernel{Client: core.NewClient()},
				Store:     prefs,
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 960, 620
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 2})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			shot := func(name string) {
				t.Helper()
				h.settle()
				if err := session.Screenshot(filepath.Join(out, name)); err != nil {
					t.Fatal(err)
				}
			}

			p := h.openTree(t, repoRoot)
			h.app.toggleFolder(p, p.tree.find(".claude"))
			awaitStateWithin(t, h, 8*time.Second, ".claude/worktrees listed", func() bool {
				return treeIdle(p) && p.tree.find(".claude/worktrees") != nil
			})
			h.app.toggleFolder(p, p.tree.find(".claude/worktrees"))
			awaitStateWithin(t, h, 8*time.Second, "feature-a styled as worktree", func() bool {
				entry, ok := p.indexing.presentation[".claude/worktrees/feature-a"]
				return treeIdle(p) && !p.tree.rowsDirty && ok && entry.Role == "worktree"
			})
			h.app.toggleFolder(p, p.tree.find(".claude/worktrees/feature-a"))
			awaitStateWithin(t, h, 8*time.Second, "feature-a expanded", func() bool {
				return treeIdle(p) && p.tree.find(".claude/worktrees/feature-a/src") != nil
			})

			// 1. Default tree with View Options menu open.
			h.click(center(h.treeAction(treeActionOptions).Bounds))
			shot("tree-visibility-options" + suffix)

			// 2. Context menu on nested worktree showing Open Worktree in New Tab.
			h.rightClickNamed("feature-a")
			shot("tree-nested-worktree-menu" + suffix)

			// 3. Dismiss the context menu and turn Show Hidden Files ON so .git and .lithe appear muted.
			h.click(center(h.treeAction(treeActionOptions).Bounds))
			h.click(center(h.treeAction(treeActionOptions).Bounds))
			h.popupClick(h.shared("desktop.files.showHiddenFiles"))
			awaitStateWithin(t, h, 8*time.Second, "hidden files shown", func() bool {
				return treeIdle(p) && p.tree.find(".git") != nil && p.tree.find(".lithe") != nil
			})
			shot("tree-show-hidden" + suffix)
		})
	}
}
