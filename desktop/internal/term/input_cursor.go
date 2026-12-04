package term

// Moving the shell's cursor to a clicked cell. A terminal has no way to place
// another program's cursor, so the owner sends cursor keys, and the shell's own
// line editor decides what they do. That is only sound while the cursor is on
// the line being edited, which the shell's OSC 133 markers delimit: B, the end
// of the prompt, is where the input starts, and A, C and D end it.

// maxInputMove bounds the cursor keys one click may ask for, so a line pasted
// from a huge buffer cannot turn a click into a flood.
const maxInputMove = 4096

// markPromptStart records the cursor at OSC 133 A as the start of the shell's
// prompt. The shell's line editor redraws the prompt after a resize from the
// rows it last drew it on, so reflowing those rows would make it draw a second
// copy; a resize leaves the prompt and input alone while this is set. Only the
// owning shell's marker counts, and a cursor with a pending wrap has no settled
// position yet. A shell that has not reported a command start is not trusted
// either: without OSC 133 C nothing ends the prompt before a command writes, and
// a resize would then keep the command's output aside as the prompt and clear
// it at the next print.
func (t *Terminal) markPromptStart(own bool) {
	t.promptActive, t.promptDrawing, t.promptWrote, t.promptStale = false, false, false, false
	t.dropPromptRows()
	if !own || !t.commandMarks || t.onAlt || t.pend {
		return
	}
	t.promptLine = t.scrolled + uint64(t.cy) + 1
	t.promptStart = t.cx
	t.promptDrawing = true
	t.promptActive = true
}

// notePromptWrite records the column where the prompt's own text begins on its
// first row. OSC 133 A is printed from PROMPT_COMMAND/precmd before PS1 is
// expanded, so a prefix inside PS1 — such as the first-prompt line clear
// (\r\e[2K) after SSH injection, or a prompt that returns to column zero — moves
// the cursor left before any character of the prompt is written.
func (t *Terminal) notePromptWrite() {
	if !t.promptDrawing || t.onAlt || int(t.promptLine)-1-int(t.scrolled) != t.cy {
		return
	}
	if !t.promptWrote || t.cx < t.promptStart {
		t.promptStart = t.cx
		t.promptWrote = true
	}
}

// notePromptColumn follows leftward cursor motion on the prompt's first row
// before any prompt text is written, so an empty or newline-leading PS1 after
// \r\e[2K still records column zero rather than the pre-clear cursor column.
func (t *Terminal) notePromptColumn() {
	if t.promptDrawing && !t.promptWrote && !t.onAlt && !t.pend &&
		int(t.promptLine)-1-int(t.scrolled) == t.cy && t.cx < t.promptStart {
		t.promptStart = t.cx
	}
}

// markInputStart records the cursor at OSC 133 B as the start of the input. Only
// the owning shell's marker counts: a program that echoes the sequence must not
// be taken for a prompt. A cursor with a pending wrap has no settled position
// yet, so it records nothing.
func (t *Terminal) markInputStart(own bool) {
	t.inputStartSet = false
	if own {
		t.notePromptColumn()
		t.promptDrawing = false
	}
	if !own || t.onAlt || t.pend {
		return
	}
	t.inputStart = Point{Line: t.scrolled + uint64(t.cy) + 1, Column: t.cx}
	t.inputStartSet = true
}

// InputMove is the number of characters the shell's editing cursor has to move
// to stand on the cell at position: negative to the left, zero when it already
// is there. ok is false whenever the move cannot be derived from the screen:
// the shell is not at a prompt it reported, the cell is outside the input, or
// the input is not one soft-wrapped logical line. A cell past the end of the
// text counts as the end of the text, so the move never asks the shell for
// more than it has.
//
// Characters are counted, not cells, because that is what cursor keys step
// over: the second cell of a wide character is skipped.
func (t *Terminal) InputMove(position Position) (moves int, ok bool) {
	if !t.inputStartSet || t.onAlt || t.pend ||
		position.Row < 0 || position.Row >= t.rows || position.Column < 0 || position.Column >= t.cols {
		return 0, false
	}
	base, count := t.lineBase(), uint64(t.bufferLineCount())
	target := t.PointAt(position)
	cursor := Point{Line: t.scrolled + uint64(t.cy) + 1, Column: t.cx}
	start := t.inputStart
	last := max(target.Line, cursor.Line)
	if pointLess(target, start) || pointLess(cursor, start) || start.Line < base || last-base >= count {
		return 0, false
	}
	for line := start.Line; line < last; line++ {
		if !t.bufferLine(int(line - base)).wrapped {
			return 0, false
		}
	}
	// The input ends on the last row of its soft-wrapped run, at the end of what
	// is written there; a click further right means the end.
	if target.Line == last {
		limit := t.bufferLine(int(last - base)).contentWidth()
		if cursor.Line == last {
			limit = max(limit, cursor.Column)
		}
		target.Column = min(target.Column, limit)
	}
	if row := t.bufferLine(int(target.Line - base)); target.Column < len(row.cells) &&
		row.cells[target.Column].Attr&WideTail != 0 && target.Column > 0 {
		target.Column--
	}
	if pointLess(target, start) {
		return 0, false
	}
	sign, from, to := 1, cursor, target
	if pointLess(target, cursor) {
		sign, from, to = -1, target, cursor
	}
	moves = t.charactersBetween(from, to, base)
	if moves > maxInputMove {
		return 0, false
	}
	return sign * moves, true
}

// charactersBetween counts the characters from one buffer point up to, not
// including, a later one. Cells a row never wrote are empty characters.
func (t *Terminal) charactersBetween(from, to Point, base uint64) int {
	total := 0
	for line := from.Line; line <= to.Line; line++ {
		first, stop := 0, t.cols
		if line == from.Line {
			first = from.Column
		}
		if line == to.Line {
			stop = to.Column
		}
		cells := t.bufferLine(int(line - base)).cells
		for column := first; column < stop; column++ {
			if column >= len(cells) || cells[column].Attr&WideTail == 0 {
				total++
			}
		}
	}
	return total
}
