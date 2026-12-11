package editorview

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// PreparedEdit is an immutable native text replacement laid out on a worker.
// Core has already planned the edit; this only prepares the native rope and reporting span.
type PreparedEdit struct {
	before, after, saved         rope.Rope
	dirty                        bool
	change                       Edit
	caret, widest                int
	caretLineNumber, caretColumn int
	// start, end and newEnd are the bytes of before the edits replace and where they end in
	// after, as rope.Diff measured them on the worker.
	start, end, newEnd int
	// Single replacements retain incremental syntax and row indexes, including for
	// very large files. Their affected line measurements are prepared on the worker.
	incremental                    bool
	first, oldLast, newLast, lines int
	wrapColumns                    int
	wraps                          []lineWrap
	rows                           map[int][]wrapRow
}

// WrapColumns captures the native layout width for preparing edits on a worker.
func (v *View) WrapColumns() int { return v.wrapCols }

// PrepareSingleEdit lays out one Core-planned replacement on a worker. It reads
// affected lines only and leaves the rest of the rope and view indexes reusable.
func PrepareSingleEdit(before, saved rope.Rope, edit TextEdit, wrapColumns int) (PreparedEdit, error) {
	if edit.Start < 0 || edit.End < edit.Start || edit.End > before.Len() || inside(before, edit.Start) || inside(before, edit.End) {
		return PreparedEdit{}, ErrPosition
	}
	after := before.Replace(edit.Start, edit.End, []byte(edit.Text))
	p := PreparedEdit{before: before, after: after, saved: saved, dirty: !after.Equal(saved), incremental: true, wrapColumns: wrapColumns}
	if before.Equal(after) {
		p.after = before
		return p, nil
	}
	p.start, p.end, p.newEnd = edit.Start, edit.End, edit.Start+len(edit.Text)
	p.first, p.oldLast, p.lines = before.LineOf(edit.Start), before.LineOf(edit.End), before.LineCount()
	p.newLast = after.LineOf(p.newEnd)
	p.widest = widestLine(after, p.first, p.newLast)
	if wrapColumns > 0 {
		p.wraps = make([]lineWrap, p.newLast-p.first+1)
		for i := range p.wraps {
			line := p.first + i
			start, end := after.LineStart(line), after.LineEnd(line)
			cells := rangeCells(after, start, end, 0)
			w := lineWrap{cells: int32(min(cells, 1<<30)), exact: true, rows: 1}
			if cells > wrapColumns {
				rows := wrapRange(nil, after, start, end, wrapColumns)
				w.rows = int32(len(rows))
				if len(p.rows) < rowCacheLimit {
					if p.rows == nil {
						p.rows = make(map[int][]wrapRow)
					}
					p.rows[line] = rows
				}
			}
			p.wraps[i] = w
		}
	}
	p.change.StartLine, p.change.StartColumn = SnapshotUTF16(before, edit.Start)
	p.change.EndLine, p.change.EndColumn = SnapshotUTF16(before, edit.End)
	p.change.Text, p.caret = edit.Text, p.newEnd
	p.caretLineNumber, p.caretColumn = SnapshotUTF16(after, p.caret)
	return p, nil
}

