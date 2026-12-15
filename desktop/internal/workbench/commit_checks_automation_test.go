package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

type preCommitSemanticKernel struct {
	*core.Client
	mu       sync.Mutex
	requests []core.PluginSemanticRequest
	next     int
	reqCh    chan core.PluginSemanticRequest
}

func newPreCommitSemanticKernel() *preCommitSemanticKernel {
	return &preCommitSemanticKernel{
		Client: core.NewClient(),
		reqCh:  make(chan core.PluginSemanticRequest, 16),
	}
}

func (k *preCommitSemanticKernel) RequestPluginSemantics(_ context.Context, request core.PluginSemanticRequest) (string, error) {
	k.mu.Lock()
	k.next++
	opID := fmt.Sprintf("precommit-op-%d", k.next)
	k.requests = append(k.requests, request)
	k.mu.Unlock()
	k.reqCh <- request
	return opID, nil
}

func (k *preCommitSemanticKernel) SyncPluginDocument(_ context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	return core.PluginDocumentSync{URI: request.URI, DocumentVersion: 2, Changed: true}, nil
}

func (k *preCommitSemanticKernel) awaitRequest(t *testing.T, h *harness, index int) core.PluginSemanticRequest {
	t.Helper()
	h.await("pre-commit semantic request", func() bool {
		k.mu.Lock()
		defer k.mu.Unlock()
		return len(k.requests) > index
	})
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.requests[index]
}

func (k *preCommitSemanticKernel) requestCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.requests)
}

type blockingErrorCommitKernel struct {
	gitKernel
	err error
}

func (k *blockingErrorCommitKernel) GitCommitChecks(ctx context.Context, req core.GitCommitChecksRequest) (core.GitCommitChecksResult, error) {
	if req.Message != nil {
		return core.GitCommitChecksResult{}, k.err
	}
	return k.gitKernel.GitCommitChecks(ctx, req)
}

type preCommitBlockingRunKernel struct {
	*core.Client
	planning chan struct{}
}

