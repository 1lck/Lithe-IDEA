package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

const twoGitConflicts = "heading\n<<<<<<< ours\nleft\n=======\nright\n>>>>>>> theirs\nbetween\n<<<<<<< ours\na\n||||||| base\nb\n=======\nc\n>>>>>>> theirs\n"

func conflictDocument(t *testing.T, kernel Kernel, text string) (*harness, *project, *document) {
	t.Helper()
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	root := t.TempDir()
	path := filepath.Join(root, "conflict.txt")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, path)
	h.settleChain()
	d := p.docs.byPath(path)
	if d == nil {
		t.Fatal("document did not open")
	}
	d.gitConflicts.debounce = -1
	h.app.scheduleGitDocumentConflicts(p, d, true)
	return h, p, d
}

func conflictTestKernel(root string) *testKernel {
	return &testKernel{Client: core.NewClient(), status: core.GitStatus{RepositoryRoot: root, Branch: "main"}}
}

func TestGitConflictEditorNavigationAndUnsavedResolution(t *testing.T) {
	h, _, d := conflictDocument(t, conflictTestKernel("/test-repository"), twoGitConflicts)
	h.await("current buffer conflicts", func() bool { return !d.gitConflicts.pending && len(d.gitConflicts.lines) == 2 })
	if !slices.Equal(d.gitConflicts.lines, []int{1, 7}) {
		t.Fatalf("conflict lines = %v", d.gitConflicts.lines)
	}
	if d.conflicted {
		t.Fatal("Git markers became an external disk-change conflict")
	}
	h.settleChain()
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	d.view.GoToLine(1)
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 1 {
		t.Fatalf("next from document start = %d, want 1", line)
	}
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 7 {
		t.Fatalf("next conflict = %d, want 7", line)
	}
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 1 {
		t.Fatalf("wrapped next conflict = %d", line)
	}
	h.clickNamed(h.shared("desktop.gitConflicts.previous"))
	if line, _ := d.view.Caret(); line != 7 {
		t.Fatalf("wrapped previous conflict = %d", line)
	}
	wantActions := [][2]string{
		{"git.conflict.navigate", string(surfaceButton)},
		{"git.conflict.navigate", string(surfaceButton)},
		{"git.conflict.navigate", string(surfaceButton)},
		{"git.conflict.navigate", string(surfaceButton)},
	}
	if got := recordedPerformedActions(logger); !slices.Equal(got, wantActions) {
		t.Fatalf("Git conflict navigation performed actions = %v, want %v", got, wantActions)
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: d.view.TextSnapshot().Len()}, Text: "Heading\n=======\nresolved\n"}}); err != nil {
		t.Fatal(err)
	}
	h.await("unsaved resolution", func() bool { return !d.gitConflicts.pending && len(d.gitConflicts.lines) == 0 })
	h.settleChain()
	if h.shows(h.shared("desktop.gitConflicts.next")) {
		t.Fatal("navigation remained after resolving markers")
	}
	data, err := os.ReadFile(d.path)
	if err != nil || string(data) != twoGitConflicts {
		t.Fatalf("the scan changed the disk: %q %v", data, err)
	}
}

// The test gates the first query, edits while it is in flight, then lets it
// return despite cancellation. Neither that late result nor a close may publish.
type gatedConflictKernel struct {
	*testKernel
	mu       sync.Mutex
	gate     chan struct{}
	started  chan struct{}
	canceled chan struct{}
	finished chan struct{}
}

func (k *gatedConflictKernel) FindEditorText(ctx context.Context, source []byte, request core.EditorFindRequest) (core.EditorFindResult, error) {
	k.mu.Lock()
	gate := k.gate
	k.gate = nil
	k.mu.Unlock()
	if gate != nil {
		close(k.started)
		defer close(k.finished)
		select {
		case <-ctx.Done():
			close(k.canceled)
		case <-gate:
		}
		// A backend that finishes after cancellation still cannot publish stale state.
		return core.EditorFindResult{Matches: []core.EditorByteRange{{Start: 0, End: 1}}}, nil
	}
	return k.Client.FindEditorText(ctx, source, request)
}

