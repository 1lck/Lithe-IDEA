//go:build darwin || linux

package workbench

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
	"golang.org/x/sys/unix"
)

func TestEditorSessionSkipsNonRegularFileWithoutErrorToast(t *testing.T) {
	prefsDir := t.TempDir()
	alpha := filepath.Join(t.TempDir(), "alpha")
	createProjectFiles(t, alpha, map[string]string{
		"keep.txt": "keep\n",
	})
	fifoPath := filepath.Join(alpha, "pipe.fifo")
	if err := unix.Mkfifo(fifoPath, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, saveErr := writeEditorSession(ctx, store.At(prefsDir), alpha, savedEditorSession{
		Groups: []savedEditorGroup{{
			ID:       "group-1",
			Selected: "pipe.fifo",
			Files: []savedEditorFile{
				{Path: "pipe.fifo"},
				{Path: "keep.txt"},
			},
		}},
	}, true, time.Unix(2000, 0), nextEditorSessionSeq()); saveErr != nil {
		t.Fatalf("writeEditorSession: %v", saveErr)
	}

	h := newSessionHarness(t, prefsDir, nil)
	log := &faultLog{}
	h.app.logSink = log
	h.open(alpha)
	h.await("keep.txt restored while FIFO skipped", func() bool {
		p := h.app.project
		return p != nil && p.docs.restore == nil && p.docs.byPath(filepath.Join(alpha, "keep.txt")) != nil
	})
	h.settleTabs()

	p := h.app.project
	if p.docs.byPath(fifoPath) != nil {
		t.Fatalf("FIFO %q should not be opened", fifoPath)
	}
	if sel := p.selectedDocument(p.docs.group); sel == nil || sel.name != "keep.txt" {
		t.Fatalf("selected document = %v, want keep.txt", sel)
	}
	for _, notice := range h.app.notifications.list {
		if notice.kind == ui.ToastError || notice.kind == ui.ToastWarning {
			t.Fatalf("unexpected error/warning toast when skipping FIFO: %+v", notice)
		}
	}
	log.mu.Lock()
	events := slices.Clone(log.events)
	log.mu.Unlock()
	for _, ev := range events {
		if ev.event == documentEventOpenFailed {
			t.Fatalf("unexpected open_failed log event when skipping FIFO: %+v", ev)
		}
	}
}
