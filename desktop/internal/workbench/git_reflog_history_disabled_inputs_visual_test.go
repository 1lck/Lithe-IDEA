//go:build vivahead && lithevisual

package workbench

import (
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualGitReflogAndHistoryResetDisabledInputs captures paired idle and busy states for the
// multi-repository Reflog dialog and Reset Current Branch dialog in dark zh-Hans and light en.
func TestVisualGitReflogAndHistoryResetDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("git-reflog-multi-repo-"+look.theme, func(t *testing.T) {
			parent := newWorkspaceFolder(t, "alpha", "beta")
			gate := newBlockingGate(t)
			kernel := &blockingReflogHistoryKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				err:       errors.New("checkout revision blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openWorkspaceFolder(parent)
			s := &p.reflog
			h.app.post(func(a *App) { a.openGitReflog(p, surfacePalette) })
			h.await("reflog loaded", func() bool { return !s.loading && len(s.reflog.Entries) > 0 })
			h.app.post(func(a *App) { s.selected = 0 })
			h.settle()

			captureDialogPair(t, out, "git-reflog-multi-repo", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.branchGate = gate
				kernel.mu.Unlock()
				h.app.post(func(a *App) { a.checkoutRevisionAt(p, s.root, "HEAD") })
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "GitCheckoutRevision")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("branch checkout settled", func() bool { return !h.app.branch.busy })
				h.app.post(func(a *App) { a.closeGitReflog(p) })
				pumpBusyFrame(t, h)
			})
		})

		t.Run("git-history-reset-"+look.theme, func(t *testing.T) {
			requireTestGit(t)
			dir := newTestRepository(t)
			gitRun(t, dir, "checkout", "--", "changed.txt")
			commitFile(t, dir, "second.txt", "second")
			initial := gitRun(t, dir, "rev-parse", "HEAD~1")
			second := gitRun(t, dir, "rev-parse", "HEAD")

			gate := newBlockingGate(t)
			kernel := &blockingReflogHistoryKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				err:       errors.New("revert blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openCommit(dir)
			h.app.post(func(a *App) { a.beginHistoryReset(p, dir, initial) })
			h.settle()

			captureDialogPair(t, out, "git-history-reset", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.historyGate = gate
				kernel.mu.Unlock()
				h.app.post(func(a *App) {
					p.gitHistory.confirm = historyConfirmState{
						open:      true,
						operation: gitOperationRevert,
						revision:  second,
						subject:   "second",
						root:      dir,
					}
					a.runCherryPick(p)
				})
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "GitRevert")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("history revert settled", func() bool { return !p.historyBusy() })
				h.app.post(func(a *App) { p.gitHistory.reset.open = false })
				pumpBusyFrame(t, h)
			})
		})
	}
}
