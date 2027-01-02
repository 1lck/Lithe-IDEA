package editorview

import (
	"errors"
	"testing"

	"github.com/vivaui/viva/markdown"
)

func TestApplyEditsIsOneUndoStepAndReportsOneChange(t *testing.T) {
	v := newTestView(t, "alpha\nbeta\ngamma\n")
	var reported []Edit
	v.cfg.OnEdit = func(e Edit) { reported = append(reported, e) }
	a, _ := OffsetOfSnapshot(v.text, 0, 0)
	b, _ := OffsetOfSnapshot(v.text, 2, 5)
	if err := v.ApplyEdits([]TextEdit{{Range{a, a + 5}, "ALPHA"}, {Range{b, b}, "!"}}); err != nil {
		t.Fatal(err)
	}
	if got := v.contents(); got != "ALPHA\nbeta\ngamma!\n" {
		t.Fatalf("text = %q", got)
	}
	if len(v.undo) != 1 || len(reported) != 1 {
		t.Fatalf("undo steps %d, reported changes %d, want one each", len(v.undo), len(reported))
	}
	if !v.Undo() || v.contents() != "alpha\nbeta\ngamma\n" {
		t.Fatalf("undo = %q", v.contents())
	}
}

func TestApplyEditsRestoresCustomEditorSelection(t *testing.T) {
	const original = "甲🙂\r\nb"
	v := newTestView(t, original)
	end := len("甲🙂")
	edits := []TextEdit{{Range{0, end + 2}, ""}, {Range{len(original), len(original)}, "\r\n甲🙂"}}
	before := EditSelection{AnchorColumn: 3}
	after := EditSelection{AnchorLine: 1, AnchorColumn: 3, ActiveLine: 1}
	bad := after
	bad.AnchorColumn = 2 // splits the emoji
	if err := v.ApplyEditsWithSelection(edits, before, bad); !errors.Is(err, ErrPosition) || v.contents() != original || len(v.undo) != 0 {
		t.Fatalf("invalid result selection: %v, %q", err, v.contents())
	}
	if err := v.ApplyEditsWithSelection(edits, before, after); err != nil {
		t.Fatal(err)
	}
	check := func(text string, start int) {
		t.Helper()
		a, c := v.SelectionOffsets()
		if v.contents() != text || a != start+end || c != start {
			t.Fatalf("got %q with selection %d..%d", v.contents(), a, c)
		}
	}
	check("b\r\n甲🙂", 3)
	if !v.Undo() {
		t.Fatal("missing undo")
	}
	check(original, 0)
	if !v.Redo() {
		t.Fatal("missing redo")
	}
	check("b\r\n甲🙂", 3)
}

func TestApplyEditsRevealsCustomEditorSelection(t *testing.T) {
	v, _ := setupSimpleDocView(t, "start\n# Value\nend", []DocBlockCandidate{
		{StartLine: 1, EndLine: 1, ContentHash: 1},
	}, map[uint64]markdown.Document{1: makeTestMarkdownDoc("# Value")}, nil)
	if !v.DocBlockRendered(1) {
		t.Fatal("expected a rendered heading")
	}
	selection := EditSelection{AnchorLine: 1, ActiveLine: 1, ActiveColumn: 4}
	if err := v.ApplyEditsWithSelection([]TextEdit{{Range{0, 1}, "s"}}, EditSelection{}, selection); err != nil || len(v.undo) != 0 || !v.DocBlockRendered(1) {
		t.Fatalf("unchanged edit affected selection or history: %v", err)
	}
	if err := v.ApplyEditsWithSelection([]TextEdit{{Text: "!"}}, EditSelection{}, selection); err != nil {
		t.Fatal(err)
	}
	if v.DocBlockRendered(1) {
		t.Fatal("selection is hidden inside the rendered heading")
	}
}

func TestApplyEditsRefusesBadRanges(t *testing.T) {
	v := newTestView(t, "a😀b")
	if err := v.ApplyEdits([]TextEdit{{Range{1, 5}, "x"}, {Range{0, 1}, "y"}}); !errors.Is(err, ErrOverlap) {
		t.Fatalf("out of order = %v", err)
	}
	if err := v.ApplyEdits([]TextEdit{{Range{2, 3}, "x"}}); !errors.Is(err, ErrPosition) {
		t.Fatalf("inside a character = %v", err)
	}
	if v.contents() != "a😀b" || len(v.undo) != 0 {
		t.Fatalf("a refused batch changed the view: %q", v.contents())
	}
}

func TestOffsetOfSnapshotRefusesWhatByteOffsetClamps(t *testing.T) {
	v := newTestView(t, "a😀b\r\nxy")
	if off, err := OffsetOfSnapshot(v.text, 0, 3); err != nil || off != 5 {
		t.Fatalf("OffsetOfSnapshot(0,3) = %d %v", off, err)
	}
	if _, err := OffsetOfSnapshot(v.text, 0, 2); !errors.Is(err, ErrPosition) {
		t.Fatalf("inside a surrogate pair = %v", err)
	}
	if _, err := OffsetOfSnapshot(v.text, 0, 5); !errors.Is(err, ErrPosition) {
		t.Fatalf("past the line, into its CRLF = %v", err)
	}
	if _, err := OffsetOfSnapshot(v.text, 2, 0); !errors.Is(err, ErrPosition) {
		t.Fatalf("past the last line = %v", err)
	}
	if v.LineEnding() != "crlf" {
		t.Fatal("line ending")
	}
}

func TestReadOnlyViewRefusesEdits(t *testing.T) {
	v := newTestView(t, "abc")
	v.SetReadOnly(true)
	if err := v.ApplyEdits([]TextEdit{{Range{0, 1}, "x"}}); !errors.Is(err, ErrReadOnly) {
		t.Fatal(err)
	}
	v.insert("zzz", editTyping)
	if v.contents() != "abc" {
		t.Fatalf("typing changed a read-only view: %q", v.contents())
	}
}

func TestApplyEditsCoalescesContinuousTypingUndo(t *testing.T) {
	v := newTestView(t, "")
	for i, ch := range "hello" {
		if err := v.ApplyEdits([]TextEdit{{Range{i, i}, string(ch)}}); err != nil {
			t.Fatal(err)
		}
	}
	if v.contents() != "hello" {
		t.Fatalf("contents = %q, want hello", v.contents())
	}
	if len(v.undo) != 1 {
		t.Fatalf("continuous typing created %d undo steps, want 1", len(v.undo))
	}
	if !v.Undo() || v.contents() != "" {
		t.Fatalf("single undo after typing = %q, want empty", v.contents())
	}
}

func TestApplyExternalTextPreservesScrollAndSkipsOnEdit(t *testing.T) {
	v := newTestView(t, "line0\nline1\nline2\nline3\n")
	v.scroll = 42
	v.SetSelection(len("line0\nline1\n"), len("line0\nline1\n"))
	called := 0
	v.cfg.OnEdit = func(Edit) { called++ }

	edit, ok := v.ApplyExternalText("line0\nline1\nline2 updated\nline3\n")
	if !ok {
		t.Fatal("expected external edit to apply")
	}
	if called != 0 {
		t.Fatalf("ApplyExternalText emitted %d OnEdit callbacks, want 0", called)
	}
	if v.scroll != 42 {
		t.Fatalf("scroll changed to %v, want 42", v.scroll)
	}
	if edit.StartLine != 2 || edit.Text != " updated" {
		t.Fatalf("unexpected diff edit: %+v", edit)
	}
}
