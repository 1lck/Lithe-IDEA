//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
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
