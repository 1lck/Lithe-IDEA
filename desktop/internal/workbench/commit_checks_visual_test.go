//go:build vivahead && lithevisual

package workbench

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualCommitChecks(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				dir := commitTemplateRepository(t)
				h, _, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, theme, language, "commit-checks")
				p := h.openCommit(dir)
				h.await("template", func() bool { return p.commit.history.loaded })
				h.clickNamed(h.app.text.Commit.Options)
				h.pageHit(h.shared("desktop.commitChecks.analyzeCode"))
				shot("options")
				h.clickNamed(h.app.text.Commit.Options)
				h.openMessageHistory(&p.commit)
				shot("history")
				h.clickNamed("initial")
				p.commit.checks = &commitCheckReport{
					message:  []core.GitCommitFinding{{Kind: core.CommitFindingMissingBlank}},
					todos:    []core.GitCommitFinding{{Path: "changed.txt", Line: 2, Text: "// TODO: validate input"}},
					problems: []commitProblemFile{{name: "changed.txt", path: filepath.Join(dir, "changed.txt"), line: 1, errors: 1, warnings: 2}},
				}
				h.app.invalidator.Invalidate()
				h.settleUntil("report layout", func() bool { _, ok := h.findPageHit("changed.txt:1"); return ok })
				shot("report")
			})
		}
	}
}
