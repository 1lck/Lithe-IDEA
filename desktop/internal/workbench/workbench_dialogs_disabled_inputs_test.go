package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type blockingBranchWriteKernel struct {
	*gitKernel
	mu     sync.Mutex
	gate   *blockingGate
	err    error
	action string
}

func (k *blockingBranchWriteKernel) wait(ctx context.Context, action string) error {
	k.mu.Lock()
	k.action = action
	gate := k.gate
	err := k.err
	k.mu.Unlock()
	if gate != nil {
		if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
			return waitErr
		}
	}
	return err
}

func (k *blockingBranchWriteKernel) GitCreateBranch(ctx context.Context, root, name string, from core.GitReference, checkout bool) error {
	if err := k.wait(ctx, "create-branch"); err != nil {
		return err
	}
	return k.gitKernel.GitCreateBranch(ctx, root, name, from, checkout)
}

func (k *blockingBranchWriteKernel) GitRenameBranch(ctx context.Context, root string, branch core.GitReference, name string) error {
	if err := k.wait(ctx, "rename-branch"); err != nil {
		return err
	}
	return k.gitKernel.GitRenameBranch(ctx, root, branch, name)
}

func (k *blockingBranchWriteKernel) GitCheckoutRevision(ctx context.Context, root, revision string) error {
	if err := k.wait(ctx, "checkout-revision"); err != nil {
		return err
	}
	return k.gitKernel.GitCheckoutRevision(ctx, root, revision)
}

func (k *blockingBranchWriteKernel) GitCreateTag(ctx context.Context, root, name, revision, message string) error {
	if err := k.wait(ctx, "create-tag"); err != nil {
		return err
	}
	return k.gitKernel.GitCreateTag(ctx, root, name, revision, message)
}