// PrepareEdits must run off the UI thread. A bulk replacement builds its rope and
// measures width here, so applying the result does not rebuild a document in Paint.
func PrepareEdits(before, saved rope.Rope, edits []TextEdit) (PreparedEdit, error) {
	after := before
	last := 0
	for _, e := range edits {
		if e.Start < last {
			return PreparedEdit{}, ErrOverlap
		}
		if e.Start < 0 || e.End < e.Start || e.End > before.Len() || inside(before, e.Start) || inside(before, e.End) {
			return PreparedEdit{}, ErrPosition
		}
		last = e.End
	}
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		after = after.Replace(e.Start, e.End, []byte(e.Text))
	}
	prepared := PreparedEdit{before: before, after: after, saved: saved, dirty: !after.Equal(saved)}
	if len(edits) == 0 {
		return prepared, nil
	}
	start, end, newEnd := rope.Diff(before, after)
	if start == end && start == newEnd {
		prepared.after = before
		return prepared, nil
	}
	prepared.start, prepared.end, prepared.newEnd = start, end, newEnd
	prepared.widest = widestOf(after)
	text, _ := after.Substring(start, newEnd)
	prepared.change.Text = strings.Clone(text)
	prepared.change.StartLine, prepared.change.StartColumn = SnapshotUTF16(before, start)
	prepared.change.EndLine, prepared.change.EndColumn = SnapshotUTF16(before, end)
	tail := edits[len(edits)-1]
	prepared.caret = tail.Start + len(tail.Text)
	for _, e := range edits[:len(edits)-1] {
		prepared.caret += len(e.Text) - (e.End - e.Start)
	}
	return prepared, nil
}

// Snapshot returns the replacement text prepared on the worker.
func (p PreparedEdit) Snapshot() rope.Rope { return p.after }

// ApplyPreparedEdit keeps saved contents and undo history while replacing the native
// buffer. A stale result, composing input or a read-only view changes nothing.
func (v *View) ApplyPreparedEdit(prepared PreparedEdit) bool {
	if v.readOnly || v.preedit.Composing || !v.text.Same(prepared.before) || !v.saved.Same(prepared.saved) || prepared.incremental && v.wrapCols != prepared.wrapColumns {
		return false
	}
	if v.text.Same(prepared.after) {
		return true
	}
	v.undo = append(v.undo, v.snapshot())
	if len(v.undo) > undoLimit {
		v.undo = v.undo[len(v.undo)-undoLimit:]
	}
	v.redo = v.redo[:0]
	v.extra = nil
	if !prepared.incremental {
		v.ClearInlayHints()
	}
	v.text = prepared.after
	if prepared.incremental && len(v.vim.marks) > 0 {
		v.vimShiftMarks(prepared.start, prepared.end, prepared.newEnd-prepared.start)
	}
	if prepared.incremental {
		v.widest = max(v.widest, prepared.widest)
		v.caretLine = lineCells{}
	} else {
		v.widest = prepared.widest
	}
	v.revision++
	v.clearCursorHistory()
	if prepared.incremental {
		v.keepStops(prepared.first, prepared.oldLast, prepared.newLast, prepared.start-v.text.LineStart(prepared.first))
		v.hl.Edit(v.text, prepared.start, prepared.end, prepared.newEnd)
	} else {
		v.hl.SetText(v.text)
	}
	v.shiftColors(prepared.start, prepared.end, prepared.newEnd)
	if prepared.incremental {
		v.shiftInlayHints(prepared.before, prepared.start, prepared.end, prepared.newEnd)
		v.splicePreparedRows(prepared.first, prepared.oldLast, prepared.newLast, prepared.lines, prepared.wraps, prepared.rows)
		v.reflowShiftedInlayRows()
	} else {
		v.forgetRows()
	}
	v.anchor, v.caret = prepared.caret, prepared.caret
	if prepared.incremental {
		v.caretUTF16Text, v.caretUTF16Offset = v.text, v.caret
		v.caretUTF16Line, v.caretUTF16Column, v.caretUTF16Valid = prepared.caretLineNumber, prepared.caretColumn, true
	}
	v.lastKind, v.goal = editOther, -1
	v.dirty = prepared.dirty
	v.moved()
	v.reportEdit(prepared.change)
	return true
}

// SnapshotUTF16 computes the native line and UTF-16 column of a byte offset. Call on a
// worker for unbounded source lines; capturing the offset and immutable rope is O(1).
func SnapshotUTF16(snapshot rope.Rope, at int) (line, column int) {
	at = min(max(at, 0), snapshot.Len())
	line = snapshot.LineOf(at)
	snapshot.Chunks(snapshot.LineStart(line), at, func(chunk string) bool {
		for _, r := range chunk {
			column++
			if r > 0xffff {
				column++
			}
		}
		return true
	})
	return
}
