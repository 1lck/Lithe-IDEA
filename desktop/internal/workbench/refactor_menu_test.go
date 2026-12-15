package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

type refactorMenuKernel struct {
	*semanticTestKernel
	mu        sync.Mutex
	reqErr    error
	cancelled []string
}

func (k *refactorMenuKernel) RequestPluginSemantics(ctx context.Context, request core.PluginSemanticRequest) (string, error) {
	k.mu.Lock()
	err := k.reqErr
	k.mu.Unlock()
	if err != nil {
		return "", err
	}
	return k.semanticTestKernel.RequestPluginSemantics(ctx, request)
}

func (k *refactorMenuKernel) CancelPluginOperation(_ context.Context, _, operation string) error {
	k.mu.Lock()
	k.cancelled = append(k.cancelled, operation)
	k.mu.Unlock()
	return nil
}

func (k *refactorMenuKernel) cancelledOps() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.cancelled)
}

type refactorGatedSyncKernel struct {
	*closeRecordKernel
	started chan core.PluginDocumentSyncRequest
	release <-chan struct{}
	err     error
}

func (k *refactorGatedSyncKernel) SyncPluginDocument(ctx context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	if k.started != nil {
		select {
		case k.started <- request:
		case <-ctx.Done():
			return core.PluginDocumentSync{}, ctx.Err()
		}
	}
	if k.release != nil {
		select {
		case <-k.release:
		case <-ctx.Done():
			return core.PluginDocumentSync{}, ctx.Err()
		}
	}
	if k.err != nil {
		return core.PluginDocumentSync{}, k.err
	}
	return k.closeRecordKernel.SyncPluginDocument(ctx, request)
}

