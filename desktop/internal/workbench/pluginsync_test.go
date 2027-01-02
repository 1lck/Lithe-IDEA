package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// newHarnessWithEmptyPluginService installs an isolated plugin stack before any
// project work can read it on a background goroutine.
func newHarnessWithEmptyPluginService(t *testing.T) *harness {
	t.Helper()
	pluginRoot := t.TempDir()
	kernel := &testKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	service, err := pluginservice.Open(kernel, h.store, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	return h
}

// openSyncDocument opens one real file through the workbench action and returns
// its document, without requiring a language server.
func openSyncDocument(t *testing.T, h *harness, root, name string) (*project, *document) {
	t.Helper()
	return openSyncDocumentText(t, h, root, name, "one\n")
}

// openSyncDocumentText opens name, a file holding text, in the project at root.
func openSyncDocumentText(t *testing.T, h *harness, root, name, text string) (*project, *document) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openFileAt(h.app.project, path, 1)
	h.settle()
	p := h.app.project
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("the document did not open")
	}
	return p, d
}

func TestDocumentSyncDropsSupersededResult(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p, d := openSyncDocument(t, h, h.app.project.root, "A.java")
	d.sync.opened, d.sync.running = true, true
	d.sync.generation = 2

	// A result from the previous generation is ignored and leaves the current
	// state, including its in-flight flag, for the newer work.
	h.app.finishDocumentChange(p, d, 1, 0, nil, nil)
	if !d.sync.opened || !d.sync.running || d.sync.generation != 2 {
		t.Fatalf("a superseded result changed the state: %+v", d.sync)
	}

	// A result for another project is ignored as well.
	h.app.finishDocumentChange(&project{root: t.TempDir()}, d, 2, 0, nil, nil)
	if !d.sync.opened || !d.sync.running {
		t.Fatalf("a result for another project changed the state: %+v", d.sync)
	}
}

func TestReleasePluginDocumentsInvalidatesOnlyThatPlugin(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	_, first := openSyncDocument(t, h, h.app.project.root, "A.java")
	_, second := openSyncDocument(t, h, h.app.project.root, "B.java")
	first.sync.opened, first.sync.pluginID, first.sync.uri = true, "java", "file:///A.java"
	second.sync.opened, second.sync.pluginID, second.sync.uri = true, "other", "file:///B.java"

	h.app.releasePluginDocuments("java")
	if first.sync.opened || first.sync.pluginID != "" || first.sync.uri != "" {
		t.Fatalf("the released document kept its sync: %+v", first.sync)
	}
	if !second.sync.opened || second.sync.pluginID != "other" {
		t.Fatalf("another plugin's document was released: %+v", second.sync)
	}
}

func TestDocumentSyncResetInvalidatesInFlightWork(t *testing.T) {
	var sync documentSync
	sync.opened, sync.running, sync.uri, sync.pluginID = true, true, "file:///A.java", "java"
	sync.saveAfterReload = true
	generation := sync.generation
	sync.reset()
	if sync.opened || sync.running || sync.saveAfterReload || sync.uri != "" || sync.pluginID != "" {
		t.Fatalf("reset state = %+v", sync)
	}
	if sync.generation == generation {
		t.Fatal("reset did not invalidate the previous generation")
	}
}

type closeRecordKernel struct {
	closed []string
}

func (k *closeRecordKernel) SyncPluginDocument(_ context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	return core.PluginDocumentSync{URI: request.URI, DocumentVersion: 1, Changed: true}, nil
}

