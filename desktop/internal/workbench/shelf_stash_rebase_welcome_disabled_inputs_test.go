package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingShelfWriteKernel struct {
	*gitKernel
	mu   sync.Mutex
	gate *blockingGate
	err  error
}

func (k *blockingShelfWriteKernel) GitShelfRestore(ctx context.Context, root, layer string, snapshot core.GitShelfSnapshot) error {
	k.mu.Lock()
	gate := k.gate
	err := k.err
	k.mu.Unlock()
	if gate != nil {
		if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
			return waitErr
		}
		if err != nil {
			return err
		}
	}
	return k.gitKernel.GitShelfRestore(ctx, root, layer, snapshot)
}

func TestShelfDialogsDisabledInputsAndGuardsWhileBusy(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingShelfWriteKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("restore shelf blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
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
	if len(s.list) != 1 {
		t.Fatalf("shelves after setup shelve = %d, want 1", len(s.list))
	}
	shelf := s.list[0]

	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("third\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.reloadGit(p) })
	h.settleChain()

	shelveLabel := i18n.Shared(lang, "native.shelveChanges")
	nameLabel := i18n.Shared(lang, "native.name")
	cancelLabel := i18n.Shared(lang, "desktop.gitReview.cancel")

	h.clickNamed(shelveLabel)
	h.settle()
	if !s.shelveOpen {
		t.Fatal("shelve dialog did not open")
	}
	nameHit := h.pageHit(nameLabel)
	if nameHit.Disabled {
		t.Fatalf("%q disabled while idle", nameLabel)
	}
	h.sendClick(center(nameHit.Bounds))
	if err := h.driver.Type("draft-shelf"); err != nil {
		t.Fatalf("type shelf name: %v", err)
	}
	h.settle()
	focusID := h.driver.Snapshot().Focused
	if focusID != h.pageHit(nameLabel).ID {
		t.Fatalf("focused = %v, want shelf name %v", focusID, h.pageHit(nameLabel).ID)
	}

	kernel.mu.Lock()
	kernel.gate = gate
	kernel.mu.Unlock()
	h.app.post(func(a *App) { a.restoreShelf(p, shelf) })
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "GitShelfRestore")
	pumpBusyFrame(t, h)
	if !s.busy || !s.shelveOpen {
		t.Fatalf("state while busy: busy=%v shelveOpen=%v", s.busy, s.shelveOpen)
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, focusID, s.message.Text, "draft-shelf")
	if !h.pageHit(shelveLabel).Disabled {
		t.Fatalf("%q submit button disabled = false while busy, want true", shelveLabel)
	}
	if h.pageHit(cancelLabel).Disabled {
		t.Fatalf("%q cancel button disabled = true while busy, want false", cancelLabel)
	}

	h.app.post(func(a *App) {
		a.shelveChanges(p)
		s.confirmDropShelf(shelf)
	})
	pumpBusyFrame(t, h)
	if !s.shelveOpen || s.message.Text() != "draft-shelf" {
		t.Fatalf("shelveChanges while busy mutated dialog: open=%v text=%q", s.shelveOpen, s.message.Text())
	}
	if s.dropping != nil {
		t.Fatalf("confirmDropShelf while busy set dropping=%v, want nil", s.dropping)
	}

	gate.Release()
	h.await("shelf restore settled", func() bool { return !s.busy })
	h.settle()
	recovered := h.pageHit(nameLabel)
	if recovered.Disabled {
		t.Fatal("shelf name field remained disabled after busy ended")
	}
	h.sendClick(center(recovered.Bounds))
	if err := h.driver.Type("-after"); err != nil {
		t.Fatalf("type after recovery: %v", err)
	}
	h.settle()
	if got := s.message.Text(); got != "draft-shelf-after" {
		t.Fatalf("shelf name after recovery = %q, want %q", got, "draft-shelf-after")
	}
}

type blockingStashWriteKernel struct {
	*gitKernel
	mu   sync.Mutex
	gate *blockingGate
	err  error
}

func (k *blockingStashWriteKernel) GitStashApply(ctx context.Context, root string, stash core.GitStash) error {
	k.mu.Lock()
	gate := k.gate
	err := k.err
	k.mu.Unlock()
	if gate != nil {
		if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
			return waitErr
		}
		if err != nil {
			return err
		}
	}
	return k.gitKernel.GitStashApply(ctx, root, stash)
}

