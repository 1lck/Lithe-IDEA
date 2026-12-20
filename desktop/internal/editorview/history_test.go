package editorview

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

func TestHistoryBudgetEvictsOldestWholeReplacements(t *testing.T) {
	v := newTestView(t, "saved")
	// Install independent strings, as successive full-file reloads do. The last
	// version is the save point and must remain clean after a round trip.
	const size = 4 << 20
	for i := range 10 {
		text := rope.FromString(strings.Repeat(string(rune('a'+i)), size))
		if !v.Reload(Content{text: text, widest: size}) {
			t.Fatalf("reload %d rejected", i)
		}
	}
	if !v.Undo() || v.text.ByteAt(0) != 'i' || !v.Dirty() || !v.Redo() || v.Dirty() {
		t.Fatal("the most recent reload must undo and redo across the save point")
	}
	steps := 0
	for steps < 10 && v.Undo() {
		steps++
		if v.text.Len() != size || v.text.ByteAt(0) != byte('j'-steps) {
			t.Fatalf("step %d crossed an evicted group or retained the original text", steps)
		}
	}
	if steps == 0 || steps >= 9 {
		t.Fatalf("kept %d old 4 MiB replacements, want a bounded nonempty suffix", steps)
	}
}

func TestHistoryBudgetDropsStackReferences(t *testing.T) {
	v := newTestView(t, "saved")
	v.typeText("one two")
	check := func(name string, slot *snapshot) {
		t.Helper()
		if slot.text.Len() != 0 || slot.extra != nil {
			t.Errorf("%s left %d bytes or selections in a dead stack slot", name, slot.text.Len())
		}
	}
	last := &v.undo[len(v.undo)-1]
	if !v.Undo() {
		t.Fatal("missing undo")
	}
	check("undo", last)
	last = &v.redo[0]
	if !v.Redo() {
		t.Fatal("missing redo")
	}
	check("redo", last)
	if !v.Undo() || !v.Undo() {
		t.Fatal("missing typing groups")
	}
	branch := v.redo
	v.RecordUndoCheckpoint()
	if v.Redo() {
		t.Fatal("redo survived a branch")
	}
	for i := range branch {
		check("branch", &branch[i])
	}
	for range undoLimit - 1 {
		v.RecordUndoCheckpoint()
	}
	first := &v.undo[0]
	v.RecordUndoCheckpoint()
	if len(v.undo) != undoLimit {
		t.Fatalf("kept %d checkpoints", len(v.undo))
	}
	check("count eviction", first)
}

func TestHistoryBudgetEditAtStepLimit(t *testing.T) {
	v := newTestView(t, "saved")
	v.extra = []span{{1, 1}}
	v.RecordUndoCheckpoint()
	v.extra = nil
	for range undoLimit - 1 {
		v.RecordUndoCheckpoint()
	}
	if v.history.selections == 0 {
		t.Fatal("checkpoint did not charge selections")
	}
	v.insert("x", editOther)
	if len(v.undo) != undoLimit || v.history.selections != 0 || v.history.Bytes() != 0 {
		t.Fatalf("step eviction: %d steps, %d selection bytes, %d text bytes", len(v.undo), v.history.selections, v.history.Bytes())
	}
	if !v.Undo() || v.Dirty() || !v.Redo() || !v.Dirty() {
		t.Fatal("step eviction broke the latest edit")
	}
	v.history.limit = 1
	v.insert("y", editOther)
	if v.historyBytes() != 0 || v.Undo() || v.Redo() {
		t.Fatal("step eviction skipped the byte limit")
	}
}

