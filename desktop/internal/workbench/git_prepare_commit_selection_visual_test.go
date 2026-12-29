//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualCommitPrepareSelection(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				dir := newTestRepository(t)
				writeRepoFile(t, dir, "selected.txt", "line1\nline2\n")
				writeRepoFile(t, dir, "other.txt", "base\n")
				gitRun(t, dir, "add", ".")
				gitRun(t, dir, "commit", "-m", "seed")
				writeRepoFile(t, dir, "selected.txt", "staged-part\nline2\n")
				writeRepoFile(t, dir, "other.txt", "other-staged\n")
				gitRun(t, dir, "add", "selected.txt", "other.txt")
				writeRepoFile(t, dir, "selected.txt", "staged-part\nworktree-part\n")

				h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, theme, language, "commit-prepare-selection")
				p := h.openCommit(dir)
				h.settleChain()
				p.commit.editor.Insert("feat: preserve partial index")
				h.settle()

				h.rightClickAt(h.pageHit("selected.txt").Bounds)
				shot("menu")
				h.popupClick(h.shared("vcs.commitFiles.commitFiles"))
				h.await("selection prepared", func() bool {
					return !p.commit.busy && gitRun(t, dir, "diff", "--cached", "--name-only") == "selected.txt"
				})
				h.settleChain()
				shot("prepared")
			})
		}
	}
}