func TestStashDialogsDisabledInputsAndGuardsWhileBusy(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingStashWriteKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("apply stash blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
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
	if len(s.list) != 1 {
		t.Fatalf("stashes after setup push = %d, want 1", len(s.list))
	}
	stash := s.list[0]

	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("third\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.post(func(a *App) { a.reloadGit(p) })
	h.settleChain()

	pushLabel := i18n.Shared(lang, "desktop.gitReview.stashPush")
	msgLabel := i18n.Shared(lang, "git.stashMessage")
	untrackedLabel := i18n.Shared(lang, "git.saved.untracked")
	cancelLabel := i18n.Shared(lang, "desktop.gitReview.cancel")

	h.clickNamed(pushLabel)
	h.settle()
	if !s.pushOpen {
		t.Fatal("stash push dialog did not open")
	}
	msgHit := h.pageHit(msgLabel)
	if msgHit.Disabled {
		t.Fatalf("%q disabled while idle", msgLabel)
	}
	h.sendClick(center(msgHit.Bounds))
	if err := h.driver.Type("draft-stash"); err != nil {
		t.Fatalf("type stash message: %v", err)
	}
	h.settle()
	focusID := h.driver.Snapshot().Focused
	if focusID != h.pageHit(msgLabel).ID {
		t.Fatalf("focused = %v, want stash message %v", focusID, h.pageHit(msgLabel).ID)
	}

	kernel.mu.Lock()
	kernel.gate = gate
	kernel.mu.Unlock()
	h.app.post(func(a *App) { a.applyStash(p, stash, false) })
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "GitStashApply")
	pumpBusyFrame(t, h)
	if !s.busy || !s.pushOpen {
		t.Fatalf("state while busy: busy=%v pushOpen=%v", s.busy, s.pushOpen)
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, msgLabel, focusID, s.message.Text, "draft-stash")
	untrackedHit := h.pageHit(untrackedLabel)
	if !untrackedHit.Disabled {
		t.Fatalf("%q checkbox disabled = false while busy, want true", untrackedLabel)
	}
	h.sendClick(center(untrackedHit.Bounds))
	pumpBusyFrame(t, h)
	if s.untracked {
		t.Fatal("disabled untracked checkbox flipped while busy")
	}
	if !h.pageHit(pushLabel).Disabled {
		t.Fatalf("%q submit button disabled = false while busy, want true", pushLabel)
	}
	if h.pageHit(cancelLabel).Disabled {
		t.Fatalf("%q cancel button disabled = true while busy, want false", cancelLabel)
	}

	h.app.post(func(a *App) {
		a.pushStash(p)
		s.confirmDropStash(stash)
	})
	pumpBusyFrame(t, h)
	if !s.pushOpen || s.message.Text() != "draft-stash" {
		t.Fatalf("pushStash while busy mutated dialog: open=%v text=%q", s.pushOpen, s.message.Text())
	}
	if s.dropping != nil {
		t.Fatalf("confirmDropStash while busy set dropping=%v, want nil", s.dropping)
	}

	gate.Release()
	h.await("stash apply settled", func() bool { return !s.busy })
	h.settle()
	recovered := h.pageHit(msgLabel)
	if recovered.Disabled || h.pageHit(untrackedLabel).Disabled {
		t.Fatal("stash push controls remained disabled after busy ended")
	}
	h.sendClick(center(recovered.Bounds))
	if err := h.driver.Type("-after"); err != nil {
		t.Fatalf("type after recovery: %v", err)
	}
	h.settle()
	if got := s.message.Text(); got != "draft-stash-after" {
		t.Fatalf("stash message after recovery = %q, want %q", got, "draft-stash-after")
	}
}

func TestRebaseEditorDisabledInputsAndGuardsWhileBusy(t *testing.T) {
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
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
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
	amendTitle := i18n.Shared(lang, "desktop.rebase.amendTitle")
	applyLabel := i18n.Shared(lang, "desktop.rebase.messageApply")
	cancelLabel := i18n.Shared(lang, "desktop.gitReview.cancel")
	closeLabel := i18n.Shared(lang, "desktop.gitReview.close")

	h.app.post(func(a *App) { a.openRebaseAmend(p) })
	h.settle()
	if !p.rebase.open || p.rebase.editMode != rebaseEditAmend {
		t.Fatalf("rebase amend did not open: open=%v editMode=%d", p.rebase.open, p.rebase.editMode)
	}
	msgHit := h.pageHit(amendTitle)
	if msgHit.Disabled {
		t.Fatalf("%q disabled while idle", amendTitle)
	}
	h.sendClick(center(msgHit.Bounds))
	if err := h.driver.Type(" amended"); err != nil {
		t.Fatalf("type rebase amend message: %v", err)
	}
	h.settle()
	focusID := h.driver.Snapshot().Focused
	if focusID != h.pageHit(amendTitle).ID {
		t.Fatalf("focused = %v, want rebase message %v", focusID, h.pageHit(amendTitle).ID)
	}
	wantText := p.rebase.message.Text()

	h.app.post(func(a *App) { a.controlRebase(p, "continue") })
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "GitRebaseControl")
	pumpBusyFrame(t, h)
	if !p.rebase.busy || !p.rebase.open || p.rebase.editMode != rebaseEditAmend {
		t.Fatalf("state while busy: busy=%v open=%v editMode=%d", p.rebase.busy, p.rebase.open, p.rebase.editMode)
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, amendTitle, focusID, p.rebase.message.Text, wantText)
	for _, label := range []string{applyLabel, cancelLabel, closeLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while busy, want true", label)
		}
	}
	if _, hasClose := h.findPageHit("Close dialog"); hasClose {
		t.Fatal("modal close button shown while busy")
	}

	h.app.post(func(a *App) {
		a.confirmRebaseMessage(p)
		a.cancelRebaseMessage(p)
		a.openRebaseAmend(p)
	})
	pumpBusyFrame(t, h)
	if !p.rebase.open || p.rebase.editMode != rebaseEditAmend || p.rebase.message.Text() != wantText {
		t.Fatalf("rebase message actions while busy mutated state: open=%v editMode=%d text=%q", p.rebase.open, p.rebase.editMode, p.rebase.message.Text())
	}
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("GitRebaseControl calls while busy = %d, want 1", got)
	}

	gate.Release()
	h.await("rebase control settled", func() bool { return !p.rebase.busy })
	h.settle()
	recovered := h.pageHit(amendTitle)
	if recovered.Disabled || h.pageHit(applyLabel).Disabled || h.pageHit(cancelLabel).Disabled || h.pageHit(closeLabel).Disabled {
		t.Fatal("rebase editor controls remained disabled after busy ended")
	}
	if _, hasClose := h.findPageHit("Close dialog"); !hasClose {
		t.Fatal("expected Close dialog button after busy ended")
	}
	h.sendClick(center(recovered.Bounds))
	if err := h.driver.Type("!"); err != nil {
		t.Fatalf("type after recovery: %v", err)
	}
	h.settle()
	if got := p.rebase.message.Text(); got != wantText+"!" {
		t.Fatalf("rebase message after recovery = %q, want %q", got, wantText+"!")
	}

	// Blank amend message disables Apply and confirmRebaseMessage refuses to send an empty amend.
	p.rebase.message.SetText("   ")
	h.redraw()
	h.settle()
	if !h.pageHit(applyLabel).Disabled {
		t.Fatalf("%q disabled = false for blank amend message, want true", applyLabel)
	}
	h.app.post(func(a *App) { a.confirmRebaseMessage(p) })
	h.settle()
	if !p.rebase.open || p.rebase.editMode != rebaseEditAmend {
		t.Fatalf("blank amend closed editor: open=%v editMode=%d", p.rebase.open, p.rebase.editMode)
	}
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("GitRebaseControl calls after blank amend = %d, want 1", got)
	}
}

