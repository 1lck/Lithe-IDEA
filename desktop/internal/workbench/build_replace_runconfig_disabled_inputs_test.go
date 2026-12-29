package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type blockingSearchReplacerKernel struct {
	*testKernel
	previewGate  atomic.Pointer[blockingGate]
	applyGate    atomic.Pointer[blockingGate]
	previewCalls atomic.Int32
	applyCalls   atomic.Int32
}

func (k *blockingSearchReplacerKernel) PreviewWorkspaceReplace(ctx context.Context, request core.WorkspaceReplaceRequest) ([]core.WorkspaceReplaceFile, error) {
	k.previewCalls.Add(1)
	if gate := k.previewGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	return k.testKernel.PreviewWorkspaceReplace(ctx, request)
}

func (k *blockingSearchReplacerKernel) ReplaceText(ctx context.Context, request core.TextReplaceRequest) (string, int, error) {
	k.applyCalls.Add(1)
	if gate := k.applyGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return "", 0, err
		}
	}
	return k.testKernel.ReplaceText(ctx, request)
}

type blockingRunConfigDialogKernel struct {
	*blockingRunConfigFormAndEditorKernel
	formGate atomic.Pointer[blockingGate]
}

func (k *blockingRunConfigDialogKernel) RunEditorForm(ctx context.Context, request core.RunEditorFormRequest) (core.RunEditorForm, error) {
	if gate := k.formGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.RunEditorForm{}, err
		}
	}
	return k.blockingRunConfigFormAndEditorKernel.RunEditorForm(ctx, request)
}