func TestBranchDialogsDisabledInputsRejectEditsAndDismissWhileBusy(t *testing.T) {
	t.Run("create-branch", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingBranchWriteKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("create branch blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = gate
		kernel.mu.Unlock()

		p := h.openBranches(dir)
		tb := h.app.text.Branch
		h.clickNamed(tb.NewBranch)
		b := &h.app.branch
		if b.dialog != branchDialogCreate {
			t.Fatalf("dialog = %v, want branchDialogCreate", b.dialog)
		}

		h.app.post(func(a *App) { a.branch.name.SetText("") })
		h.settle()
		nameHit := h.pageHit(tb.BranchName)
		if nameHit.Disabled {
			t.Fatalf("%q disabled before submit", tb.BranchName)
		}
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type("feature-busy"); err != nil {
			t.Fatalf("type branch name: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != h.pageHit(tb.BranchName).ID {
			t.Fatalf("focused = %v, want branch name field %v", focusID, h.pageHit(tb.BranchName).ID)
		}

		h.sendClick(center(h.pageHit(tb.Create).Bounds))
		gate.AwaitStarted(t, "GitCreateBranch")
		pumpBusyFrame(t, h)
		if !b.busy || b.dialog != branchDialogCreate {
			t.Fatalf("state while busy: busy=%v dialog=%v", b.busy, b.dialog)
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, tb.BranchName, focusID, b.name.Text, "feature-busy")
		for _, label := range []string{tb.CheckoutAfter, tb.Cancel, tb.Create} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while busy, want true", label)
			}
		}

		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while busy: %v", err)
		}
		h.app.post(func(a *App) { a.cancelBranchDialog() })
		pumpBusyFrame(t, h)
		if b.dialog != branchDialogCreate || !b.busy {
			t.Fatalf("busy branch create dialog closed: dialog=%v busy=%v", b.dialog, b.busy)
		}
		_ = p

		gate.Release()
		h.await("create branch failure settled", func() bool { return !b.busy })
		h.settle()
		if b.dialog != branchDialogCreate {
			t.Fatalf("dialog closed on failed branch create: %v", b.dialog)
		}
		if h.pageHit(tb.Cancel).Disabled {
			t.Fatal("Cancel remained disabled after failure")
		}
		recovered := h.pageHit(tb.BranchName)
		if recovered.Disabled {
			t.Fatal("branch name field remained disabled after failure")
		}
		h.sendClick(center(recovered.Bounds))
		if err := h.driver.Type("-retry"); err != nil {
			t.Fatalf("type after recovery: %v", err)
		}
		h.settle()
		if got := b.name.Text(); got != "feature-busy-retry" {
			t.Fatalf("branch name after recovery = %q, want %q", got, "feature-busy-retry")
		}
	})

	t.Run("rename-branch", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingBranchWriteKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("rename branch blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = gate
		kernel.mu.Unlock()

		p := h.openBranches(dir)
		tb := h.app.text.Branch
		var mainRef core.GitReference
		for _, ref := range h.app.branch.refs.References {
			if ref.Kind == "local" && ref.ShortName == "main" {
				mainRef = ref
				break
			}
		}
		if mainRef.FullName == "" {
			t.Fatal("missing main reference")
		}
		h.app.post(func(a *App) { a.beginRename(p, mainRef) })
		h.redraw()
		b := &h.app.branch
		if b.dialog != branchDialogRename {
			t.Fatalf("dialog = %v, want branchDialogRename", b.dialog)
		}

		b.name.SetText("")
		h.settle()
		nameHit := h.pageHit(tb.BranchName)
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type("main-renamed"); err != nil {
			t.Fatalf("type rename branch name: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != h.pageHit(tb.BranchName).ID {
			t.Fatalf("focused = %v, want rename field %v", focusID, h.pageHit(tb.BranchName).ID)
		}

		h.sendClick(center(h.pageHit(tb.RenameButton).Bounds))
		gate.AwaitStarted(t, "GitRenameBranch")
		pumpBusyFrame(t, h)
		if !b.busy || b.dialog != branchDialogRename {
			t.Fatalf("state while busy: busy=%v dialog=%v", b.busy, b.dialog)
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, tb.BranchName, focusID, b.name.Text, "main-renamed")
		for _, label := range []string{tb.Cancel, tb.RenameButton} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while busy, want true", label)
			}
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while busy: %v", err)
		}
		h.app.post(func(a *App) { a.cancelBranchDialog() })
		pumpBusyFrame(t, h)
		if b.dialog != branchDialogRename || !b.busy {
			t.Fatalf("busy rename dialog closed: dialog=%v busy=%v", b.dialog, b.busy)
		}

		gate.Release()
		h.await("rename failure settled", func() bool { return !b.busy })
		h.settle()
		recovered := h.pageHit(tb.BranchName)
		if recovered.Disabled || h.pageHit(tb.Cancel).Disabled {
			t.Fatal("rename dialog controls remained disabled after failure")
		}
		h.sendClick(center(recovered.Bounds))
		if err := h.driver.Type("-v2"); err != nil {
			t.Fatalf("type after recovery: %v", err)
		}
		h.settle()
		if got := b.name.Text(); got != "main-renamed-v2" {
			t.Fatalf("rename field after recovery = %q, want %q", got, "main-renamed-v2")
		}
	})

	t.Run("checkout-revision", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingBranchWriteKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("checkout revision blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = gate
		kernel.mu.Unlock()

		h.openBranches(dir)
		tb := h.app.text.Branch
		h.app.post(func(a *App) { a.beginRevision() })
		h.redraw()
		b := &h.app.branch
		if b.dialog != branchDialogRevision {
			t.Fatalf("dialog = %v, want branchDialogRevision", b.dialog)
		}

		revHit := h.pageHit(tb.Revision)
		h.sendClick(center(revHit.Bounds))
		if err := h.driver.Type("HEAD~0"); err != nil {
			t.Fatalf("type revision: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != h.pageHit(tb.Revision).ID {
			t.Fatalf("focused = %v, want revision field %v", focusID, h.pageHit(tb.Revision).ID)
		}

		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("submit revision with Enter: %v", err)
		}
		gate.AwaitStarted(t, "GitCheckoutRevision")
		pumpBusyFrame(t, h)
		if !b.busy || b.dialog != branchDialogRevision {
			t.Fatalf("state while busy: busy=%v dialog=%v", b.busy, b.dialog)
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, tb.Revision, focusID, b.revision.Text, "HEAD~0")
		for _, label := range []string{tb.Cancel, tb.Checkout} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while busy, want true", label)
			}
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("Enter while busy: %v", err)
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("Escape while busy: %v", err)
		}
		h.app.post(func(a *App) { a.cancelBranchDialog() })
		pumpBusyFrame(t, h)
		if b.dialog != branchDialogRevision || !b.busy {
			t.Fatalf("busy revision dialog closed: dialog=%v busy=%v", b.dialog, b.busy)
		}
		if got := gate.calls.Load(); got != 1 {
			t.Fatalf("GitCheckoutRevision calls while busy = %d, want 1", got)
		}

		gate.Release()
		h.await("checkout revision failure settled", func() bool { return !b.busy })
		h.settle()
		recovered := h.pageHit(tb.Revision)
		if recovered.Disabled || h.pageHit(tb.Cancel).Disabled {
			t.Fatal("revision dialog controls remained disabled after failure")
		}
		h.sendClick(center(recovered.Bounds))
		if err := h.driver.Type("-fix"); err != nil {
			t.Fatalf("type revision after recovery: %v", err)
		}
		h.settle()
		if got := b.revision.Text(); got != "HEAD~0-fix" {
			t.Fatalf("revision after recovery = %q, want %q", got, "HEAD~0-fix")
		}
	})
}

