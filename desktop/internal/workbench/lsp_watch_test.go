package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

type watchRecordKernel struct {
	mu       sync.Mutex
	watched  [][]core.PluginWorkspaceFileChange
	watchErr error
	onWatch  func(ctx context.Context, changes []core.PluginWorkspaceFileChange) error
}

func newWatchRecordKernel() *watchRecordKernel {
	return &watchRecordKernel{}
}

func (k *watchRecordKernel) SyncPluginDocument(_ context.Context, req core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	return core.PluginDocumentSync{URI: req.URI, DocumentVersion: 1, Changed: true}, nil
}

func (k *watchRecordKernel) SavePluginDocument(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (k *watchRecordKernel) ClosePluginDocument(context.Context, string, string) error { return nil }

func (k *watchRecordKernel) NotifyPluginWorkspaceFilesChanged(ctx context.Context, _ string, changes []core.PluginWorkspaceFileChange) error {
	k.mu.Lock()
	hook := k.onWatch
	err := k.watchErr
	k.watched = append(k.watched, append([]core.PluginWorkspaceFileChange(nil), changes...))
	k.mu.Unlock()
	if hook != nil {
		return hook(ctx, changes)
	}
	return err
}

func (k *watchRecordKernel) snapshotWatched() [][]core.PluginWorkspaceFileChange {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([][]core.PluginWorkspaceFileChange, len(k.watched))
	for i, b := range k.watched {
		out[i] = append([]core.PluginWorkspaceFileChange(nil), b...)
	}
	return out
}

type failingFilterKernel struct {
	*testKernel
	mu  sync.Mutex
	err error
}

func (k *failingFilterKernel) FilterWorkspaceChanges(ctx context.Context, paths []string) ([]string, error) {
	k.mu.Lock()
	err := k.err
	k.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return k.testKernel.FilterWorkspaceChanges(ctx, paths)
}

func seedPluginServer(h *harness, p *project, pluginID, langID string, k pluginlsp.Kernel) *pluginServer {
	tracker := pluginlsp.New(k, "session-"+pluginID)
	server := &pluginServer{
		project: p,
		session: &pluginservice.LanguageSession{
			PluginID:   pluginID,
			LanguageID: langID,
			Documents:  tracker,
		},
		cancel: func() {},
		done:   make(chan struct{}),
	}
	close(server.done)
	h.app.pluginServerMu.Lock()
	if h.app.pluginServers == nil {
		h.app.pluginServers = make(map[string]*pluginServer)
	}
	if h.app.pluginServerLanguages == nil {
		h.app.pluginServerLanguages = make(map[string]string)
	}
	h.app.pluginServers[pluginID] = server
	h.app.pluginServerLanguages[langID] = pluginID
	h.app.pluginServerMu.Unlock()
	return server
}

func TestLSPWorkspaceWatchAttachesAndDetachesWithLanguageServers(t *testing.T) {
	h := newHarnessWithEmptyPluginService(t)
	h.open(t.TempDir())
	p := h.app.project

	rk := newWatchRecordKernel()
	seedPluginServer(h, p, "dev.lithe.test.java", "java", rk)
	h.app.syncLSPWorkspaceWatch(p)
	t.Cleanup(func() { h.app.stopAllPluginServers() })

	if !p.lspWatch.watchAttached || p.search.watch == nil {
		t.Fatalf("expected lspWatch attached with shared watch: attached=%v watch=%v", p.lspWatch.watchAttached, p.search.watch)
	}
	shared := p.search.watch

	// Detaching other consumers must keep the shared watch alive while LSP is attached.
	h.app.cancelProjectSearch(p)
	h.app.detachTreeRecursiveWatch(p)
	h.app.detachBuildMarkerWatch(p)
	h.app.closeEverywhere(p)
	if p.search.watch != shared || !p.lspWatch.watchAttached {
		t.Fatalf("detaching other consumers dropped shared LSP watch: watch=%v attached=%v", p.search.watch, p.lspWatch.watchAttached)
	}

	// Stopping the last language server detaches lspWatch and releases the shared watch.
	h.app.stopPluginServer("dev.lithe.test.java")
	h.settle()
	if p.lspWatch.watchAttached || p.search.watch != nil {
		t.Fatalf("expected lspWatch detached and shared watch closed: attached=%v watch=%v", p.lspWatch.watchAttached, p.search.watch)
	}
}

func TestLSPWorkspaceWatchForwardsExternalChangesAndExcludesOpenDocuments(t *testing.T) {
	t.Run("classifies files, skips dirs and hidden paths, excludes only owning server", func(t *testing.T) {
		h := newHarnessWithEmptyPluginService(t)
		root := t.TempDir()
		// Populate the fixture before either the shared or per-directory watches can
		// forward setup writes as an extra batch alongside the synthetic changes.
		dirPath := filepath.Join(root, "pkg")
		if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, ".worktrees", "copy"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dirPath, 0o700); err != nil {
			t.Fatal(err)
		}
		pomPath := filepath.Join(root, "pom.xml")
		javaPath := filepath.Join(dirPath, "Main.java")
		if err := os.WriteFile(pomPath, []byte("<project/>"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(javaPath, []byte("class Main {}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".git", "index"), []byte("idx"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".worktrees", "copy", "generated.java"), []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}

		h.open(root)
		p := h.app.project
		replaceSearchWatchForTest(p, &documentWatch{})
		javaKernel := newWatchRecordKernel()
		xmlKernel := newWatchRecordKernel()
		seedPluginServer(h, p, "dev.lithe.test.java", "java", javaKernel)
		seedPluginServer(h, p, "dev.lithe.test.xml", "xml", xmlKernel)
		h.app.syncLSPWorkspaceWatch(p)
		t.Cleanup(func() {
			h.app.detachBuildMarkerWatch(p)
			h.app.stopAllPluginServers()
		})

		// Open pom.xml under the XML server only.
		h.app.openFileAt(p, pomPath, 1)
		h.settle()
		doc := p.docs.byPath(pomPath)
		if doc == nil {
			t.Fatal("pom.xml did not open")
		}
		doc.languageID = "xml"
		doc.sync.pluginID = "dev.lithe.test.xml"
		doc.sync.opened = true

		// Deliver changed file, directory, deleted file, and Core built-in hidden paths.
		h.app.applyLSPWorkspaceWatch(p, true, true, nil, app.DirectoryChanges{
			Names: []string{
				"pom.xml",
				"pkg",
				"pkg/Main.java",
				"pkg/Deleted.java",
				".git/index",
				".worktrees/copy/generated.java",
			},
		})
		awaitStateWithinDiag(t, h, 3*time.Second, "both LSP servers notified", func() bool {
			return !p.lspWatch.running && len(javaKernel.snapshotWatched()) == 1 && len(xmlKernel.snapshotWatched()) == 1
		}, func() string {
			return fmt.Sprintf("attached=%v running=%v pending=%v java=%+v xml=%+v",
				p.lspWatch.watchAttached, p.lspWatch.running, p.lspWatch.pending,
				javaKernel.snapshotWatched(), xmlKernel.snapshotWatched())
		})

		wantJava := []core.PluginWorkspaceFileChange{
			{Path: pomPath, Kind: core.PluginWorkspaceFileChanged},
			{Path: javaPath, Kind: core.PluginWorkspaceFileChanged},
			{Path: filepath.Join(dirPath, "Deleted.java"), Kind: core.PluginWorkspaceFileDeleted},
		}
		if got := javaKernel.snapshotWatched()[0]; !reflect.DeepEqual(got, wantJava) {
			t.Fatalf("java server changes = %+v, want %+v", got, wantJava)
		}

		// XML server owns pom.xml, so pom.xml is excluded there while other files still arrive.
		wantXML := []core.PluginWorkspaceFileChange{
			{Path: javaPath, Kind: core.PluginWorkspaceFileChanged},
			{Path: filepath.Join(dirPath, "Deleted.java"), Kind: core.PluginWorkspaceFileDeleted},
		}
		if got := xmlKernel.snapshotWatched()[0]; !reflect.DeepEqual(got, wantXML) {
			t.Fatalf("xml server changes = %+v, want %+v", got, wantXML)
		}
	})

	t.Run("coalesces bursts and logs overflow at pending cap", func(t *testing.T) {
		h := newHarnessWithEmptyPluginService(t)
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		root := t.TempDir()
		h.open(root)
		p := h.app.project

		gate := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce sync.Once
		closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
		t.Cleanup(closeRelease)
		rk := newWatchRecordKernel()
		rk.onWatch = func(_ context.Context, _ []core.PluginWorkspaceFileChange) error {
			select {
			case gate <- struct{}{}:
			default:
			}
			<-release
			return nil
		}
		replaceSearchWatchForTest(p, &documentWatch{})
		seedPluginServer(h, p, "dev.lithe.test.java", "java", rk)
		h.app.syncLSPWorkspaceWatch(p)
		t.Cleanup(func() {
			h.app.detachBuildMarkerWatch(p)
			h.app.stopAllPluginServers()
		})

		// Start first batch and wait until it blocks inside the kernel call.
		h.app.applyLSPWorkspaceWatch(p, true, true, nil, app.DirectoryChanges{Names: []string{"first.java"}})
		awaitValueWithin(t, h, 3*time.Second, gate, "first watch batch started")

		// Push more than lspWorkspaceWatchPendingCap names while the first batch is running.
		burst := make([]string, lspWorkspaceWatchPendingCap+20)
		for i := range burst {
			burst[i] = fmt.Sprintf("gen/File%04d.java", i)
		}
		h.app.applyLSPWorkspaceWatch(p, false, true, nil, app.DirectoryChanges{Names: burst})
		closeRelease()
		awaitStateWithin(t, h, 3*time.Second, "watch queue drained", func() bool {
			return !p.lspWatch.running && len(p.lspWatch.pending) == 0 && len(rk.snapshotWatched()) == 2
		})

		foundOverflow := false
		for _, ev := range loggedEvents(logger, backgroundFailedEvent) {
			if ev.Fields["operation"] == "lsp_workspace_watch_overflow" {
				foundOverflow = true
				break
			}
		}
		if !foundOverflow {
			t.Fatalf("expected lsp_workspace_watch_overflow event, got %+v", loggedEvents(logger, backgroundFailedEvent))
		}
		if got := len(rk.snapshotWatched()[1]); got > lspWorkspaceWatchPendingCap {
			t.Fatalf("second batch exceeded pending cap: got %d > %d", got, lspWorkspaceWatchPendingCap)
		}
	})

	t.Run("logs filter, deadline, and notification errors while exempting canceled and retired sessions", func(t *testing.T) {
		// 1. Filter failure is logged and fails closed.
		fk := &failingFilterKernel{testKernel: &testKernel{Client: core.NewClient()}, err: errors.New("filter exploded")}
		h := newHarness(t, fk)
		service, err := pluginservice.Open(fk.Client, h.store, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		h.app.plugins = service
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		h.open(t.TempDir())
		p := h.app.project

		replaceSearchWatchForTest(p, &documentWatch{})
		rk := newWatchRecordKernel()
		seedPluginServer(h, p, "dev.lithe.test.java", "java", rk)
		h.app.syncLSPWorkspaceWatch(p)
		t.Cleanup(func() {
			h.app.detachBuildMarkerWatch(p)
			h.app.stopAllPluginServers()
		})

		h.app.applyLSPWorkspaceWatch(p, true, true, nil, app.DirectoryChanges{Names: []string{"A.java"}})
		awaitStateWithin(t, h, 3*time.Second, "filter failure finished", func() bool { return !p.lspWatch.running })
		if len(rk.snapshotWatched()) != 0 {
			t.Fatalf("filter error should fail closed, got %+v", rk.snapshotWatched())
		}
		assertBackgroundFailedOp(t, logger, "lsp_workspace_watch_filter", true)

		// 2. Notification DeadlineExceeded is NOT exempted as cancellation.
		fk.mu.Lock()
		fk.err = nil
		fk.mu.Unlock()
		rk.mu.Lock()
		rk.watchErr = context.DeadlineExceeded
		rk.mu.Unlock()
		h.app.applyLSPWorkspaceWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{"B.java"}})
		awaitStateWithin(t, h, 3*time.Second, "deadline failure finished", func() bool { return !p.lspWatch.running })
		assertBackgroundFailedOp(t, logger, "lsp_workspace_files_changed", true)

		// 3. Pure context.Canceled is exempted.
		logger2 := &treeRecordingLog{}
		h.app.logSink = logger2
		rk.mu.Lock()
		rk.watchErr = context.Canceled
		rk.mu.Unlock()
		h.app.applyLSPWorkspaceWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{"C.java"}})
		awaitStateWithin(t, h, 3*time.Second, "cancel finished", func() bool { return !p.lspWatch.running })
		assertBackgroundFailedOp(t, logger2, "lsp_workspace_files_changed", false)

		// 4. Error from a server retired while the notification was in flight is exempted.
		logger3 := &treeRecordingLog{}
		h.app.logSink = logger3
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce sync.Once
		closeRelease := func() { releaseOnce.Do(func() { close(release) }) }
		t.Cleanup(closeRelease)
		rk.mu.Lock()
		rk.onWatch = func(_ context.Context, _ []core.PluginWorkspaceFileChange) error {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			return &core.Error{Code: core.CodeInvalidRequest, Message: "session stopped"}
		}
		rk.mu.Unlock()
		h.app.applyLSPWorkspaceWatch(p, false, true, nil, app.DirectoryChanges{Names: []string{"D.java"}})
		awaitValueWithin(t, h, 3*time.Second, entered, "retired server notification started")
		// Replace the server without closing the project so generation stays active.
		h.app.pluginServerMu.Lock()
		delete(h.app.pluginServers, "dev.lithe.test.java")
		h.app.pluginServerMu.Unlock()
		closeRelease()
		awaitStateWithin(t, h, 3*time.Second, "retired server finished", func() bool { return !p.lspWatch.running })
		assertBackgroundFailedOp(t, logger3, "lsp_workspace_files_changed", false)
	})

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		t.Run("logs stat error without leaking local path", func(t *testing.T) {
			h := newHarnessWithEmptyPluginService(t)
			logger := &treeRecordingLog{}
			h.app.logSink = logger
			t.Cleanup(func() { h.app.logSink = nil })
			root := t.TempDir()
			locked := filepath.Join(root, "locked")
			if err := os.MkdirAll(locked, 0o700); err != nil {
				t.Fatal(err)
			}
			secretFile := filepath.Join(locked, "Secret.java")
			if err := os.WriteFile(secretFile, []byte("class Secret {}"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(locked, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				// Restore permissions so TempDir cleanup succeeds.
				if err := os.Chmod(locked, 0o700); err != nil {
					t.Errorf("restore dir perms: %v", err)
				}
			})

			h.open(root)
			p := h.app.project
			replaceSearchWatchForTest(p, &documentWatch{})
			rk := newWatchRecordKernel()
			seedPluginServer(h, p, "dev.lithe.test.java", "java", rk)
			h.app.syncLSPWorkspaceWatch(p)
			t.Cleanup(func() {
				h.app.detachBuildMarkerWatch(p)
				h.app.stopAllPluginServers()
			})

			h.app.applyLSPWorkspaceWatch(p, true, true, nil, app.DirectoryChanges{Names: []string{"locked/Secret.java"}})
			awaitStateWithin(t, h, 3*time.Second, "stat failure finished", func() bool { return !p.lspWatch.running })
			assertBackgroundFailedOp(t, logger, "lsp_workspace_watch_stat", true)
			for _, ev := range loggedEvents(logger, backgroundFailedEvent) {
				if ev.Fields["operation"] == "lsp_workspace_watch_stat" {
					if raw, err := json.Marshal(ev.Fields); err == nil && strings.Contains(string(raw), root) {
						t.Fatalf("stat log leaked workspace path %q: %s", root, raw)
					}
				}
			}
		})
	}
}

func assertBackgroundFailedOp(t *testing.T, logger *treeRecordingLog, wantOp string, wantPresent bool) {
	t.Helper()
	events := loggedEvents(logger, backgroundFailedEvent)
	found := false
	for _, ev := range events {
		if ev.Fields["operation"] == wantOp {
			found = true
			break
		}
	}
	if found != wantPresent {
		t.Fatalf("backgroundFailed operation %q present=%v, want %v (events=%+v)", wantOp, found, wantPresent, events)
	}
}

func TestLSPWorkspaceWatchAndBuildMarkerWatchHandleRegistrationFailureTogether(t *testing.T) {
	t.Run("both attached reports build_marker_watch once and allows retry", func(t *testing.T) {
		h := newHarnessWithEmptyPluginService(t)
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		h.open(t.TempDir())
		p := h.app.project

		p.search.watchAttached = false
		p.everywhere.watchAttached = false
		p.tree.recursiveWatch = false
		p.build.watchAttached = true
		p.lspWatch.watchAttached = true
		replaceSearchWatchForTest(p, &documentWatch{})
		rk := newWatchRecordKernel()
		seedPluginServer(h, p, "dev.lithe.test.java", "java", rk)
		t.Cleanup(func() {
			h.app.detachBuildMarkerWatch(p)
			h.app.stopAllPluginServers()
		})

		regErr := errors.New("watch limit reached")
		h.app.applyBuildMarkerWatch(p, true, false, regErr, app.DirectoryChanges{})
		h.app.applyLSPWorkspaceWatch(p, true, false, regErr, app.DirectoryChanges{})

		events := loggedEvents(logger, backgroundFailedEvent)
		if len(events) != 1 || events[0].Fields["operation"] != "build_marker_watch" {
			t.Fatalf("backgroundFailed events = %+v, want single build_marker_watch event", events)
		}
		if p.search.watch != nil || p.build.watchReady || p.lspWatch.watchReady {
			t.Fatalf("failed watch slot not cleared: watch=%v buildReady=%v lspReady=%v",
				p.search.watch, p.build.watchReady, p.lspWatch.watchReady)
		}

		// A subsequent sync retries watch registration rather than stalling on a dead slot.
		h.app.syncLSPWorkspaceWatch(p)
		if p.search.watch == nil {
			t.Fatal("syncLSPWorkspaceWatch did not retry registering the shared watch")
		}
	})

	t.Run("only lsp attached reports lsp_workspace_watch once and clears slot", func(t *testing.T) {
		h := newHarnessWithEmptyPluginService(t)
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		h.open(t.TempDir())
		p := h.app.project

		p.search.watchAttached = false
		p.everywhere.watchAttached = false
		p.tree.recursiveWatch = false
		p.build.watchAttached = false
		p.lspWatch.watchAttached = true
		replaceSearchWatchForTest(p, &documentWatch{})
		rk := newWatchRecordKernel()
		seedPluginServer(h, p, "dev.lithe.test.java", "java", rk)
		t.Cleanup(func() {
			h.app.detachBuildMarkerWatch(p)
			h.app.stopAllPluginServers()
		})

		h.app.applyLSPWorkspaceWatch(p, true, false, errors.New("watch limit reached"), app.DirectoryChanges{})

		events := loggedEvents(logger, backgroundFailedEvent)
		if len(events) != 1 || events[0].Fields["operation"] != "lsp_workspace_watch" {
			t.Fatalf("backgroundFailed events = %+v, want single lsp_workspace_watch event", events)
		}
		if p.search.watch != nil || p.lspWatch.watchReady {
			t.Fatalf("failed watch slot not cleared: watch=%v lspReady=%v", p.search.watch, p.lspWatch.watchReady)
		}
	})

	t.Run("resync attributes project_tree_watch when tree is sole interactive consumer", func(t *testing.T) {
		h := newHarnessWithEmptyPluginService(t)
		logger := &treeRecordingLog{}
		h.app.logSink = logger
		t.Cleanup(func() { h.app.logSink = nil })
		h.open(t.TempDir())
		p := h.app.project

		p.search.watchAttached = false
		p.everywhere.watchAttached = false
		p.tree.recursiveWatch = true
		p.build.watchAttached = false
		p.lspWatch.watchAttached = true
		slot := &documentWatch{}
		slot.finish(&lostSearchWatch{}, nil)
		replaceSearchWatchForTest(p, slot)
		t.Cleanup(func() {
			h.app.detachTreeRecursiveWatch(p)
			h.app.detachLSPWorkspaceWatch(p)
		})

		h.app.drainProjectSearchWatch(p, slot)

		assertBackgroundFailedOp(t, logger, "project_tree_watch", true)
		assertBackgroundFailedOp(t, logger, "workspace_search_incremental_update", false)
		assertBackgroundFailedOp(t, logger, "lsp_workspace_watch", false)
	})
}

func TestLSPWorkspaceWatchEndToEndDeliversToRealCoreSession(t *testing.T) {
	if os.Getenv("LITHE_TEST_LSP_WATCH_HELPER") == "1" {
		runLSPWatchHelper()
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	client := core.NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	fixture, err := os.ReadFile(contractfixture.Path("fixtures/backend/backend.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(fixture, &manifest); err != nil {
		t.Fatal(err)
	}
	backend := manifest["backend"].(map[string]any)
	backend["launch"].(map[string]any)["path"] = filepath.Base(executable)
	backend["arguments"] = []string{"-test.run=^TestLSPWorkspaceWatchEndToEndDeliversToRealCoreSession$"}
	input, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	validated, err := client.ValidatePluginManifest(ctx, input, map[string][]int{"backend": {0}, "ui": {0}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := client.PlanPluginBackend(ctx, validated, core.PluginBackendDirectories{
		PluginDirectory: filepath.Dir(executable),
		StateDirectory:  root,
		Architecture:    core.PluginArchitecture(),
	})
	if err != nil {
		t.Fatal(err)
	}
	started, err := client.StartPluginBackend(ctx, core.PluginBackendStart{
		ProviderID:                    "test-lsp-watch-e2e",
		PluginID:                      "dev.lithe.test.watch-e2e",
		ExecutablePath:                filepath.Join(filepath.Dir(executable), plan.Launch.Path),
		Arguments:                     plan.Arguments,
		Environment:                   map[string]string{"LITHE_TEST_LSP_WATCH_HELPER": "1"},
		RootURI:                       core.NativeDocumentPath{Path: root, Platform: "auto"},
		WorkingDirectory:              root,
		InitializeTimeoutMilliseconds: 5000,
		RequestTimeoutMilliseconds:    5000,
		ShutdownTimeoutMilliseconds:   3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer stopCancel()
		if err := client.StopPluginBackend(stopCtx, started.SessionID); err != nil {
			t.Errorf("stop backend: %v", err)
			return
		}
		for {
			if err := client.DestroyPluginBackend(stopCtx, started.SessionID); err == nil {
				return
			}
			if _, err := client.WaitBackendEvents(stopCtx, started.SessionID, 250); err != nil {
				t.Errorf("wait backend stop: %v", err)
				return
			}
		}
	})

	readyDeadline := time.Now().Add(5 * time.Second)
	ready := false
	for !ready && time.Now().Before(readyDeadline) {
		events, err := client.WaitBackendEvents(ctx, started.SessionID, 250)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Type == "stateChanged" && event.State == "ready" {
				ready = true
				break
			}
			if event.Type == "exit" || (event.Type == "stateChanged" && event.State == "failed") {
				t.Fatalf("e2e lsp helper ended before ready: %+v", event)
			}
		}
	}
	if !ready {
		t.Fatal("real Core LSP helper did not reach ready state")
	}

	changedFile := filepath.Join(root, "Changed.txt")
	if err := os.WriteFile(changedFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithEmptyPluginService(t)
	h.open(root)
	p := h.app.project
	changedURI, err := client.PluginDocumentURI(ctx, changedFile, "auto")
	if err != nil {
		t.Fatal(err)
	}
	deletedURI, err := client.PluginDocumentURI(ctx, filepath.Join(root, "Gone.txt"), "auto")
	if err != nil {
		t.Fatal(err)
	}

	tracker := pluginlsp.New(client, started.SessionID)
	server := &pluginServer{
		project: p,
		session: &pluginservice.LanguageSession{
			PluginID:   "dev.lithe.test.watch-e2e",
			LanguageID: "plaintext",
			Documents:  tracker,
		},
		cancel: func() {},
		done:   make(chan struct{}),
	}
	close(server.done)
	replaceSearchWatchForTest(p, &documentWatch{})
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"dev.lithe.test.watch-e2e": server}
	h.app.pluginServerLanguages = map[string]string{"plaintext": "dev.lithe.test.watch-e2e"}
	h.app.pluginServerMu.Unlock()
	h.app.syncLSPWorkspaceWatch(p)
	t.Cleanup(func() {
		h.app.detachLSPWorkspaceWatch(p)
		h.app.pluginServerMu.Lock()
		delete(h.app.pluginServers, "dev.lithe.test.watch-e2e")
		delete(h.app.pluginServerLanguages, "plaintext")
		h.app.pluginServerMu.Unlock()
	})

	h.app.applyLSPWorkspaceWatch(p, true, true, nil, app.DirectoryChanges{
		Names: []string{"Changed.txt", "Gone.txt"},
	})
	awaitStateWithin(t, h, 3*time.Second, "e2e lsp watch drained", func() bool {
		return !p.lspWatch.running && len(p.lspWatch.pending) == 0
	})

	waitDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(waitDeadline) {
		events, err := client.WaitBackendEvents(ctx, started.SessionID, 250)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range events {
			var fields struct {
				Diagnostic string `json:"diagnostic"`
			}
			if len(ev.Fields) > 0 {
				if err := json.Unmarshal(ev.Fields, &fields); err != nil {
					t.Fatalf("decode event fields %s: %v", ev.Fields, err)
				}
			}
			if raw, ok := strings.CutPrefix(fields.Diagnostic, "watched:"); ok {
				var decoded struct {
					Changes []struct {
						URI  string `json:"uri"`
						Type int    `json:"type"`
					} `json:"changes"`
				}
				if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
					t.Fatalf("decode watched message %q: %v", raw, err)
				}
				// Only the diagnostic echo is redacted. Keep the real paths for the watch.
				want := make(map[string]int, 2)
				for uri, kind := range map[string]int{changedURI: 2, deletedURI: 3} {
					logged, err := client.RedactText(ctx, uri)
					if err != nil {
						t.Fatal(err)
					}
					want[logged] = kind
				}
				got := make(map[string]int, len(decoded.Changes))
				for _, item := range decoded.Changes {
					got[item.URI] = item.Type
				}
				if len(decoded.Changes) != 2 || len(want) != 2 || !reflect.DeepEqual(got, want) {
					t.Fatalf("e2e watched changes = %+v, want %+v", got, want)
				}
				return
			}
			if ev.Type == "exit" || (ev.Type == "stateChanged" && ev.State == "failed") {
				t.Fatalf("e2e lsp helper ended before notification: %+v", ev)
			}
		}
	}
	t.Fatal("timed out waiting for workspace/didChangeWatchedFiles on real Core session")
}

func runLSPWatchHelper() {
	reader := bufio.NewReader(os.Stdin)
	send := func(message any) {
		body, err := json.Marshal(message)
		if err != nil {
			os.Exit(7)
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(8)
		}
	}
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				os.Exit(2)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					os.Exit(3)
				}
			}
		}
		if length < 0 || length > 1<<20 {
			os.Exit(4)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			os.Exit(5)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(body, &req) != nil {
			os.Exit(6)
		}
		if req.Method == "workspace/didChangeWatchedFiles" {
			send(map[string]any{"jsonrpc": "2.0", "method": "window/logMessage", "params": map[string]any{"type": 3, "message": "watched:" + string(req.Params)}})
			continue
		}
		if req.Method == "exit" {
			os.Exit(0)
		}
		if len(req.ID) == 0 {
			continue
		}
		var result any
		if req.Method == "initialize" {
			result = map[string]any{"capabilities": map[string]any{}}
		}
		send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}
