//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// TestVisualShelfStashRebaseWelcomeDisabledInputs captures paired idle and busy states for the
// Shelf, Stash, interactive Rebase message editor, and Welcome Tags dialogs in dark zh-Hans and light en.
func TestVisualShelfStashRebaseWelcomeDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("shelf-shelve-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			kernel := &blockingShelfWriteKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				err:       errors.New("restore shelf blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			gate := newBlockingGate(t)

			p := h.openCommit(dir)
			lang := h.app.language()
			s := &p.shelf
			h.clickNamed(i18n.Shared(lang, "git.saved.tab"))
			h.settle()
			h.await("the shelves", func() bool { return s.loaded })
			h.settle()

			h.app.post(func(a *App) {
				a.openShelve(p)
				s.message.SetText("parked")
				a.shelveChanges(p)
			})
			h.settleChain()
			shelf := s.list[0]

			if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("third\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			h.app.post(func(a *App) { a.reloadGit(p) })
			h.settleChain()

			h.clickNamed(i18n.Shared(lang, "native.shelveChanges"))
			h.settle()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "native.name")).Bounds))
			if err := h.driver.Type("wip-shelf"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "shelf-shelve", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.gate = gate
				kernel.mu.Unlock()
				h.app.post(func(a *App) { a.restoreShelf(p, shelf) })
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "GitShelfRestore")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("shelf settled", func() bool { return !s.busy })
				h.app.post(func(a *App) { s.shelveOpen = false })
				pumpBusyFrame(t, h)
			})
		})

		t.Run("stash-push-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			kernel := &blockingStashWriteKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				err:       errors.New("apply stash blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			gate := newBlockingGate(t)

			p := h.openCommit(dir)
			lang := h.app.language()
			s := &p.stash
			h.clickNamed(i18n.Shared(lang, "native.stash"))
			h.settle()
			h.await("the stashes", func() bool { return s.loaded })
			h.settle()

			h.app.post(func(a *App) {
				a.openStashPush(p)
				s.message.SetText("parked")
				a.pushStash(p)
			})
			h.settleChain()
			stash := s.list[0]

			if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("third\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			h.app.post(func(a *App) { a.reloadGit(p) })
			h.settleChain()

			h.clickNamed(i18n.Shared(lang, "desktop.gitReview.stashPush"))
			h.settle()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "git.stashMessage")).Bounds))
			if err := h.driver.Type("wip-stash"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "stash-push", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.gate = gate
				kernel.mu.Unlock()
				h.app.post(func(a *App) { a.applyStash(p, stash, false) })
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "GitStashApply")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("stash settled", func() bool { return !s.busy })
				h.app.post(func(a *App) { s.pushOpen = false })
				pumpBusyFrame(t, h)
			})
		})

		t.Run("rebase-amend-"+look.theme, func(t *testing.T) {
			var gate *blockingGate
			kernel := &stubRebaseKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				controlFn: func(ctx context.Context, _ string, _ core.RebaseSession, _, _, _ string) (*core.RebaseSession, error) {
					if gate != nil {
						if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
							return nil, waitErr
						}
					}
					return nil, errors.New("rebase control blocked")
				},
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			gate = newBlockingGate(t)
			h.open(t.TempDir())
			p := h.app.project

			head := "abc1234"
			msg := "initial msg"
			p.rebase.session = &core.RebaseSession{
				Status:         "edit",
				Head:           &head,
				CurrentMessage: &msg,
				CanContinue:    true,
				CanAbort:       true,
			}

			lang := h.app.language()
			h.app.post(func(a *App) { a.openRebaseAmend(p) })
			h.settle()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.rebase.amendTitle")).Bounds))
			if err := h.driver.Type(" amended"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "rebase-amend", look.theme, session, func() {
				h.app.post(func(a *App) { a.controlRebase(p, "continue") })
				pumpBusyFrame(t, h)
				gate.AwaitStarted(t, "GitRebaseControl")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("rebase settled", func() bool { return !p.rebase.busy })
				h.app.post(func(a *App) { a.cancelRebaseMessage(p) })
				pumpBusyFrame(t, h)
			})
		})

		t.Run("welcome-tags-"+look.theme, func(t *testing.T) {
			kernel := &blockingRecentTagsKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				err:        errors.New("tags save blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			gate := newBlockingGate(t)

			base := t.TempDir()
			alpha := welcomeRecentDir(t, base, "alpha")
			h.seedRecent([]core.RecentProject{{Path: alpha}})
			h.settle()

			lang := h.app.language()
			h.rightClickRow(alpha)
			h.clickNamed(i18n.Shared(lang, "desktop.welcome.editTags"))
			h.settle()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.welcome.tagsInput")).Bounds))
			if err := h.driver.Type("Work"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "welcome-tags", look.theme, session, func() {
				kernel.mu.Lock()
				kernel.gate = gate
				kernel.mu.Unlock()
				h.sendClick(center(h.pageHit(i18n.Shared(lang, "ui.save")).Bounds))
				gate.AwaitStarted(t, "ReduceRecentProjects(setTags)")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("tags settled", func() bool { return !h.app.welcome.tagEdit.saving })
				h.settle()
			})
		})
	}
}