func TestTagCreateDialogDisabledInputsRejectEditsAndDismissWhileBusy(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingBranchWriteKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("create tag blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	gate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.gate = gate
	kernel.mu.Unlock()

	p := h.openBranches(dir)
	h.app.post(func(a *App) { a.beginCreateTag(p) })
	h.redraw()
	b := &h.app.branch
	lang := h.app.language()
	nameLabel := i18n.Shared(lang, "desktop.tags.name")
	annotatedLabel := i18n.Shared(lang, "desktop.tags.annotated")
	msgLabel := i18n.Shared(lang, "desktop.tags.message")
	createLabel := i18n.Shared(lang, "desktop.tags.create")
	cancelLabel := h.app.text.Branch.Cancel

	h.sendClick(center(h.pageHit(nameLabel).Bounds))
	if err := h.driver.Type("v1.0.0"); err != nil {
		t.Fatalf("type tag name: %v", err)
	}
	h.sendClick(center(h.pageHit(annotatedLabel).Bounds))
	h.settle()
	h.sendClick(center(h.pageHit(msgLabel).Bounds))
	if err := h.driver.Type("Release note"); err != nil {
		t.Fatalf("type tag message: %v", err)
	}
	h.settle()
	msgFocusID := h.driver.Snapshot().Focused
	if msgFocusID != h.pageHit(msgLabel).ID {
		t.Fatalf("focused = %v, want tag message field %v", msgFocusID, h.pageHit(msgLabel).ID)
	}

	h.sendClick(center(h.pageHit(createLabel).Bounds))
	gate.AwaitStarted(t, "GitCreateTag")
	pumpBusyFrame(t, h)
	if !b.busy || b.dialog != branchDialogTag {
		t.Fatalf("tag state while busy: busy=%v dialog=%v", b.busy, b.dialog)
	}

	assertClickedDisabledInputRejectsEdits(t, h, nameLabel, b.name.Text, "v1.0.0")
	assertFocusedInputDisabledAndRejectsEdits(t, h, msgLabel, msgFocusID, b.tagMessage.Text, "Release note")
	for _, label := range []string{annotatedLabel, cancelLabel, createLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while busy, want true", label)
		}
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while busy: %v", err)
	}
	h.app.post(func(a *App) { a.cancelBranchDialog() })
	pumpBusyFrame(t, h)
	if b.dialog != branchDialogTag || !b.busy {
		t.Fatalf("busy tag create dialog closed: dialog=%v busy=%v", b.dialog, b.busy)
	}

	gate.Release()
	h.await("create tag failure settled", func() bool { return !b.busy })
	h.settle()
	if h.pageHit(cancelLabel).Disabled || h.pageHit(nameLabel).Disabled || h.pageHit(msgLabel).Disabled {
		t.Fatal("tag create controls remained disabled after failure")
	}
	h.sendClick(center(h.pageHit(nameLabel).Bounds))
	if err := h.driver.Type("-rc1"); err != nil {
		t.Fatalf("type tag name after recovery: %v", err)
	}
	h.settle()
	if got := b.name.Text(); got != "v1.0.0-rc1" {
		t.Fatalf("tag name after recovery = %q, want %q", got, "v1.0.0-rc1")
	}
}

