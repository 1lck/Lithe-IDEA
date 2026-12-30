package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStudioTOCDuplicateSkippedCodeFenceAndFoldIndependence(t *testing.T) {
	store, err := loadSettingsStore(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m: &module{settings: store},
	}
	w.toc.pendingJump = -1
	src := strings.Join([]string{
		"---",
		"title: '# Ignored Front Matter'",
		"---",
		"",
		"# Guide",
		"",
		"Intro text.",
		"",
		"```md",
		"## Not a heading",
		"```",
		"",
		"### Install",
		"",
		"First install paragraph.",
		"",
		"## Advanced",
		"",
		"Advanced paragraph.",
		"",
		"### Install",
		"",
		"Second install paragraph.",
		"",
	}, "\n")
	w.setSource(src)
	w.ensureTOC()

	if len(w.toc.nodes) != 4 {
		t.Fatalf("nodes = %d, want 4: %+v", len(w.toc.nodes), w.toc.nodes)
	}
	wantNums := []string{"1", "1.1", "1.2", "1.2.1"}
	for i, want := range wantNums {
		if w.toc.nodes[i].Number != want {
			t.Fatalf("node %d number = %q, want %q", i, w.toc.nodes[i].Number, want)
		}
	}
	if w.toc.nodes[1].Key == w.toc.nodes[3].Key {
		t.Fatalf("duplicate headings shared key %q", w.toc.nodes[1].Key)
	}

	// TOC collapse does not fold body blocks.
	w.toggleTOCBranch(w.toc.nodes[0].Key)
	w.ensureTOC()
	if len(w.toc.rows) != 1 {
		t.Fatalf("rows after TOC collapse = %d, want 1", len(w.toc.rows))
	}
	if len(w.toc.hidden) != 0 {
		t.Fatalf("TOC collapse unexpectedly hid body blocks: %v", w.toc.hidden)
	}

	// Body fold does not collapse TOC rows.
	w.toggleTOCBranch(w.toc.nodes[0].Key)
	w.toggleBodySectionFold(2) // fold "## Advanced" (and its child "### Install")
	w.ensureTOC()
	if len(w.toc.rows) != 4 {
		t.Fatalf("body fold unexpectedly hid TOC rows: %d", len(w.toc.rows))
	}
	if !w.blockHidden(w.toc.nodes[3].BlockIndex) {
		t.Fatal("folding parent section did not hide child heading block in body")
	}

	// Jumping to child inside folded parent unfolds parent section.
	if !w.unfoldBodyForJump(3) {
		t.Fatal("unfoldBodyForJump did not unfold folded ancestor")
	}
	w.ensureTOC()
	if len(w.toc.hidden) != 0 {
		t.Fatalf("hidden blocks remain after jump unfold: %v", w.toc.hidden)
	}
	if w.rawSource != src {
		t.Fatal("TOC operations mutated rawSource")
	}
}