func newRefactorMenuFixture(t *testing.T, features map[string]bool) (*semanticFixture, *refactorMenuKernel, *treeRecordingLog) {
	t.Helper()
	sem := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	rk := &refactorMenuKernel{semanticTestKernel: sem}
	h := newHarnessWithLanguages(t, rk, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	f := openSemanticFixtureText(t, h, sem, "one\n")
	// Re-open pluginservice against rk so RequestPluginSemantics and CancelPluginOperation hit rk.
	service, err := pluginservice.Open(rk, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	f.server.features = features
	return f, rk, logger
}

func openEditorRefactorSubmenu(t *testing.T, f *semanticFixture) gfx.Rect {
	t.Helper()
	f.d.view.GoToNavigation(0, 1, false)
	f.h.settle()
	cell, ok := f.d.view.CaretRect()
	if !ok {
		t.Fatal("missing caret geometry")
	}
	f.d.view.SetSelection(0, 3)
	f.h.settle()
	f.h.rightClickAt(cell)
	hit := popupMenuItemHit(t, f.h, f.h.shared("desktop.contextMenu.refactor"))
	if hit.Disabled {
		t.Fatalf("Refactor submenu is disabled unexpectedly")
	}
	f.h.sendClick(center(hit.Bounds))
	return cell
}

func assertRefactorEmptyPlaceholder(t *testing.T, h *harness) {
	t.Helper()
	emptyLabel := h.shared("desktop.contextMenu.refactorEmpty")
	h.await("empty refactor placeholder", func() bool {
		return h.hasPopupMenuItem(emptyLabel)
	})
	if h.hasPopupMenuItem(h.shared("desktop.contextMenu.refactorFetching")) {
		t.Fatal("fetching placeholder still visible after empty/error transition")
	}
	if hit := popupMenuItemHit(t, h, emptyLabel); !hit.Disabled {
		t.Fatalf("%q should be disabled", emptyLabel)
	}
}

func dismissOpenContextMenu(t *testing.T, h *harness) {
	t.Helper()
	refactorLabel := h.shared("desktop.contextMenu.refactor")
	for range 3 {
		if !h.hasPopupMenuItem(refactorLabel) {
			return
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	if h.hasPopupMenuItem(refactorLabel) {
		t.Fatalf("context menu remained open after Escape")
	}
}

func TestEditorRefactorMenuPrefetchesShowsFetchingLiveUpdatesAndApplies(t *testing.T) {
	f, _, logger := newRefactorMenuFixture(t, map[string]bool{
		featureCodeActions:    true,
		"codeAction.refactor": true,
	})
	f.d.view.GoToNavigation(0, 1, false)
	f.h.settle()
	cell, ok := f.d.view.CaretRect()
	if !ok {
		t.Fatal("missing caret geometry")
	}
	f.d.view.SetSelection(0, 3)
	f.h.settle()

	// Right-clicking the editor prefetches refactor code actions before opening Refactor ▸.
	f.h.rightClickAt(cell)
	f.waitForRequests(t, 1)
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("prefetch request count = %d, want 1", got)
	}
	req := f.kernel.request(0)
	var filter struct {
		Only        []string `json:"only"`
		TriggerKind int      `json:"triggerKind"`
	}
	if err := json.Unmarshal(req.CodeActionContext, &filter); err != nil ||
		req.Operation != string(pluginSemanticCodeActions) ||
		filter.TriggerKind != 1 ||
		len(filter.Only) != 1 || filter.Only[0] != "refactor" ||
		req.Range == nil || req.Range.Start.UTF16Column != 0 || req.Range.End.UTF16Column != 3 {
		t.Fatalf("prefetch request = %+v, context %s", req, req.CodeActionContext)
	}

	// Opening the Refactor submenu while pending displays the disabled "Fetching…" row.
	refactorLabel := f.h.shared("desktop.contextMenu.refactor")
	hit := popupMenuItemHit(t, f.h, refactorLabel)
	if hit.Disabled {
		t.Fatal("Refactor submenu should be enabled")
	}
	f.h.sendClick(center(hit.Bounds))
	fetchingLabel := f.h.shared("desktop.contextMenu.refactorFetching")
	if !f.h.hasPopupMenuItem(fetchingLabel) {
		t.Fatalf("expected %q while prefetch is pending", fetchingLabel)
	}
	if fetchHit := popupMenuItemHit(t, f.h, fetchingLabel); !fetchHit.Disabled {
		t.Fatalf("%q should be disabled", fetchingLabel)
	}
	// Painting again while open must not issue a duplicate prefetch.
	f.h.redraw()
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("duplicate prefetch sent while open: count=%d", got)
	}

	// Deliver mixed groups: only refactor items appear, in Core's order, replacing "Fetching…".
	response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
		{Title: "Quick fix should be excluded", Group: "quickfix"},
		{Title: "Extract variable", Group: "refactor", Edit: &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{f.d.path: wordEdit(0, 0, 3, "two")}}},
		{Title: "Inline constant", Group: "refactor", Edit: &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{f.d.path: wordEdit(0, 0, 3, "three")}}},
		{Title: "Source action excluded", Group: "source"},
		{Title: "Other action excluded", Group: "other"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f.deliver(t, "op-1", pluginMethodCodeActions, response)
	f.h.await("refactor items visible", func() bool {
		return f.h.hasPopupMenuItem("Extract variable") && f.h.hasPopupMenuItem("Inline constant")
	})
	if f.h.hasPopupMenuItem(fetchingLabel) {
		t.Fatal("fetching placeholder remained after response arrived")
	}
	for _, hidden := range []string{"Quick fix should be excluded", "Source action excluded", "Other action excluded"} {
		if f.h.hasPopupMenuItem(hidden) {
			t.Fatalf("non-refactor action %q leaked into Refactor submenu", hidden)
		}
	}
	firstHit := popupMenuItemHit(t, f.h, "Extract variable")
	secondHit := popupMenuItemHit(t, f.h, "Inline constant")
	if firstHit.Bounds.Y >= secondHit.Bounds.Y {
		t.Fatalf("refactor ordering not preserved: first.Y=%v second.Y=%v", firstHit.Bounds.Y, secondHit.Bounds.Y)
	}

	f.h.sendClick(center(firstHit.Bounds))
	f.h.await("refactor edit applied", func() bool { return f.d.view.TextSnapshot().String() == "two\n" })
	if got, want := recordedPerformedActions(logger), [][2]string{{"editor.codeAction.apply", string(surfaceContextMenu)}}; !slices.Equal(got, want) {
		t.Fatalf("performed actions = %v, want %v", got, want)
	}
}

func TestEditorRefactorMenuResolvesLazyRefactorAction(t *testing.T) {
	f, _, logger := newRefactorMenuFixture(t, map[string]bool{
		featureCodeActions:       true,
		"codeAction.refactor":    true,
		featureCodeActionResolve: true,
	})
	openEditorRefactorSubmenu(t, f)
	f.waitForRequests(t, 1)

	response := json.RawMessage(`{"actions":[{"title":"Extract method","group":"refactor","data":{"id":99}}]}`)
	f.deliver(t, "op-1", pluginMethodCodeActions, response)
	f.h.await("lazy refactor item", func() bool { return f.h.hasPopupMenuItem("Extract method") })

	f.h.sendClick(center(popupMenuItemHit(t, f.h, "Extract method").Bounds))
	f.waitForRequests(t, 2)
	resolveReq := f.kernel.request(1)
	if resolveReq.Operation != string(pluginSemanticResolveCodeAction) || len(resolveReq.CodeAction) == 0 {
		t.Fatalf("resolve request = %+v", resolveReq)
	}

	resolved, err := json.Marshal(map[string]any{"action": core.PluginSemanticCodeAction{
		Title: "Extract method",
		Group: "refactor",
		Edit:  &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{f.d.path: wordEdit(0, 0, 3, "extracted")}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f.deliver(t, "op-2", pluginMethodResolveCodeAction, resolved)
	f.h.await("resolved refactor edit applied", func() bool { return f.d.view.TextSnapshot().String() == "extracted\n" })
	if got, want := recordedPerformedActions(logger), [][2]string{{"editor.codeAction.apply", string(surfaceContextMenu)}}; !slices.Equal(got, want) {
		t.Fatalf("performed actions = %v, want %v", got, want)
	}
}

func TestEditorRefactorMenuEmptyErrorAndTimeoutShowEmptyState(t *testing.T) {
	t.Run("empty-refactor-group", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		openEditorRefactorSubmenu(t, f)
		f.waitForRequests(t, 1)
		response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
			{Title: "Quick fix only", Group: "quickfix"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		f.deliver(t, "op-1", pluginMethodCodeActions, response)
		assertRefactorEmptyPlaceholder(t, f.h)
		if f.h.app.notice != "" {
			t.Fatalf("unexpected notice = %q", f.h.app.notice)
		}
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("lsp-error", func(t *testing.T) {
		f, _, logger := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		openEditorRefactorSubmenu(t, f)
		f.waitForRequests(t, 1)
		f.h.app.applyPluginSemanticEvent(f.server, core.BackendEvent{
			Type:        pluginSemanticCompleted,
			OperationID: "op-1",
			Method:      pluginMethodCodeActions,
			Error:       json.RawMessage(`{"code":-32603,"message":"server error"}`),
		})
		f.h.app.invalidator.Invalidate()
		assertRefactorEmptyPlaceholder(t, f.h)
		if f.h.app.notice != "" {
			t.Fatalf("unexpected user toast = %q", f.h.app.notice)
		}
		if events := loggedEvents(logger, operationFailedEvent); len(events) != 0 {
			t.Fatalf("unexpected operationFailed events: %+v", events)
		}
		if events := loggedEvents(logger, backgroundFailedEvent); len(events) == 0 {
			t.Fatal("expected backgroundFailed event for LSP refactor prefetch error")
		}
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("start-error", func(t *testing.T) {
		f, rk, logger := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		rk.mu.Lock()
		rk.reqErr = errors.New("session down")
		rk.mu.Unlock()
		openEditorRefactorSubmenu(t, f)
		assertRefactorEmptyPlaceholder(t, f.h)
		if f.h.app.notice != "" {
			t.Fatalf("unexpected user toast = %q", f.h.app.notice)
		}
		if events := loggedEvents(logger, operationFailedEvent); len(events) != 0 {
			t.Fatalf("unexpected operationFailed events: %+v", events)
		}
		if events := loggedEvents(logger, backgroundFailedEvent); len(events) == 0 {
			logger.mu.Lock()
			allEvents := slices.Clone(logger.events)
			logger.mu.Unlock()
			t.Fatalf("expected backgroundFailed event for start error; status=%v events=%+v", f.h.app.semantics.refactorMenu.status, allEvents)
		}
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("timeout", func(t *testing.T) {
		f, rk, logger := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		f.h.app.semantics.refactorMenu.waitTimeout = 20 * time.Millisecond
		openEditorRefactorSubmenu(t, f)
		f.waitForRequests(t, 1)
		assertRefactorEmptyPlaceholder(t, f.h)
		f.h.await("timed-out operation cancelled", func() bool {
			return slices.Contains(rk.cancelledOps(), "op-1")
		})
		if f.h.app.notice != "" {
			t.Fatalf("unexpected user toast = %q", f.h.app.notice)
		}
		if events := loggedEvents(logger, backgroundFailedEvent); len(events) == 0 {
			t.Fatal("expected backgroundFailed event on prefetch timeout")
		}
		dismissOpenContextMenu(t, f.h)
	})
}

func TestEditorRefactorMenuCloseCancelsAndDropsStaleResponses(t *testing.T) {
	t.Run("dismiss-menu-cancels-and-ignores-late-reply", func(t *testing.T) {
		f, rk, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		openEditorRefactorSubmenu(t, f)
		f.waitForRequests(t, 1)
		dismissOpenContextMenu(t, f.h)
		f.h.await("refactor prefetch cancelled on dismiss", func() bool {
			return slices.Contains(rk.cancelledOps(), "op-1")
		})
		if got := f.h.app.semantics.refactorMenu.status; got != refactorMenuIdle {
			t.Fatalf("status after menu dismiss = %v, want idle", got)
		}
		response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
			{Title: "Late refactor", Group: "refactor"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		f.deliver(t, "op-1", pluginMethodCodeActions, response)
		if f.h.app.semantics.refactorMenu.status != refactorMenuIdle || len(f.h.app.semantics.refactorMenu.actions) != 0 {
			t.Fatalf("late reply mutated cleared state: %+v", f.h.app.semantics.refactorMenu)
		}
	})

	t.Run("edit-or-caret-move-drops-stale-state", func(t *testing.T) {
		f, rk, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		f.d.view.GoToNavigation(0, 1, false)
		f.h.settle()
		cell, ok := f.d.view.CaretRect()
		if !ok {
			t.Fatal("missing caret geometry")
		}
		f.h.rightClickAt(cell)
		f.waitForRequests(t, 1)
		// Move caret via keyboard navigation (Shift+Right changes selection / target) while menu was open/dismissed.
		dismissOpenContextMenu(t, f.h)

		// Also verify Shift+F10 keyboard invocation prefetches and clears on edit.
		f.h.app.focusDocument(f.d.id)
		f.h.settle()
		if err := f.h.driver.Key(gfx.KeyF10, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 2)
		// Editing the document cancels the in-flight op-2 prefetch (after dismissing so the
		// frame does not immediately re-prefetch for the new revision while the menu stays open).
		dismissOpenContextMenu(t, f.h)
		f.h.await("op-2 cancelled on dismiss", func() bool {
			return slices.Contains(rk.cancelledOps(), "op-2")
		})

		// Verify editing the document while op-3 is pending (with the menu open) cancels op-3
		// and drops any late reply for op-3.
		if err := f.h.driver.Key(gfx.KeyF10, gfx.ModifierShift); err != nil {
			t.Fatal(err)
		}
		f.waitForRequests(t, 3)
		f.h.app.post(func(a *App) {
			if !f.d.view.ApplyTextChange(editorview.PrepareTextChange(f.d.view.TextSnapshot(), "xone\n", 1)) {
				t.Errorf("failed to apply text change")
			}
		})
		f.h.await("edit cancels op-3 prefetch", func() bool {
			return slices.Contains(rk.cancelledOps(), "op-3")
		})
		response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
			{Title: "Stale refactor", Group: "refactor"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		f.deliver(t, "op-3", pluginMethodCodeActions, response)
		if f.h.hasPopupMenuItem("Stale refactor") {
			t.Fatalf("stale reply for op-3 appeared in menu")
		}
		dismissOpenContextMenu(t, f.h)
	})
}

func TestEditorRefactorMenuWaitsForDocumentSyncAndHandlesSyncFailure(t *testing.T) {
	t.Run("resumes-after-sync", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		release := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(release) })
		defer releaseOnce()
		syncKernel := &refactorGatedSyncKernel{
			closeRecordKernel: &closeRecordKernel{},
			started:           make(chan core.PluginDocumentSyncRequest, 2),
			release:           release,
		}
		f.server.session.Documents = pluginlsp.New(syncKernel, "fake")
		f.d.sync.reset()

		f.d.view.GoToNavigation(0, 1, false)
		f.h.settle()
		cell, ok := f.d.view.CaretRect()
		if !ok {
			t.Fatal("missing caret geometry")
		}
		f.h.sendClick(center(cell))
		if err := f.driverClickSecondary(center(cell)); err != nil {
			t.Fatal(err)
		}
		f.h.await("document sync started", func() bool {
			select {
			case <-syncKernel.started:
				return true
			default:
				return false
			}
		})
		hit := popupMenuItemHit(t, f.h, f.h.shared("desktop.contextMenu.refactor"))
		f.h.sendClick(center(hit.Bounds))
		if !f.h.hasPopupMenuItem(f.h.shared("desktop.contextMenu.refactorFetching")) {
			t.Fatal("expected Fetching… while document sync is in flight")
		}
		if got := f.kernel.requestCount(); got != 0 {
			t.Fatalf("sent %d codeActions requests before document sync finished", got)
		}

		releaseOnce()
		f.waitForRequests(t, 1)
		response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
			{Title: "Extract after sync", Group: "refactor"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		f.deliver(t, "op-1", pluginMethodCodeActions, response)
		f.h.await("refactor visible after sync", func() bool {
			return f.h.hasPopupMenuItem("Extract after sync")
		})
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("sync-failure-shows-empty", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		syncKernel := &refactorGatedSyncKernel{
			closeRecordKernel: &closeRecordKernel{},
			err:               errors.New("sync refused"),
		}
		f.server.session.Documents = pluginlsp.New(syncKernel, "fake")
		f.d.sync.reset()

		openEditorRefactorSubmenu(t, f)
		assertRefactorEmptyPlaceholder(t, f.h)
		if got := f.kernel.requestCount(); got != 0 {
			t.Fatalf("sent %d codeActions requests after sync failure", got)
		}
		dismissOpenContextMenu(t, f.h)
	})
}

func (f *semanticFixture) driverClickSecondary(point gfx.Point) error {
	if err := f.h.driver.ClickButton(point.X, point.Y, gfx.PointerButtonSecondary); err != nil {
		return err
	}
	return f.h.driver.Pump()
}

func TestEditorRefactorMenuDisabledStatesAndGenericCapability(t *testing.T) {
	t.Run("no-ready-server", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		f.server.buildReady = false
		f.d.view.GoToNavigation(0, 1, false)
		f.h.settle()
		cell, ok := f.d.view.CaretRect()
		if !ok {
			t.Fatal("missing caret geometry")
		}
		f.h.rightClickAt(cell)
		hit := popupMenuItemHit(t, f.h, f.h.shared("desktop.contextMenu.refactor"))
		if !hit.Disabled {
			t.Fatal("Refactor submenu should be disabled when server is not ready")
		}
		if got := f.kernel.requestCount(); got != 0 {
			t.Fatalf("unexpected request count = %d", got)
		}
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("read-only-document", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true, "codeAction.refactor": true})
		f.d.view.SetReadOnly(true)
		f.d.view.GoToNavigation(0, 1, false)
		f.h.settle()
		cell, ok := f.d.view.CaretRect()
		if !ok {
			t.Fatal("missing caret geometry")
		}
		f.h.rightClickAt(cell)
		hit := popupMenuItemHit(t, f.h, f.h.shared("desktop.contextMenu.refactor"))
		if !hit.Disabled {
			t.Fatal("Refactor submenu should be disabled on read-only documents")
		}
		if got := f.kernel.requestCount(); got != 0 {
			t.Fatalf("unexpected request count = %d", got)
		}
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("quickfix-only-server", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{
			featureCodeActions:    true,
			"codeAction.quickfix": true,
		})
		f.d.view.GoToNavigation(0, 1, false)
		f.h.settle()
		cell, ok := f.d.view.CaretRect()
		if !ok {
			t.Fatal("missing caret geometry")
		}
		f.h.rightClickAt(cell)
		hit := popupMenuItemHit(t, f.h, f.h.shared("desktop.contextMenu.refactor"))
		if !hit.Disabled {
			t.Fatal("Refactor submenu should be disabled when server only advertises quickfix")
		}
		if got := f.kernel.requestCount(); got != 0 {
			t.Fatalf("unexpected request count = %d", got)
		}
		dismissOpenContextMenu(t, f.h)
	})

	t.Run("generic-codeActions-without-kind-list", func(t *testing.T) {
		f, _, _ := newRefactorMenuFixture(t, map[string]bool{featureCodeActions: true})
		openEditorRefactorSubmenu(t, f)
		f.waitForRequests(t, 1)
		response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
			{Title: "Generic refactor", Group: "refactor"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		f.deliver(t, "op-1", pluginMethodCodeActions, response)
		f.h.await("generic refactor visible", func() bool {
			return f.h.hasPopupMenuItem("Generic refactor")
		})
		dismissOpenContextMenu(t, f.h)
	})
}

func TestEditorRefactorMenuFiltersMissingClosedFileTargets(t *testing.T) {
	f, _, _ := newRefactorMenuFixture(t, map[string]bool{
		featureCodeActions:    true,
		"codeAction.refactor": true,
	})
	openEditorRefactorSubmenu(t, f)
	f.waitForRequests(t, 1)

	response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
		{
			Title: "Creates missing file",
			Group: "refactor",
			Edit:  &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{filepath.Join(f.p.root, "missing.txt"): wordEdit(0, 0, 0, "new")}},
		},
		{
			Title: "Valid local refactor",
			Group: "refactor",
			Edit:  &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{f.d.path: wordEdit(0, 0, 3, "two")}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f.deliver(t, "op-1", pluginMethodCodeActions, response)
	f.h.await("filtered refactor visible", func() bool {
		return f.h.hasPopupMenuItem("Valid local refactor")
	})
	if f.h.hasPopupMenuItem("Creates missing file") {
		t.Fatal("unavailable missing-file refactor leaked into submenu")
	}
	dismissOpenContextMenu(t, f.h)
}

// Compile-time check that *refactorMenuKernel satisfies pluginbackend.Kernel.
var _ pluginbackend.Kernel = (*refactorMenuKernel)(nil)
