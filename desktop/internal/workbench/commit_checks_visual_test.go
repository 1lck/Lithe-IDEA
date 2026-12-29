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
				h.app.settings.CommitBlockMessage = true
				h.app.settings.CommitCheckTODO = true
				h.app.settings.CommitAnalyzeCode = true
				h.app.settings.CommitReformatCode = true
				h.app.settings.CommitOptimizeImports = true
				h.app.settings.CommitRunTests = true
				h.app.settings.CommitBlockRunTests = true
				h.app.settings.CommitRunConfigID = "user:tests"
				p.runConfigs.list = []core.RunConfiguration{{ID: "user:tests", Name: "Unit Tests"}}
				h.app.invalidator.Invalidate()
				h.clickNamed(h.app.text.Commit.Options)
				h.pageHit(h.shared("desktop.commitChecks.runTests"))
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

				exitCode := 1
				p.build.runs = []*runEntry{{id: "run-1", label: "Unit Tests"}}
				p.commit.checks = &commitCheckReport{
					defaultRoot:     dir,
					message:         []core.GitCommitFinding{{Kind: core.CommitFindingMissingBlank}},
					messageBlocking: true,
					actions: []commitActionFailure{{
						kind:       commitActionReformat,
						name:       "changed.txt",
						path:       filepath.Join(dir, "changed.txt"),
						reasonKind: actionReasonTimedOut,
						blocking:   true,
					}},
					run: &commitRunFailure{
						configID:   "user:tests",
						configName: "Unit Tests",
						state:      "failed",
						exitCode:   &exitCode,
						sessionID:  "run-1",
						blocking:   true,
					},
				}
				h.app.invalidator.Invalidate()
				h.settleUntil("blocked report layout", func() bool {
					_, ok := h.findPageHit(h.shared("desktop.commitChecks.openRunWindow"))
					return ok
				})
				shot("blocked")
			})
		}
	}
}
