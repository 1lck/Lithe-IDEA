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

func popupHitInfo(t testing.TB, h *harness, label string) gfx.Hit {
	t.Helper()
	var found *gfx.Hit
	hits := h.driver.Snapshot().Hits
	for i := range hits {
		if hits[i].Label == label && !hits[i].IsLabel && (found == nil || hits[i].Layer > found.Layer) {
			found = &hits[i]
		}
	}
	if found == nil {
		t.Fatalf("no popup control named %q is shown", label)
	}
	return *found
}

func optionHit(t testing.TB, h *harness, label string) gfx.Hit {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleOption && hit.Label == label {
			return hit
		}
	}
	t.Fatalf("no RoleOption hit labeled %q", label)
	return gfx.Hit{}
}

type blockingChangeListKernel struct {
	*gitKernel
	mu   sync.Mutex
	gate *blockingGate
	err  error
}

func (k *blockingChangeListKernel) ReduceChangeLists(ctx context.Context, request core.ChangeListRequest) (core.ChangeListResult, error) {
	k.mu.Lock()
	gate := k.gate
	err := k.err
	k.mu.Unlock()
	if gate != nil && request.Action != nil && request.Action.Type != "rememberRenames" {
		if waitErr := gate.SignalAndWait(ctx); waitErr != nil {
			return core.ChangeListResult{}, waitErr
		}
		if err != nil {
			return core.ChangeListResult{}, err
		}
	}
	return k.gitKernel.ReduceChangeLists(ctx, request)
}

