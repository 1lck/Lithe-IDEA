package editorview

import (
	"unsafe"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// Three independent 10 MiB replacements fit with their tree overhead. Unlike
// the step limit this also bounds a single undo or redo: no oversized exception.
const historyByteLimit = 32 << 20

type historyBudget struct {
	rope.Retention
	limit      int64
	selections int64
}

func (v *View) historyBytes() int64 {
	return v.history.Bytes() + v.history.selections + int64(len(v.undo)+len(v.redo))*int64(unsafe.Sizeof(snapshot{}))
}

func (s snapshot) selectionBytes() int64 {
	return int64(cap(s.extra)) * int64(unsafe.Sizeof(span{}))
}

func (v *View) drop(s *snapshot) {
	v.history.Release(s.text)
	v.history.selections -= s.selectionBytes()
	*s = snapshot{}
}

func (v *View) discardRedo() {
	for i := range v.redo {
		v.drop(&v.redo[i])
	}
	v.redo = v.redo[:0]
}

func (v *View) clearHistory() {
	v.undo, v.redo = nil, nil
	v.multiBefore = snapshot{}
	v.history = historyBudget{limit: v.history.limit}
}

// Each stack is contiguous from the current state. Only its far end can
// be evicted without skipping an operation. Prefer the older push across
// stacks, so the inverse of the last operation is the last to go.
func (v *View) trimHistory() {
	for len(v.undo)+len(v.redo) > undoLimit || v.historyBytes() > v.history.limit {
		stack := &v.undo
		if len(v.undo) == 0 || len(v.redo) > 0 && v.redo[0].pushed < v.undo[0].pushed {
			stack = &v.redo
		}
		v.drop(&(*stack)[0])
		*stack = (*stack)[1:]
	}
}

// A text edit has already discarded redo. If a push crossed the step limit,
// the oldest undo is unconditionally due for eviction, even before charging
// this edit's bytes. Pair it with the incoming version to cancel shared edges.
func (v *View) moveAfterEdit(before rope.Rope) {
	if len(v.undo) > undoLimit {
		oldest := &v.undo[0]
		v.history.MoveAndRelease(before, v.text, oldest.text)
		v.history.selections -= oldest.selectionBytes()
		*oldest = snapshot{}
		v.undo = v.undo[1:]
	} else {
		v.history.Move(before, v.text)
	}
	v.trimHistory()
}

func (v *View) pushUndo(s snapshot) {
	v.discardRedo()
	v.history.Hold(s.text)
	v.history.selections += s.selectionBytes()
	v.undo = append(v.undo, s)
	v.nextStateID++
	v.stateID = v.nextStateID
}

// Moving between stacks swaps a history root with the current pin. Even
// though the union stays the same, the exclusive bytes can change greatly.
func (v *View) stepHistory(from, to *[]snapshot) bool {
	i := len(*from) - 1
	if i < 0 {
		return false
	}
	next, current := (*from)[i], v.snapshot()
	v.history.Swap(current.text, next.text)
	v.history.selections += current.selectionBytes() - next.selectionBytes()
	*to = append(*to, current)
	(*from)[i] = snapshot{}
	*from = (*from)[:i]
	v.trimHistory()
	v.restore(next)
	return true
}
