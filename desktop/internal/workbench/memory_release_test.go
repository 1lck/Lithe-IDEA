package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"weak"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
)

// TestWorkbenchCloseReleasesMemory verifies that closing editor tabs and closing a project
// immediately release their document and editorview.View graphs (no lingering timers or
// caches pinning closed files in the Go heap).
func TestWorkbenchCloseReleasesMemory(t *testing.T) {
	root := t.TempDir()
	const fileSize = 2 << 20 // 2 MiB each x 3 = 6 MiB raw text per round
	text := editorperf.Text(editorperf.Go, fileSize)
	h := perfHarness(t)
	h.open(root)
	h.settle()

	openAndWait := func(p string) *document {
		h.app.openFileAt(h.app.project, p, 1)
		h.awaitWithin(30*time.Second, "open "+filepath.Base(p), func() bool {
			d := h.app.project.docs.byPath(p)
			return d != nil && d.view != nil && d.view.TextSnapshot().Len() == len(text)
		})
		return h.app.project.docs.byPath(p)
	}
	closeAllTabs := func() {
		for len(h.app.project.docs.list) > 0 {
			d := h.app.project.docs.list[0]
			h.app.closeDocument(h.app.project, d.id)
			h.awaitWithin(30*time.Second, "close "+d.name, func() bool {
				return h.app.project.docs.find(d.id) == nil
			})
		}
		h.settle()
		perfPaint(t, h)
	}

	// Warm one open+close cycle to pay one-time grammar, theme and canvas buffer growth.
	warmPath := filepath.Join(root, "warm.go")
	if err := os.WriteFile(warmPath, text, 0o600); err != nil {
		t.Fatal(err)
	}
	openAndWait(warmPath)
	perfPaint(t, h)
	closeAllTabs()

	baseHeap := editorperf.LiveHeap()
	var docPtrs []weak.Pointer[document]
	var viewPtrs []weak.Pointer[editorview.View]
	countAlive := func() (docs, views int) {
		for _, p := range docPtrs {
			if p.Value() != nil {
				docs++
			}
		}
		for _, p := range viewPtrs {
			if p.Value() != nil {
				views++
			}
		}
		return docs, views
	}

	// 1. Repeated open + closeDocument rounds must release every closed document immediately.
	for round := range 3 {
		for i := range 3 {
			p := filepath.Join(root, fmt.Sprintf("r%d_large_%d.go", round, i))
			if err := os.WriteFile(p, text, 0o600); err != nil {
				t.Fatal(err)
			}
			d := openAndWait(p)
			docPtrs = append(docPtrs, weak.Make(d))
			viewPtrs = append(viewPtrs, weak.Make(d.view))
		}
		perfPaint(t, h)
		closeAllTabs()
	}

	afterTabs := editorperf.LiveHeap()
	dAlive, vAlive := countAlive()
	if dAlive != 0 || vAlive != 0 {
		t.Errorf("closing tabs left closed objects reachable: docs=%d views=%d", dAlive, vAlive)
	}
	const maxRetained = 2 << 20
	if delta := int64(afterTabs) - int64(baseHeap); delta > maxRetained {
		t.Errorf("closing tabs retained %.2f MiB above baseline (limit %.2f MiB)", float64(delta)/(1<<20), float64(maxRetained)/(1<<20))
	}

	// 2. Open files and close the whole project via closeProject() (closeDocuments path).
	for i := range 3 {
		p := filepath.Join(root, fmt.Sprintf("project_close_%d.go", i))
		if err := os.WriteFile(p, text, 0o600); err != nil {
			t.Fatal(err)
		}
		d := openAndWait(p)
		docPtrs = append(docPtrs, weak.Make(d))
		viewPtrs = append(viewPtrs, weak.Make(d.view))
	}
	perfPaint(t, h)
	h.app.closeProject()
	h.awaitWithin(30*time.Second, "close project", func() bool { return h.app.project == nil })
	h.settle()
	perfPaint(t, h)

	afterProject := editorperf.LiveHeap()
	dAlive, vAlive = countAlive()
	if dAlive != 0 || vAlive != 0 {
		t.Errorf("closing project left closed objects reachable: docs=%d views=%d", dAlive, vAlive)
	}
	if delta := int64(afterProject) - int64(baseHeap); delta > maxRetained {
		t.Errorf("closing project retained %.2f MiB above baseline (limit %.2f MiB)", float64(delta)/(1<<20), float64(maxRetained)/(1<<20))
	}
}