func TestChangeListDialogsDisabledInputsRejectEditsAndDismissWhileRunning(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingChangeListKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("create changelist blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = gate
		kernel.mu.Unlock()

		p := h.openCommit(dir)
		h.settleChain()
		lang := h.app.language()
		newLabel := i18n.Shared(lang, "native.newChangeList")
		nameLabel := i18n.Shared(lang, "native.name")
		cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
		saveLabel := i18n.Shared(lang, "ui.save")

		h.clickNamed(newLabel)
		if p.lists.dialog != changeListCreate {
			t.Fatalf("dialog = %v, want changeListCreate", p.lists.dialog)
		}
		nameHit := h.pageHit(nameLabel)
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type("Feature"); err != nil {
			t.Fatalf("type changelist name: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != h.pageHit(nameLabel).ID {
			t.Fatalf("focused = %v, want changelist name %v", focusID, h.pageHit(nameLabel).ID)
		}

		h.sendClick(center(h.pageHit(saveLabel).Bounds))
		gate.AwaitStarted(t, "ReduceChangeLists(create)")
		pumpBusyFrame(t, h)
		if !p.lists.running || p.lists.dialog != changeListCreate {
			t.Fatalf("state while running: running=%v dialog=%v", p.lists.running, p.lists.dialog)
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, focusID, p.lists.name.Text, "Feature")
		for _, label := range []string{cancelLabel, saveLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while running, want true", label)
			}
		}
		if _, hasClose := h.findPageHit("Close dialog"); hasClose {
			t.Fatal("modal close button shown while running")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while running: %v", err)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("enter while running: %v", err)
		}
		h.app.post(func(a *App) {
			a.closeChangeListDialog(p)
			a.submitChangeListName(p)
		})
		pumpBusyFrame(t, h)
		if p.lists.dialog != changeListCreate || !p.lists.running {
			t.Fatalf("running create changelist dialog closed: dialog=%v running=%v", p.lists.dialog, p.lists.running)
		}
		if got := gate.calls.Load(); got != 1 {
			t.Fatalf("ReduceChangeLists calls while running = %d, want 1", got)
		}

		gate.Release()
		h.await("create changelist failure settled", func() bool { return !p.lists.running })
		h.settle()
		if p.lists.dialog != changeListCreate {
			t.Fatalf("dialog closed on failed create: %v", p.lists.dialog)
		}
		recovered := h.pageHit(nameLabel)
		if recovered.Disabled || h.pageHit(cancelLabel).Disabled {
			t.Fatal("create changelist controls remained disabled after failure")
		}
		h.sendClick(center(recovered.Bounds))
		if err := h.driver.Type("-v2"); err != nil {
			t.Fatalf("type after recovery: %v", err)
		}
		h.settle()
		if got := p.lists.name.Text(); got != "Feature-v2" {
			t.Fatalf("changelist name after recovery = %q, want %q", got, "Feature-v2")
		}
		h.app.post(func(a *App) { a.closeChangeListDialog(p) })
	})

	t.Run("rename-and-delete", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingChangeListKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		p := h.openCommit(dir)
		h.settleChain()
		h.createChangeList(p, "Later")
		laterID := p.lists.state.Lists[1].ID
		h.app.post(func(a *App) { a.activateChangeList(p, laterID) })
		h.settleChain()

		lang := h.app.language()
		renameBtn := i18n.Shared(lang, "native.renameChangeList")
		deleteBtn := i18n.Shared(lang, "native.deleteChangeList")
		nameLabel := i18n.Shared(lang, "native.name")
		cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
		saveLabel := i18n.Shared(lang, "ui.save")
		confirmDeleteLabel := i18n.Shared(lang, "git.delete")

		renameGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = renameGate
		kernel.err = errors.New("rename changelist blocked")
		kernel.mu.Unlock()

		h.clickNamed(renameBtn)
		if p.lists.dialog != changeListRename {
			t.Fatalf("dialog = %v, want changeListRename", p.lists.dialog)
		}
		h.sendClick(center(h.pageHit(nameLabel).Bounds))
		if err := h.driver.Type("-next"); err != nil {
			t.Fatalf("type rename changelist: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		h.sendClick(center(h.pageHit(saveLabel).Bounds))
		renameGate.AwaitStarted(t, "ReduceChangeLists(rename)")
		pumpBusyFrame(t, h)

		assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, focusID, p.lists.name.Text, "Later-next")
		for _, label := range []string{cancelLabel, saveLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("rename %q disabled = false while running, want true", label)
			}
		}
		if _, hasClose := h.findPageHit("Close dialog"); hasClose {
			t.Fatal("rename modal close button shown while running")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape rename while running: %v", err)
		}
		h.app.post(func(a *App) {
			a.closeChangeListDialog(p)
			a.submitChangeListName(p)
		})
		pumpBusyFrame(t, h)
		if p.lists.dialog != changeListRename || !p.lists.running || renameGate.calls.Load() != 1 {
			t.Fatalf("rename modal state altered while running: dialog=%v running=%v calls=%d", p.lists.dialog, p.lists.running, renameGate.calls.Load())
		}
		renameGate.Release()
		h.await("rename changelist settled", func() bool { return !p.lists.running })
		h.settle()
		h.app.post(func(a *App) { a.closeChangeListDialog(p) })
		h.settle()

		deleteGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = deleteGate
		kernel.err = errors.New("delete changelist blocked")
		kernel.mu.Unlock()

		h.clickNamed(deleteBtn)
		if p.lists.dialog != changeListDelete {
			t.Fatalf("dialog = %v, want changeListDelete", p.lists.dialog)
		}
		h.sendClick(center(h.pageHit(confirmDeleteLabel).Bounds))
		deleteGate.AwaitStarted(t, "ReduceChangeLists(remove)")
		pumpBusyFrame(t, h)

		for _, label := range []string{cancelLabel, confirmDeleteLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("delete %q disabled = false while running, want true", label)
			}
		}
		if _, hasClose := h.findPageHit("Close dialog"); hasClose {
			t.Fatal("delete modal close button shown while running")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape delete while running: %v", err)
		}
		h.app.post(func(a *App) {
			a.closeChangeListDialog(p)
			a.removeChangeList(p)
		})
		pumpBusyFrame(t, h)
		if p.lists.dialog != changeListDelete || !p.lists.running || deleteGate.calls.Load() != 1 {
			t.Fatalf("delete modal state altered while running: dialog=%v running=%v calls=%d", p.lists.dialog, p.lists.running, deleteGate.calls.Load())
		}
		deleteGate.Release()
		h.await("delete changelist settled", func() bool { return !p.lists.running })
	})
}

type blockingWorktreeWriteKernel struct {
	*gitKernel
	mu   sync.Mutex
	gate *blockingGate
	err  error
}

