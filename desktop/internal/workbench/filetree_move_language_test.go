package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginlsp"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

type moveSyncRecordKernel struct {
	mu     sync.Mutex
	opened []core.PluginDocumentSyncRequest
	closed []string
}

func (k *moveSyncRecordKernel) SyncPluginDocument(_ context.Context, request core.PluginDocumentSyncRequest) (core.PluginDocumentSync, error) {
	k.mu.Lock()
	k.opened = append(k.opened, request)
	k.mu.Unlock()
	return core.PluginDocumentSync{URI: request.URI, DocumentVersion: 1, Changed: true}, nil
}

func (k *moveSyncRecordKernel) SavePluginDocument(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func (k *moveSyncRecordKernel) ClosePluginDocument(_ context.Context, _, uri string) error {
	k.mu.Lock()
	k.closed = append(k.closed, uri)
	k.mu.Unlock()
	return nil
}

func (k *moveSyncRecordKernel) NotifyPluginWorkspaceFilesChanged(context.Context, string, []core.PluginWorkspaceFileChange) error {
	return nil
}

func TestRenameOpenDocumentRefreshesLanguageAndSyntax(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "cv")
	if err := os.WriteFile(source, []byte("import cv2\nx = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	h.openTreeFileTab(p, source)
	h.settleChain()

	doc := p.docs.byPath(source)
	if doc == nil {
		t.Fatal("document did not open")
	}
	if doc.languageID != "" || doc.grammar != nil {
		t.Fatalf("extensionless file resolved unexpectedly: lang=%q grammar=%v", doc.languageID, doc.grammar)
	}

	h.app.commitTreeMove(p, "cv", "cv_2.py")
	h.settleChain()

	renamed := filepath.Join(root, "cv_2.py")
	if p.docs.byPath(renamed) != doc {
		t.Fatal("renamed tab did not stay open at its new path")
	}
	if doc.languageID != "python" || doc.grammar == nil || doc.grammar.Language().ID != "python" {
		t.Fatalf("renamed document did not resolve to python: lang=%q grammar=%v", doc.languageID, doc.grammar)
	}

	// Verify the editor view itself uses the refreshed syntax grammar (not only doc metadata).
	doc.view.GoToLine(1)
	h.app.runLineOperation(p, doc, core.ToggleLineComment)
	h.settleChain()
	if got := doc.view.TextSnapshot().String(); !strings.HasPrefix(got, "# import cv2") {
		t.Fatalf("line comment did not use refreshed python grammar: %q", got)
	}

	// Renaming back to a plain text file updates language to plaintext and clears the old grammar.
	h.app.commitTreeMove(p, "cv_2.py", "notes.txt")
	h.settleChain()

	plain := filepath.Join(root, "notes.txt")
	if p.docs.byPath(plain) != doc {
		t.Fatal("tab did not follow second rename")
	}
	if doc.languageID != "plaintext" || doc.grammar != nil {
		t.Fatalf("renamed plain file kept stale language: lang=%q grammar=%v", doc.languageID, doc.grammar)
	}
}

func TestRenameOpenDocumentStartsLanguageSyncForNewLanguage(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "cv")
	if err := os.WriteFile(source, []byte("import cv2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithEmptyPluginService(t)
	p := h.openTree(t, root)

	const pluginID = "dev.lithe.test.python"
	recorder := &moveSyncRecordKernel{}
	tracker := pluginlsp.New(recorder, "rename-sync-session")
	server := &pluginServer{
		session: &pluginservice.LanguageSession{PluginID: pluginID, Documents: tracker},
		cancel:  func() {},
	}
	h.app.pluginServers = map[string]*pluginServer{pluginID: server}
	h.app.pluginServerLanguages = map[string]string{"python": pluginID}
	defer func() {
		h.app.pluginServers = nil
		h.app.pluginServerLanguages = nil
	}()

	h.openTreeFileTab(p, source)
	h.settleChain()

	doc := p.docs.byPath(source)
	if doc == nil {
		t.Fatal("document did not open")
	}
	if doc.sync.opened {
		t.Fatal("extensionless document should not open in python language server")
	}

	h.app.commitTreeMove(p, "cv", "cv_2.py")
	h.settleChain()

	if !doc.sync.opened || doc.sync.pluginID != pluginID {
		t.Fatalf("renamed document did not open in python server: %+v", doc.sync)
	}
	recorder.mu.Lock()
	openedCount := len(recorder.opened)
	var firstOpened core.PluginDocumentSyncRequest
	if openedCount > 0 {
		firstOpened = recorder.opened[0]
	}
	recorder.mu.Unlock()
	if openedCount != 1 || firstOpened.LanguageID != "python" || !strings.HasSuffix(firstOpened.URI, "/cv_2.py") {
		t.Fatalf("unexpected sync open requests: count=%d first=%+v", openedCount, firstOpened)
	}

	// Renaming away from python closes the old URI and does not reopen the plain file in the python server.
	h.app.commitTreeMove(p, "cv_2.py", "plain")
	h.settleChain()

	if doc.sync.opened {
		t.Fatalf("renamed plain document remained open in server: %+v", doc.sync)
	}
	recorder.mu.Lock()
	openedAfter := len(recorder.opened)
	closedCount := len(recorder.closed)
	var firstClosed string
	if closedCount > 0 {
		firstClosed = recorder.closed[0]
	}
	recorder.mu.Unlock()
	if openedAfter != 1 {
		t.Fatalf("plain file should not trigger a second open in python server: opened=%d", openedAfter)
	}
	if closedCount != 1 || !strings.HasSuffix(firstClosed, "/cv_2.py") {
		t.Fatalf("expected old python URI to close, got closed=%v", recorder.closed)
	}
}
