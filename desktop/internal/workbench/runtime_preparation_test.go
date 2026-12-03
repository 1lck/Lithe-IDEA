package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/ui"
)

func TestPluginWorkspaceRequestKeepsIdentityAcrossReopen(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	root := t.TempDir()
	h.open(root)
	first := h.app.pluginBackendRequest()
	if first.Context.ContextID == "" {
		t.Fatal("the project opened before owning its plugin workspace context")
	}
	h.app.closeProject()
	h.settle()
	if h.app.project != nil {
		t.Fatal("the first project did not close")
	}
	h.open(root)
	second := h.app.pluginBackendRequest()
	if first.WorkingDirectory != second.WorkingDirectory || first.Context == second.Context {
		t.Fatal("reopening a path reused the previous language-server request identity")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.app.plugins.ActivateWorkspace(ctx, nil, first.Context); !errors.Is(err, pluginservice.ErrContextExpired) {
		t.Fatalf("the old queued activation adopted the reopened project: %v", err)
	}
	if _, err := h.app.plugins.Contexts.Lookup(second.Context); err != nil {
		t.Fatalf("a late activation invalidated the new project: %v", err)
	}
}

func TestClosingProjectCancelsRuntimePreparationAndIgnoresLateResult(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	previous := &pluginServerPreparation{project: h.app.project, cancel: cancel}
	h.app.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": previous}
	h.app.pluginServerStarting = map[string]bool{"fixture": true}
	h.app.stopAllPluginServers()
	if ctx.Err() != context.Canceled || len(h.app.pluginServerPreparations) != 0 {
		t.Fatal("project close left runtime preparation running")
	}
	next := &pluginServerPreparation{project: h.app.project, cancel: func() {}}
	h.app.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": next}
	h.app.pluginServerStarting = map[string]bool{"fixture": true}
	h.app.finishPluginServerPreparation(previous, "fixture", "dev.example.runtime", "1", nil, context.Canceled)
	if h.app.pluginServerPreparations["fixture"] != next || !h.app.pluginServerStarting["fixture"] {
		t.Fatal("late result cleared the next project's preparation")
	}
}

func TestDisableInvalidatesPreparationEvenAfterReenable(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	previous := &pluginServerPreparation{project: h.app.project, cancel: cancel, pluginID: "dev.example.runtime"}
	h.app.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": previous}
	h.app.pluginServerStarting = map[string]bool{"fixture": true}
	h.app.detachPluginServer(previous.pluginID)
	if ctx.Err() != context.Canceled || h.app.pluginServerStarting["fixture"] {
		t.Fatal("disabling did not cancel and invalidate the old preparation")
	}
	delete(h.app.pluginServerSuppressed, previous.pluginID)
	h.app.finishPluginServerPreparation(previous, "fixture", previous.pluginID, "1", nil, context.Canceled)
	if len(h.app.pluginServerFailed) != 0 || len(h.app.notifications.list) != 0 {
		t.Fatal("late canceled start affected the reenabled plugin")
	}
}

func TestRuntimePreparationStatusShowsProgressAndCancels(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	attempt := &pluginServerPreparation{project: f.p, cancel: cancel}
	progress := pluginruntime.Progress{ID: "engine", Phase: "downloading", Received: 48 << 20, Total: 192 << 20}
	attempt.progress.Store(&progress)
	a.pluginServers = nil
	a.pluginServerLanguages = nil
	a.pluginServerPreparations = map[string]*pluginServerPreparation{f.d.languageID: attempt}
	a.invalidator.Invalidate()
	f.h.settle()
	if a.lspStatusText() != settingswindow.RuntimeProgressText(a.language(), progress) || a.lspStatusColor() != a.colors.Warning {
		t.Fatalf("status bar = (%q, %v), want (%q, %v)", a.lspStatusText(), a.lspStatusColor(), settingswindow.RuntimeProgressText(a.language(), progress), a.colors.Warning)
	}
	f.h.click(center(f.h.button(itemLSP)))
	f.h.settle()
	if !f.h.shows(settingswindow.RuntimeProgressText(a.language(), progress)) {
		t.Fatal("server menu does not show runtime download progress")
	}
	f.h.clickNamed(f.d.languageID)
	f.h.settle()
	f.h.clickNamed(i18n.Shared(a.language(), "desktop.marketplace.cancel"))
	f.h.settle()
	if ctx.Err() != context.Canceled {
		t.Fatal("cancel action left the runtime download running")
	}
}

func TestRuntimePreparationCancelWinsQueuedSuccessfulResult(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	attempt := &pluginServerPreparation{project: h.app.project, cancel: func() {}}
	h.app.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": attempt}
	h.app.pluginServerStarting = map[string]bool{"fixture": true}
	attempt.stop()
	h.app.finishPluginServerPreparation(attempt, "fixture", "dev.example.runtime", "1", nil, nil)
	if h.app.pluginServerFailed["fixture"] == nil || h.app.pluginServerStarting["fixture"] || len(h.app.notifications.list) != 0 {
		t.Fatal("queued completion ignored cancellation or produced an error toast")
	}
}

func TestRuntimePreparationStatusShowsActivePhasesAndFallsBackOnChecking(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	_, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	attempt := &pluginServerPreparation{project: f.p, cancel: cancel}
	a.pluginServers = nil
	a.pluginServerLanguages = nil
	a.pluginServerPreparations = map[string]*pluginServerPreparation{f.d.languageID: attempt}
	t.Cleanup(func() { a.stopAllPluginServers() })

	starting := i18n.Shared(a.language(), "desktop.status.lspStarting")
	if got := a.lspStatusText(); got != starting {
		t.Fatalf("nil progress status = %q, want %q", got, starting)
	}

	for _, phase := range []string{"checking", "ready"} {
		progress := pluginruntime.Progress{ID: "engine", Phase: phase}
		a.reportRuntimePreparationProgress(attempt, f.d.languageID, progress)
		f.h.settle()
		if got := a.lspStatusText(); got != starting {
			t.Fatalf("phase %q status = %q, want %q", phase, got, starting)
		}
		if len(a.notifications.list) != 0 {
			t.Fatalf("phase %q emitted unexpected notification: %+v", phase, a.notifications.list)
		}
	}

	activePhases := []pluginruntime.Progress{
		{ID: "engine", Phase: "downloading", Received: 48 << 20, Total: 192 << 20},
		{ID: "engine", Phase: "downloading", Received: 12 << 20, Total: -1},
		{ID: "engine", Phase: "verifying", Total: -1},
		{ID: "engine", Phase: "extracting", Total: -1},
		{ID: "engine", Phase: "repairing", Total: -1},
	}
	for _, progress := range activePhases {
		attempt.notifiedDownload.Store(true) // Isolate status bar formatting from toast creation here.
		attempt.progress.Store(&progress)
		a.invalidator.Invalidate()
		f.h.settle()
		want := settingswindow.RuntimeProgressText(a.language(), progress)
		if got := a.lspStatusText(); got != want {
			t.Fatalf("phase %+v status = %q, want %q", progress, got, want)
		}
	}
}

func TestRuntimePreparationStatusVisibleAcrossNonLSPDocumentTabs(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	_, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	attempt := &pluginServerPreparation{project: f.p, cancel: cancel}
	progress := pluginruntime.Progress{ID: "engine", Phase: "downloading", Received: 48 << 20, Total: 192 << 20}
	attempt.progress.Store(&progress)
	a.pluginServers = nil
	a.pluginServerLanguages = nil
	a.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": attempt}
	t.Cleanup(func() { a.stopAllPluginServers() })

	notesPath := filepath.Join(f.p.root, "README.md")
	if err := os.WriteFile(notesPath, []byte("# notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openFile(f.p, notesPath)
	f.h.settle()
	notesDoc := f.p.docs.byPath(notesPath)
	if notesDoc == nil {
		t.Fatal("notes document did not open")
	}
	notesDoc.languageID = "markdown"
	a.selectDocument(f.p, notesDoc.id)
	f.h.settle()

	want := settingswindow.RuntimeProgressText(a.language(), progress)
	if got := a.lspStatusText(); got != want || a.lspStatusColor() != a.colors.Warning {
		t.Fatalf("status on non-LSP tab = (%q, %v), want (%q, %v)", got, a.lspStatusColor(), want, a.colors.Warning)
	}

	// Switching back to a document whose own server is ready keeps that server's status.
	a.pluginServerMu.Lock()
	a.pluginServers = map[string]*pluginServer{"test": f.server}
	a.pluginServerLanguages = map[string]string{f.d.languageID: "test"}
	a.pluginServerMu.Unlock()
	a.selectDocument(f.p, f.d.id)
	f.h.settle()
	if got := a.lspStatusText(); got != i18n.Shared(a.language(), "desktop.status.lspReady") {
		t.Fatalf("status on ready-server tab = %q, want ready", got)
	}

	// Switching to a document whose own server failed keeps the failure status over another language's download.
	failedPath := filepath.Join(f.p.root, "Broken.other")
	if err := os.WriteFile(failedPath, []byte("broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openFile(f.p, failedPath)
	f.h.settle()
	failedDoc := f.p.docs.byPath(failedPath)
	if failedDoc == nil {
		t.Fatal("failed document did not open")
	}
	failedDoc.languageID = "other"
	a.recordPluginServerFailure(f.p, "other", "dev.example.other", "1", errors.New("boom"), nil, 0)
	a.selectDocument(f.p, failedDoc.id)
	f.h.settle()
	if got := a.lspStatusText(); got != i18n.Shared(a.language(), "desktop.status.lspFailed") {
		t.Fatalf("status on failed-server tab = %q, want failed", got)
	}
}

func TestRuntimePreparationDownloadNotifiesOnceOpensProgressAndDismissesOnFinish(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	_, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	attempt := &pluginServerPreparation{project: f.p, cancel: cancel, pluginID: "dev.example.runtime"}
	a.pluginServers = nil
	a.pluginServerLanguages = nil
	a.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": attempt}
	a.pluginServerStarting = map[string]bool{"fixture": true}
	t.Cleanup(func() { a.stopAllPluginServers() })

	// Warm checking must stay silent.
	a.reportRuntimePreparationProgress(attempt, "fixture", pluginruntime.Progress{ID: "engine", Phase: "checking"})
	f.h.settle()
	if len(a.notifications.list) != 0 || a.overlay.toaster.Len() != 0 {
		t.Fatalf("checking emitted notification: notices=%d toasts=%d", len(a.notifications.list), a.overlay.toaster.Len())
	}

	// First download phase emits one Info toast, and subsequent updates/dependencies stay deduplicated.
	downloading1 := pluginruntime.Progress{ID: "jdk", Phase: "downloading", Received: 16 << 20, Total: 192 << 20}
	downloading2 := pluginruntime.Progress{ID: "jdk", Phase: "downloading", Received: 64 << 20, Total: 192 << 20}
	downloadingOther := pluginruntime.Progress{ID: "engine", Phase: "downloading", Received: 12 << 20, Total: 48 << 20}
	a.reportRuntimePreparationProgress(attempt, "fixture", downloading1)
	f.h.settle()
	a.reportRuntimePreparationProgress(attempt, "fixture", downloading2)
	a.reportRuntimePreparationProgress(attempt, "fixture", downloadingOther)
	f.h.settle()

	if len(a.notifications.list) != 1 || a.overlay.toaster.Len() != 1 {
		t.Fatalf("notifications = %d, toasts = %d, want 1, 1", len(a.notifications.list), a.overlay.toaster.Len())
	}
	entry := a.notifications.list[0]
	lang := a.language()
	wantTitle := i18n.Shared(lang, "desktop.lsp.runtimePreparingTitle")
	wantDetail := i18n.SharedFormat(lang, "desktop.lsp.runtimePreparingDetail", map[string]string{"language": "fixture"})
	wantAction := i18n.Shared(lang, "desktop.lsp.runtimePreparingAction")
	if entry.kind != ui.ToastInfo || entry.text != wantTitle || entry.detail != wantDetail || entry.actLabel != wantAction {
		t.Fatalf("unexpected notification entry: %+v", entry)
	}

	// Clicking the toast's primary button opens the LSP status menu showing live progress.
	f.h.clickNamed(wantAction)
	f.h.settle()
	if !a.editor.lsp.menu {
		t.Fatal("expected LSP status menu to open on toast action click")
	}
	if !f.h.shows(settingswindow.RuntimeProgressText(lang, downloadingOther)) {
		t.Fatal("opened LSP status menu does not show current runtime download progress")
	}

	// Finishing preparation closes the floating toast while preserving notification history
	// and clearing the expired action button.
	a.finishPluginServerPreparation(attempt, "fixture", "dev.example.runtime", "1", nil, nil)
	f.h.settle()
	if a.overlay.toaster.Len() != 0 {
		t.Fatalf("floating toast remained open after preparation finished: %d", a.overlay.toaster.Len())
	}
	if len(a.notifications.list) != 1 {
		t.Fatalf("notification history length = %d, want 1", len(a.notifications.list))
	}
	if entry := a.notifications.list[0]; entry.act != nil || entry.actLabel != "" {
		t.Fatalf("expired notification history kept action button: label=%q hasAct=%v", entry.actLabel, entry.act != nil)
	}

	// A late progress callback after cancellation must not emit another toast.
	stopped := &pluginServerPreparation{project: f.p, cancel: func() {}}
	a.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": stopped}
	stopped.stop()
	a.reportRuntimePreparationProgress(stopped, "fixture", downloading1)
	f.h.settle()
	if len(a.notifications.list) != 1 || a.overlay.toaster.Len() != 0 {
		t.Fatalf("cancelled preparation emitted toast: notices=%d toasts=%d", len(a.notifications.list), a.overlay.toaster.Len())
	}

	// Cancelling an active preparation from the status menu also closes its toast and clears history action.
	cancelledAttempt := &pluginServerPreparation{project: f.p, cancel: func() {}}
	a.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture2": cancelledAttempt}
	a.pluginServerStarting = map[string]bool{"fixture2": true}
	a.reportRuntimePreparationProgress(cancelledAttempt, "fixture2", downloading1)
	f.h.settle()
	if a.overlay.toaster.Len() != 1 || len(a.notifications.list) != 2 || a.notifications.list[0].act == nil {
		t.Fatalf("active preparation toast not shown cleanly: toasts=%d notices=%d", a.overlay.toaster.Len(), len(a.notifications.list))
	}
	cancelledAttempt.stop()
	a.dismissRuntimePreparationNotice(cancelledAttempt)
	f.h.settle()
	if a.overlay.toaster.Len() != 0 || len(a.notifications.list) != 2 {
		t.Fatalf("menu cancel left toast open: toasts=%d notices=%d", a.overlay.toaster.Len(), len(a.notifications.list))
	}
	if entry := a.notifications.list[0]; entry.act != nil || entry.actLabel != "" {
		t.Fatalf("cancelled notification history kept action button: label=%q hasAct=%v", entry.actLabel, entry.act != nil)
	}
}

func TestRuntimePreparationStatusTakesPriorityOverProjectProblems(t *testing.T) {
	f := newSemanticFixture(t)
	a := f.h.app
	a.pluginServers = nil

	set := plugindiag.NewSet()
	if err := set.Replace("/w/Other.fixture", []plugindiag.Diagnostic{
		{FileKey: "/w/Other.fixture", Line: 1, Column: 0, EndLine: 1, EndColumn: 2, Severity: plugindiag.SeverityError, Message: "error"},
	}); err != nil {
		t.Fatal(err)
	}
	a.pluginDiagnostics = map[string]*plugindiag.Set{"dev.example.runtime": set}

	wantProblems := a.text.Status.Problems(1)
	if got := a.lspStatusText(); got != wantProblems {
		t.Fatalf("baseline status = %q, want %q", got, wantProblems)
	}

	attempt := &pluginServerPreparation{project: f.p, cancel: func() {}}
	a.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": attempt}
	a.pluginServerStarting = map[string]bool{"fixture": true}

	// While only checking without an active progress label, project problem count keeps precedence.
	a.reportRuntimePreparationProgress(attempt, "fixture", pluginruntime.Progress{ID: "engine", Phase: "checking"})
	f.h.settle()
	if got := a.lspStatusText(); got != wantProblems {
		t.Fatalf("checking status = %q, want %q", got, wantProblems)
	}

	downloading := pluginruntime.Progress{ID: "engine", Phase: "downloading", Received: 512, Total: 1024}
	a.reportRuntimePreparationProgress(attempt, "fixture", downloading)
	f.h.settle()
	wantProgress := settingswindow.RuntimeProgressText(a.language(), downloading)
	if got := a.lspStatusText(); got != wantProgress {
		t.Fatalf("active download status = %q, want %q", got, wantProgress)
	}

	// When a running server already exists for the document, problem count retains precedence.
	a.pluginServers = map[string]*pluginServer{"test": f.server}
	if got := a.lspStatusText(); got != wantProblems {
		t.Fatalf("status with running server = %q, want %q", got, wantProblems)
	}
}

func TestRuntimePreparationToastSwitchesToOwningProjectTab(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	owner := h.app
	h.app.openProject(beta)
	h.settleTabs()
	other := owner.sessions.active
	if other == owner {
		t.Fatal("expected second project tab to become active")
	}

	attempt := &pluginServerPreparation{project: owner.project, cancel: func() {}}
	owner.pluginServerPreparations = map[string]*pluginServerPreparation{"fixture": attempt}
	owner.pluginServerStarting = map[string]bool{"fixture": true}

	owner.reportRuntimePreparationProgress(attempt, "fixture", pluginruntime.Progress{
		ID:       "engine",
		Phase:    "downloading",
		Received: 100,
		Total:    400,
	})
	h.settleTabs()

	if len(other.notifications.list) != 1 || other.notifications.list[0].act == nil {
		t.Fatalf("visible tab did not receive actionable toast: notices=%d", len(other.notifications.list))
	}

	act := other.notifications.list[0].act
	act(other)
	h.settleTabs()

	if owner.sessions.active != owner {
		t.Fatalf("active project tab = %p, want owning tab %p", owner.sessions.active, owner)
	}
	if !owner.editor.lsp.menu {
		t.Fatal("expected owning tab LSP status menu to open")
	}

	// Clicking a stale callback after preparation is cancelled must not switch tabs or open the menu.
	owner.editor.lsp.menu = false
	other.sessions.activate(other)
	h.settleTabs()
	attempt.stop()
	owner.dismissRuntimePreparationNotice(attempt)
	h.settleTabs()

	if entry := other.notifications.list[0]; entry.act != nil || entry.actLabel != "" {
		t.Fatalf("dismissed notification kept action button: label=%q hasAct=%v", entry.actLabel, entry.act != nil)
	}
	act(other)
	h.settleTabs()
	if owner.sessions.active != other {
		t.Fatalf("stale action switched project tab after cancellation")
	}
	if owner.editor.lsp.menu {
		t.Fatal("stale action opened LSP status menu after cancellation")
	}
}
