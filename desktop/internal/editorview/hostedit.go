package editorview

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// What a plugin backend may do to a document through the host: read positions in
// the contract's terms (UTF-16 columns) and change the text as one undoable step.
// The checks that need Core's rules (permissions, versions, limits) live with the
// caller; this file only keeps the view's own invariants.

var (
	// ErrPosition reports a position that is outside the text or splits a
	// surrogate pair.
	ErrPosition = errors.New("editorview: position is outside the text")
	// ErrOverlap reports edits whose ranges overlap or are out of order.
	ErrOverlap = errors.New("editorview: edits overlap")
	// ErrReadOnly reports a view that does not take changes.
	ErrReadOnly = errors.New("editorview: the document is read-only")
	// ErrComposing reports an active input-method composition, which an outside
	// change would corrupt.
	ErrComposing = errors.New("editorview: input method composition is active")
)

// Range is a half-open span of byte offsets of the current text.
type Range struct{ Start, End int }

// TextEdit replaces a byte range with Text.
type TextEdit struct {
	Range
	Text string
}

// SetReadOnly makes the view refuse every change. Undo history of a read-only
// view stays empty, so nothing can bring text back in.
func (v *View) SetReadOnly(on bool) { v.readOnly = on }

// ReadOnly reports whether the view refuses changes.
func (v *View) ReadOnly() bool { return v.readOnly }

// LineEnding is "crlf" when the first line break is \r\n and "lf" otherwise.
func (v *View) LineEnding() string {
	if v.text.LineCount() > 1 {
		if end := v.text.LineEnd(0); end > 0 && v.text.ByteAt(end-1) == '\r' {
			return "crlf"
		}
	}
	return "lf"
}

// lineContentSpan excludes CR in CRLF, but keeps a bare CR at EOF.
func lineContentSpan(text rope.Rope, line int) (int, int) {
	start, end := text.LineSpan(line)
	if end > start && end < text.Len() && text.ByteAt(end-1) == '\r' {
		end--
	}
	return start, end
}

// OffsetOfSnapshot resolves a zero-based line and UTF-16 column against immutable editor text.
// Unlike ByteOffset, a column past the line or inside a surrogate pair is an error.
func OffsetOfSnapshot(text rope.Rope, line, column int) (int, error) {
	if line < 0 || line >= text.LineCount() || column < 0 {
		return 0, ErrPosition
	}
	start, end := lineContentSpan(text, line)
	offset, ok := text.UTF16Offset(start, end, column)
	if !ok {
		return 0, ErrPosition
	}
	return offset, nil
}

// PositionOf is the zero-based line and UTF-16 column of a byte offset.
func (v *View) PositionOf(offset int) (line, column int) {
	offset = min(max(offset, 0), v.text.Len())
	return v.positionAt(offset)
}

// SelectionOffsets are the selection's anchor and active (caret) offsets.
func (v *View) SelectionOffsets() (anchor, active int) { return v.anchor, v.caret }

// SetSelection selects from anchor to active and reveals the active end on the
// next paint. Both must be offsets of the current text.
func (v *View) SetSelection(anchor, active int) bool {
	if v.preedit.Composing || anchor < 0 || active < 0 || anchor > v.text.Len() || active > v.text.Len() {
		return false
	}
	if len(v.docs.active) > 0 || v.docs.activeDirty {
		v.expandDocBlocksInLineRange(v.text.LineOf(min(anchor, active)), v.text.LineOf(max(anchor, active)))
	}
	v.anchor, v.caret = anchor, active
	v.goal, v.lastKind, v.reveal = -1, editOther, true
	v.clearCursorHistory()
	v.moved()
	v.pauseTypewriter()
	return true
}

// ApplyEdits applies non-overlapping edits, given in ascending order of their
// ranges, as one undo step and one change to the language-server session. The
// caret ends after the last replacement. Nothing is changed when any edit is
// refused.
func (v *View) ApplyEdits(edits []TextEdit) error {
	return v.applyEdits(edits, nil, nil)
}

// EditSelection is directed, with zero-based lines and UTF-16 columns.
type EditSelection struct {
	AnchorLine, AnchorColumn, ActiveLine, ActiveColumn int
}

func (s EditSelection) offsets(text rope.Rope) (int, int, error) {
	a, err := OffsetOfSnapshot(text, s.AnchorLine, s.AnchorColumn)
	if err != nil {
		return 0, 0, err
	}
	b, err := OffsetOfSnapshot(text, s.ActiveLine, s.ActiveColumn)
	return a, b, err
}

// ApplyEditsWithSelection records the custom editor's selection in the same
// undo step as the text. Neither endpoint is applied until both ranges pass.
func (v *View) ApplyEditsWithSelection(edits []TextEdit, before, after EditSelection) error {
	return v.applyEdits(edits, &before, &after)
}