func TestGitConflictScanRejectsStaleResultAndCloses(t *testing.T) {
	kernel := &gatedConflictKernel{testKernel: conflictTestKernel("/test-repository")}
	h, p, d := conflictDocument(t, kernel, twoGitConflicts)
	h.await("initial conflicts", func() bool { return !d.gitConflicts.pending && len(d.gitConflicts.lines) == 2 })
	kernel.mu.Lock()
	kernel.gate, kernel.started, kernel.canceled, kernel.finished = make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	gate := kernel.gate
	kernel.mu.Unlock()
	t.Cleanup(func() { close(gate) })
	d.gitConflicts.computed = false
	h.app.scheduleGitDocumentConflicts(p, d, true)
	awaitTaskGroupSignal(t, kernel.started, "conflict scan start")
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: d.view.TextSnapshot().Len()}, Text: "resolved\n"}}); err != nil {
		t.Fatal(err)
	}
	awaitTaskGroupSignal(t, kernel.canceled, "superseded conflict scan cancellation")
	awaitTaskGroupSignal(t, kernel.finished, "superseded conflict scan completion")
	h.await("new revision conflict result", func() bool { return !d.gitConflicts.pending && len(d.gitConflicts.lines) == 0 })
	h.settleChain()
	if len(d.gitConflicts.lines) != 0 {
		t.Fatal("the old scan published after the new revision")
	}
	h.app.removeDocument(p, d)
	if d.gitConflicts.cancel != nil || d.gitConflicts.timer != nil || d.gitConflicts.pending {
		t.Fatal("closed document retained conflict scan resources")
	}
}

type operationConflictKernel struct {
	*testKernel
	operation core.GitOperation
	markers   []string
	versions  map[string]core.GitConflictVersions
}

func (k *operationConflictKernel) GitOperationState(context.Context, string) (core.GitOperation, error) {
	return k.operation, nil
}

func (k *operationConflictKernel) GitConflictMarkers(context.Context, string) ([]string, error) {
	return k.markers, nil
}

func (k *operationConflictKernel) GitConflictVersions(ctx context.Context, root, path string) (core.GitConflictVersions, error) {
	if v, ok := k.versions[path]; ok {
		return v, nil
	}
	return k.testKernel.GitConflictVersions(ctx, root, path)
}

func TestGitOperationBannerConflictFileClick(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "conflict.txt")
	if err := os.WriteFile(path, []byte(twoGitConflicts), 0600); err != nil {
		t.Fatal(err)
	}
	kernel := &operationConflictKernel{
		testKernel: conflictTestKernel(root),
		operation:  core.GitOperation{Kind: "merge", ConflictedPaths: []string{"conflict.txt"}},
		markers:    []string{"conflict.txt", "staged.txt"},
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openCommit(root)
	h.await("operation conflict paths", func() bool { return len(p.gitHistory.markerPaths) == 2 })
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
	if !p.gitHistory.conflicts.open {
		t.Fatal("conflict dialog did not open")
	}
	h.clickNamed("conflict.txt")
	h.await("opened conflict and scanned markers", func() bool {
		d := p.docs.byPath(path)
		return d != nil && !d.gitConflicts.pending
	})
	if d := p.docs.byPath(path); d != nil {
		if line, _ := d.view.Caret(); line != 1 {
			t.Fatalf("first conflict line = %d, state = %+v, selected = %v", line, d.gitConflicts, p.selectedDocument(p.docs.group) == d)
		}
	}
	if !slices.Equal(p.gitHistory.markerPaths, []string{"conflict.txt", "staged.txt"}) || p.gitHistory.conflicts.selection.document != p.docs.byPath(path).id {
		t.Fatalf("dialog selection = %+v", p.gitHistory.conflicts.selection)
	}
	h.settleChain()
	d := p.docs.byPath(path)
	h.clickNamed(h.shared("desktop.gitConflicts.next"))
	if line, _ := d.view.Caret(); line != 7 {
		t.Fatalf("dialog next conflict line = %d", line)
	}
	h.settleChain()
	if err := h.driver.Type("edit "); err != nil {
		t.Fatalf("dialog editor did not receive text input: %v", err)
	}
	if !d.dirty() {
		t.Fatal("dialog editor input did not change the document")
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: d.view.TextSnapshot().Len()}, Text: "resolved\n"}}); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.clickNamed(h.shared("ui.save"))
	h.await("resolution saved from dialog", func() bool { return !d.saving && !d.dirty() })
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "resolved\n" {
		t.Fatalf("saved resolution = %q, %v", data, err)
	}
	h.settleChain()
	h.clickNamed(h.shared("desktop.gitConflicts.stagedTab"))
	if !p.gitHistory.conflicts.staged || !h.shows("staged.txt") {
		t.Fatal("staged marker paths were not available separately")
	}
	h.clickNamed(h.shared("desktop.gitReview.close"))
	if p.gitHistory.conflicts.open || p.docs.byPath(path) != d {
		t.Fatal("closing the dialog lost its editor document")
	}
}