type blockingLocalHistoryRenameKernel struct {
	*testKernel
	gate *blockingGate
	err  error
}

func (k *blockingLocalHistoryRenameKernel) RenameHistory(ctx context.Context, storageRoot, path, id, label string) error {
	if k.gate != nil {
		if err := k.gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	if k.err != nil {
		return k.err
	}
	return k.testKernel.RenameHistory(ctx, storageRoot, path, id, label)
}

func localHistoryRenameFieldHit(t testing.TB, h *harness) gfx.Hit {
	t.Helper()
	hits := h.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if hit.Label == h.app.text.History.Rename && hit.Role == gfx.RoleTextField && !hit.IsLabel && !hit.Backdrop {
			return hit
		}
	}
	t.Fatalf("no local history rename RoleTextField hit found")
	return gfx.Hit{}
}

func TestLocalHistoryRenameAndCreateDisabledInputsRejectEditsWhileBusy(t *testing.T) {
	t.Run("sidebar-rename-busy-and-unselected", func(t *testing.T) {
		kernel := &blockingLocalHistoryRenameKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			err:        errors.New("rename history blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.gate = gate

		root := t.TempDir()
		path := filepath.Join(root, "a.txt")
		if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) {
			a.recordLocalHistory(p, path, "manual", historyTexts{after: []byte("two\n")}, historyByUser)
		})
		h.settleChain()

		history := &p.history
		h.app.post(func(a *App) { a.openLocalHistory(p, path) })
		h.await("history snapshots loaded", func() bool { return !history.loading && len(history.entries) == 1 && history.ready })
		h.redraw()

		fieldHit := localHistoryRenameFieldHit(t, h)
		if fieldHit.Disabled {
			t.Fatal("rename field disabled while idle with selected entry")
		}
		h.sendClick(center(fieldHit.Bounds))
		if err := h.driver.Type("Pre-busy"); err != nil {
			t.Fatalf("type rename label: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != localHistoryRenameFieldHit(t, h).ID {
			t.Fatalf("focused = %v, want rename field %v", focusID, localHistoryRenameFieldHit(t, h).ID)
		}

		h.sendClick(center(localHistoryRenameButton(h).Bounds))
		gate.AwaitStarted(t, "RenameHistory")
		pumpBusyFrame(t, h)
		if !history.busy {
			t.Fatal("local history did not enter busy state")
		}

		busyField := localHistoryRenameFieldHit(t, h)
		if !busyField.Disabled || busyField.ID != focusID {
			t.Fatalf("busy rename field = (disabled=%v id=%v), want (true, %v)", busyField.Disabled, busyField.ID, focusID)
		}
		if focused := h.driver.Snapshot().Focused; focused == focusID {
			t.Fatalf("rename field retained focus while busy (%v)", focused)
		}
		if err := h.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("typing into disabled rename field: %v, want ErrNoTextInput", err)
		}
		h.sendClick(center(busyField.Bounds))
		if err := h.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("typing after clicking disabled rename field: %v, want ErrNoTextInput", err)
		}
		if got := history.label.Text(); got != "Pre-busy" {
			t.Fatalf("label changed while busy = %q, want %q", got, "Pre-busy")
		}
		if !localHistoryRenameButton(h).Disabled {
			t.Fatal("rename button not disabled while busy")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while busy: %v", err)
		}
		h.app.post(func(a *App) { a.closeLocalHistory(p) })
		pumpBusyFrame(t, h)
		if !history.open || !history.busy {
			t.Fatalf("busy local history modal closed: open=%v busy=%v", history.open, history.busy)
		}

		gate.Release()
		h.await("rename history failure settled", func() bool { return !history.busy })
		h.settle()
		recovered := localHistoryRenameFieldHit(t, h)
		if recovered.Disabled {
			t.Fatal("rename field remained disabled after failure")
		}
		h.sendClick(center(recovered.Bounds))
		if err := h.driver.Type("-ok"); err != nil {
			t.Fatalf("type after recovery: %v", err)
		}
		h.settle()
		if got := history.label.Text(); got != "Pre-busy-ok" {
			t.Fatalf("label after recovery = %q, want %q", got, "Pre-busy-ok")
		}

		// Clearing selection also disables the rename text field.
		h.app.post(func(a *App) { history.selected = -1 })
		pumpBusyFrame(t, h)
		unselected := localHistoryRenameFieldHit(t, h)
		if !unselected.Disabled {
			t.Fatal("rename field not disabled when h.selected < 0")
		}
		h.sendClick(center(unselected.Bounds))
		if err := h.driver.Type("ignored"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("typing with no selection: %v, want ErrNoTextInput", err)
		}
		if got := history.label.Text(); got != "Pre-busy-ok" {
			t.Fatalf("label changed with no selection = %q, want %q", got, "Pre-busy-ok")
		}
		h.app.post(func(a *App) { a.closeLocalHistory(p) })
	})

	t.Run("create-entry-modal-busy", func(t *testing.T) {
		gate := make(chan struct{})
		var release sync.Once
		defer release.Do(func() { close(gate) })
		started := make(chan struct{})
		var mark sync.Once

		kernel := &createHistoryKernel{
			testKernel:    &testKernel{Client: core.NewClient()},
			recordErr:     errors.New("record blocked"),
			recordGate:    gate,
			recordStarted: func() { mark.Do(func() { close(started) }) },
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		root := t.TempDir()
		writeTreeFiles(t, root, "note.txt")
		path := filepath.Join(root, "note.txt")
		if err := os.WriteFile(path, []byte("alpha\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		p := h.openTree(t, root)
		words := h.app.text.History

		h.app.post(func(a *App) { a.openCreateLocalHistoryEntry(p, path) })
		h.settle()
		h.sendClick(center(h.pageHit(words.NamePrompt).Bounds))
		if err := h.driver.Type("Manual snap"); err != nil {
			t.Fatalf("type create label: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != h.pageHit(words.NamePrompt).ID {
			t.Fatalf("focused = %v, want create label %v", focusID, h.pageHit(words.NamePrompt).ID)
		}

		h.sendClick(center(h.pageHit(h.shared("desktop.files.create")).Bounds))
		awaitTaskGroupSignal(t, started, "RecordHistory start")
		pumpBusyFrame(t, h)
		if !p.history.create.busy {
			t.Fatal("create modal did not enter busy state")
		}
		assertFocusedInputDisabledAndRejectsEdits(t, h, words.NamePrompt, focusID, p.history.create.label.Text, "Manual snap")
		for _, label := range []string{h.shared("desktop.files.cancel"), h.shared("desktop.files.create")} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while busy, want true", label)
			}
		}

		release.Do(func() { close(gate) })
		h.await("create failure settled", func() bool { return !p.history.create.busy })
		h.settle()
		recovered := h.pageHit(words.NamePrompt)
		if recovered.Disabled {
			t.Fatal("create label field remained disabled after failure")
		}
		h.sendClick(center(recovered.Bounds))
		if err := h.driver.Type("-2"); err != nil {
			t.Fatalf("type after create recovery: %v", err)
		}
		h.settle()
		if got := p.history.create.label.Text(); got != "Manual snap-2" {
			t.Fatalf("create label after recovery = %q, want %q", got, "Manual snap-2")
		}
		h.app.post(func(a *App) { a.closeCreateLocalHistoryEntry(p) })
	})
}

type blockingGitRemoteKernel struct {
	*testKernel
	mu        sync.Mutex
	remotes   []core.GitRemote
	addGate   *blockingGate
	renGate   *blockingGate
	err       error
	testCalls atomic.Int32
}

func (k *blockingGitRemoteKernel) GitRemotes(context.Context, string) ([]core.GitRemote, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]core.GitRemote(nil), k.remotes...), nil
}