func (k *blockingWorktreeWriteKernel) wait(ctx context.Context) error {
	k.mu.Lock()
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

func (k *blockingWorktreeWriteKernel) GitCreateWorktree(ctx context.Context, root string, creation core.GitWorktreeCreation) error {
	if err := k.wait(ctx); err != nil {
		return err
	}
	return k.gitKernel.GitCreateWorktree(ctx, root, creation)
}

func (k *blockingWorktreeWriteKernel) GitPruneWorktrees(ctx context.Context, root string) error {
	if err := k.wait(ctx); err != nil {
		return err
	}
	return k.gitKernel.GitPruneWorktrees(ctx, root)
}

func TestWorktreeDialogsDisabledInputsAndNoCloseWhileBusy(t *testing.T) {
	t.Run("create-new-branch-and-detached", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := &blockingWorktreeWriteKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("create worktree blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = gate
		kernel.mu.Unlock()

		w := h.openWorktrees(t, dir)
		p := h.app.project
		text := &h.app.text.Worktrees

		h.clickNamed(text.New)
		h.await("create worktree references loaded", func() bool { return w.create.refsLoaded })
		h.sendClick(center(h.pageHit(text.BranchName).Bounds))
		if err := h.driver.Type("wt-busy"); err != nil {
			t.Fatalf("type worktree branch: %v", err)
		}
		h.settle()
		focusID := h.driver.Snapshot().Focused
		if focusID != h.pageHit(text.BranchName).ID {
			t.Fatalf("focused = %v, want branch name %v", focusID, h.pageHit(text.BranchName).ID)
		}
		wantDest := w.create.destination.Text()

		h.sendClick(center(h.pageHit(text.Create).Bounds))
		gate.AwaitStarted(t, "GitCreateWorktree(new-branch)")
		pumpBusyFrame(t, h)
		if !w.busy || w.dialog != worktreeDialogCreate {
			t.Fatalf("worktree create state while busy: busy=%v dialog=%v", w.busy, w.dialog)
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, text.BranchName, focusID, w.create.name.Text, "wt-busy")
		assertClickedDisabledInputRejectsEdits(t, h, text.Destination, w.create.destination.Text, wantDest)
		comboCount := 0
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role == gfx.RoleCombobox && !hit.IsLabel && (hit.Label == text.Mode || hit.Label == text.Reference || hit.Label == text.AfterCreate) {
				comboCount++
				if !hit.Disabled {
					t.Fatalf("select %q disabled = false while busy, want true", hit.Label)
				}
			}
		}
		if comboCount != 4 {
			t.Fatalf("create dialog combobox count = %d, want 4", comboCount)
		}
		for _, label := range []string{text.NoCheckout, text.Cancel, text.Create} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("%q disabled = false while busy, want true", label)
			}
		}
		if _, hasClose := h.findPageHit("Close dialog"); hasClose {
			t.Fatal("worktree create modal close button shown while busy")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while busy: %v", err)
		}
		if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatalf("enter while busy: %v", err)
		}
		h.app.post(func(a *App) {
			a.cancelWorktreeDialog()
			a.submitCreateWorktree(p)
		})
		pumpBusyFrame(t, h)
		if w.dialog != worktreeDialogCreate || !w.busy || gate.calls.Load() != 1 {
			t.Fatalf("busy create worktree dialog altered: dialog=%v busy=%v calls=%d", w.dialog, w.busy, gate.calls.Load())
		}
		gate.Release()
		h.await("create worktree settled", func() bool { return !w.busy })

		detachedGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = detachedGate
		kernel.mu.Unlock()

		h.clickNamed(text.New)
		h.await("create worktree references reloaded", func() bool { return w.create.refsLoaded })
		h.app.post(func(a *App) {
			p.worktrees.create.mode = core.GitWorktreeDetached
		})
		h.settle()
		h.sendClick(center(h.pageHit(text.Revision).Bounds))
		if err := h.driver.Type("HEAD"); err != nil {
			t.Fatalf("type detached revision: %v", err)
		}
		h.settle()
		revFocusID := h.driver.Snapshot().Focused
		h.sendClick(center(h.pageHit(text.Create).Bounds))
		detachedGate.AwaitStarted(t, "GitCreateWorktree(detached)")
		pumpBusyFrame(t, h)
		assertFocusedInputDisabledAndRejectsEdits(t, h, text.Revision, revFocusID, w.create.revision.Text, "HEAD")
		detachedGate.Release()
		h.await("detached worktree settled", func() bool { return !w.busy })
	})

	t.Run("batch-remove-and-confirm-dialogs", func(t *testing.T) {
		dir, parent := newTestRepository(t), t.TempDir()
		for _, name := range []string{"wt-a", "wt-b"} {
			gitRun(t, dir, "worktree", "add", "-b", name, filepath.Join(parent, name))
		}
		if err := os.RemoveAll(filepath.Join(parent, "wt-b")); err != nil {
			t.Fatal(err)
		}
		kernel := &blockingWorktreeWriteKernel{
			gitKernel: &gitKernel{Client: core.NewClient()},
			err:       errors.New("prune blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.gate = gate
		kernel.mu.Unlock()

		w := h.openWorktrees(t, dir)
		p := h.app.project
		text := &h.app.text.Worktrees

		h.clickNamed(text.Prune)
		if w.dialog != worktreeDialogPrune {
			t.Fatalf("dialog = %v, want worktreeDialogPrune", w.dialog)
		}
		h.sendClick(center(popupHitInfo(t, h, text.Prune).Bounds))
		gate.AwaitStarted(t, "GitPruneWorktrees")
		pumpBusyFrame(t, h)

		if !popupHitInfo(t, h, text.Cancel).Disabled || !popupHitInfo(t, h, text.Prune).Disabled {
			t.Fatal("prune confirmation buttons not disabled while busy")
		}
		if _, hasClose := h.findPageHit("Close dialog"); hasClose {
			t.Fatal("prune confirmation close button shown while busy")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape prune while busy: %v", err)
		}
		h.app.post(func(a *App) {
			a.cancelWorktreeDialog()
			a.pruneWorktrees(p)
		})
		pumpBusyFrame(t, h)
		if w.dialog != worktreeDialogPrune || !w.busy || gate.calls.Load() != 1 {
			t.Fatalf("busy prune dialog altered: dialog=%v busy=%v calls=%d", w.dialog, w.busy, gate.calls.Load())
		}
		gate.Release()
		h.await("prune settled", func() bool { return !w.busy })

		// Batch removal confirmation disables Cancel and hides close while busy.
		h.app.post(func(a *App) {
			p.worktrees.batch = &worktreeRemovalBatch{
				root:    p.git.repositoryRoot(p.root),
				targets: append([]core.GitWorktree(nil), p.worktrees.list...),
				count:   1,
			}
			p.worktrees.dialog = worktreeDialogBatchRemove
			p.worktrees.busy = true
		})
		pumpBusyFrame(t, h)
		for _, label := range []string{text.Cancel, text.RemoveButton} {
			if !popupHitInfo(t, h, label).Disabled {
				t.Fatalf("batch remove %q disabled = false while busy, want true", label)
			}
		}
		if _, hasClose := h.findPageHit("Close dialog"); hasClose {
			t.Fatal("batch remove close button shown while busy")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape batch remove while busy: %v", err)
		}
		h.app.post(func(a *App) { a.cancelWorktreeDialog() })
		pumpBusyFrame(t, h)
		if w.dialog != worktreeDialogBatchRemove || !w.busy {
			t.Fatalf("busy batch remove dialog closed: dialog=%v busy=%v", w.dialog, w.busy)
		}
		h.app.post(func(a *App) {
			p.worktrees.busy = false
			a.cancelWorktreeDialog()
		})
		pumpBusyFrame(t, h)
	})
}

func TestRollbackDialogDisabledCancelAndNoCloseWhileBusy(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openCommit(dir)
	h.settleChain()
	lang := h.app.language()
	cancelLabel := i18n.Shared(lang, "desktop.gitReview.cancel")
	confirmLabel := i18n.Shared(lang, "git.rollback.confirm")
	deleteAddedLabel := i18n.Shared(lang, "git.rollback.deleteAdded")

	h.app.post(func(a *App) {
		a.openRollback(p, []core.GitChange{changeNamed(t, p, "changed.txt")})
	})
	pumpBusyFrame(t, h)
	if !p.review.rollback.open {
		t.Fatal("rollback dialog did not open")
	}
	if _, hasClose := h.findPageHit("Close dialog"); !hasClose {
		t.Fatal("expected Close dialog button while idle")
	}

	h.app.post(func(a *App) { p.review.rollback.busy = true })
	pumpBusyFrame(t, h)
	for _, label := range []string{cancelLabel, confirmLabel, deleteAddedLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("rollback %q disabled = false while busy, want true", label)
		}
	}
	if _, hasClose := h.findPageHit("Close dialog"); hasClose {
		t.Fatal("rollback modal close button shown while busy")
	}
	h.sendClick(center(h.pageHit(cancelLabel).Bounds))
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape rollback while busy: %v", err)
	}
	h.app.post(func(a *App) {
		a.closeRollbackDialog(p)
		a.openRollback(p, []core.GitChange{changeNamed(t, p, "changed.txt")})
	})
	pumpBusyFrame(t, h)
	if !p.review.rollback.open || !p.review.rollback.busy {
		t.Fatalf("busy rollback dialog closed or reset: open=%v busy=%v", p.review.rollback.open, p.review.rollback.busy)
	}

	h.app.post(func(a *App) { p.review.rollback.busy = false })
	pumpBusyFrame(t, h)
	h.sendClick(center(h.pageHit(cancelLabel).Bounds))
	pumpBusyFrame(t, h)
	if p.review.rollback.open {
		t.Fatal("rollback dialog did not close after busy cleared")
	}
}

