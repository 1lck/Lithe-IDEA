package editorview

import (
	"strings"
	"testing"
)

func TestPreparedSingleEditKeepsLayoutUndoAndUTF16Span(t *testing.T) {
	v := newTestView(t, "first\na 😀 needle\nlast\n"+strings.Repeat("unchanged\n", 10000))
	before := v.TextSnapshot()
	prepared, err := PrepareSingleEdit(before, v.SavedSnapshot(), TextEdit{Range{13, 19}, "β\nnew"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.change.StartLine != 1 || prepared.change.StartColumn != 5 || prepared.change.EndColumn != 11 {
		t.Fatalf("UTF16 change: %+v", prepared.change)
	}
	if !v.ApplyPreparedEdit(prepared) || !v.text.EqualBytes([]byte("first\na 😀 β\nnew\nlast\n"+strings.Repeat("unchanged\n", 10000))) {
		t.Fatal("single replacement changed the wrong bytes")
	}
	if !v.Dirty() || v.caret != 19 || v.text.LineCount() != before.LineCount()+1 {
		t.Fatal("single replacement lost dirty, caret or line state")
	}
	v.Undo()
	if !v.text.Same(before) || v.Dirty() {
		t.Fatal("undo did not restore the saved large snapshot")
	}
	v.Redo()
	if !v.text.Same(prepared.after) || !v.Dirty() {
		t.Fatal("redo did not restore the replacement")
	}
}

func TestPreparedSingleEditRejectsStaleReadOnlyAndComposingViews(t *testing.T) {
	for _, state := range []string{"stale", "saved", "read-only", "composing", "wrap-width"} {
		t.Run(state, func(t *testing.T) {
			v := newTestView(t, "one 😀")
			prepared, err := PrepareSingleEdit(v.TextSnapshot(), v.SavedSnapshot(), TextEdit{Range{0, 3}, "two"}, 0)
			if err != nil {
				t.Fatal(err)
			}
			switch state {
			case "stale":
				v.typeText("x")
			case "saved":
				v.saved = v.saved.Replace(0, 3, []byte("new"))
			case "read-only":
				v.SetReadOnly(true)
			case "composing":
				v.preedit.Composing = true
			case "wrap-width":
				v.wrapCols = 60
			}
			before, count := v.TextSnapshot(), len(v.undo)
			if v.ApplyPreparedEdit(prepared) || !v.text.Same(before) || len(v.undo) != count {
				t.Fatal("unavailable or stale replacement changed the buffer")
			}
		})
	}
}

func TestPreparedSingleEditRetainsWrappedRows(t *testing.T) {
	v := newTestView(t, strings.Repeat("one two three ", 100)+"\nuntouched\n")
	v.wrapCols = 40
	v.ensureRows()
	prepared, err := PrepareSingleEdit(v.TextSnapshot(), v.SavedSnapshot(), TextEdit{Range{0, 3}, "一二三\nnew"}, v.WrapColumns())
	if err != nil {
		t.Fatal(err)
	}
	if !v.ApplyPreparedEdit(prepared) {
		t.Fatal("prepared wrapped edit was rejected")
	}
	for line := 0; line <= prepared.newLast; line++ {
		start, end := v.text.LineStart(line), v.text.LineEnd(line)
		want := wrapRange(nil, v.text, start, end, 40)
		if got := v.rowsOf(v.ref(line)); len(got) != len(want) {
			t.Fatalf("line %d rows: %d, want %d", line, len(got), len(want))
		}
	}
	line, column := v.CaretUTF16()
	if line != 1 || column != 3 {
		t.Fatalf("prepared status position: %d:%d", line, column)
	}
}

func TestPreparedBulkEditIsAtomicUndoableAndRejectsStaleText(t *testing.T) {
	v := newTestView(t, "a 😀 a")
	prepared, err := PrepareEdits(v.TextSnapshot(), v.SavedSnapshot(), []TextEdit{{Range{0, 1}, "ALPHA"}, {Range{7, 8}, "β"}})
	if err != nil {
		t.Fatal(err)
	}
	if !v.ApplyPreparedEdit(prepared) || v.contents() != "ALPHA 😀 β" {
		t.Fatalf("prepared content: %q", v.contents())
	}
	v.Undo()
	if v.contents() != "a 😀 a" {
		t.Fatalf("undo: %q", v.contents())
	}
	v.typeText("x")
	if v.ApplyPreparedEdit(prepared) {
		t.Fatal("stale edit changed the document")
	}
}

func TestPreparedBulkEditRejectsChangedSavedBaselineAndKeepsNoOpOutOfUndo(t *testing.T) {
	v := newTestView(t, "one")
	v.SetSelection(3, 3)
	v.typeText("!")
	before := v.TextSnapshot()
	prepared, err := PrepareEdits(before, v.SavedSnapshot(), []TextEdit{{Range{0, 3}, "two"}})
	if err != nil {
		t.Fatal(err)
	}
	v.MarkSaved(before)
	if v.ApplyPreparedEdit(prepared) || v.contents() != "one!" {
		t.Fatal("saved baseline race was not rejected")
	}
	noOp, err := PrepareEdits(before, v.SavedSnapshot(), []TextEdit{{Range{0, 3}, "one"}})
	if err != nil {
		t.Fatal(err)
	}
	count := len(v.undo)
	if !v.ApplyPreparedEdit(noOp) || len(v.undo) != count || v.Dirty() {
		t.Fatal("identical replacement added undo or changed dirty state")
	}
}

func TestViewStateIDAndRecordUndoCheckpoint(t *testing.T) {
	v := newTestView(t, "keep\n")
	initialID := v.StateID()
	if initialID == 0 {
		t.Fatal("expected non-zero initial StateID")
	}

	v.RecordUndoCheckpoint()
	afterCheckpointID := v.StateID()
	if afterCheckpointID == initialID {
		t.Fatalf("RecordUndoCheckpoint did not advance StateID (%d)", afterCheckpointID)
	}
	if !v.Undo() {
		t.Fatal("Undo() returned false after RecordUndoCheckpoint")
	}
	if got := v.StateID(); got != initialID {
		t.Fatalf("after Undo StateID = %d, want %d", got, initialID)
	}
	if !v.Redo() {
		t.Fatal("Redo() returned false after Undo")
	}
	if got := v.StateID(); got != afterCheckpointID {
		t.Fatalf("after Redo StateID = %d, want %d", got, afterCheckpointID)
	}
}
