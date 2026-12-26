//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestVisualGitRollbackPlan(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				dir := newTestRepository(t)
				if err := os.WriteFile(filepath.Join(dir, "loose.txt"), []byte("untracked content\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, theme, language, "git-rollback-plan")
				p := h.openCommit(dir)
				h.settleChain()

				h.app.post(func(a *App) {
					a.openRollback(p, []core.GitChange{changeNamed(t, p, "loose.txt")})
				})
				pumpBusyFrame(t, h)
				shot("untracked-disabled")

				lang := h.app.language()
				h.sendClick(center(h.pageHit(i18n.Shared(lang, "git.rollback.deleteAdded")).Bounds))
				pumpBusyFrame(t, h)
				if !p.review.rollback.deleteAdded {
					t.Fatal("deleteAdded did not turn true after click")
				}
				shot("untracked-enabled")
			})
		}
	}
}
