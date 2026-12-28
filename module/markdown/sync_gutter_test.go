package main

import (
	"testing"
)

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