func TestLocalHistoryBusyBlocksFilterAndSelectionChanges(t *testing.T) {
	t.Run("single-file-list-selection", func(t *testing.T) {
		kernel := &blockingLocalHistoryRenameKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			err:        errors.New("rename blocked"),
		}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		gate := newBlockingGate(t)
		kernel.gate = gate

		root := t.TempDir()
		path := filepath.Join(root, "a.txt")
		if err := os.WriteFile(path, []byte("one\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		p := h.app.project
		h.app.post(func(a *App) {
			a.recordLocalHistory(p, path, "manual", historyTexts{after: []byte("one\n")}, historyByUser)
		})
		h.settleChain()
		if err := os.WriteFile(path, []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.app.post(func(a *App) {
			a.recordLocalHistory(p, path, "manual", historyTexts{after: []byte("two\n")}, historyByUser)
		})
		h.settleChain()

		history := &p.history
		h.app.post(func(a *App) { a.openLocalHistory(p, path) })
		h.await("two snapshots loaded", func() bool { return !history.loading && len(history.entries) == 2 && history.ready })
		h.redraw()
		initialTextID := history.textID
		row0Label := history.list.Label(0)
		row1Label := history.list.Label(1)

		h.sendClick(center(localHistoryRenameFieldHit(t, h).Bounds))
		if err := h.driver.Type("Pre-busy"); err != nil {
			t.Fatalf("type label: %v", err)
		}
		h.settle()
		h.sendClick(center(localHistoryRenameButton(h).Bounds))
		gate.AwaitStarted(t, "RenameHistory")
		pumpBusyFrame(t, h)

		for _, label := range []string{row0Label, row1Label} {
			if !optionHit(t, h, label).Disabled {
				t.Fatalf("snapshot row %q disabled = false while busy, want true", label)
			}
		}
		h.sendClick(center(optionHit(t, h, row1Label).Bounds))
		if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatalf("KeyDown while busy: %v", err)
		}
		h.app.post(func(a *App) { a.selectLocalHistory(p, 1) })
		pumpBusyFrame(t, h)
		if history.selected != 0 || history.list.Selected() != 0 || history.textID != initialTextID || history.label.Text() != "Pre-busy" {
			t.Fatalf("snapshot selection mutated while busy: selected=%d list=%d textID=%q label=%q",
				history.selected, history.list.Selected(), history.textID, history.label.Text())
		}

		gate.Release()
		h.await("rename settled", func() bool { return !history.busy })
		h.app.post(func(a *App) { a.closeLocalHistory(p) })
	})

	t.Run("directory-filter-and-lists", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "src/a.txt", "src/b.txt", "keep.txt")
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openTree(t, root)
		keepPath := filepath.Join(root, "keep.txt")
		h.app.post(func(a *App) {
			a.recordLocalHistory(p, keepPath, "save", historyTexts{before: []byte("old\n"), after: []byte("keep.txt\n")}, historyByUser)
		})
		h.settleChain()

		stubTreeTrash(t)
		h.app.post(func(a *App) { a.removeTreeItems(p, []string{"src"}, false) })
		h.settleChain()

		history := &p.history
		h.app.post(func(a *App) { a.openDirectoryLocalHistory(p, root) })
		h.await("directory history loaded", func() bool {
			return !history.loading && len(history.events) >= 2 && len(history.events[0].Entries) == 2 && history.ready
		})
		h.redraw()
		words := h.app.text.History
		deletedFilterLabel := words.FilterDeletedCount(len(history.deletedPaths))
		event1Label := history.eventList.Label(1)
		file1Label := history.fileList.Label(1)
		initialTextID := history.textID

		h.app.post(func(a *App) { p.history.busy = true })
		pumpBusyFrame(t, h)
		for _, label := range []string{words.FilterAll, deletedFilterLabel} {
			if !h.pageHit(label).Disabled {
				t.Fatalf("filter button %q disabled = false while busy, want true", label)
			}
		}
		for _, label := range []string{event1Label, file1Label} {
			if !optionHit(t, h, label).Disabled {
				t.Fatalf("directory list row %q disabled = false while busy, want true", label)
			}
		}
		h.sendClick(center(h.pageHit(deletedFilterLabel).Bounds))
		h.sendClick(center(optionHit(t, h, event1Label).Bounds))
		h.sendClick(center(optionHit(t, h, file1Label).Bounds))
		if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatalf("KeyDown while busy: %v", err)
		}
		h.app.post(func(a *App) {
			a.setLocalHistoryDeletedOnly(p, true)
			a.selectLocalHistoryEvent(p, 1)
			a.selectLocalHistoryFile(p, 1)
			a.openDirectoryLocalHistoryAt(p, root, true, "", "")
		})
		pumpBusyFrame(t, h)
		if !history.busy || history.deletedOnly || history.selectedEvent != 0 || history.selectedFile != 0 ||
			history.eventList.Selected() != 0 || history.fileList.Selected() != 0 || history.textID != initialTextID {
			t.Fatalf("directory history state mutated while busy: busy=%v deletedOnly=%v ev=%d(%d) file=%d(%d) textID=%q",
				history.busy, history.deletedOnly, history.selectedEvent, history.eventList.Selected(),
				history.selectedFile, history.fileList.Selected(), history.textID)
		}

		h.app.post(func(a *App) { p.history.busy = false })
		pumpBusyFrame(t, h)
		h.sendClick(center(h.pageHit(deletedFilterLabel).Bounds))
		h.await("deleted filter active after busy cleared", func() bool { return !history.loading && history.deletedOnly })
		h.app.post(func(a *App) { a.closeLocalHistory(p) })
	})
}