func (v *View) applyEdits(edits []TextEdit, original, result *EditSelection) error {
	switch {
	case v.readOnly:
		return ErrReadOnly
	case v.preedit.Composing:
		return ErrComposing
	}
	last := 0
	for _, e := range edits {
		if e.Start < last || e.End < e.Start || e.End > v.text.Len() ||
			inside(v.text, e.Start) || inside(v.text, e.End) {
			if e.Start < last && e.Start >= 0 {
				return ErrOverlap
			}
			return ErrPosition
		}
		last = e.End
	}
	// Build the result from the back so earlier offsets stay valid, then let the
	// rope diff find the one span that changed.
	after := v.text
	caret := 0
	for _, e := range slices.Backward(edits) {
		after = after.Replace(e.Start, e.End, []byte(e.Text))
	}
	if len(edits) > 0 {
		shift := 0
		for _, e := range edits[:len(edits)-1] {
			shift += len(e.Text) - (e.End - e.Start)
		}
		tail := edits[len(edits)-1]
		caret = tail.Start + shift + len(tail.Text)
	}
	anchor := caret
	var oldAnchor, oldCaret int
	if original != nil {
		var err error
		oldAnchor, oldCaret, err = original.offsets(v.text)
		if err != nil {
			return err
		}
		anchor, caret, err = result.offsets(after)
		if err != nil {
			return err
		}
	}
	start, oldEnd, newEnd := rope.Diff(v.text, after)
	if start == oldEnd && start == newEnd {
		return nil
	}
	text, _ := after.Substring(start, newEnd)
	kind := editOther
	if original == nil && len(edits) == 1 {
		switch {
		case start == oldEnd && len(text) > 0 && !strings.ContainsRune(text, '\n') && utf8.RuneCountInString(text) == 1:
			kind = editTyping
		case len(text) == 0 && oldEnd > start:
			if deleted, _ := v.text.Substring(start, oldEnd); !strings.ContainsRune(deleted, '\n') && utf8.RuneCountInString(deleted) == 1 {
				kind = editDeleting
			}
		}
	}
	if original != nil {
		v.anchor, v.caret = oldAnchor, oldCaret
	}
	v.edit(start, oldEnd, text, kind)
	if original != nil {
		v.SetSelection(anchor, caret)
		return nil
	}
	v.anchor, v.caret = min(anchor, v.text.Len()), min(caret, v.text.Len())
	v.moved()
	return nil
}

// ApplyExternalText synchronizes the view to text from an external source (such
// as host undo/redo or concurrent disk/AI edits) via an incremental rope diff.
// Unlike ShowContent, it preserves scroll offset, untouched doc-block layouts,
// and caret continuity without emitting OnEdit or recording local undo.
func (v *View) ApplyExternalText(text string) (Edit, bool) {
	after := rope.New([]byte(text))
	start, oldEnd, newEnd := rope.Diff(v.text, after)
	if start == oldEnd && start == newEnd {
		return Edit{}, false
	}
	replaced, _ := after.Substring(start, newEnd)
	change := v.editBetween(start, oldEnd, replaced)
	firstLine, oldLast, oldCount := v.text.LineOf(start), v.text.LineOf(oldEnd), v.text.LineCount()
	before := v.text
	v.text = after
	v.textChanged()
	newLast := v.text.LineOf(newEnd)
	v.measureEdited(firstLine, newLast, false, 0)
	v.keepStops(firstLine, oldLast, newLast, start-v.text.LineStart(firstLine))
	v.hl.Edit(v.text, start, oldEnd, newEnd)
	v.shiftColors(start, oldEnd, newEnd)
	v.shiftInlayHints(before, start, oldEnd, newEnd)
	v.spliceRows(firstLine, oldLast, newLast, oldCount)
	v.reflowShiftedInlayRows()

	delta := newEnd - oldEnd
	maxLen := v.text.Len()
	if v.caret >= start && v.caret <= oldEnd {
		v.anchor, v.caret = min(newEnd, maxLen), min(newEnd, maxLen)
	} else {
		if v.caret > oldEnd {
			v.caret += delta
		}
		if v.anchor > oldEnd {
			v.anchor += delta
		} else if v.anchor > start {
			v.anchor = newEnd
		}
		v.caret = min(max(v.caret, 0), maxLen)
		v.anchor = min(max(v.anchor, 0), maxLen)
	}
	v.extra = nil
	v.lastKind = editOther
	v.goal = -1
	if v.docs.cb.Flow && v.anchor == v.caret {
		v.caret = v.snapHiddenMarker(v.caret)
		v.anchor = v.caret
	}
	v.compare()
	prevReveal := v.reveal
	v.moved()
	// External updates must not yank the viewport back to an offscreen caret.
	v.reveal = prevReveal
	return change, true
}

func inside(text rope.Rope, offset int) bool {
	return offset > 0 && offset < text.Len() && !utf8.RuneStart(text.ByteAt(offset))
}
