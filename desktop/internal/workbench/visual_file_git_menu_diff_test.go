//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualFileGitMenuDiffReview(t *testing.T) {
	out := os.Getenv("LITHE_FILE_MENU_DIFF_VISUAL_OUT")
	if out == "" {
		t.Skip("set LITHE_FILE_MENU_DIFF_VISUAL_OUT to save PNGs")
	}
	cases := []struct {
		name string
		run  func(*testing.T, *harness, func(string))
	}{
		{"source-location", checkDiffTabOpenSelectedSourceLine},
		{"rollback-reuse", checkFileMenuDiffRollbackReuse},
		{"rollback-index-write", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRollbackIndexWrite(t, h, "replace", capture)
		}},
		{"rollback-index-removal", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRollbackIndexWrite(t, h, "remove", capture)
		}},
		{"rollback-index-and-worktree", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRollbackIndexWrite(t, h, "both", capture)
		}},
		{"rollback-superseded-status", func(t *testing.T, h *harness, capture func(string)) {
			checkFileGitMenuDiffSupersededStatus(t, h, false, capture)
		}},
		{"rollback-superseding-clean-status", func(t *testing.T, h *harness, capture func(string)) {
			checkSupersedingCleanRollback(t, h, false, "newer-first", capture)
		}},
		{"multi-repository", checkFileMenuDiffIsolatesRepositories},
		{"repository-navigation", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRepositoryNavigation(t, h, "tree", capture)
		}},
		{"rename-editor", checkFileMenuDiffRenameDetachesMovedEditor},
		{"root-alias-commit-first", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRootAliasReuseAndReload(t, h, "commit-first", capture)
		}},
		{"root-alias-menu-first", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRootAliasReuseAndReload(t, h, "menu-first", capture)
		}},
		{"root-alias-menu-only", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffRootAliasReuseAndReload(t, h, "menu-only", capture)
		}},
		{"editor-return", func(t *testing.T, h *harness, capture func(string)) {
			checkFileMenuDiffReturnsToOwnDocument(t, h, true, capture)
		}},
		{"summarized-untracked", checkFileMenuSummarizedUntrackedVisual},
	}
	for _, style := range []struct {
		theme    themeChoice
		language string
	}{{"light", "en-US"}, {"dark", "zh-CN"}} {
		for _, scene := range cases {
			t.Run(string(style.theme)+"/"+scene.name, func(t *testing.T) {
				dir := filepath.Join(out, string(style.theme), scene.name)
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				git := gitKernel{Client: core.NewClient()}
				var kernel Kernel = git
				if strings.HasPrefix(scene.name, "rollback-index-") || scene.name == "rollback-superseded-status" || scene.name == "rollback-superseding-clean-status" {
					kernel = &rollbackDiffKernel{gitKernel: git}
				}
				if scene.name == "repository-navigation" || strings.HasPrefix(scene.name, "root-alias-") {
					kernel = unavailableFileMenuDiscovery{git}
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, fileMenuDiffOptions(t, kernel, style.theme, style.language), func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1200, 760
					switch scene.name {
					case "multi-repository":
						config.Height = 960
					case "editor-return":
						config.Width = 1440
					}
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				scene.run(t, h, func(name string) {
					t.Helper()
					h.redraw()
					h.frames()
					if err := session.Screenshot(filepath.Join(dir, name+".png")); err != nil {
						t.Fatal(err)
					}
				})
			})
		}
	}
}

func checkFileMenuSummarizedUntrackedVisual(t *testing.T, h *harness, capture func(string)) {
	root := fileMenuDiffTestRoot(t)
	requireTestGit(t)
	gitRun(t, root, "init")
	gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	if err := os.WriteFile(filepath.Join(root, "base.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "base.txt")
	gitRun(t, root, "commit", "-m", "initial")

	bulkDir := filepath.Join(root, "bulk")
	if err := os.MkdirAll(bulkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 101; i++ {
		name := fmt.Sprintf("item-%03d.txt", i)
		body := fmt.Sprintf("content item-%03d\nline two\n", i)
		if err := os.WriteFile(filepath.Join(bulkDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	p := h.openTree(t, root)
	h.settleUntil("bulk/ summarized in Git status", func() bool {
		c, ok := p.git.changeAt("bulk/")
		return ok && c.Untracked && c.UntrackedFileCount > 100
	})
	h.settleUntil("bulk folder in tree", func() bool { return p.tree.find("bulk") != nil })
	h.app.toggleFolder(p, p.tree.find("bulk"))
	h.settleUntil("bulk/item-001.txt in tree", func() bool { return p.tree.find("bulk/item-001.txt") != nil })

	h.rightClickAt(h.treeRowHit("item-001.txt").Bounds)
	h.settleChain()
	h.popupClick(h.shared("desktop.files.gitSubmenu"))
	actions := h.topMenuItems()
	if !slices.Contains(actions, h.shared("desktop.files.stage")) || !slices.Contains(actions, h.shared("desktop.files.showDiff")) {
		t.Fatalf("visual menu actions = %v, want stage and showDiff", actions)
	}
	if slices.Contains(actions, h.shared("git.blame.annotate")) {
		t.Fatalf("visual menu actions = %v, must not offer Annotate", actions)
	}
	capture("menu")

	h.popupClick(h.shared("desktop.files.showDiff"))
	fileMenuDiffReady(h, p, "bulk/item-001.txt")
	capture("diff")
}
