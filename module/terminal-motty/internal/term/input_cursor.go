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
	t.editReset = false
	t.EndMultilineInput()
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
	start := Point{Line: t.scrolled + uint64(t.cy) + 1, Column: t.cx}
	if !t.inputStartSet || start != t.inputStart {
		t.EndMultilineInput()
	}
	t.inputStartSet = false
	t.editReset = false
	if own {
		t.notePromptColumn()
		t.promptDrawing = false
	}
	if !own || t.onAlt || t.pend {
		return
	}
	t.inputStart = start
	t.inputStartSet = true
}

// BeginMultilineInput lets InputMove cross explicit newlines in the shell's
// editing buffer after a bracketed multiline paste. Ordinary output and PS2
// prompts can contain hard line breaks too, so a break by itself is ambiguous.
func (t *Terminal) BeginMultilineInput() {
	if t.inputStartSet && t.modes.BracketedPaste && !t.onAlt {
		t.multilineInputBottom = max(t.multilineInputBottom, t.scrolled+uint64(t.cy)+1)
	}
}

// noteEditedRow extends the multiline edit range to the row the shell's line
// editor left the cursor on. Recalling a multiline history entry repaints the
// buffer across hard-broken rows with the cursor on one of them, so no
// bracketed paste is involved, while temporary rows the editor draws below the
// input (a completion list) leave the cursor back on the input row. A
// continuation prompt (PS2) ends the previous edit session in bracketed paste
// mode before it is printed, so rows below it are not taken for input.
func (t *Terminal) noteEditedRow() {
	if !t.inputStartSet || t.onAlt {
		return
	}
	line := t.scrolled + uint64(t.cy) + 1
	if t.multilineInputBottom != 0 {
		t.multilineInputBottom = max(t.multilineInputBottom, line)
		return
	}
	if t.editReset || !t.modes.BracketedPaste || line <= t.inputStart.Line {
		return
	}
	t.multilineInputBottom = line
}

// EndMultilineInput stops treating hard line breaks as part of the current input.
func (t *Terminal) EndMultilineInput() { t.multilineInputBottom = 0 }

// InputMove is the number of characters the shell's editing cursor has to move
// to stand on the cell at position: negative to the left, zero when it already
// is there. ok is false whenever the move cannot be derived from the screen:
// the shell is not at a prompt it reported, or the cell is outside the input.
// A click beyond the text on an input row means the end of that row.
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
	bottom := t.inputBottom(base, count, cursor)
	for line := start.Line; line < last; line++ {
		if !t.bufferMeta(int(line-base)).wrapped && line >= bottom {
			return 0, false
		}
	}
	row := t.bufferLine(int(target.Line - base))
	if !row.wrapped {
		var limit int
		if target.Line <= bottom {
			limit = t.inputRowEnd(row, target.Line, cursor)
		} else {
			limit = row.contentWidth()
			if cursor.Line == target.Line {
				limit = max(limit, cursor.Column)
			}
		}
		target.Column = min(target.Column, limit)
	}
	if target.Column < len(row.cells) && row.cells[target.Column].Attr&WideTail != 0 && target.Column > 0 {
		target.Column--
	}
	if pointLess(target, start) {
		return 0, false
	}
	sign, from, to := 1, cursor, target
	if pointLess(target, cursor) {
		sign, from, to = -1, target, cursor
	}
	moves = t.charactersBetween(from, to, base, cursor)
	if moves > maxInputMove {
		return 0, false
	}
	return sign * moves, true
}

// inputBottom is the last row of the multiline edit buffer, or zero when the
// input is a single logical line. The shell's cursor can move back up and
// delete the last rows (zsh clears them with EL and moves on), so the rows the
// cursor has reached are only an upper bound: trailing rows below the cursor
// that hold nothing are not part of the buffer any more.
func (t *Terminal) inputBottom(base, count uint64, cursor Point) uint64 {
	bottom := t.multilineInputBottom
	for bottom > cursor.Line && bottom-base < count && t.bufferLine(int(bottom-base)).contentWidth() == 0 {
		bottom--
	}
	return bottom
}

// inputRowEnd is one past the last column of the editable text in a hard-broken
// row of a multiline input. The shell's cursor is always inside its buffer, so
// it bounds the row from below.
//
// Past the first row, the text ends at the row's last written cell: a line
// editor skips unchanged cells with cursor motion rather than rewriting them,
// so an empty cell between written ones is an indent or a gap inside the
// text, not the end of it. Only the row the prompt ends on can carry a right
// prompt, painted after a gap of cells the shell never wrote.
func (t *Terminal) inputRowEnd(row *line, number uint64, cursor Point) int {
	var end int
	if number == t.inputStart.Line {
		end = inputFirstRowWidth(row, t.inputStart.Column)
	} else {
		end = row.contentWidth()
	}
	if number == cursor.Line {
		end = max(end, cursor.Column)
	}
	return end
}

// inputFirstRowWidth finds the end of the editable text on the row the input
// starts on. Shells can move across unwritten cells to paint a right prompt,
// so the first unwritten cell after the input start ends the text.
func inputFirstRowWidth(row *line, first int) int {
	end := min(row.used, len(row.cells))
	for column := first; column < end; column++ {
		cell := row.cells[column]
		if cell.R == 0 && cell.Attr&WideTail == 0 {
			return column
		}
	}
	return max(first, end)
}

// charactersBetween counts characters between buffer points. Crossing an
// explicit newline takes one step, and crossing a screen wrap adds none.
func (t *Terminal) charactersBetween(from, to Point, base uint64, cursor Point) int {
	total := 0
	for line := from.Line; line <= to.Line; line++ {
		first := 0
		if line == from.Line {
			first = from.Column
		}
		row := t.bufferLine(int(line - base))
		stop := to.Column
		if line != to.Line {
			if row.wrapped {
				// A wide character can leave the last column unwritten.
				stop = row.contentWidth()
			} else {
				stop = t.inputRowEnd(row, line, cursor)
				total++
			}
		}
		cells := row.cells
		for column := first; column < stop; column++ {
			if column >= len(cells) || cells[column].Attr&WideTail == 0 {
				total++
			}
		}
	}
	return total
}
