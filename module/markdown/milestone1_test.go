//go:build vivahead

package main

import (
	"strings"
	"testing"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

func TestMergeThreeWay(t *testing.T) {
	base := "# Title\n\nFirst paragraph.\n\nSecond paragraph.\n"
	local := "# Title\n\nFirst paragraph edited locally.\n\nSecond paragraph.\n"
	remote := "# Title\n\nFirst paragraph.\n\nSecond paragraph edited by AI.\n"

	merged, ok := mergeThreeWay(base, local, remote)
	if !ok {
		t.Fatal("expected disjoint edits to auto-merge")
	}
	want := "# Title\n\nFirst paragraph edited locally.\n\nSecond paragraph edited by AI.\n"
	if merged != want {
		t.Fatalf("merged = %q, want %q", merged, want)
	}

	// Overlapping edits on the same span must NOT silently overwrite.
	localOverlap := "# Title\n\nLocal version.\n\nSecond paragraph.\n"
	remoteOverlap := "# Title\n\nRemote version.\n\nSecond paragraph.\n"
	if _, ok := mergeThreeWay(base, localOverlap, remoteOverlap); ok {
		t.Fatal("expected overlapping edits to report conflict")
	}
}

func TestExternalSnapshotPreservesLiveStateAndScroll(t *testing.T) {
	var body strings.Builder
	for i := range 80 {
		body.WriteString("## Heading ")
		body.WriteString(strings.Repeat("x", i%5+1))
		body.WriteString("\n\nParagraph content line.\n\n")
	}
	src := body.String()
	h, session := openLiveEditor(t, src)
	w := h.w
	v := w.sourceView
	v.SetScrollOffset(0, 320)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	_, scrollBefore := v.ScrollOffset()
	liveBefore := w.live

	// Simulate an external edit (or host undo/redo) updating a later line.
	updated := strings.Replace(src, "Paragraph content line.", "Paragraph content updated.", 1)
	w.applySnapshot(&documentSnapshot{DocumentID: w.docID, Path: w.path, Version: w.version + 1, Text: updated})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.live != liveBefore {
		t.Fatal("external snapshot tore down liveEditor instead of updating in place")
	}
	_, scrollAfter := v.ScrollOffset()
	if scrollAfter != scrollBefore {
		t.Fatalf("scroll jumped from %v to %v on external snapshot", scrollBefore, scrollAfter)
	}
	if got := w.draftText(); got != updated {
		t.Fatalf("draft did not match updated snapshot")
	}
}

func TestLiveHeadingsUpdateWithoutSyncPreview(t *testing.T) {
	h, session := openLiveEditor(t, "# First\n\nBody text\n")
	w := h.w
	v := w.sourceView
	end := v.TextSnapshot().Len()
	v.SetSelection(end, end)
	if err := session.Type("\n## Second\n"); err != nil {
		t.Fatal(err)
	}
	if !w.previewDirty {
		t.Fatal("expected previewDirty after typing in live mode")
	}
	headings := w.currentHeadings()
	if !w.previewDirty {
		t.Fatal("currentHeadings unexpectedly triggered full syncPreview()")
	}
	if len(headings) != 2 || headings[0].text != "First" || headings[1].text != "Second" {
		t.Fatalf("headings = %+v, want [First, Second]", headings)
	}
}

func TestConflictAutoMergeAndManualRecovery(t *testing.T) {
	base := "# Doc\n\nTop local line.\n\nBottom remote line.\n"
	h, session := openLiveEditor(t, base)
	w := h.w
	v := w.sourceView

	// Local edit on top line; host simultaneously edited bottom line -> disjoint auto-merge.
	remote := "# Doc\n\nTop local line.\n\nBottom remote line UPDATED.\n"
	w.fetchSnapshot = func(lithe.WorkspaceContext, string) (*documentSnapshot, error) {
		return &documentSnapshot{DocumentID: w.docID, Path: w.path, Version: 2, Text: remote}, nil
	}
	pos := strings.Index(base, "Top local line.") + len("Top local line")
	v.SetSelection(pos, pos)
	if err := session.Type("!"); err != nil {
		t.Fatal(err)
	}
	id, _ := h.request("editor/applyEdits")
	h.send(object{"id": id, "error": object{"code": -32017, "message": "version conflict"}})
	h.dispatch() // receives conflict error, launches fetchSnapshot
	h.dispatch() // receives fetchSnapshot, auto-merges and sends rebased edit
	id2, _ := h.request("editor/applyEdits")
	h.reply(id2, object{"documentID": w.docID, "version": 3, "applied": true})
	h.dispatch()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.editFailed || v.ReadOnly() {
		t.Fatalf("disjoint conflict did not auto-recover: editFailed=%v readOnly=%v", w.editFailed, v.ReadOnly())
	}
	wantMerged := "# Doc\n\nTop local line!.\n\nBottom remote line UPDATED.\n"
	if got := w.draftText(); got != wantMerged {
		t.Fatalf("merged draft = %q, want %q", got, wantMerged)
	}
}