func (k *blockingGitRemoteKernel) GitAddRemote(ctx context.Context, _, _, _ string) error {
	if k.addGate != nil {
		if err := k.addGate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	return k.err
}

func (k *blockingGitRemoteKernel) GitRenameRemote(ctx context.Context, _, _, _ string) error {
	if k.renGate != nil {
		if err := k.renGate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	return k.err
}

func (k *blockingGitRemoteKernel) GitTestRemote(context.Context, string, string) (core.GitRemoteTest, error) {
	k.testCalls.Add(1)
	return core.GitRemoteTest{Reachable: true}, nil
}

func TestGitRemoteFormDisabledInputsRejectEditsWhileRunningAndExternalURLs(t *testing.T) {
	t.Run("add-remote-running", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingGitRemoteKernel{
			testKernel: conflictTestKernel(dir),
			err:        errors.New("add remote blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.addGate = gate

		p := h.openCommit(dir)
		s := &p.remotes
		h.app.post(func(a *App) { a.openGitRemotes(p, surfacePalette) })
		h.await("remotes loaded", func() bool { return !s.loading && s.open })
		h.app.post(func(a *App) { a.openGitRemoteForm(p, gitRemoteAddForm) })
		h.redraw()

		lang := h.app.language()
		nameLabel := i18n.Shared(lang, "desktop.gitRemotes.name")
		urlLabel := i18n.Shared(lang, "desktop.gitRemotes.url")
		testLabel := i18n.Shared(lang, "desktop.gitRemotes.test")
		cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
		saveLabel := i18n.Shared(lang, "ui.save")

		s.name.SetText("")
		h.settle()
		h.sendClick(center(h.pageHit(nameLabel).Bounds))
		if err := h.driver.Type("upstream"); err != nil {
			t.Fatalf("type remote name: %v", err)
		}
		h.sendClick(center(h.pageHit(urlLabel).Bounds))
		if err := h.driver.Type("https://example.com/repo.git"); err != nil {
			t.Fatalf("type remote url: %v", err)
		}
		h.settle()
		urlFocusID := h.driver.Snapshot().Focused
		if urlFocusID != h.pageHit(urlLabel).ID {
			t.Fatalf("focused = %v, want URL field %v", urlFocusID, h.pageHit(urlLabel).ID)
		}

		h.sendClick(center(h.pageHit(saveLabel).Bounds))
		gate.AwaitStarted(t, "GitAddRemote")
		pumpBusyFrame(t, h)
		if !s.running || s.form != gitRemoteAddForm {
			t.Fatalf("remote form state while running: running=%v form=%v", s.running, s.form)
		}

		assertClickedDisabledInputRejectsEdits(t, h, nameLabel, s.name.Text, "upstream")
		assertFocusedInputDisabledAndRejectsEdits(t, h, urlLabel, urlFocusID, s.urls[0].field.Text, "https://example.com/repo.git")
		for _, label := range []string{cancelLabel, saveLabel, testLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while running, want true", label)
			}
		}

		h.app.post(func(a *App) { a.testGitRemoteURL(p, s.urls[0]) })
		pumpBusyFrame(t, h)
		if got := kernel.testCalls.Load(); got != 0 {
			t.Fatalf("GitTestRemote calls while running = %d, want 0", got)
		}

		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while running: %v", err)
		}
		h.app.post(func(a *App) { a.closeGitRemoteForm(p) })
		pumpBusyFrame(t, h)
		if s.form != gitRemoteAddForm || !s.running {
			t.Fatalf("running remote add form closed: form=%v running=%v", s.form, s.running)
		}

		gate.Release()
		h.await("add remote failure settled", func() bool { return !s.running })
		h.settle()
		if h.pageHit(nameLabel).Disabled || h.pageHit(urlLabel).Disabled || h.pageHit(testLabel).Disabled {
			t.Fatal("remote form controls remained disabled after failure")
		}
		h.sendClick(center(h.pageHit(urlLabel).Bounds))
		if err := h.driver.Type("2"); err != nil {
			t.Fatalf("type url after recovery: %v", err)
		}
		h.settle()
		if got := s.urls[0].field.Text(); got != "https://example.com/repo.git2" {
			t.Fatalf("url after recovery = %q, want %q", got, "https://example.com/repo.git2")
		}
		h.app.post(func(a *App) { a.closeGitRemotes(p) })
	})

	t.Run("edit-remote-external-urls-locked", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingGitRemoteKernel{
			testKernel: conflictTestKernel(dir),
			err:        errors.New("rename remote blocked"),
			remotes: []core.GitRemote{{
				Name:     "origin",
				URL:      "https://example.com/external.git",
				URLs:     []string{"https://example.com/external.git"},
				Editable: false,
			}},
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.renGate = gate

		p := h.openCommit(dir)
		s := &p.remotes
		h.app.post(func(a *App) { a.openGitRemotes(p, surfacePalette) })
		h.await("external remote loaded", func() bool { return !s.loading && len(s.remotes) == 1 })
		h.app.post(func(a *App) { a.openGitRemoteForm(p, gitRemoteEditForm) })
		h.redraw()

		lang := h.app.language()
		nameLabel := i18n.Shared(lang, "desktop.gitRemotes.name")
		urlLabel := i18n.Shared(lang, "desktop.gitRemotes.url")
		testLabel := i18n.Shared(lang, "desktop.gitRemotes.test")
		saveLabel := i18n.Shared(lang, "ui.save")

		nameHit := h.pageHit(nameLabel)
		if nameHit.Disabled {
			t.Fatal("remote name field disabled for external URL while idle, want enabled")
		}
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type("-2"); err != nil {
			t.Fatalf("type remote rename: %v", err)
		}
		h.settle()
		nameFocusID := h.driver.Snapshot().Focused
		if nameFocusID != h.pageHit(nameLabel).ID {
			t.Fatalf("focused = %v, want name field %v", nameFocusID, h.pageHit(nameLabel).ID)
		}

		// Verify the external URL field is disabled and rejects click/typing (first move focus off the enabled Name field via another control, or verify clicking the disabled URL field neither focuses URL nor blurs into an editable input).
		h.sendClick(center(h.pageHit(testLabel).Bounds))
		pumpBusyFrame(t, h)
		assertClickedDisabledInputRejectsEdits(t, h, urlLabel, s.urls[0].field.Text, "https://example.com/external.git")
		if h.pageHit(testLabel).Disabled {
			t.Fatal("test connection button disabled for external URL while idle, want enabled")
		}

		h.sendClick(center(h.pageHit(nameLabel).Bounds))
		h.settle()
		nameFocusID = h.driver.Snapshot().Focused
		h.sendClick(center(h.pageHit(saveLabel).Bounds))
		gate.AwaitStarted(t, "GitRenameRemote")
		pumpBusyFrame(t, h)
		assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, nameFocusID, s.name.Text, "origin-2")
		if !h.pageHit(testLabel).Disabled {
			t.Fatal("test connection button not disabled while rename running")
		}

		gate.Release()
		h.await("rename remote failure settled", func() bool { return !s.running })
		h.settle()
		if h.pageHit(nameLabel).Disabled || !h.pageHit(urlLabel).Disabled {
			t.Fatalf("post-recovery disabled states unexpected: name=%v url=%v", h.pageHit(nameLabel).Disabled, h.pageHit(urlLabel).Disabled)
		}
		h.app.post(func(a *App) { a.closeGitRemotes(p) })
	})
}