func hitByID(h *harness, id gfx.ID) (gfx.Hit, bool) {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == id && !hit.IsLabel && !hit.Backdrop {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func topmostPageHit(h *harness, label string, role gfx.Role) (gfx.Hit, bool) {
	hits := h.driver.Snapshot().Hits
	caption, captioned := uint16(0), false
	for _, hit := range hits {
		if hit.Label == h.app.text.Window.Minimize && !hit.IsLabel {
			caption, captioned = hit.Layer, true
			break
		}
	}
	var found *gfx.Hit
	for i := range hits {
		hit := &hits[i]
		if captioned && hit.Layer == caption {
			continue
		}
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			if role != 0 && hit.Role != role {
				continue
			}
			if found == nil || hit.Layer >= found.Layer {
				found = hit
			}
		}
	}
	if found == nil {
		return gfx.Hit{}, false
	}
	return *found, true
}

func TestBuildOptionsDialogDisabledCancelAndNoCloseWhileSaving(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	t.Run("ignored-paths-saving-and-noclose", func(t *testing.T) {
		kernel := &blockingBuildOptionsKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, p := openIgnoredPathsProject(t, "", kernel)

		lang := h.app.language()
		patternsLabel := i18n.Shared(lang, "desktop.build.ignoredPaths")
		cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
		saveLabel := i18n.Shared(lang, "ui.save")

		// Read-only loading keeps Cancel and Close dialog active so slow reads stay cancellable.
		resolveGate := newBlockingGate(t)
		kernel.resolveGate.Store(resolveGate)
		h.app.post(func(a *App) { a.openBuildOptions(p, nil) })
		pumpBusyFrame(t, h)
		resolveGate.AwaitStarted(t, "ResolveStoredBuildOptions")
		pumpBusyFrame(t, h)
		if !p.build.options.open || !p.build.options.loading || p.build.options.saving {
			t.Fatalf("loading build options state = open:%v loading:%v saving:%v", p.build.options.open, p.build.options.loading, p.build.options.saving)
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("expected Close dialog button while read-only loading")
		}
		loadingCancel := h.pageHit(cancelLabel)
		if loadingCancel.Disabled {
			t.Fatal("Cancel button unexpectedly disabled while read-only loading")
		}
		h.sendClick(center(loadingCancel.Bounds))
		pumpBusyFrame(t, h)
		if p.build.options.open {
			t.Fatal("Cancel did not dismiss build options dialog while read-only loading")
		}
		kernel.resolveGate.Store(nil)
		resolveGate.Release()
		h.settle()

		// Reopen and wait until idle, then edit and start an async save blocked at EditBuildIgnoredPaths.
		h.app.post(func(a *App) { a.openBuildOptions(p, nil) })
		h.awaitIgnoredPathsLoaded(p)
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("expected Close dialog button while idle")
		}
		if h.pageHit(cancelLabel).Disabled {
			t.Fatal("Cancel button disabled while idle")
		}

		h.sendClick(center(h.pageHit(patternsLabel).Bounds))
		if err := h.driver.Type("\nbuild-out/"); err != nil {
			t.Fatalf("typing ignored paths: %v", err)
		}
		h.settle()

		saveGate := newBlockingGate(t)
		kernel.setEditErr(errors.New("save ignored paths blocked"))
		kernel.editGate.Store(saveGate)
		h.sendClick(center(h.pageHit(saveLabel).Bounds))
		saveGate.AwaitStarted(t, "EditBuildIgnoredPaths save")
		pumpBusyFrame(t, h)
		if !p.build.options.open || !p.build.options.saving {
			t.Fatalf("saving build options state = open:%v saving:%v, want both true", p.build.options.open, p.build.options.saving)
		}

		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while build options are saving")
		}
		cancelHit := h.pageHit(cancelLabel)
		if !cancelHit.Disabled {
			t.Fatalf("%q button disabled = false while saving, want true", cancelLabel)
		}
		h.sendClick(center(cancelHit.Bounds))
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("escape while build options saving: %v", err)
		}
		pumpBusyFrame(t, h)
		if !p.build.options.open || !p.build.options.saving {
			t.Fatalf("saving build options dialog closed prematurely: open=%v saving=%v", p.build.options.open, p.build.options.saving)
		}
		h.sendClick(center(h.pageHit(saveLabel).Bounds))
		if got := saveGate.calls.Load(); got != 1 {
			t.Fatalf("EditBuildIgnoredPaths calls while saving = %d, want 1", got)
		}

		// Failure clears saving, keeps dialog open with error, and restores dismiss controls.
		kernel.editGate.Store(nil)
		saveGate.Release()
		h.settleUntil("build options save failure settled", func() bool {
			return !p.build.options.saving && !p.build.optionSaving && p.build.options.failure != ""
		})
		pumpBusyFrame(t, h)
		if !p.build.options.open {
			t.Fatal("build options dialog closed after failed save")
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("Close dialog button stayed hidden after failed save")
		}
		recoveredCancel := h.pageHit(cancelLabel)
		if recoveredCancel.Disabled {
			t.Fatal("Cancel button remained disabled after failed save")
		}
		h.sendClick(center(recoveredCancel.Bounds))
		pumpBusyFrame(t, h)
		if p.build.options.open {
			t.Fatal("Cancel did not close build options dialog after recovery")
		}
	})

	t.Run("dropped-options-clear-disabled-while-optionSaving", func(t *testing.T) {
		h, p := openTreeOptionsProjectWith(t, &testKernel{Client: core.NewClient()}, treeOptionsRuntimeManifest)
		lang := h.app.language()
		clearLabel := i18n.Shared(lang, "desktop.build.clearDropped")

		local := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"fixture-profiles":{"options":{"legacyHome":"/opt/fixture-17"}}}}}`)
		if err := buildprefs.WriteLocal(context.Background(), h.app.buildPrefsStore(), p.root, local); err != nil {
			t.Fatal(err)
		}
		h.app.post(func(a *App) { a.requestBuildReload(p) })
		awaitStateWithin(t, h, 10*time.Second, "detection reports dropped option", func() bool {
			instance := p.selectedBuildInstance()
			return !p.build.loading && instance != nil && slices.Contains(instance.DroppedOptions, "legacyHome")
		})
		h.settle()

		h.clickNamed(h.instanceOptions(p))
		awaitStateWithin(t, h, 10*time.Second, "build options dialog loaded with dropped option", func() bool {
			e := &p.build.options
			return e.open && !e.loading && e.runtimesLoaded && len(e.dropped) == 1
		})
		h.settle()
		h.scrollBuildOptionsToBottom()

		if h.pageHit(clearLabel).Disabled {
			t.Fatal("Clear dropped option button disabled while idle")
		}
		h.app.post(func(*App) { p.build.optionSaving = true })
		pumpBusyFrame(t, h)
		if !h.pageHit(clearLabel).Disabled {
			t.Fatalf("%q button disabled = false while p.build.optionSaving is true, want true", clearLabel)
		}
		h.app.post(func(*App) { p.build.optionSaving = false })
		pumpBusyFrame(t, h)
		if h.pageHit(clearLabel).Disabled {
			t.Fatal("Clear dropped option button remained disabled after optionSaving cleared")
		}
	})
}

func TestSearchReplaceDisabledInputsAndNoCloseWhileApplying(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("needle "+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	kernel := &blockingSearchReplacerKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(root)
	p := h.app.project
	lang := h.app.language()
	cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
	replaceAllLabel := i18n.Shared(lang, "desktop.search.replaceAll")
	openFileLabel := i18n.Shared(lang, "desktop.files.open")

	h.app.post(func(a *App) { a.openFindInFiles(p, true) })
	h.settle()

	h.sendClick(center(h.hit(searchQueryID)))
	if err := h.driver.Type("needle"); err != nil {
		t.Fatalf("typing search query: %v", err)
	}
	awaitStateWithin(t, h, 10*time.Second, "initial project search settled", func() bool {
		return !p.search.loading && len(p.search.matches) == 2
	})
	h.sendClick(center(h.hit(searchReplaceID)))
	if err := h.driver.Type("thread"); err != nil {
		t.Fatalf("typing replacement text: %v", err)
	}
	h.settle()
	if got := h.app.searchView.replace.Text(); got != "thread" {
		t.Fatalf("replace field text = %q, want %q", got, "thread")
	}

	// Phase 1: preview loading disables the replace field, while keeping Cancel and Close dialog usable.
	previewGate := newBlockingGate(t)
	kernel.previewGate.Store(previewGate)
	rowReplaceBtn, ok := topmostPageHit(h, replaceAllLabel, gfx.RoleButton)
	if !ok {
		t.Fatalf("missing %q button in search replace row", replaceAllLabel)
	}
	h.sendClick(center(rowReplaceBtn.Bounds))
	previewGate.AwaitStarted(t, "PreviewWorkspaceReplace")
	pumpBusyFrame(t, h)
	if !p.replace.open || !p.replace.loading || p.replace.applying {
		t.Fatalf("replace preview loading state = %+v", p.replace)
	}

	replaceFieldHit, ok := hitByID(h, searchReplaceID)
	if !ok {
		t.Fatal("missing replace field hit while preview loading")
	}
	if !replaceFieldHit.Disabled {
		t.Fatal("replace TextField disabled = false while preview loading, want true")
	}
	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("expected Close dialog button while read-only preview loading")
	}
	loadingCancel := h.pageHit(cancelLabel)
	if loadingCancel.Disabled {
		t.Fatal("Cancel button unexpectedly disabled while preview loading")
	}
	h.sendClick(center(loadingCancel.Bounds))
	pumpBusyFrame(t, h)
	if p.replace.open {
		t.Fatal("Cancel did not dismiss preview modal while read-only loading")
	}
	kernel.previewGate.Store(nil)
	previewGate.Release()
	h.settle()
	if p.replace.open || len(p.replace.files) != 0 {
		t.Fatalf("late preview result mutated closed modal: open=%v files=%d", p.replace.open, len(p.replace.files))
	}

	// Phase 2: reload preview to completion and confirm modal controls are interactive while idle.
	rowReplaceBtn, ok = topmostPageHit(h, replaceAllLabel, gfx.RoleButton)
	if !ok {
		t.Fatalf("missing %q button to reopen replace preview", replaceAllLabel)
	}
	h.sendClick(center(rowReplaceBtn.Bounds))
	awaitStateWithin(t, h, 10*time.Second, "replace preview loaded", func() bool {
		return p.replace.open && !p.replace.loading && len(p.replace.files) == 2
	})
	h.settle()
	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("expected Close dialog button while preview idle")
	}
	if h.pageHit(cancelLabel).Disabled {
		t.Fatal("Cancel disabled while preview idle")
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		cb, ok := topmostPageHit(h, name, gfx.RoleCheckbox)
		if !ok || cb.Disabled {
			t.Fatalf("preview file checkbox %q = ok:%v disabled:%v, want enabled", name, ok, cb.Disabled)
		}
	}

	// Phase 3: applying replacement locks replace field, modal dismissal, checkboxes, and file context menu.
	applyGate := newBlockingGate(t)
	kernel.applyGate.Store(applyGate)
	modalReplaceBtn, ok := topmostPageHit(h, replaceAllLabel, gfx.RoleButton)
	if !ok {
		t.Fatalf("missing modal %q button", replaceAllLabel)
	}
	h.sendClick(center(modalReplaceBtn.Bounds))
	applyGate.AwaitStarted(t, "ReplaceText apply")
	pumpBusyFrame(t, h)
	if !p.replace.open || !p.replace.applying {
		t.Fatalf("replace applying state = open:%v applying:%v, want both true", p.replace.open, p.replace.applying)
	}

	replaceFieldHit, ok = hitByID(h, searchReplaceID)
	if !ok || !replaceFieldHit.Disabled {
		t.Fatalf("replace TextField while applying = ok:%v disabled:%v, want disabled=true", ok, replaceFieldHit.Disabled)
	}
	if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
		t.Fatal("Close dialog button shown while applying replace")
	}
	if !h.pageHit(cancelLabel).Disabled {
		t.Fatal("Cancel button disabled = false while applying replace, want true")
	}

	for i, name := range []string{"a.txt", "b.txt"} {
		cb, ok := topmostPageHit(h, name, gfx.RoleCheckbox)
		if !ok || !cb.Disabled {
			t.Fatalf("preview checkbox %q while applying = ok:%v disabled:%v, want disabled=true", name, ok, cb.Disabled)
		}
		h.sendClick(center(cb.Bounds))
		pumpBusyFrame(t, h)
		if !p.replace.include[i] {
			t.Fatalf("clicking disabled checkbox %q toggled include[%d] to false", name, i)
		}
	}

	var fileRow gfx.Rect
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == i18n.Shared(lang, "desktop.search.replaceFile") && hit.Value == "a.txt" {
			fileRow = hit.Bounds
		}
	}
	if fileRow.Width == 0 {
		t.Fatal("missing replace preview row for a.txt")
	}
	rowPt := center(gfx.Rect{X: fileRow.X + fileRow.Width/2, Y: fileRow.Y, Width: 1, Height: fileRow.Height})
	if err := h.driver.ClickButton(rowPt.X, rowPt.Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatalf("right click replace preview row while applying: %v", err)
	}
	pumpBusyFrame(t, h)
	if _, menuOpen := h.popupHitEntry(openFileLabel); menuOpen {
		t.Fatal("replace preview row context menu opened while applying")
	}

	h.sendClick(center(h.pageHit(cancelLabel).Bounds))
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while applying replace: %v", err)
	}
	h.app.post(func(a *App) { a.closeProjectReplace(p) })
	pumpBusyFrame(t, h)
	if !p.replace.open || !p.replace.applying {
		t.Fatalf("applying replace modal closed prematurely: open=%v applying=%v", p.replace.open, p.replace.applying)
	}

	// Release applyGate and verify disk updates and replace field recovery.
	kernel.applyGate.Store(nil)
	applyGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "replace apply settled", func() bool {
		return !p.replace.open && !p.replace.applying
	})
	h.settle()

	for _, name := range []string{"a.txt", "b.txt"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "thread "+name) {
			t.Fatalf("%s content after replace = %q, want thread", name, string(data))
		}
	}
	replaceFieldHit, ok = hitByID(h, searchReplaceID)
	if !ok || replaceFieldHit.Disabled {
		t.Fatalf("replace TextField remained disabled after apply: ok=%v disabled=%v", ok, replaceFieldHit.Disabled)
	}
	h.sendClick(center(replaceFieldHit.Bounds))
	if err := h.driver.Type("2"); err != nil {
		t.Fatalf("typing replace field after apply: %v", err)
	}
	h.settle()
	if got := h.app.searchView.replace.Text(); got != "thread2" {
		t.Fatalf("replace field after post-apply edit = %q, want %q", got, "thread2")
	}
}

func TestRunConfigDialogNoCloseDisabledCancelAndTreeGuardsWhileSaving(t *testing.T) {
	const dialogCloseLabel = "Close dialog"

	root := t.TempDir()
	baseKernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernel := &blockingRunConfigDialogKernel{blockingRunConfigFormAndEditorKernel: baseKernel}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(root)
	p := h.app.project
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitStateWithin(t, h, 10*time.Second, "run configurations settled", func() bool {
		s := &p.runConfigs
		return s.generation > 0 && !s.loading && s.types != nil
	})

	d := &p.runConfigs.dialog
	one := newRunConfigDraft(t, h, p, runProviderShell)
	fillScriptText(t, h, p, one, "One", "echo one\n")
	var two *runConfigForm
	h.app.post(func(a *App) {
		a.addRunConfigDraft(p, builtInKind(runProviderShell), nil)
		two = d.drafts[d.selected].form
	})
	awaitStateWithin(t, h, 10*time.Second, "second shell form ready", func() bool { return two != nil && two.ready() })
	fillScriptText(t, h, p, two, "Two", "echo two\n")
	h.settle()
	applyDialog(t, h, p, runConfigDialogOK)
	if len(p.runConfigs.list) != 2 {
		t.Fatalf("saved configurations = %d, want 2", len(p.runConfigs.list))
	}
	oneID := p.runConfigs.list[0].ID
	twoID := p.runConfigs.list[1].ID
	if p.runConfigs.list[0].Name != "One" {
		oneID, twoID = twoID, oneID
	}

	lang := h.app.language()
	cancelLabel := i18n.Shared(lang, "desktop.git.cancel")
	applyLabel := i18n.Shared(lang, "desktop.runConfig.apply")
	nameLabel := i18n.Shared(lang, "desktop.runConfig.fieldName")

	// Read-only draft loading keeps Cancel and Close dialog enabled while !d.saving.
	formGate := newBlockingGate(t)
	kernel.formGate.Store(formGate)
	h.app.post(func(a *App) { a.openRunConfigDialog(p, oneID) })
	pumpBusyFrame(t, h)
	formGate.AwaitStarted(t, "RunEditorForm loading")
	pumpBusyFrame(t, h)
	if !d.open || d.saving {
		t.Fatalf("loading dialog state = open:%v saving:%v, want open && !saving", d.open, d.saving)
	}
	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("expected Close dialog button while read-only form loading")
	}
	loadingCancel := h.pageHit(cancelLabel)
	if loadingCancel.Disabled {
		t.Fatal("Cancel button disabled while read-only form loading")
	}
	h.sendClick(center(loadingCancel.Bounds))
	pumpBusyFrame(t, h)
	if d.open {
		t.Fatal("Cancel did not dismiss dialog while read-only form loading")
	}
	kernel.formGate.Store(nil)
	formGate.Release()
	h.settle()

	// Reopen One cleanly and make it dirty.
	h.app.post(func(a *App) { a.openRunConfigDialog(p, oneID) })
	awaitStateWithin(t, h, 10*time.Second, "reopened One form ready", func() bool {
		draft := d.drafts[oneID]
		return d.open && draft != nil && draft.form != nil && draft.form.ready()
	})
	h.settle()
	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("expected Close dialog button while idle")
	}
	if h.pageHit(cancelLabel).Disabled {
		t.Fatal("Cancel button disabled while idle")
	}

	nameHits := textFieldHitsByLabel(h, nameLabel)
	if len(nameHits) == 0 {
		t.Fatalf("missing %q field hit", nameLabel)
	}
	h.sendClick(center(nameHits[0].Bounds))
	if err := h.driver.Type(" Edited"); err != nil {
		t.Fatalf("typing configuration name: %v", err)
	}
	h.settle()

	saveGate := newBlockingGate(t)
	kernel.setSaveFormErr(errors.New("save run config blocked"))
	kernel.saveFormGate.Store(saveGate)
	h.sendClick(center(h.pageHit(applyLabel).Bounds))
	saveGate.AwaitStarted(t, "SaveRunConfiguration")
	pumpBusyFrame(t, h)
	if !d.open || !d.saving {
		t.Fatalf("saving dialog state = open:%v saving:%v, want both true", d.open, d.saving)
	}

	// Verify NoClose, disabled Cancel, and dismissal immunity while saving.
	if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
		t.Fatal("Close dialog button shown while run config dialog is saving")
	}
	cancelHit := h.pageHit(cancelLabel)
	if !cancelHit.Disabled {
		t.Fatalf("%q button disabled = false while saving, want true", cancelLabel)
	}
	h.sendClick(center(cancelHit.Bounds))
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("escape while run config saving: %v", err)
	}
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
	pumpBusyFrame(t, h)
	if !d.open || !d.saving {
		t.Fatalf("saving run config dialog closed prematurely: open=%v saving=%v", d.open, d.saving)
	}

	// Verify tree selection/mutation guards while saving.
	twoHit := h.pageHit("Two")
	h.sendClick(center(twoHit.Bounds))
	wasSorted := p.runConfigDialogSorted()
	addedBefore := len(d.added)
	h.app.post(func(a *App) {
		a.selectRunConfigDraft(p, twoID)
		a.selectRunConfigDialogRow(p, runConfigDialogRow{key: twoID})
		a.addRunConfigDraft(p, builtInKind(runProviderShell), nil)
		p.toggleRunConfigDialogSort()
		d.toggleNewMenu(runConfigNewMenuToolbar)
	})
	pumpBusyFrame(t, h)
	if d.selected != oneID {
		t.Fatalf("d.selected mutated while saving = %q, want %q", d.selected, oneID)
	}
	if len(d.added) != addedBefore {
		t.Fatalf("d.added mutated while saving = %v, want len %d", d.added, addedBefore)
	}
	if p.runConfigDialogSorted() != wasSorted {
		t.Fatalf("sort mutated while saving = %v, want %v", p.runConfigDialogSorted(), wasSorted)
	}
	if d.newMenu != runConfigNewMenuClosed {
		t.Fatalf("d.newMenu opened while saving = %v, want closed", d.newMenu)
	}

	// Release gate with failure: dialog remains open, displays failure, and restores Cancel / Close dialog.
	kernel.saveFormGate.Store(nil)
	saveGate.Release()
	awaitStateWithin(t, h, 10*time.Second, "run config save failure settled", func() bool {
		draft := d.drafts[oneID]
		return !d.saving && draft != nil && draft.form != nil && !draft.form.saving && draft.form.failure != ""
	})
	pumpBusyFrame(t, h)
	if !d.open {
		t.Fatal("run config dialog closed after failed save")
	}
	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("Close dialog button stayed hidden after failed save")
	}
	recoveredCancel := h.pageHit(cancelLabel)
	if recoveredCancel.Disabled {
		t.Fatal("Cancel button remained disabled after failed save")
	}
	h.sendClick(center(recoveredCancel.Bounds))
	pumpBusyFrame(t, h)
	if d.open {
		t.Fatal("Cancel did not close run config dialog after recovery")
	}
}
