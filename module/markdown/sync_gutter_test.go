package main

import (
	"testing"
)

func TestClearDocumentDropsSourceMarkers(t *testing.T) {
	w := &previewWindow{sourceMarkers: []sourceLineMarker{{1, 0}}}
	w.clearDocument()
	if w.sourceMarkers != nil {
		t.Fatal("cleared document retained source markers")
	}
}

func TestVisibleSourceMarkers(t *testing.T) {
	markers := []sourceLineMarker{{1, 0}, {2, 20}, {3, 20}, {4, 40}, {5, 60}}
	if got := visibleSourceMarkers(markers, 20, 40); len(got) != 3 || got[0].line != 2 || got[2].line != 4 {
		t.Fatalf("inclusive clip with repeated tops: %v", got)
	}
	for _, top := range []float32{-10, 21, 61} {
		if got := visibleSourceMarkers(markers, top, top+5); len(got) != 0 {
			t.Fatalf("unexpected markers at %v: %v", top, got)
		}
	}
}

func TestSyncScrollDefaultAndToggle(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{m: &module{settings: store}}
	if !w.syncScrollEnabled() {
		t.Fatal("sync scroll should be enabled by default")
	}
	if err := store.update(func(s *moduleSettings) { s.DisableSyncScroll = true }); err != nil {
		t.Fatal(err)
	}
	if w.syncScrollEnabled() {
		t.Fatal("sync scroll should be disabled after toggle")
	}
}

func TestSourceLineNumbersAccountForFrontMatterOffset(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m:         &module{settings: store},
		rawSource: "---\ntitle: Spec\nauthor: Lithe\n---\n\n# Heading\n\nParagraph text\n",
		version:   1,
	}
	w.rebuildDocument()
	// Front matter occupies 4 lines; "# Heading" sits on 1-based absolute file line 6.
	if w.fmLines != 4 {
		t.Fatalf("fmLines = %d, want 4", w.fmLines)
	}
	if len(w.headings) != 1 || w.headings[0].line != 6 {
		t.Fatalf("headings = %+v, want Heading on line 6", w.headings)
	}
	if got := w.fileLine(1) + 1; got != 6 {
		t.Fatalf("fileLine(1)+1 = %d, want 6", got)
	}
}