func (k *closeRecordKernel) SavePluginDocument(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (k *closeRecordKernel) ClosePluginDocument(_ context.Context, _, uri string) error {
	k.closed = append(k.closed, uri)
	return nil
}

func (k *closeRecordKernel) NotifyPluginWorkspaceFilesChanged(context.Context, string, []core.PluginWorkspaceFileChange) error {
	return nil
}

func TestLateOpenClosesDocumentItOpened(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p, d := openSyncDocument(t, h, h.app.project.root, "A.java")
	kernel := &closeRecordKernel{}
	tracker := pluginlsp.New(kernel, "session-1")
	if _, err := tracker.Open(context.Background(), pluginlsp.Document{URI: "file:///late.java", LanguageID: "java", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	server := &pluginServer{session: &pluginservice.LanguageSession{PluginID: "java", Documents: tracker}, cancel: func() {}}
	h.app.pluginServers = map[string]*pluginServer{"java": server}
	// The document was closed while Open was in flight: the generation no
	// longer matches, so the successful Open must be undone.
	d.sync.generation = 2
	h.app.finishDocumentOpen(p, d, server, "java", 1, 0, "file:///late.java", nil, nil)
	h.settle()
	if len(kernel.closed) != 1 || kernel.closed[0] != "file:///late.java" {
		t.Fatalf("closed = %v, want the late document closed", kernel.closed)
	}
}

func TestReleasePluginInvalidatesOpeningDocument(t *testing.T) {
	h := newHarnessWithEmptyPluginService(t)
	h.open(t.TempDir())
	p, d := openSyncDocument(t, h, h.app.project.root, "A.java")
	d.languageID = "java"
	tracker := pluginlsp.New(&closeRecordKernel{}, "opening-session")
	server := &pluginServer{session: &pluginservice.LanguageSession{PluginID: "java", Documents: tracker}, cancel: func() {}}
	h.app.pluginServers = map[string]*pluginServer{"java": server}
	h.app.pluginServerLanguages = map[string]string{"java": "java"}
	defer func() {
		h.app.pluginServers = nil
		h.app.pluginServerLanguages = nil
	}()
	h.app.startDocumentSync(p, d)
	// The window releases the plugin before applying the background Open result.
	// No sleeps: the window queue is only drained below.
	h.app.releasePluginDocuments("java")
	h.settle()
	if d.sync.opened || d.sync.running {
		t.Fatal("a late Open restored synchronization for the released plugin")
	}
}

// Providers may serve any language. Preserve the document's URI verbatim so
// subsequent definitions refer to the same identity that supplied its text.
func TestVirtualDocumentPreservesLanguageAndSyncURI(t *testing.T) {
	h := newHarnessWithEmptyPluginService(t)
	root, _ := openNote(t, h, "x")
	uri := "dependency-source://library/Widget.go?revision=one%2Ftwo"
	_, err := callOnWindow(h, "virtual language document", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, (pluginWorkbench{app: h.app}).OpenVirtualDocument(ctx, root, pluginservice.VirtualDocument{URI: uri, Name: "Widget.go", Text: "package dependency\ntype Widget struct{}\n"})
	})
	if err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	d := p.docs.byPath(uri)
	if d == nil || d.languageID != "go" {
		t.Fatal("virtual source did not retain its Go language")
	}
	capture := &virtualSyncKernel{request: make(chan core.PluginDocumentSyncRequest, 1)}
	tracker := pluginlsp.New(capture, "virtual-session")
	h.app.pluginServers = map[string]*pluginServer{"dependency": {session: &pluginservice.LanguageSession{PluginID: "dependency", Documents: tracker}, cancel: func() {}}}
	h.app.pluginServerLanguages = map[string]string{"go": "dependency"}
	defer func() { h.app.pluginServers = nil; h.app.pluginServerLanguages = nil }()
	h.app.startDocumentSync(p, d)
	awaitStateWithin(t, h, 3*time.Second, "virtual synchronization", func() bool { return !d.sync.running })
	if !d.sync.opened || d.sync.uri != uri {
		t.Fatalf("virtual sync lost identity: %+v", d.sync)
	}
	select {
	case got := <-capture.request:
		if got.URI != uri || got.LanguageID != "go" {
			t.Fatalf("sync request = %+v", got)
		}
	default:
		t.Fatal("virtual source was not synchronized")
	}
}

type virtualSyncKernel struct {
	closeRecordKernel
	request chan core.PluginDocumentSyncRequest
}

func (k *virtualSyncKernel) SyncPluginDocument(_ context.Context, r core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	select {
	case k.request <- r:
	default:
		return core.PluginDocumentSync{}, errors.New("unexpected duplicate virtual sync")
	}
	return core.PluginDocumentSync{URI: r.URI, DocumentVersion: 1, Changed: true}, nil
}

type syncErrorTestKernel struct {
	mu            sync.Mutex
	openErr       error
	openText      string
	changes       []core.PluginTextChange
	changeErr     error
	saveErr       error
	calls         []string
	closeErr      error
	waitCtx       bool
	openStarted   chan struct{}
	changeStarted chan struct{}
	saveStarted   chan struct{}
	closeStarted  chan struct{}
	unblock       chan struct{}
	release       func()
	saveReady     func() bool
}

func signalSyncStep(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (k *syncErrorTestKernel) awaitCancelIfConfigured(ctx context.Context) {
	k.mu.Lock()
	waitCtx := k.waitCtx
	unblock := k.unblock
	k.mu.Unlock()
	if waitCtx {
		select {
		case <-ctx.Done():
		case <-unblock:
		}
	}
}

func (k *syncErrorTestKernel) SyncPluginDocument(ctx context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	if len(request.ContentChanges) == 0 {
		signalSyncStep(k.openStarted)
		k.awaitCancelIfConfigured(ctx)
		k.mu.Lock()
		k.openText = request.Text
		k.changes = nil
		err := k.openErr
		k.mu.Unlock()
		if err != nil {
			return core.PluginDocumentSync{}, err
		}
		return core.PluginDocumentSync{URI: request.URI, DocumentVersion: 1, Changed: true}, nil
	}
	signalSyncStep(k.changeStarted)
	k.awaitCancelIfConfigured(ctx)
	k.mu.Lock()
	k.calls = append(k.calls, "change")
	err := k.changeErr
	if err == nil {
		k.changes = append(k.changes, request.ContentChanges...)
	}
	k.mu.Unlock()
	if err != nil {
		return core.PluginDocumentSync{}, err
	}
	return core.PluginDocumentSync{URI: request.URI, DocumentVersion: 2, Changed: true}, nil
}

func (k *syncErrorTestKernel) SavePluginDocument(ctx context.Context, _, _, text string) (bool, error) {
	k.mu.Lock()
	k.calls = append(k.calls, "save "+text)
	k.mu.Unlock()
	signalSyncStep(k.saveStarted)
	k.awaitCancelIfConfigured(ctx)
	k.mu.Lock()
	err := k.saveErr
	k.mu.Unlock()
	if err != nil {
		return false, err
	}
	return k.saveReady(), nil
}

func (k *syncErrorTestKernel) ClosePluginDocument(ctx context.Context, _, _ string) error {
	signalSyncStep(k.closeStarted)
	k.awaitCancelIfConfigured(ctx)
	k.mu.Lock()
	err := k.closeErr
	k.mu.Unlock()
	return err
}

func (k *syncErrorTestKernel) NotifyPluginWorkspaceFilesChanged(context.Context, string, []core.PluginWorkspaceFileChange) error {
	return nil
}

func (k *syncErrorTestKernel) setWaitCtx(wait bool) {
	k.mu.Lock()
	k.waitCtx = wait
	k.mu.Unlock()
}

func newDocumentSyncFailureHarness(t *testing.T) (*harness, *project, *document, *pluginServer, *syncErrorTestKernel, *treeRecordingLog) {
	t.Helper()
	h := newHarnessWithEmptyPluginService(t)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	h.open(t.TempDir())
	p, d := openSyncDocument(t, h, h.app.project.root, "A.java")
	d.languageID = "java"
	sk := &syncErrorTestKernel{
		openStarted:   make(chan struct{}, 1),
		changeStarted: make(chan struct{}, 1),
		saveStarted:   make(chan struct{}, 1),
		closeStarted:  make(chan struct{}, 1),
		unblock:       make(chan struct{}),
	}
	sk.release = sync.OnceFunc(func() { close(sk.unblock) })
	t.Cleanup(sk.release)
	tracker := pluginlsp.New(sk, "sync-session")
	server := &pluginServer{
		project: p,
		session: &pluginservice.LanguageSession{PluginID: "java", Documents: tracker},
		cancel:  func() {},
	}
	sk.saveReady = server.isReady
	h.app.pluginServers = map[string]*pluginServer{"java": server}
	h.app.pluginServerLanguages = map[string]string{"java": "java"}
	t.Cleanup(func() {
		h.app.pluginServers = nil
		h.app.pluginServerLanguages = nil
	})
	return h, p, d, server, sk, logger
}

func openDocumentForSyncTest(t *testing.T) (*harness, *project, *document, *pluginServer, *syncErrorTestKernel) {
	t.Helper()
	h, p, d, server, sk := prepareReloadSyncTest(t)
	h.app.startDocumentSync(p, d)
	awaitStateWithin(t, h, 3*time.Second, "initial sync", func() bool {
		return d.sync.opened && !d.checking && !d.checkPending
	})
	return h, p, d, server, sk
}

func prepareReloadSyncTest(t *testing.T) (*harness, *project, *document, *pluginServer, *syncErrorTestKernel) {
	t.Helper()
	h, p, d, server, sk, _ := newDocumentSyncFailureHarness(t)
	h.app.settings.DisableAutoSave = true
	// Drive disk observations explicitly so native events cannot race a test read.
	if watch := p.docs.watches[p.root]; watch != nil {
		watch.close()
		delete(p.docs.watches, p.root)
	}
	return h, p, d, server, sk
}

func assertDocumentSyncCalls(t *testing.T, h *harness, sk *syncErrorTestKernel, want ...string) {
	t.Helper()
	// The Change callback may have started an asynchronous Save.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	h.settleWithin(ctx)
	sk.mu.Lock()
	defer sk.mu.Unlock()
	if !slices.Equal(sk.calls, want) {
		t.Fatalf("document notifications = %q, want %q", sk.calls, want)
	}
	// Reconstruct the server's buffer from the actual Open and Change
	// payloads. A matching Save argument alone cannot prove it caught up.
	if len(want) == 0 || !strings.HasPrefix(want[len(want)-1], "save ") {
		return
	}
	buf := rope.FromString(sk.openText)
	offset := func(p core.PluginDocumentPosition) int {
		t.Helper()
		at, err := editorview.OffsetOfSnapshot(buf, p.Line, p.UTF16Column)
		if err != nil {
			t.Fatalf("invalid change position %+v: %v", p, err)
		}
		return at
	}
	for _, change := range sk.changes {
		if r := change.Range; r != nil {
			buf = buf.Replace(offset(r.Start), offset(r.End), []byte(change.Text))
		} else {
			buf = rope.FromString(change.Text)
		}
	}
	if saved := strings.TrimPrefix(want[len(want)-1], "save "); buf.String() != saved {
		t.Fatalf("server saw %q after Change, Save received %q", buf.String(), saved)
	}
}

func TestDocumentSyncExternalReloadBeforeServerRegistration(t *testing.T) {
	for _, scenario := range []string{"latest", "local edit", "read failed", "close", "restart"} {
		t.Run(scenario, func(t *testing.T) {
			h, p, d, server, sk := prepareReloadSyncTest(t)
			a := h.app
			id := server.session.PluginID
			delete(a.pluginServers, id)
			delete(a.pluginServerLanguages, d.languageID)
			a.pluginServerStarting = map[string]bool{d.languageID: true}
			for _, text := range []string{"first", "latest"} {
				baseline := d.view.SavedSnapshot()
				content := editorview.PrepareAgainst(baseline, []byte(text))
				a.applyDocumentCheck(p, d, baseline, content, true, true, nil, []byte(text))
			}
			switch scenario {
			case "local edit":
				if err := d.view.ApplyEdits([]editorview.TextEdit{{Text: "local"}}); err != nil {
					t.Fatal(err)
				}
			case "read failed":
				a.applyDocumentCheck(p, d, d.view.SavedSnapshot(), editorview.Content{}, false, false, errors.New("read"), nil)
				// A successful retry with unchanged bytes must not revive the save.
				d.checkFailed = false
				a.applyDocumentCheck(p, d, d.view.SavedSnapshot(), editorview.Content{}, false, false, nil, nil)
			}

			delete(a.pluginServerStarting, d.languageID)
			a.pluginServerLanguages[d.languageID] = id
			register := func(s *pluginServer) {
				a.pluginServers[id] = s
				a.releasePluginDocuments(id)
				a.openDocumentsForPlugin(p, s, d.languageID)
			}
			register(server)
			if !d.sync.running {
				t.Fatal("registration did not start Open")
			}
			ready := core.BackendEvent{Type: "stateChanged", State: "ready"}
			// Replace or close before the window accepts the first Open.
			switch scenario {
			case "close":
				a.removeDocument(p, d)
				if p.docs.byPath(d.path) != nil {
					t.Fatal("document stayed open")
				}
			case "restart":
				old := server
				server = &pluginServer{
					project: p,
					session: &pluginservice.LanguageSession{PluginID: id, Documents: pluginlsp.New(sk, "replacement")},
					cancel:  func() {},
				}
				sk.saveReady = server.isReady
				register(server)
				old.forwardBuild(ready)
				a.recordPluginServerReady(old)
			}
			if scenario != "close" {
				awaitStateWithin(t, h, 3*time.Second, "registered Open", func() bool { return a.semanticDocumentReady(d) })
			}
			assertDocumentSyncCalls(t, h, sk)
			if scenario == "latest" && sk.openText != "latest" {
				t.Fatalf("Open text = %q, want latest", sk.openText)
			}
			server.forwardBuild(ready)
			a.recordPluginServerReady(server)
			a.recordPluginServerReady(server)
			if scenario == "latest" {
				assertDocumentSyncCalls(t, h, sk, "save latest")
			} else {
				assertDocumentSyncCalls(t, h, sk)
			}
		})
	}
}

func TestDocumentSyncExternalReloadSavesOnlyTheAcceptedRevision(t *testing.T) {
	for _, scenario := range []string{"reload", "superseded", "waiting for ready", "pending editor save", "local edit", "change failed", "conflict", "conflict cleared", "read failed"} {
		t.Run(scenario, func(t *testing.T) {
			h, p, d, server, sk := openDocumentForSyncTest(t)
			ready := core.BackendEvent{Type: "stateChanged", State: "ready"}
			if scenario != "waiting for ready" && scenario != "pending editor save" {
				server.forwardBuild(ready)
			}
			reload := func(text string) {
				baseline := d.view.SavedSnapshot()
				content := editorview.PrepareAgainst(baseline, []byte(text))
				h.app.applyDocumentCheck(p, d, baseline, content, true, true, nil, []byte(text))
			}
			var want []string
			switch scenario {
			case "pending editor save":
				reload("external")
				awaitDocumentState(t, h, func() bool { return !d.sync.running })
				assertDocumentSyncCalls(t, h, sk, "change")
				view := d.custom.view
				d.custom.view = &customEditorView{save: &customEditorSave{stop: func() {}}}
				if !d.dirty() || d.dirtySnapshot() {
					t.Fatal("pending save should protect the tab without changing the snapshot")
				}
				server.forwardBuild(ready)
				h.app.recordPluginServerReady(server)
				d.custom.view = view
				h.app.recordPluginServerReady(server)
				want = []string{"change", "save external"}
			case "waiting for ready":
				reload("first")
				awaitDocumentState(t, h, func() bool { return !d.sync.running })
				reload("latest")
				awaitDocumentState(t, h, func() bool { return !d.sync.running })
				assertDocumentSyncCalls(t, h, sk, "change", "change")
				server.forwardBuild(ready)
				h.app.recordPluginServerReady(server)
				h.app.recordPluginServerReady(server)
				want = []string{"change", "change", "save latest"}
			case "read failed":
				reload("external")
				h.app.applyDocumentCheck(p, d, d.view.SavedSnapshot(), editorview.Content{}, false, false, errors.New("read"), nil)
				want = []string{"change"}
			case "conflict":
				d.conflicted = true
				reload("conflicting")
				defer h.app.clearDocumentConflict(d)
			case "conflict cleared":
				reload("external")
				h.app.applyDocumentCheck(p, d, d.view.SavedSnapshot(), editorview.Content{}, false, false, os.ErrNotExist, nil)
				if !d.conflicted {
					t.Fatal("the deleted file did not enter conflict")
				}
				// Restoring identical bytes must not revive the invalidated save.
				h.app.applyDocumentCheck(p, d, d.view.SavedSnapshot(), editorview.Content{}, false, false, nil, nil)
				want = []string{"change"}
			case "change failed":
				sk.changeErr = errors.New("change failed")
				reload("failed")
				want = []string{"change"}
			case "local edit":
				reload("external")
				if err := d.view.ApplyEdits([]editorview.TextEdit{{Text: "local"}}); err != nil {
					t.Fatal(err)
				}
				want = []string{"change", "change"}
			default:
				reload("second\n")
				want = []string{"change", "save second\n"}
				if scenario == "superseded" {
					// No window turn has accepted the first change yet.
					reload("third\n")
					want = []string{"change", "change", "save third\n"}
				}
				// A second observation of the same disk snapshot is a no-op.
				h.app.applyDocumentCheck(p, d, d.view.SavedSnapshot(), editorview.Content{}, false, false, nil, nil)
			}
			awaitStateWithin(t, h, 3*time.Second, "reload sync result", func() bool { return !d.sync.running })
			assertDocumentSyncCalls(t, h, sk, want...)
		})
	}
}

func TestDocumentSyncExternalReloadReadFailureInvalidatesSaveDuringRetry(t *testing.T) {
	h, p, d, server, sk := openDocumentForSyncTest(t)
	server.forwardBuild(core.BackendEvent{Type: "stateChanged", State: "ready"})
	sk.setWaitCtx(true)
	read := h.app.documentReader
	defer func() { h.app.documentReader = read }()
	check := func(reader func(string) ([]byte, error)) {
		h.app.documentReader = reader
		d.checkPending = true
		h.app.scheduleDocumentChecks(p)
	}
	check(func(string) ([]byte, error) { return []byte("external"), nil })
	awaitValueWithin(t, h, 3*time.Second, sk.changeStarted, "reload Change")

	// Queue the retry before the failed check returns to the window. Its
	// scheduling clears checkFailed while Change is still in flight.
	check(func(string) ([]byte, error) { return nil, errors.New("read failed") })
	started, resume := make(chan struct{}, 1), make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	check(func(string) ([]byte, error) {
		signalSyncStep(started)
		select {
		case <-resume:
			return []byte("external"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	awaitValueWithin(t, h, 3*time.Second, started, "disk retry")
	sk.release()
	awaitStateWithin(t, h, 3*time.Second, "Change during retry", func() bool { return !d.sync.running })
	if !d.checking || ctx.Err() != nil {
		t.Fatal("the retry did not stay blocked until Change completed")
	}
	close(resume)
	awaitDocumentState(t, h, func() bool { return !d.checking && !d.checkPending })
	assertDocumentSyncCalls(t, h, sk, "change")
}

func TestDocumentSyncReportsNonCancelFailuresAndSuppressesCancellation(t *testing.T) {
	assertHasOp := func(t *testing.T, logger *treeRecordingLog, wantOp string) {
		t.Helper()
		events := loggedEvents(logger, backgroundFailedEvent)
		for _, event := range events {
			if event.Fields["operation"] == wantOp {
				return
			}
		}
		t.Fatalf("backgroundFailed events = %+v, want operation %q", events, wantOp)
	}
	assertNoDocSyncBackgroundFail := func(t *testing.T, logger *treeRecordingLog, op string) {
		t.Helper()
		for _, event := range loggedEvents(logger, backgroundFailedEvent) {
			if event.Fields["operation"] == op {
				t.Fatalf("unexpected backgroundFailed event for %s: %+v", op, event)
			}
		}
	}
	seedOpenDoc := func(t *testing.T, p *project, d *document, server *pluginServer) string {
		t.Helper()
		uri := "file://" + filepath.ToSlash(d.path)
		if _, err := server.session.Documents.Open(t.Context(), pluginlsp.Document{
			URI: uri, LanguageID: "java", Text: "one\n",
		}); err != nil {
			t.Fatal(err)
		}
		d.sync.opened, d.sync.pluginID, d.sync.uri = true, "java", uri
		return uri
	}

	t.Run("open-error", func(t *testing.T) {
		h, p, d, _, sk, logger := newDocumentSyncFailureHarness(t)
		sk.openErr = errors.New("open failed")
		h.app.startDocumentSync(p, d)
		awaitValueWithin(t, h, 3*time.Second, sk.openStarted, "open sync started")
		h.settle()
		if d.sync.opened || d.sync.running {
			t.Fatalf("unexpected sync state after open failure: %+v", d.sync)
		}
		assertHasOp(t, logger, "plugin_document_open")
	})

	t.Run("open-canceled", func(t *testing.T) {
		h, p, d, _, sk, logger := newDocumentSyncFailureHarness(t)
		sk.setWaitCtx(true)
		sk.openErr = errors.New("aborted after cancel")
		h.app.startDocumentSync(p, d)
		awaitValueWithin(t, h, 3*time.Second, sk.openStarted, "open sync started")
		p.cancel()
		h.settle()
		assertNoDocSyncBackgroundFail(t, logger, "plugin_document_open")
	})

	t.Run("change-error", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		seedOpenDoc(t, p, d, server)
		d.sync.full = true
		sk.changeErr = errors.New("change failed")
		h.app.startDocumentSync(p, d)
		awaitValueWithin(t, h, 3*time.Second, sk.changeStarted, "change sync started")
		h.settle()
		if d.sync.opened || d.sync.running {
			t.Fatalf("unexpected sync state after change failure: %+v", d.sync)
		}
		assertHasOp(t, logger, "plugin_document_change")
	})

	t.Run("change-canceled", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		seedOpenDoc(t, p, d, server)
		d.sync.full = true
		sk.setWaitCtx(true)
		sk.changeErr = errors.New("aborted after cancel")
		h.app.startDocumentSync(p, d)
		awaitValueWithin(t, h, 3*time.Second, sk.changeStarted, "change sync started")
		p.cancel()
		h.settle()
		assertNoDocSyncBackgroundFail(t, logger, "plugin_document_change")
	})

	t.Run("close-late-error", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		uri := seedOpenDoc(t, p, d, server)
		d.sync.generation++
		sk.closeErr = errors.New("late close failed")
		h.app.finishDocumentOpen(p, d, server, "java", d.sync.generation-1, 0, uri, nil, nil)
		awaitValueWithin(t, h, 3*time.Second, sk.closeStarted, "late close started")
		h.settle()
		assertHasOp(t, logger, "plugin_document_close_late")
	})

	t.Run("close-late-canceled", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		uri := seedOpenDoc(t, p, d, server)
		d.sync.generation++
		sk.closeErr = context.Canceled
		h.app.finishDocumentOpen(p, d, server, "java", d.sync.generation-1, 0, uri, nil, nil)
		awaitValueWithin(t, h, 3*time.Second, sk.closeStarted, "late close started")
		h.settle()
		assertNoDocSyncBackgroundFail(t, logger, "plugin_document_close_late")
	})

	t.Run("save-error", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		seedOpenDoc(t, p, d, server)
		sk.saveErr = errors.New("save failed")
		h.app.syncDocumentSaved(p, d, []byte("one\n"))
		awaitValueWithin(t, h, 3*time.Second, sk.saveStarted, "save sync started")
		h.settle()
		assertHasOp(t, logger, "plugin_document_save")
	})

	t.Run("save-canceled", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		seedOpenDoc(t, p, d, server)
		sk.setWaitCtx(true)
		sk.saveErr = errors.New("aborted after cancel")
		h.app.syncDocumentSaved(p, d, []byte("one\n"))
		awaitValueWithin(t, h, 3*time.Second, sk.saveStarted, "save sync started")
		p.cancel()
		h.settle()
		assertNoDocSyncBackgroundFail(t, logger, "plugin_document_save")
	})

	t.Run("close-error", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		seedOpenDoc(t, p, d, server)
		sk.closeErr = errors.New("close failed")
		h.app.closeDocumentInSession(p, d)
		awaitValueWithin(t, h, 3*time.Second, sk.closeStarted, "close sync started")
		h.settle()
		assertHasOp(t, logger, "plugin_document_close")
	})

	t.Run("close-canceled", func(t *testing.T) {
		h, p, d, server, sk, logger := newDocumentSyncFailureHarness(t)
		seedOpenDoc(t, p, d, server)
		sk.setWaitCtx(true)
		sk.closeErr = errors.New("aborted after cancel")
		h.app.closeDocumentInSession(p, d)
		awaitValueWithin(t, h, 3*time.Second, sk.closeStarted, "close sync started")
		p.cancel()
		h.settle()
		assertNoDocSyncBackgroundFail(t, logger, "plugin_document_close")
	})
}