type blockingGitHubParseKernel struct {
	*testKernel
	gate *blockingGate
	err  error
}

func (k *blockingGitHubParseKernel) GitHubParseRemote(ctx context.Context, _ string) (core.GitHubRepo, error) {
	if k.gate != nil {
		if err := k.gate.SignalAndWait(ctx); err != nil {
			return core.GitHubRepo{}, err
		}
	}
	return core.GitHubRepo{}, k.err
}

func TestGitHubRepositoryToolbarDisabledInputRejectsEditsWhileBusy(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessWithLanguages(t, &blockingGitHubParseKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		err:        errors.New("parse remote blocked"),
	}, []string{"en-US"})
	gate := newBlockingGate(t)
	h.app.kernel.(*blockingGitHubParseKernel).gate = gate

	h.open(dir)
	client := &pullRequestClientStub{}
	h.app.github.mu.Lock()
	h.app.github.client, h.app.github.token = client, "fixture-token"
	h.app.github.mu.Unlock()
	p := h.app.project
	h.app.post(func(a *App) {
		a.pullRequests = pullRequestState{
			open: true, owner: p, root: dir,
			repo: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, filter: "open",
			loaded: true,
		}
		a.layout.bottom = 600
		a.reduceChrome(core.SetChromeOpen(itemGitHub, true))
		a.invalidator.Invalidate()
	})
	h.settleChain()

	lang := h.app.language()
	addRepoLabel := i18n.Shared(lang, "desktop.github.repository.add")
	inputLabel := i18n.Shared(lang, "desktop.github.repository.input")
	confirmLabel := i18n.Shared(lang, "desktop.github.repository.confirm")

	h.clickNamed(addRepoLabel)
	form := h.app.pullRequests.repositoryForm
	if form == nil {
		t.Fatal("repository form did not open")
	}

	inputHit := h.pageHit(inputLabel)
	if inputHit.Disabled {
		t.Fatal("repository input disabled while idle")
	}
	h.sendClick(center(inputHit.Bounds))
	if err := h.driver.Type("org/repo"); err != nil {
		t.Fatalf("type repository: %v", err)
	}
	h.settle()
	focusID := h.driver.Snapshot().Focused
	if focusID != h.pageHit(inputLabel).ID {
		t.Fatalf("focused = %v, want repository input %v", focusID, h.pageHit(inputLabel).ID)
	}

	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("submit repository via Enter: %v", err)
	}
	gate.AwaitStarted(t, "GitHubParseRemote")
	pumpBusyFrame(t, h)
	if !form.busy {
		t.Fatal("repository form did not enter busy state")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, inputLabel, focusID, form.field.Text, "org/repo")
	if !h.pageHit(confirmLabel).Disabled {
		t.Fatal("repository confirm button not disabled while busy")
	}
	cancelRepoLabel := i18n.Shared(lang, "desktop.gitReview.cancel")
	if !h.pageHit(cancelRepoLabel).Disabled {
		t.Fatal("repository cancel button not disabled while busy")
	}
	h.sendClick(center(h.pageHit(cancelRepoLabel).Bounds))
	pumpBusyFrame(t, h)
	if h.app.pullRequests.repositoryForm == nil || !form.busy {
		t.Fatalf("busy repository form closed on cancel click: form=%v", h.app.pullRequests.repositoryForm)
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("Enter while busy: %v", err)
	}
	h.app.post(func(a *App) { a.addGitHubRepository(p) })
	pumpBusyFrame(t, h)
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("GitHubParseRemote calls while busy = %d, want 1", got)
	}

	gate.Release()
	h.await("repository parse failure settled", func() bool { return !form.busy })
	h.settle()
	recovered := h.pageHit(inputLabel)
	if recovered.Disabled {
		t.Fatal("repository input remained disabled after failure")
	}
	h.sendClick(center(recovered.Bounds))
	if err := h.driver.Type("2"); err != nil {
		t.Fatalf("type repository after recovery: %v", err)
	}
	h.settle()
	if got := form.field.Text(); got != "org/repo2" {
		t.Fatalf("repository input after recovery = %q, want %q", got, "org/repo2")
	}
}
