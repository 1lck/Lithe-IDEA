//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// TestVisualProjectCloneAndCommitReviewBusyDisabledInputs captures paired idle and
// busy/cancelling modal states for New Project, Clone Repository, and Commit Review
// in dark zh-Hans and light en (#1821 Item 1).
func TestVisualProjectCloneAndCommitReviewBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("new-project-"+look.theme, func(t *testing.T) {
			kernel := newSlowCancelNewProjectKernel()
			h, session := newVisualDialogHarness(t, kernel, look)
			t.Cleanup(kernel.finish)

			plugin := syntheticRequirementGeneratorPlugin(t)
			h.app.generatorPlugins = func(context.Context) ([]pluginservice.GeneratorPlugin, error) {
				return []pluginservice.GeneratorPlugin{plugin}, nil
			}
			h.openNewProjectSheet()
			h.await("generator row loaded", func() bool {
				_, ok := h.findPageHit("Synthetic ReqGen")
				return ok
			})

			n := &h.app.newProject
			lang := h.app.language()
			createLabel := i18n.Shared(lang, "desktop.newProject.create")
			cancelLabel := i18n.Shared(lang, "desktop.newProject.cancel")
			n.parent = t.TempDir()
			n.name = "busy-precheck"
			h.app.invalidator.Invalidate()
			h.settle()
			h.await("new project checkFx settled", func() bool {
				return n.checked && n.check.key == n.parent+"\x00"+n.name && !h.pageHit(createLabel).Disabled
			})

			captureDialogPair(t, out, "new-project", look.theme, session, func() {
				n.name = "busy-empty"
				n.visible = nil
				h.app.submitNewProject()
				awaitSignal(t, "CheckProjectName", kernel.started)
				pumpBusyFrame(t, h)
				h.sendClick(center(h.pageHit(cancelLabel).Bounds))
				pumpBusyFrame(t, h)
			}, func() {
				kernel.finish()
				h.await("new project closed", func() bool { return !n.open && !n.busy })
			})
		})

		t.Run("clone-dialog-"+look.theme, func(t *testing.T) {
			kernel := newSlowCancelCloneKernel()
			h, session := newVisualDialogHarness(t, kernel, look)
			t.Cleanup(kernel.finish)

			lang := h.app.language()
			submitLabel := i18n.Shared(lang, "desktop.clone.submit")
			cancelLabel := i18n.Shared(lang, "desktop.clone.cancel")
			h.app.openClone(surfaceButton)
			h.app.clone.source.SetText("https://example.invalid/repo.git")
			h.app.clone.parent.SetText(t.TempDir())
			h.app.clone.name.SetText("demo")
			h.app.invalidator.Invalidate()
			h.settle()

			captureDialogPair(t, out, "clone-dialog", look.theme, session, func() {
				h.sendClick(center(h.pageHit(submitLabel).Bounds))
				awaitSignal(t, "GitClone", kernel.started)
				pumpBusyFrame(t, h)
				h.sendClick(center(h.pageHit(cancelLabel).Bounds))
				awaitSignal(t, "GitClone context cancelled", kernel.cancelled)
				pumpBusyFrame(t, h)
			}, func() {
				kernel.finish()
				h.await("clone dialog closed", func() bool { return !h.app.clone.open && !h.app.clone.busy })
			})
		})

		t.Run("commit-review-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			kernel := &reviewTargetBlockingCommitKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				repoRoot:   dir,
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openCommit(dir)
			h.stageAll(p)
			p.commit.editor.Insert("Commit with push target")
			h.settle()

			target := p.projectCommit()
			h.app.prepareCommit(p, target, h.app.commitRequest(target, true), true)
			h.await("commit review modal", func() bool { return !p.commit.busy && p.commit.review != nil })

			tc := h.app.text.Commit
			h.sendClick(center(h.pageHit(tc.PublishTo("origin", "feature")).Bounds))
			var gate *blockingGate

			captureDialogPair(t, out, "commit-review", look.theme, session, func() {
				gate = newBlockingGate(t)
				t.Cleanup(gate.Release)
				kernel.gate.Store(gate)
				h.sendClick(center(h.pageHit(tc.CommitAndPush).Bounds))
				gate.AwaitStarted(t, "WorkspaceCommitPrepare confirmReview")
				pumpBusyFrame(t, h)
			}, func() {
				kernel.gate.Store(nil)
				gate.Release()
				h.await("commit review settled", func() bool { return !p.commit.busy })
			})
		})
	}
}