func (k *preCommitBlockingRunKernel) CreateRunLaunchPlan(ctx context.Context, _, _, _ string) (core.RunLaunchPlan, error) {
	select {
	case k.planning <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return core.RunLaunchPlan{}, ctx.Err()
}

func attachPreCommitLanguageServer(t *testing.T, h *harness, kernel pluginservice.Kernel, p *project, docs []*document, features map[string]bool) *pluginServer {
	t.Helper()
	if kernel != nil {
		service, err := pluginservice.Open(kernel, h.store, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		h.app.plugins = service
	} else if h.app.plugins == nil {
		service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		h.app.plugins = service
	}
	tracker := pluginlsp.New(&closeRecordKernel{}, "precommit-fake")
	server := &pluginServer{
		session: &pluginservice.LanguageSession{
			PluginID:  "dev.lithe.test.precommit-lsp",
			Session:   pluginbackend.Session{ID: "precommit-fake"},
			Documents: tracker,
		},
		project:    p,
		features:   features,
		cancel:     func() {},
		done:       make(chan struct{}),
		buildReady: true,
	}
	h.app.pluginServerMu.Lock()
	if h.app.pluginServers == nil {
		h.app.pluginServers = map[string]*pluginServer{}
	}
	if h.app.pluginServerLanguages == nil {
		h.app.pluginServerLanguages = map[string]string{}
	}
	h.app.pluginServers[server.session.PluginID] = server
	for _, d := range docs {
		if d.languageID == "" {
			d.languageID = "java"
		}
		h.app.pluginServerLanguages[d.languageID] = server.session.PluginID
		uri := "file://" + filepath.ToSlash(d.path)
		text, _ := d.view.Text()
		if _, err := tracker.Open(context.Background(), pluginlsp.Document{URI: uri, LanguageID: d.languageID, Text: string(text)}); err != nil {
			t.Fatal(err)
		}
		d.sync.opened = true
		d.sync.pluginID = server.session.PluginID
		d.sync.uri = uri
		d.sync.running = false
		d.sync.full = false
		d.sync.pending = nil
	}
	h.app.pluginServerMu.Unlock()
	return server
}

func newVcsSemanticHarness(t *testing.T, kernel *preCommitSemanticKernel) *harness {
	t.Helper()
	prefs := newTestDarkStore(t)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(vcsFixtureManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(filepath.Join(installed, "provider"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeTargetErr := target.Close()
	closeSourceErr := source.Close()
	if copyErr != nil || closeTargetErr != nil || closeSourceErr != nil {
		t.Fatalf("copy provider: %v, close: %v, %v", copyErr, closeTargetErr, closeSourceErr)
	}
	if err := pluginstate.New(prefs).SetEnabled("dev.lithe.test.provider-tests", true); err != nil {
		t.Fatal(err)
	}
	return newHarnessWithDriver(t, Options{
		Kernel:                  kernel,
		PluginKernel:            kernel,
		PluginRoot:              pluginRoot,
		Store:                   prefs,
		Languages:               []string{"en-US"},
		PluginInitializeTimeout: 60 * time.Second,
	}, defaultTestDriver)
}

func deliverPreCommitSemanticEvent(h *harness, server *pluginServer, opID, method string, result json.RawMessage, errPayload json.RawMessage) {
	h.app.post(func(a *App) {
		a.applyPluginSemanticEvent(server, core.BackendEvent{
			Type:        pluginSemanticCompleted,
			OperationID: opID,
			Method:      method,
			Result:      result,
			Error:       errPayload,
		})
	})
}

func createPreCommitShellRunConfig(t *testing.T, h *harness, p *project, name, script string) core.RunConfiguration {
	t.Helper()
	provider := runProviderShell
	if runtime.GOOS == "windows" {
		provider = runProviderBatch
	}
	h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
	awaitStateWithin(t, h, 10*time.Second, "run configurations loaded", func() bool {
		return p.runConfigs.generation > 0 && !p.runConfigs.loading && p.runConfigs.types != nil
	})
	f := newRunConfigDraft(t, h, p, provider)
	h.app.post(func(a *App) {
		*f.texts["name"] = name
		*f.texts["source"] = "text"
		*f.flags["storeAsProjectFile"] = true
		a.runConfigFormEdited(p, f)
	})
	awaitStateWithin(t, h, 10*time.Second, "script text field", func() bool {
		return !f.refreshing && f.texts["text"] != nil
	})
	h.app.post(func(a *App) {
		*f.texts["text"] = script
		a.applyRunConfigDialog(p, runConfigDialogApply)
	})
	d := &p.runConfigs.dialog
	awaitStateWithin(t, h, 10*time.Second, "run configuration saved", func() bool {
		return !d.saving && !p.runConfigs.loading && p.runConfigs.configuration(d.selected) != nil
	})
	cfg := *p.runConfigs.configuration(d.selected)
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
	h.settle()
	return cfg
}

func TestPreCommitAutomationOptionsOfferedInCommitPopover(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarnessWithLanguages(t, gitKernel{core.NewClient()}, []string{"en-US"})
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	p := h.openCommit(dir)
	h.clickNamed(h.app.text.Commit.Options)
	for _, key := range []string{
		"desktop.commitChecks.checkMessage",
		"desktop.commitChecks.checkTodo",
		"desktop.commitChecks.analyzeCode",
		"desktop.commitChecks.reformatCode",
		"desktop.commitChecks.optimizeImports",
		"desktop.commitChecks.cleanupCode",
		"desktop.commitChecks.runTests",
	} {
		if _, ok := h.findPageHit(h.shared(key)); !ok {
			t.Fatalf("commit options popover does not offer %q (%s)", h.shared(key), key)
		}
	}

	// Default message check is enabled so its Warn toggle is visible; clicking switches to Block.
	warnLabel := h.shared("desktop.commitChecks.modeWarn")
	if _, ok := h.findPageHit(warnLabel); !ok {
		t.Fatalf("missing initial Warn toggle %q", warnLabel)
	}
	h.clickNamed(warnLabel)
	if !h.app.settings.CommitBlockMessage {
		t.Fatal("clicking Warn toggle did not enable CommitBlockMessage")
	}
	if _, ok := h.findPageHit(h.shared("desktop.commitChecks.modeBlock")); !ok {
		t.Fatal("Block label did not appear after toggling mode")
	}

	// Toggling Run tests reveals the run configuration selector/hint inside the popover.
	h.clickNamed(h.shared("desktop.commitChecks.runTests"))
	if !h.app.settings.CommitRunTests {
		t.Fatal("CommitRunTests did not toggle on")
	}
	h.await("run configuration hint shown", func() bool {
		return h.shows(h.shared("desktop.commitChecks.noRunConfigs"))
	})

	// Linked worktree options keep Message and TODO (with Warn/Block toggles) and omit project-only items.
	h.clickNamed(h.app.text.Commit.Options)
	dir2, linked := newWorktreeRepository(t)
	h2 := newHarnessWithLanguages(t, gitKernel{core.NewClient()}, []string{"en-US"})
	if err := h2.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h2.openWorktrees(t, dir2)
	h2.selectWorktreeAt(t, linked)
	h2.clickNamed(h2.app.text.Worktrees.Changes)
	h2.awaitWorktreeChanges("linked worktree ready", linked, func([]core.GitChange) bool { return true })
	h2.clickNamed(h2.app.text.Commit.Options)
	for _, key := range []string{"desktop.commitChecks.checkMessage", "desktop.commitChecks.checkTodo"} {
		if _, ok := h2.findPageHit(h2.shared(key)); !ok {
			t.Fatalf("linked worktree options missing %q", key)
		}
	}
	for _, key := range []string{
		"desktop.commitChecks.analyzeCode",
		"desktop.commitChecks.reformatCode",
		"desktop.commitChecks.optimizeImports",
		"desktop.commitChecks.cleanupCode",
		"desktop.commitChecks.runTests",
	} {
		if _, ok := h2.findPageHit(h2.shared(key)); ok {
			t.Fatalf("linked worktree options unexpectedly offered %q", key)
		}
	}
	_ = p
}

func TestPreCommitBlockingDisablesCommitAnywayOnProjectAndLinkedWorktree(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)
	h.app.settings.CommitBlockMessage = true
	h.app.settings.CommitCheckTODO = true
	h.app.settings.CommitBlockTODO = false

	longDraft := strings.Repeat("x", 73)
	h.app.post(func(*App) { p.commit.messageField.SetText(longDraft) })
	h.settle()
	h.sendNamed(h.app.text.Commit.Commit)
	h.await("blocked commit modal", func() bool { return p.commit.checks != nil && !p.commit.busy })
	if !p.commit.checks.blocked() {
		t.Fatal("expected blocked report when CommitBlockMessage is true")
	}
	if !h.shows(h.shared("desktop.commitChecks.blockedTitle")) || !h.shows(h.shared("desktop.commitChecks.blockingBadge")) {
		t.Fatal("blocked modal title or Blocking badge missing")
	}
	btn := h.pageHit(h.shared("desktop.commitChecks.commitAnyway"))
	if !btn.Disabled {
		t.Fatal("Commit Anyway button remained enabled when blocking check failed")
	}
	if h.app.proceedPreCommitChecks(&p.commit.preCommitCheckState, p.commit.busy, func() {}) {
		t.Fatal("proceedPreCommitChecks succeeded despite blocked report")
	}
	if gitRun(t, dir, "log", "-1", "--format=%s") != "initial" {
		t.Fatal("blocked commit wrote to git")
	}
	h.clickNamed(h.shared("desktop.commitChecks.cancel"))

	// Unblocking allows Commit Anyway to complete.
	h.app.settings.CommitBlockMessage = false
	h.sendNamed(h.app.text.Commit.Commit)
	h.await("warn commit modal", func() bool { return p.commit.checks != nil && !p.commit.busy })
	if p.commit.checks.blocked() || h.pageHit(h.shared("desktop.commitChecks.commitAnyway")).Disabled {
		t.Fatal("expected Commit Anyway to be enabled in warn mode")
	}
	h.sendNamed(h.shared("desktop.commitChecks.commitAnyway"))
	h.awaitWithin(gitTimeout, "warn commit finished", func() bool { return p.commit.checks == nil && !p.commit.busy })
	if gitRun(t, dir, "log", "-1", "--format=%s") != longDraft {
		t.Fatal("commit did not succeed after unblocking")
	}

	// Linked worktree per-item blocking on TODO.
	wtDir, linked := newWorktreeRepository(t)
	todoFile := filepath.Join(linked, "todo.txt")
	if err := os.WriteFile(todoFile, []byte("// TODO: must fix before commit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, linked, "add", "todo.txt")
	h2 := newHarness(t, gitKernel{core.NewClient()})
	h2.openWorktrees(t, wtDir)
	p2 := h2.app.project
	h2.selectWorktreeAt(t, linked)
	h2.clickNamed(h2.app.text.Worktrees.Changes)
	h2.awaitWorktreeChanges("linked staged file", linked, stagedAs("todo.txt", true))
	h2.app.settings.SkipCommitMessageChecks = true
	h2.app.settings.CommitCheckTODO = true
	h2.app.settings.CommitBlockTODO = true
	cs := p2.worktreeCommit(linked).state
	h2.app.post(func(*App) { cs.messageField.SetText("feat: worktree blocked todo") })
	h2.settle()
	h2.sendNamed(h2.app.text.Commit.Commit)
	h2.await("linked blocked TODO modal", func() bool { return cs.checks != nil && !cs.busy })
	if !cs.checks.blocked() || !h2.pageHit(h2.shared("desktop.commitChecks.commitAnyway")).Disabled {
		t.Fatal("linked worktree blocking TODO did not disable Commit Anyway")
	}
}

func TestPreCommitBlockingCheckerErrorFailsClosed(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingErrorCommitKernel{
		gitKernel: gitKernel{core.NewClient()},
		err:       errors.New("commit checker unavailable"),
	}
	h := newHarness(t, kernel)
	h.open(dir)
	p := h.app.project
	h.app.settings.SkipCommitMessageChecks = false

	// Advisory error proceeds without opening modal.
	h.app.settings.CommitBlockMessage = false
	var state preCommitCheckState
	var proceeded atomic.Bool
	h.app.runPreCommitChecks(p, &state, preCommitCheckRequest{
		logOperation: "test_advisory_err",
		message:      "feat: test",
		defaultRoot:  dir,
		scopes:       []preCommitCheckScope{{root: dir}},
		onProceed:    func(*App) { proceeded.Store(true) },
	})
	h.await("advisory checker error proceeded", func() bool { return !state.checking && proceeded.Load() })
	if state.checks != nil {
		t.Fatalf("advisory checker error unexpectedly opened modal: %+v", state.checks)
	}

	// Blocking checker error fails closed.
	state = preCommitCheckState{}
	proceeded.Store(false)
	h.app.settings.CommitBlockMessage = true
	h.app.runPreCommitChecks(p, &state, preCommitCheckRequest{
		logOperation: "test_blocking_err",
		message:      "feat: test",
		defaultRoot:  dir,
		scopes:       []preCommitCheckScope{{root: dir}},
		onProceed:    func(*App) { proceeded.Store(true) },
	})
	h.await("blocking checker error settled", func() bool { return !state.checking })
	if proceeded.Load() || state.checks == nil || !state.checks.blocked() || state.checks.messageErr == "" {
		t.Fatalf("blocking error did not fail closed: proceeded=%v checks=%+v", proceeded.Load(), state.checks)
	}
}

func TestPreCommitAutomationOrganizeCleanupReformatSavesAndRestages(t *testing.T) {
	dir := newTestRepository(t)
	cleanPath := filepath.Join(dir, "Clean.java")
	partialPath := filepath.Join(dir, "Partial.java")
	if err := os.WriteFile(cleanPath, []byte("raw\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partialPath, []byte("staged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "Clean.java", "Partial.java")
	if err := os.WriteFile(partialPath, []byte("staged\nunstaged\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := newPreCommitSemanticKernel()
	h := newHarness(t, kernel)
	p := h.openCommit(dir)

	h.app.openFile(p, cleanPath)
	h.app.openFile(p, partialPath)
	h.await("both files open", func() bool {
		return p.docs.byPath(cleanPath) != nil && p.docs.byPath(partialPath) != nil
	})
	cleanDoc := p.docs.byPath(cleanPath)
	partialDoc := p.docs.byPath(partialPath)
	server := attachPreCommitLanguageServer(t, h, kernel, p, []*document{cleanDoc, partialDoc}, map[string]bool{
		featureCodeActions:                  true,
		featureCodeActionResolve:            true,
		featureFormatting:                   true,
		"codeAction.source.organizeImports": true,
		"codeAction.source.fixAll":          true,
	})

	h.app.settings.SkipCommitMessageChecks = true
	h.app.settings.CommitOptimizeImports = true
	h.app.settings.CommitCleanupCode = true
	h.app.settings.CommitReformatCode = true
	h.app.post(func(*App) { p.commit.messageField.SetText("feat: apply pre-commit edits") })
	h.settle()

	h.sendNamed(h.app.text.Commit.Commit)

	// Step 1: source.organizeImports with lazy resolve (data only, edit returned on resolve).
	req0 := kernel.awaitRequest(t, h, 0)
	if req0.Operation != string(pluginSemanticCodeActions) || req0.URI != cleanDoc.sync.uri || !strings.Contains(string(req0.CodeActionContext), "source.organizeImports") {
		t.Fatalf("step 0 request = %+v, ctx=%s", req0, string(req0.CodeActionContext))
	}
	unresolved, _ := json.Marshal(map[string]any{"actions": []map[string]any{{
		"title": "Organize Imports",
		"kind":  "source.organizeImports",
		"data":  map[string]any{"step": "imports"},
	}}})
	deliverPreCommitSemanticEvent(h, server, "precommit-op-1", pluginMethodCodeActions, unresolved, nil)

	req1 := kernel.awaitRequest(t, h, 1)
	if req1.Operation != string(pluginSemanticResolveCodeAction) {
		t.Fatalf("step 1 request = %+v, want resolveCodeAction", req1)
	}
	resolved, _ := json.Marshal(map[string]any{"action": map[string]any{
		"title": "Organize Imports",
		"kind":  "source.organizeImports",
		"edit": map[string]any{
			"changes": map[string][]core.PluginTextEdit{
				cleanPath:   {{Range: core.PluginDocumentRange{Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 0}, End: core.PluginDocumentPosition{Line: 0, UTF16Column: 3}}, NewText: "imports"}},
				partialPath: {{Range: core.PluginDocumentRange{Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 0}, End: core.PluginDocumentPosition{Line: 0, UTF16Column: 6}}, NewText: "MUTATED"}},
			},
		},
	}})
	deliverPreCommitSemanticEvent(h, server, "precommit-op-2", pluginMethodResolveCodeAction, resolved, nil)

	// Step 2: source.fixAll after didChange sync completes.
	req2 := kernel.awaitRequest(t, h, 2)
	if req2.Operation != string(pluginSemanticCodeActions) || req2.URI != cleanDoc.sync.uri || !strings.Contains(string(req2.CodeActionContext), "source.fixAll") {
		t.Fatalf("step 2 request = %+v, ctx=%s", req2, string(req2.CodeActionContext))
	}
	fixAll, _ := json.Marshal(map[string]any{"actions": []map[string]any{{
		"title": "Cleanup",
		"kind":  "source.fixAll",
		"edit": map[string]any{
			"changes": map[string][]core.PluginTextEdit{
				cleanPath: {{Range: core.PluginDocumentRange{Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 0}, End: core.PluginDocumentPosition{Line: 0, UTF16Column: 7}}, NewText: "cleaned"}},
			},
		},
	}}})
	deliverPreCommitSemanticEvent(h, server, "precommit-op-3", pluginMethodCodeActions, fixAll, nil)

	// Step 3: textDocument/formatting.
	req3 := kernel.awaitRequest(t, h, 3)
	if req3.Operation != pluginSemanticFormatting || req3.URI != cleanDoc.sync.uri {
		t.Fatalf("step 3 request = %+v, want formatting on cleanDoc", req3)
	}
	formatted, _ := json.Marshal(map[string]any{
		"edits": []core.PluginTextEdit{{
			Range:   core.PluginDocumentRange{Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 0}, End: core.PluginDocumentPosition{Line: 0, UTF16Column: 7}},
			NewText: "formatted",
		}},
	})
	deliverPreCommitSemanticEvent(h, server, "precommit-op-4", pluginMethodFormatting, formatted, nil)

	h.awaitWithin(gitTimeout, "commit finished after pre-commit actions", func() bool {
		return !p.commit.busy && !p.commit.checking && gitRun(t, dir, "log", "-1", "--format=%s") == "feat: apply pre-commit edits"
	})

	if got := kernel.requestCount(); got != 4 {
		t.Fatalf("requestCount = %d, want 4 (partial.java must not be queried)", got)
	}
	if got := gitRun(t, dir, "show", "HEAD:Clean.java"); got != "formatted" {
		t.Fatalf("committed Clean.java = %q, want %q", got, "formatted")
	}
	if got := gitRun(t, dir, "show", "HEAD:Partial.java"); got != "staged" {
		t.Fatalf("committed Partial.java = %q, want %q (unstaged edits must not be staged)", got, "staged")
	}
	if disk, err := os.ReadFile(partialPath); err != nil || string(disk) != "staged\nunstaged\n" {
		t.Fatalf("partialPath on disk = %q (%v), want unstaged edits untouched", string(disk), err)
	}
}

func TestPreCommitAutomationActionFailureRespectsWarnVsBlock(t *testing.T) {
	dir := newTestRepository(t)
	filePath := filepath.Join(dir, "App.java")
	if err := os.WriteFile(filePath, []byte("code\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "App.java")

	kernel := newPreCommitSemanticKernel()
	h := newHarness(t, kernel)
	p := h.openCommit(dir)
	h.app.openFile(p, filePath)
	h.await("file open", func() bool { return p.docs.byPath(filePath) != nil })
	doc := p.docs.byPath(filePath)
	server := attachPreCommitLanguageServer(t, h, kernel, p, []*document{doc}, map[string]bool{
		featureFormatting: true,
	})

	h.app.settings.SkipCommitMessageChecks = true
	h.app.settings.CommitReformatCode = true
	h.app.settings.CommitBlockReformat = false
	h.app.post(func(*App) { p.commit.messageField.SetText("feat: reformat warning") })
	h.settle()

	h.sendNamed(h.app.text.Commit.Commit)
	_ = kernel.awaitRequest(t, h, 0)
	deliverPreCommitSemanticEvent(h, server, "precommit-op-1", pluginMethodFormatting, nil, json.RawMessage(`{"code":-32603,"message":"formatter crashed"}`))
	h.await("reformat failure modal", func() bool { return p.commit.checks != nil && !p.commit.busy })
	if p.commit.checks.blocked() || len(p.commit.checks.actions) != 1 || p.commit.checks.actions[0].reason != "formatter crashed" {
		t.Fatalf("checks = %+v", p.commit.checks)
	}
	if h.pageHit(h.shared("desktop.commitChecks.commitAnyway")).Disabled {
		t.Fatal("Commit Anyway disabled for non-blocking reformat error")
	}
	h.clickNamed(h.shared("desktop.commitChecks.cancel"))

	// Timeout with CommitBlockReformat = true fails closed.
	h.app.preCommitStepTimeout = 20 * time.Millisecond
	h.app.settings.CommitBlockReformat = true
	h.sendNamed(h.app.text.Commit.Commit)
	h.await("reformat timeout modal", func() bool { return p.commit.checks != nil && !p.commit.busy })
	if !p.commit.checks.blocked() || len(p.commit.checks.actions) != 1 || p.commit.checks.actions[0].reasonKind != actionReasonTimedOut {
		t.Fatalf("blocked timeout checks = %+v", p.commit.checks)
	}
	if !h.pageHit(h.shared("desktop.commitChecks.commitAnyway")).Disabled {
		t.Fatal("Commit Anyway enabled after blocking reformat timeout")
	}
}

func TestPreCommitRunConfigurationPassFailAndCancel(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(dir)
	h.stageAll(p)

	passScript, failScript := "echo precommit-ok\n", "echo precommit-fail\nexit 1\n"
	if runtime.GOOS == "windows" {
		passScript, failScript = "@echo precommit-ok\r\n", "@echo precommit-fail\r\n@exit /b 1\r\n"
	}
	passCfg := createPreCommitShellRunConfig(t, h, p, "PassCheck", passScript)
	failCfg := createPreCommitShellRunConfig(t, h, p, "FailCheck", failScript)

	// 1. Failing config in Warn mode opens modal with "Show in Run" and allows Commit Anyway.
	h.app.settings.SkipCommitMessageChecks = true
	h.app.settings.CommitRunTests = true
	h.app.settings.CommitRunConfigID = failCfg.ID
	h.app.settings.CommitBlockRunTests = false
	h.app.post(func(*App) { p.commit.messageField.SetText("feat: warn on run failure") })
	h.settle()
	h.sendNamed(h.app.text.Commit.Commit)
	h.awaitWithin(20*time.Second, "run failure modal", func() bool {
		return p.commit.checks != nil && !p.commit.checking && !p.commit.busy
	})
	if p.commit.checks.run == nil || p.commit.checks.blocked() || p.commit.checks.run.sessionID == "" {
		t.Fatalf("run failure = %+v", p.commit.checks.run)
	}
	if _, ok := h.findPageHit(h.shared("desktop.commitChecks.openRunWindow")); !ok {
		t.Fatal("missing Show in Run button in modal")
	}
	h.sendNamed(h.shared("desktop.commitChecks.commitAnyway"))
	h.awaitWithin(gitTimeout, "warn run commit finished", func() bool {
		return p.commit.checks == nil && !p.commit.busy && gitRun(t, dir, "log", "-1", "--format=%s") == "feat: warn on run failure"
	})

	// 2. Failing config in Block mode disables Commit Anyway.
	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "tracked.txt")
	h.app.post(func(a *App) { a.reloadGit(p) })
	h.await("tracked.txt staged", func() bool { return p.activeStagedCount() > 0 })
	h.app.settings.CommitBlockRunTests = true
	h.app.post(func(*App) { p.commit.messageField.SetText("feat: blocked run failure") })
	h.settle()
	h.sendNamed(h.app.text.Commit.Commit)
	h.awaitWithin(20*time.Second, "blocked run failure modal", func() bool {
		return p.commit.checks != nil && !p.commit.checking && !p.commit.busy
	})
	if !p.commit.checks.blocked() || !h.pageHit(h.shared("desktop.commitChecks.commitAnyway")).Disabled {
		t.Fatal("blocking run failure did not disable Commit Anyway")
	}
	h.clickNamed(h.shared("desktop.commitChecks.cancel"))

	// 3. Passing config commits directly without modal.
	h.app.settings.CommitRunConfigID = passCfg.ID
	h.app.post(func(*App) { p.commit.messageField.SetText("feat: pass precommit run") })
	h.settle()
	h.sendNamed(h.app.text.Commit.Commit)
	h.awaitWithin(20*time.Second, "passing run commit finished", func() bool {
		return !p.commit.checking && !p.commit.busy && gitRun(t, dir, "log", "-1", "--format=%s") == "feat: pass precommit run"
	})
	if p.commit.checks != nil {
		t.Fatalf("passing run unexpectedly opened modal: %+v", p.commit.checks)
	}

	// 4. Cancelling an in-flight run stops the operation and resets checking state cleanly.
	blockingDir := newTestRepository(t)
	blockingKernel := &preCommitBlockingRunKernel{
		Client:   core.NewClient(),
		planning: make(chan struct{}, 2),
	}
	hCancel := newHarness(t, blockingKernel)
	pCancel := hCancel.openCommit(blockingDir)
	hCancel.stageAll(pCancel)
	cfgCancel := createPreCommitShellRunConfig(t, hCancel, pCancel, "SlowCheck", passScript)
	hCancel.app.settings.SkipCommitMessageChecks = true
	hCancel.app.settings.CommitRunTests = true
	hCancel.app.settings.CommitRunConfigID = cfgCancel.ID
	hCancel.app.settings.CommitBlockRunTests = true
	hCancel.app.post(func(*App) { pCancel.commit.messageField.SetText("feat: cancel in-flight run") })
	hCancel.settle()
	hCancel.sendNamed(hCancel.app.text.Commit.Commit)

	ctxWait, cancelWait := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelWait()
	select {
	case <-blockingKernel.planning:
	case <-ctxWait.Done():
		t.Fatal("timed out waiting for pre-commit run preparation to start")
	}
	hCancel.app.post(func(a *App) {
		a.cancelPreCommitChecks(&pCancel.commit.preCommitCheckState)
	})
	hCancel.await("cancelled pre-commit run settled", func() bool {
		return !pCancel.commit.checking && !pCancel.commit.busy && !pCancel.build.active()
	})
	if pCancel.commit.checks != nil || gitRun(t, blockingDir, "log", "-1", "--format=%s") != "initial" {
		t.Fatal("cancelled run opened modal or committed")
	}
}

func TestPreCommitVcsProviderBlockingAndAutomation(t *testing.T) {
	kernel := newPreCommitSemanticKernel()
	h2 := newVcsSemanticHarness(t, kernel)
	p2, view2, state2 := openVcsDisabledTarget(t, h2)
	if err := h2.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h2.settle()
	var wc2 string
	for _, candidate := range p2.vcs.detection.Roots {
		if candidate.ID == view2.root {
			wc2 = candidate.Path
		}
	}
	main2 := filepath.Join(wc2, "src", "main.txt")
	h2.app.openFile(p2, main2)
	h2.await("vcs2 main.txt open", func() bool { return p2.docs.byPath(main2) != nil })
	doc2 := p2.docs.byPath(main2)
	server2 := attachPreCommitLanguageServer(t, h2, nil, p2, []*document{doc2}, map[string]bool{
		featureFormatting: true,
	})

	h2.app.settings.SkipCommitMessageChecks = false
	h2.app.settings.CommitBlockMessage = true
	h2.app.settings.CommitReformatCode = true
	longDraft := strings.Repeat("x", 73)
	h2.app.post(func(*App) { view2.message.SetText(longDraft) })
	h2.settle()
	h2.click(center(h2.vcsCommitButton("notes.txt")))

	req := kernel.awaitRequest(t, h2, 0)
	if req.Operation != pluginSemanticFormatting || req.URI != doc2.sync.uri {
		t.Fatalf("vcs pre-commit format request = %+v", req)
	}
	formatted, _ := json.Marshal(map[string]any{
		"edits": []core.PluginTextEdit{{
			Range:   core.PluginDocumentRange{Start: core.PluginDocumentPosition{Line: 0, UTF16Column: 0}, End: core.PluginDocumentPosition{Line: 0, UTF16Column: 9}},
			NewText: "formatted",
		}},
	})
	deliverPreCommitSemanticEvent(h2, server2, "precommit-op-1", pluginMethodFormatting, formatted, nil)

	h2.await("vcs blocked modal after format", func() bool {
		return view2.checks != nil && !view2.checking
	})
	if disk, err := os.ReadFile(main2); err != nil || !strings.HasPrefix(string(disk), "formatted") {
		t.Fatalf("vcs main2 disk = %q (%v), want formatted content saved", string(disk), err)
	}
	if !view2.checks.blocked() || !h2.pageHit(h2.shared("desktop.commitChecks.commitAnyway")).Disabled {
		t.Fatal("vcs blocking check did not disable Commit Anyway")
	}
	if _, err := os.Stat(filepath.Join(wc2, ".fakevcs", "checkin.json")); err == nil {
		t.Fatal("vcs checkin ran despite blocking check")
	}

	// Cancel, shorten commit message, and verify checkin completes without modal.
	h2.clickNamed(h2.shared("desktop.commitChecks.cancel"))
	h2.app.settings.CommitReformatCode = false
	h2.app.post(func(*App) { view2.message.SetText("fix: short message") })
	h2.settle()
	h2.click(center(h2.vcsCommitButton("notes.txt")))
	awaitStateWithin(t, h2, 20*time.Second, "vcs checkin completed", func() bool {
		return view2.busy == "" && state2.change("src/main.txt") == nil
	})
	got := readVcsFixtureRequest(t, wc2, "checkin.json")
	if got.Message != "fix: short message" || !slices.Equal(got.Paths, []string{"src/gone.txt", "src/main.txt"}) {
		t.Fatalf("checkin = %+v", got)
	}
}