func TestHistoryBudgetSavedMergedRemoteAndPrepared(t *testing.T) {
	v := newTestView(t, "base")
	v.history.limit = 4096
	v.typeText("word")
	if len(v.undo) != 1 || v.history.Bytes() != 0 {
		t.Fatalf("typing pinned intermediate versions: %d groups, %d bytes", len(v.undo), v.history.Bytes())
	}
	saved := v.text
	v.MarkSaved(saved)
	if v.history.Bytes() == 0 || v.Dirty() {
		t.Fatal("moving save point did not charge the old baseline")
	}
	v.RecordUndoCheckpoint()
	if !v.ApplyEdit(Edit{Text: "remote"}, false) || len(v.undo) != 2 || !v.Dirty() {
		t.Fatal("remote edit created history or lost the save point")
	}
	if !v.Undo() || !v.text.Same(saved) || v.Dirty() || !v.Redo() || !v.Dirty() {
		t.Fatal("remote edit broke checkpoint restore")
	}
	if !v.Undo() || !v.ApplyEdit(Edit{Text: "branch"}, false) || v.Redo() {
		t.Fatal("remote branch kept redo")
	}
	for _, single := range []bool{true, false} {
		e := TextEdit{Range{0, v.text.Len()}, strings.Repeat("x", 8192)}
		var p PreparedEdit
		var err error
		if single {
			p, err = PrepareSingleEdit(v.text, v.saved, e, v.WrapColumns())
		} else {
			p, err = PrepareEdits(v.text, v.saved, []TextEdit{e})
		}
		if err != nil || !v.ApplyPreparedEdit(p) || v.ApplyPreparedEdit(p) || !v.Undo() {
			t.Fatalf("prepared single=%t: apply, stale rejection or undo failed: %v", single, err)
		}
		if v.Redo() || v.historyBytes() != 0 {
			t.Fatalf("oversize redo survived: %d bytes", v.historyBytes())
		}
	}
}

func TestHistoryBudgetLastSliceAndOversizedStep(t *testing.T) {
	v := newTestView(t, "")
	v.history.limit = 8192
	v.insert(strings.Repeat("x", 64<<10), editOther)
	// Leave one byte of the backing string alive, then delete it in the
	// same group. The second edit has no push but changes the cost by 64 KiB.
	v.edit(1, v.text.Len(), "", editDeleting)
	if len(v.undo) != 2 || v.history.Bytes() >= 8192 {
		t.Fatalf("a live backing string was charged: %d groups, %d bytes", len(v.undo), v.history.Bytes())
	}
	v.edit(0, 1, "", editDeleting)
	if v.Undo() || v.historyBytes() != 0 || v.Dirty() {
		t.Fatal("a merged group exceeded the hard limit or was split")
	}
	v.insert("ok", editOther)
	if !v.Undo() || !v.Redo() || v.contents() != "ok" {
		t.Fatal("small edits after an oversized group must be undoable")
	}
}

func TestHistoryBudgetRedoAndBranch(t *testing.T) {
	v := newTestView(t, "")
	v.history.limit = 2500
	for _, ch := range []string{"a", "b", "c"} {
		v.edit(0, v.text.Len(), strings.Repeat(ch, 900), editOther)
	}
	if !v.Undo() || !v.Undo() || !v.Undo() || v.Dirty() {
		t.Fatal("saved root or current root charged")
	}
	// Three old versions now cost more than the budget; only a and b fit.
	if len(v.redo) != 2 || !v.Redo() || v.text.ByteAt(0) != 'a' || !v.Redo() || v.text.ByteAt(0) != 'b' || v.Redo() {
		t.Fatal("redo should discard its far end, not its next operation")
	}
	if !v.Undo() || !v.ApplyEdit(Edit{Text: "x"}, true) || v.Redo() || v.history.Bytes() >= 1800 {
		t.Fatal("branch retained a discarded redo root")
	}
	v.ShowContent(Prepare([]byte("other")))
	if v.historyBytes() != 0 || v.Undo() || v.Redo() || v.Dirty() {
		t.Fatal("ShowContent kept history")
	}
	v.typeText("x")
	v.Close()
	if v.historyBytes() != 0 || v.undo != nil || v.redo != nil {
		t.Fatal("close kept history")
	}
}

func TestHistoryBudgetSharedPreparedVersionsAndMultiCaret(t *testing.T) {
	v := newTestView(t, strings.Repeat("a", 256<<10))
	v.history.limit = 128 << 10
	for i := range 10 {
		p, err := PrepareSingleEdit(v.text, v.saved, TextEdit{Range{i, i + 1}, "b"}, v.WrapColumns())
		if err != nil || !v.ApplyPreparedEdit(p) {
			t.Fatalf("edit %d: %v", i, err)
		}
	}
	if len(v.undo) != 10 || v.history.Bytes() <= 0 || v.historyBytes() > v.history.limit {
		t.Fatalf("shared prepared edits: %d groups, %d bytes", len(v.undo), v.historyBytes())
	}
	v.extra = []span{{20, 20}}
	v.typeText("x")
	if v.multiBefore.text.Len() != 0 || v.multiBefore.extra != nil || !v.Undo() || len(v.extra) != 1 {
		t.Fatal("multi-caret group leaked scratch or lost selections")
	}
}
