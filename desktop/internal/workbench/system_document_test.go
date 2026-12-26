package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSystemDocumentsPreserveProjectAndReuseIsolatedSession(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	path := filepath.Join(t.TempDir(), "中文 source.go")
	second := filepath.Join(t.TempDir(), "another.txt")
	for _, name := range []string{path, second} {
		if err := os.WriteFile(name, []byte("// document\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := h.app.sessions
	h.app.openSystemDocument(path)
	h.await("system document", func() bool {
		return s.active != h.app && s.active.project != nil && s.active.project.docs.byPath(path) != nil
	})
	standalone := s.active
	if len(s.list) != 2 || !standalone.documentOnly || standalone.plugins != nil || standalone.inlineEditReady() || !standalone.project.standalone {
		t.Fatal("system document did not get an isolated editor session")
	}
	if h.app.project == nil || h.app.project.root != alpha || standalone.project.search.watch != nil {
		t.Fatal("opening a system document replaced the project or started indexing")
	}
	h.clickNamed("alpha")
	h.await("project tab", func() bool { return s.active == h.app })
	h.app.openSystemDocument(path)
	h.await("existing system document tab", func() bool { return s.active == standalone })
	if len(s.list) != 2 {
		t.Fatal("reopening a document created another session")
	}
	h.app.openSystemDocument(second)
	h.await("second system document", func() bool { return standalone.project.docs.byPath(second) != nil })
	if len(s.list) != 2 || len(standalone.project.docs.list) != 2 {
		t.Fatal("multiple files did not share the isolated session")
	}
	// Starting a normal project from this window must not inherit the first file.
	s.openTab(beta)
	h.await("new project tab", func() bool { return s.active.project != nil && s.active.project.root == beta })
	if s.active.documentOnly {
		t.Fatal("a normal project inherited standalone mode")
	}
}

func tabHitsNamed(h *harness, name string) []gfx.Hit {
	hits := h.driver.Snapshot().Hits
	caption, captioned := uint16(0), false
	for _, hit := range hits {
		if hit.Label == h.app.text.Window.Minimize && !hit.IsLabel {
			caption, captioned = hit.Layer, true
			break
		}
	}
	var out []gfx.Hit
	for _, hit := range hits {
		if captioned && hit.Layer == caption {
			continue
		}
		if hit.Role == gfx.RoleTab && hit.Label == name && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			out = append(out, hit)
		}
	}
	return out
}

// Opening a single file from the Welcome screen appends a standalone session while the welcome
// session (project == nil) remains in s.list[0]. Only one visible project exists, so the
// project tab strip must stay hidden and not duplicate the document tab (#2779).
func TestSystemDocumentFromWelcomeHidesProjectTabStrip(t *testing.T) {
	h, alpha, _ := newTabsHarness(t)
	alpha = resolvedPath(t, alpha)
	dir := resolvedPath(t, t.TempDir())
	notesPath := filepath.Join(dir, "notes.md")
	secondPath := filepath.Join(dir, "second.md")
	if err := os.WriteFile(notesPath, []byte("# Test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondPath, []byte("# Second\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := h.app.sessions
	h.app.openSystemDocument(notesPath)
	h.await("standalone markdown opened from welcome", func() bool {
		return s.active != h.app && s.active.documentOnly && s.active.project != nil && s.active.project.docs.byPath(notesPath) != nil
	})
	standalone := s.active
	h.settleTabs()

	if got := s.stripHeight(); got != 0 {
		t.Fatalf("stripHeight() = %v with only one visible standalone session, want 0 (sessions=%d)", got, len(s.list))
	}
	if hits := tabHitsNamed(h, "notes.md"); len(hits) != 1 {
		ys := make([]float32, len(hits))
		for i, hit := range hits {
			ys[i] = hit.Bounds.Y
		}
		t.Fatalf("one open Markdown document has %d tab controls at y=%v, want 1", len(hits), ys)
	}

	h.app.openSystemDocument(secondPath)
	h.await("second standalone markdown", func() bool {
		return standalone.project.docs.byPath(secondPath) != nil
	})
	h.settleTabs()
	if got := s.stripHeight(); got != 0 {
		t.Fatalf("stripHeight() = %v with two files in one standalone session, want 0", got)
	}
	if len(standalone.project.docs.list) != 2 {
		t.Fatalf("standalone docs = %d, want 2", len(standalone.project.docs.list))
	}
	notesHits := tabHitsNamed(h, "notes.md")
	secondHits := tabHitsNamed(h, "second.md")
	if len(notesHits) != 1 || len(secondHits) != 1 || notesHits[0].Bounds.Y != secondHits[0].Bounds.Y {
		t.Fatalf("standalone editor tabs mismatch: notes=%+v second=%+v", notesHits, secondHits)
	}

	// Opening a real project alongside the standalone session makes 2 visible sessions: the
	// project tab strip must appear with accurate PosInSet/SetSize (1 of 2, 2 of 2).
	h.app.openSystemDocument(alpha)
	h.await("project opened into welcome slot", func() bool {
		return h.app.project != nil && sameProjectRoot(alpha, h.app.project.root)
	})
	h.settleTabs()
	if got := s.stripHeight(); got == 0 {
		t.Fatal("stripHeight() = 0 with two visible sessions (project + standalone), want > 0")
	}
	alphaHits := tabHitsNamed(h, filepath.Base(alpha))
	if len(alphaHits) != 1 || alphaHits[0].PosInSet != 1 || alphaHits[0].SetSize != 2 {
		t.Fatalf("alpha project tab hit = %+v, want PosInSet=1 SetSize=2", alphaHits)
	}
	if hits := tabHitsNamed(h, "notes.md"); len(hits) != 1 || hits[0].PosInSet != 2 || hits[0].SetSize != 2 {
		t.Fatalf("with alpha active, standalone project strip hit = %+v, want 1 hit with PosInSet=2 SetSize=2", hits)
	}
	h.clickNamed("notes.md")
	h.await("standalone tab selected", func() bool { return s.active == standalone })
	h.settleTabs()
	if hits := tabHitsNamed(h, "notes.md"); len(hits) != 2 {
		t.Fatalf("with standalone active alongside alpha, notes.md tab hits = %d, want 2 (project strip + editor tab)", len(hits))
	} else {
		stripHit := hits[0]
		if hits[1].Bounds.Y < stripHit.Bounds.Y {
			stripHit = hits[1]
		}
		if stripHit.PosInSet != 2 || stripHit.SetSize != 2 {
			t.Fatalf("standalone project strip hit = %+v, want PosInSet=2 SetSize=2", stripHit)
		}
	}

	// Closing the project leaves only the standalone session visible; the strip hides again.
	h.app.closeProject()
	h.await("project closed leaving standalone session", func() bool { return len(s.list) == 1 })
	h.settleTabs()
	if got := s.stripHeight(); got != 0 {
		t.Fatalf("stripHeight() = %v after closing project, want 0", got)
	}
}