func TestBranchRowMenusNewBranchFromDisabledWhileBusy(t *testing.T) {
	t.Run("single-repository-row-menu", func(t *testing.T) {
		dir := newTestRepository(t)
		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openBranches(dir)
		newFromLabel := h.app.text.Branch.NewBranchFrom("main")

		h.sendClick(center(h.branchRow("main")))
		if popupHitInfo(t, h, newFromLabel).Disabled {
			t.Fatal("New Branch from main disabled while idle")
		}

		h.app.post(func(a *App) { a.branch.busy = true })
		pumpBusyFrame(t, h)
		if !popupHitInfo(t, h, newFromLabel).Disabled {
			t.Fatal("New Branch from main not disabled while branch.busy is true")
		}

		h.app.post(func(a *App) {
			a.branch.busy = false
			p.log.sync.busy = true
		})
		pumpBusyFrame(t, h)
		if !popupHitInfo(t, h, newFromLabel).Disabled {
			t.Fatal("New Branch from main not disabled while log.sync.busy is true")
		}

		h.app.post(func(a *App) {
			p.log.sync.busy = false
			a.closeBranches()
		})
		pumpBusyFrame(t, h)
	})

	t.Run("common-branch-row-menu", func(t *testing.T) {
		parent := newWorkspaceFolder(t, "alpha", "beta")
		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openWorkspaceFolder(parent)
		h.openCommonBranches()
		newFromLabel := h.app.text.Branch.NewBranchFrom("main")

		h.sendClick(center(h.branchRow("main")))
		if popupHitInfo(t, h, newFromLabel).Disabled {
			t.Fatal("common New Branch from main disabled while idle")
		}

		h.app.post(func(a *App) { a.branch.busy = true })
		pumpBusyFrame(t, h)
		if !popupHitInfo(t, h, newFromLabel).Disabled {
			t.Fatal("common New Branch from main not disabled while branch.busy is true")
		}

		h.app.post(func(a *App) {
			a.branch.busy = false
			p.log.sync.busy = true
		})
		pumpBusyFrame(t, h)
		if !popupHitInfo(t, h, newFromLabel).Disabled {
			t.Fatal("common New Branch from main not disabled while log.sync.busy is true")
		}

		h.app.post(func(a *App) {
			p.log.sync.busy = false
			a.closeBranches()
		})
		pumpBusyFrame(t, h)
	})
}