type blockingRecentTagsKernel struct {
	*testKernel
	mu   sync.Mutex
	gate *blockingGate
	err  error
}

func (k *blockingRecentTagsKernel) ReduceRecentProjects(ctx context.Context, entries []core.RecentProject, action core.RecentAction, capacity int) (core.RecentProjectsResult, error) {
	var kind struct {
		Kind string `json:"kind"`
	}
	if data, err := json.Marshal(action); err == nil {
		_ = json.Unmarshal(data, &kind) // log-exempt: inspect marshaled RecentAction kind in test double
	}
	k.mu.Lock()
	gate := k.gate
	err := k.err
	k.mu.Unlock()
	if kind.Kind == "setTags" && gate != nil {
		if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
			return core.RecentProjectsResult{}, waitErr
		}
		if err != nil {
			return core.RecentProjectsResult{}, err
		}
	}
	return k.testKernel.ReduceRecentProjects(ctx, entries, action, capacity)
}

func TestWelcomeTagsDialogNoCloseAndGuardsWhileSaving(t *testing.T) {
	kernel := &blockingRecentTagsKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		err:        errors.New("tags save blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	gate := newBlockingGate(t)

	base := t.TempDir()
	alpha := welcomeRecentDir(t, base, "alpha")
	beta := welcomeRecentDir(t, base, "beta")
	h.seedRecent([]core.RecentProject{{Path: alpha}, {Path: beta}})
	h.resizeWelcome()

	lang := h.app.language()
	editTagsLabel := i18n.Shared(lang, "desktop.welcome.editTags")
	tagsInputLabel := i18n.Shared(lang, "desktop.welcome.tagsInput")
	cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
	saveLabel := i18n.Shared(lang, "ui.save")

	h.rightClickRow(alpha)
	h.clickNamed(editTagsLabel)
	h.settle()
	if h.app.welcome.tagEdit.path != alpha {
		t.Fatalf("tagEdit.path = %q, want %q", h.app.welcome.tagEdit.path, alpha)
	}
	if _, hasClose := h.findPageHit("Close dialog"); !hasClose {
		t.Fatal("expected Close dialog button while idle")
	}

	fieldHit := h.pageHit(tagsInputLabel)
	h.sendClick(center(fieldHit.Bounds))
	if err := h.driver.Type("Work"); err != nil {
		t.Fatalf("type tags: %v", err)
	}
	h.settle()
	focusID := h.driver.Snapshot().Focused
	if focusID != h.pageHit(tagsInputLabel).ID {
		t.Fatalf("focused = %v, want tags input %v", focusID, h.pageHit(tagsInputLabel).ID)
	}

	kernel.mu.Lock()
	kernel.gate = gate
	kernel.mu.Unlock()
	h.sendClick(center(h.pageHit(saveLabel).Bounds))
	gate.AwaitStarted(t, "ReduceRecentProjects(setTags)")
	pumpBusyFrame(t, h)
	if !h.app.welcome.tagEdit.saving || h.app.welcome.tagEdit.path != alpha {
		t.Fatalf("state while saving: saving=%v path=%q", h.app.welcome.tagEdit.saving, h.app.welcome.tagEdit.path)
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, tagsInputLabel, focusID, h.app.welcome.tagEdit.field.Text, "Work")
	for _, label := range []string{cancelLabel, saveLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while saving, want true", label)
		}
	}
	if _, hasClose := h.findPageHit("Close dialog"); hasClose {
		t.Fatal("modal close button shown while saving")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while saving: %v", err)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("enter while saving: %v", err)
	}
	h.app.post(func(a *App) { a.editWelcomeTags(beta) })
	pumpBusyFrame(t, h)
	if h.app.welcome.tagEdit.path != alpha || h.app.welcome.tagEdit.field.Text() != "Work" {
		t.Fatalf("editWelcomeTags while saving overwrote dialog: path=%q text=%q", h.app.welcome.tagEdit.path, h.app.welcome.tagEdit.field.Text())
	}
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("ReduceRecentProjects(setTags) calls while saving = %d, want 1", got)
	}

	gate.Release()
	h.await("tags save settled", func() bool { return !h.app.welcome.tagEdit.saving })
	h.settle()
	if h.app.welcome.tagEdit.path != alpha {
		t.Fatalf("tags dialog closed on save failure: path=%q", h.app.welcome.tagEdit.path)
	}
	if _, hasClose := h.findPageHit("Close dialog"); !hasClose {
		t.Fatal("expected Close dialog button after save failure")
	}
	recovered := h.pageHit(tagsInputLabel)
	if recovered.Disabled || h.pageHit(cancelLabel).Disabled || h.pageHit(saveLabel).Disabled {
		t.Fatal("tags dialog controls remained disabled after failure")
	}
	h.sendClick(center(recovered.Bounds))
	if err := h.driver.Type(", Extra"); err != nil {
		t.Fatalf("type after recovery: %v", err)
	}
	h.settle()
	if got := h.app.welcome.tagEdit.field.Text(); got != "Work, Extra" {
		t.Fatalf("tags after recovery = %q, want %q", got, "Work, Extra")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape after recovery: %v", err)
	}
	h.settle()
	if h.app.welcome.tagEdit.path != "" {
		t.Fatalf("escape after recovery left dialog open: path=%q", h.app.welcome.tagEdit.path)
	}
}
