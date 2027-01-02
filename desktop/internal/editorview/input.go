package editorview

import (
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// commandKey is the modifier of the editing chords: Command on a Mac, Control elsewhere.
func commandKey() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

// handled is a key or a chord the view took, with a frame to show what it did.
var handled = gfx.EventResult{Handled: true, Repaint: true}

// Shortcut does the chords the editor owns before the text system sees them: select all,
// copy, cut, paste, undo, redo and save. The second result is false for any other chord.
func (v *View) Shortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target != v.cfg.HitID || event.Release || event.Key != gfx.KeyUnknown {
		return gfx.EventResult{}, false
	}
	if v.vim.on && event.Modifiers == gfx.ModifierControl {
		if result, handled := v.vimChord(event.Text); handled {
			return result, true
		}
	}
	cmd := commandKey()
	shift := event.Modifiers&gfx.ModifierShift != 0
	if event.Modifiers&^gfx.ModifierShift != cmd {
		return gfx.EventResult{}, false
	}
	switch strings.ToLower(event.Text) {
	case "a":
		v.SelectAll()
	case "c":
		if len(v.extra) > 0 {
			return gfx.EventResult{Handled: true, ClipboardText: v.selectedTexts()}, true
		}
		if text := v.SelectedText(); text != "" {
			return gfx.EventResult{Handled: true, ClipboardText: text}, true
		}
		return gfx.EventResult{Handled: true}, true
	case "x":
		if len(v.extra) > 0 {
			text := v.selectedTexts()
			v.insertAll("", editOther, false)
			return gfx.EventResult{Handled: true, Repaint: true, ClipboardText: text}, true
		}
		text := v.SelectedText()
		if text == "" {
			return gfx.EventResult{Handled: true}, true
		}
		v.insert("", editOther)
		v.activateTypewriter()
		return gfx.EventResult{Handled: true, Repaint: true, ClipboardText: text}, true
	case "v":
		if v.vim.on && v.vim.mode != vimInsert && v.vim.mode != vimReplace {
			// In Normal and Visual modes the paste is a put (p), so the Vim commands see it.
			if text, err := app.ClipboardText(); err == nil {
				v.vimPasteAs(text)
				v.activateTypewriter()
			}
			break
		}
		if text, err := app.ClipboardText(); err == nil && text != "" {
			if len(v.extra) > 0 {
				v.insertAll(text, editOther, true)
			} else {
				v.insert(text, editOther)
			}
			v.activateTypewriter()
		}
	case "z":
		if shift {
			if !v.CursorRedo() {
				v.Redo()
			}
		} else if !v.CursorUndoPending() || !v.CursorUndo() {
			v.Undo()
		}
	case "y":
		if runtime.GOOS == "darwin" {
			return gfx.EventResult{}, false
		}
		if !v.CursorRedo() {
			v.Redo()
		}
	case "u":
		if shift {
			v.CursorRedo()
		} else {
			v.CursorUndo()
		}
	case "s":
		if v.cfg.Save != nil {
			v.cfg.Save()
		}
	default:
		return gfx.EventResult{}, false
	}
	return handled, true
}

// DocumentShortcut does undo, redo and save for a chord pressed where something else shows the text,
// and reports whether it was one of them.
func (v *View) DocumentShortcut(event gfx.KeyEvent) bool {
	redo := event.Modifiers&gfx.ModifierShift != 0
	if event.Release || event.Key != gfx.KeyUnknown || event.Modifiers&^gfx.ModifierShift != commandKey() {
		return false
	}
	switch key := strings.ToLower(event.Text); {
	case key == "z" && !redo:
		v.Undo()
	case key == "z", key == "y" && !redo && runtime.GOOS != "darwin":
		v.Redo()
	case key == "s" && !redo:
		if v.cfg.Save != nil {
			v.cfg.Save()
		}
	default:
		return false
	}
	return true
}

// Key moves the caret and edits with the named keys. Typed characters come as text input (see
// TextInput); the second result is false for a key of another target.
func (v *View) Key(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target != v.cfg.HitID || event.Release || v.preedit.Composing {
		return v.key(event)
	}
	before := cursorSpot{anchor: v.anchor, caret: v.caret}
	revision := v.revision
	result, ok := v.key(event)
	if ok && result.Handled && v.revision == revision && (v.anchor != before.anchor || v.caret != before.caret) {
		v.rememberCursor(before)
	}
	return result, ok
}

// key is Key without the cursor-history bookkeeping; the wrapper records the selection a
// keyboard move left, so Undo can restore it before it undoes text.
func (v *View) key(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if event.Target != v.cfg.HitID {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{Handled: true}, true
	}
	if v.preedit.Composing {
		// The input method owns the keys while it composes.
		return gfx.EventResult{Handled: true}, true
	}
	if v.vim.on && !v.vimBlockKeepsCarets() {
		v.extra = nil
	}
	if result, handled := v.vimKey(event); handled {
		return result, true
	}
	if len(v.extra) > 0 && !v.multiEdit {
		if event.Key != gfx.KeyPageUp && event.Key != gfx.KeyPageDown {
			return v.multiKey(event)
		}
		v.ClearExtraCarets()
	}
	mods := event.Modifiers
	extend := mods&gfx.ModifierShift != 0
	word := mods&gfx.ModifierAlt != 0
	if runtime.GOOS != "darwin" && mods&gfx.ModifierControl != 0 {
		word = true
	}
	edge := runtime.GOOS == "darwin" && mods&gfx.ModifierMeta != 0
	start, end := v.Selection()
	line := v.text.LineOf(v.caret)
	switch event.Key {
	case gfx.KeyLeft:
		switch {
		case edge:
			if target, ok := v.projectedLineEdge(false); ok {
				v.moveTo(target, extend)
			} else {
				v.moveTo(v.homeOf(line), extend)
			}
		case word:
			v.moveTo(v.wordLeft(v.caret), extend)
		case start != end && !extend:
			v.moveTo(start, false)
		default:
			if target, ok := v.stepProjectedHorizontal(-1, extend); ok {
				v.moveTo(target, extend)
			} else {
				v.moveTo(v.prevRune(v.caret), extend)
			}
		}
		v.noteTypewriterCaretMove()
	case gfx.KeyRight:
		switch {
		case edge:
			if target, ok := v.projectedLineEdge(true); ok {
				v.moveTo(target, extend)
			} else {
				v.moveTo(v.lineEnd(line), extend)
			}
		case word:
			v.moveTo(v.wordRight(v.caret), extend)
		case start != end && !extend:
			v.moveTo(end, false)
		default:
			if target, ok := v.stepProjectedHorizontal(+1, extend); ok {
				v.moveTo(target, extend)
			} else {
				v.moveTo(v.nextRune(v.caret), extend)
			}
		}
		v.noteTypewriterCaretMove()
	// Up and down go by rows, entering editable blocks and skipping comments.
	case gfx.KeyUp:
		if mods&gfx.ModifierAlt != 0 {
			return gfx.EventResult{}, false
		}
		if edge {
			top := 0
			if v.fold.hiddenPrefix > 0 && v.fold.hiddenPrefix < v.text.LineCount() {
				top = v.text.LineStart(v.fold.hiddenPrefix)
			}
			v.moveTo(top, extend)
		} else if !v.moveProjectedVertical(-1, extend) {
			switch row := v.caretRow(); {
			case row == 0:
				topLine := 0
				top := 0
				if v.fold.hiddenPrefix > 0 && v.fold.hiddenPrefix < v.text.LineCount() {
					topLine = v.fold.hiddenPrefix
					top = v.text.LineStart(topLine)
				}
				if v.activeDocBlockAtLine(topLine) < 0 {
					v.moveTo(top, extend)
				}
			default:
				if target := v.stepRowAcrossDocBlocks(row-1, -1); target >= 0 {
					v.vertical(target, extend)
				}
			}
		}
		v.noteTypewriterCaretMove()
	case gfx.KeyDown:
		if mods&gfx.ModifierAlt != 0 {
			return gfx.EventResult{}, false
		}
		if edge {
			v.moveTo(v.text.Len(), extend)
		} else if !v.moveProjectedVertical(+1, extend) {
			switch row := v.caretRow(); {
			case row >= v.rowCount()-1:
				if v.activeDocBlockAtLine(v.text.LineCount()-1) < 0 {
					v.moveTo(v.text.Len(), extend)
				}
			default:
				if target := v.stepRowAcrossDocBlocks(row+1, +1); target >= 0 {
					v.vertical(target, extend)
				}
			}
		}
		v.noteTypewriterCaretMove()
	case gfx.KeyHome:
		if target, ok := v.projectedLineEdge(false); ok {
			v.moveTo(target, extend)
		} else {
			v.moveTo(v.homeOf(line), extend)
		}
		v.noteTypewriterCaretMove()
	case gfx.KeyEnd:
		if target, ok := v.projectedLineEdge(true); ok {
			v.moveTo(target, extend)
		} else {
			v.moveTo(v.lineEnd(line), extend)
		}
		v.noteTypewriterCaretMove()
	case gfx.KeyPageUp, gfx.KeyPageDown:
		v.wheel = wheelMotion{}
		v.pauseTypewriter()
		if v.docs.cb.Flow {
			if event.Key == gfx.KeyPageUp {
				v.pageFlow(-1, extend)
			} else {
				v.pageFlow(1, extend)
			}
			break
		}
		rows := max(int(v.area.Height/max(v.lineH, 1))-1, 1)
		dir := 1
		if event.Key == gfx.KeyPageUp {
			rows = -rows
			dir = -1
		}
		row := v.caretRow()
		target := min(max(row+rows, 0), v.rowCount()-1)
		if stepped := v.stepRowAcrossDocBlocks(target, dir); stepped >= 0 {
			target = stepped
			v.scroll += float32(target-row) * v.lineH
			v.vertical(target, extend)
		} else {
			// No source row exists in the requested direction (for example, a rendered
			// doc comment starts or ends the file). Advance the caret to the furthest
			// reachable source row if it moves in dir, and scroll the viewport by one
			// page without letting revealCaret snap scroll back to the caret.
			nextScroll := v.scroll + float32(rows)*v.lineH
			if fallback := v.stepRowAcrossDocBlocks(target, -dir); fallback >= 0 && (fallback-row)*dir > 0 {
				v.vertical(fallback, extend)
			}
			v.scroll = nextScroll
			v.clampScroll()
			v.reveal = false
		}
	case gfx.KeyBackspace:
		switch {
		case start != end:
			v.insert("", editOther)
		case edge:
			v.edit(v.text.LineStart(line), v.caret, "", editOther)
		case word:
			v.edit(v.wordLeft(v.caret), v.caret, "", editOther)
		default:
			v.edit(v.backspaceFrom(line), v.caret, "", editDeleting)
		}
		v.activateTypewriter()
	case gfx.KeyDelete:
		switch {
		case start != end:
			v.insert("", editOther)
		case edge:
			v.edit(v.caret, v.lineEnd(line), "", editOther)
		case word:
			v.edit(v.caret, v.wordRight(v.caret), "", editOther)
		default:
			v.edit(v.caret, v.nextRune(v.caret), "", editOther)
		}
		v.activateTypewriter()
	case gfx.KeyEnter:
		if mods&^gfx.ModifierShift != 0 {
			return gfx.EventResult{}, false
		}
		v.newline()
		v.activateTypewriter()
	case gfx.KeyTab:
		if mods&^gfx.ModifierShift != 0 {
			return gfx.EventResult{}, false
		}
		if !v.snippetTab(extend) {
			v.tab(extend)
		}
		v.activateTypewriter()
	case gfx.KeyEscape:
		v.snippet = nil
		if start == end {
			return gfx.EventResult{}, false
		}
		v.moveTo(v.caret, false)
	default:
		return gfx.EventResult{}, false
	}
	return handled, true
}

// vertical moves the caret to row, keeping to the column it aimed at before.
func (v *View) vertical(row int, extend bool) {
	target := v.verticalTarget(row)
	goal := v.goal
	v.moveTo(target, extend)
	v.goal = goal
}

// homeOf is where Home takes the caret on line: to the first character that is not
// indentation, or to the start of the line when it is already there.
func (v *View) homeOf(line int) int {
	start := v.text.LineStart(line)
	first := start + len(v.leadingSpace(line))
	if v.caret == first {
		return start
	}
	return first
}

// backspaceFrom is where Backspace deletes back to: the character before the caret, or a whole
// indent unit of spaces when the caret is in the line's indentation.
func (v *View) backspaceFrom(line int) int {
	start := v.text.LineStart(line)
	if v.indentUnit != "\t" && v.caret > start {
		col := v.caret - start
		indent := v.leadingSpace(line)
		if col <= len(indent) && !strings.Contains(indent[:col], "\t") {
			step := (col-1)%len(v.indentUnit) + 1
			return v.caret - step
		}
	}
	return v.prevRune(v.caret)
}

// closers pairs the brackets Enter indents between.
var closers = map[byte]byte{'{': '}', '(': ')', '[': ']'}

// newline breaks the line at the caret and indents the new line as the one it came from, and
// one unit more after an opening bracket. Between a pair of brackets the closing one goes on a
// line of its own.
func (v *View) newline() {
	start, end := v.Selection()
	line := v.text.LineOf(start)
	indent := v.leadingSpace(line)
	if start-v.text.LineStart(line) < len(indent) {
		indent = indent[:start-v.text.LineStart(line)]
	}
	var before, after byte
	if start > v.text.LineStart(line) {
		before = v.text.ByteAt(start - 1)
	}
	if end < v.lineEnd(v.text.LineOf(end)) {
		after = v.text.ByteAt(end)
	}
	closer, opens := closers[before]
	if !opens {
		v.edit(start, end, "\n"+indent, editOther)
		return
	}
	inner := "\n" + indent + v.indentUnit
	if after == closer {
		v.edit(start, end, inner+"\n"+indent, editOther)
		v.moveTo(start+len(inner), false)
		return
	}
	v.edit(start, end, inner, editOther)
}

// tab indents: a selection over lines indents or, with Shift, outdents every line it touches;
// otherwise Tab inserts an indent unit, or spaces to the next tab stop.
func (v *View) tab(outdent bool) {
	start, end := v.Selection()
	first, last := v.text.LineOf(start), v.text.LineOf(end)
	if first == last && !outdent {
		unit := v.indentUnit
		if unit != "\t" {
			l := v.ref(first)
			cells := v.cellsAt(l, start-l.start)
			unit = strings.Repeat(" ", tabSize-cells%tabSize)
		}
		v.insert(unit, editOther)
		return
	}
	if last > first && end == v.text.LineStart(last) {
		last--
	}
	// The lines are rewritten as one edit, so one undo takes it back.
	from, to := v.text.LineStart(first), v.text.LineEnd(last)
	lines := strings.Split(string(v.text.AppendRange(nil, from, to)), "\n")
	for i, l := range lines {
		switch {
		case !outdent:
			if strings.TrimSpace(l) != "" {
				lines[i] = v.indentUnit + l
			}
		case strings.HasPrefix(l, "\t"):
			lines[i] = l[1:]
		default:
			n := 0
			for n < len(l) && n < tabSize && l[n] == ' ' {
				n++
			}
			lines[i] = l[n:]
		}
	}
	joined := strings.Join(lines, "\n")
	v.edit(from, to, joined, editOther)
	v.anchor, v.caret = from, from+len(joined)
}

// TextInput resolves the platform's text surface for the focused view: a preedit surface at
// the caret, where input methods compose, and the receiver of typed text and pastes. It is
// nil for any other hit. The value is reused, so resolving it each frame allocates nothing.
func (v *View) TextInput(ctx app.TextInputContext) *app.TextInput {
	if ctx.ID != v.cfg.HitID {
		return nil
	}
	cells := 1
	if v.preedit.Composing {
		for _, r := range v.preedit.Value {
			cells += runeCells(r, 0)
		}
	}
	if r, ok := v.projectedCompositionRect(); ok {
		width := r.Width
		if width <= 0 {
			scale := max(r.Height/max(v.lineH, 1), 1)
			width = float32(cells) * v.cellW * scale
		}
		v.input.Bounds = gfx.Rect{X: r.X, Y: r.Y, Width: max(width, v.cellW), Height: max(r.Height, v.cellH)}
		v.input.FontSize = v.font.Size * max(r.Height/max(v.lineH, 1), 1)
	} else if r, ok := v.projectedCaret(v.caret); ok {
		scale := max(r.Height/max(v.lineH, 1), 1)
		v.input.Bounds = gfx.Rect{X: r.X, Y: r.Y, Width: float32(cells) * v.cellW * scale, Height: max(r.Height, v.cellH)}
		v.input.FontSize = v.font.Size * scale
	} else if x, y, ok := v.caretPoint(); ok {
		v.input.Bounds = gfx.Rect{X: x, Y: y + (v.lineH-v.cellH)/2, Width: float32(cells) * v.cellW, Height: v.cellH}
		v.input.FontSize = v.font.Size
	} else {
		v.input.Bounds = gfx.Rect{}
		v.input.FontSize = v.font.Size
	}
	v.input.MonoFace = v.font.Face
	v.input.Color = v.themeFG
	v.input.State = v.preedit
	v.input.AltSendsEscape = false
	if v.input.OnEvent == nil {
		v.input.OnEvent = func(event app.TextEvent) (app.TextState, error) {
			return v.applyText(event), nil
		}
	}
	return &v.input
}

// applyText applies a text-system event: typed text and pastes replace the selection, and an input
// method's composition is kept for the platform to draw at the caret.
func (v *View) applyText(event app.TextEvent) app.TextState {
	redraw := false
	switch event.Kind {
	case app.TextInsert:
		v.preedit = app.TextState{}
		switch {
		case v.vim.on:
			v.vimText(event.Text)
		case len(v.extra) > 0:
			v.insertAll(event.Text, editTyping, false)
		default:
			v.insert(event.Text, editTyping)
		}
		v.activateTypewriter()
		redraw = true
	case app.TextPaste:
		if v.vim.on && v.vim.mode != vimInsert && v.vim.mode != vimReplace {
			v.vimPasteAs(event.Text)
		} else if len(v.extra) > 0 {
			v.insertAll(event.Text, editOther, true)
		} else {
			v.insert(event.Text, editOther)
		}
		v.activateTypewriter()
		redraw = true
	case app.TextSetMarked:
		wasComposing := v.preedit.Composing
		if len(v.docs.active) > 0 || v.docs.activeDirty {
			v.expandDocBlockAtLine(v.text.LineOf(v.caret))
		}
		if !wasComposing {
			// Freeze the active focus range before preedit changes and center once if active.
			if v.presentation.FocusMode {
				v.resolveFocusLines()
			}
			v.noteTypewriterCaretMove()
		}
		runes := utf8.RuneCountInString(event.Text)
		v.preedit = app.TextState{
			Value: event.Text, Selection: event.MarkedSelection,
			Composition: app.TextRange{End: runes}, Composing: runes > 0,
		}
		redraw = true
	case app.TextUnmark:
		v.preedit = app.TextState{}
		redraw = true
	}
	result := v.preedit
	result.Redraw = redraw
	return result
}

// Pointer places the caret and selects with the pointer: a click puts the caret, a double
// click selects a word and a triple click a line, Shift extends the selection and a drag
// selects by the unit it started with. The scrollbars and the minimap take it first (see
// chromePointer). The second result is false for an event that is not the view's.
func (v *View) Pointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	if event.Kind == gfx.PointerDown && v.Owns(event.Target) {
		v.wheel = wheelMotion{}
	}
	if result, ok := v.chromePointer(event); ok {
		return result, true
	}
	if result, ok := v.docLinkPointer(event); ok {
		return result, true
	}
	if event.Kind == gfx.PointerDown && event.Target == v.cfg.HitID && v.painted {
		v.gutterContext(event)
	}
	if event.Kind == gfx.PointerDown && event.Target == v.cfg.HitID && v.painted && v.docGutterPointer(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	}
	if event.Kind == gfx.PointerDown && event.Target == v.cfg.HitID && v.painted && v.foldPointer(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	}
	if event.Kind == gfx.PointerDown && event.Target == v.cfg.HitID && v.painted && v.lineIconPointer(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	}
	if event.Kind == gfx.PointerDown && event.Target == v.cfg.HitID && v.painted && v.breakpointPointer(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	}
	blameRes, blameConsumed := v.blameGutterPointer(event)
	if blameConsumed {
		return blameRes, true
	}
	iconHoverRepaint := v.lineIconHoverPointer(event)
	if event.Kind == gfx.PointerDown && event.Target == v.cfg.HitID && v.painted && v.gutterPointer(event) {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	}
	if v.painted {
		if result, ok := v.docBodyPointer(event); ok {
			if event.Kind == gfx.PointerDown {
				v.pauseTypewriter()
			}
			result.Repaint = result.Repaint || blameRes.Repaint || iconHoverRepaint
			return result, true
		}
	}
	switch {
	case event.Kind == gfx.PointerDown && (event.Target == v.cfg.HitID || (v.docs.cb.LinkClickRequiresModifier && !v.readOnly && v.docBlockOwnsHit(event.Target))):
	case v.dragging && (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerUp):
	default:
		if blameRes.Repaint || iconHoverRepaint {
			return gfx.EventResult{Repaint: true}, true
		}
		return gfx.EventResult{}, false
	}
	if !v.painted {
		return gfx.EventResult{Handled: true}, true
	}
	offset := v.offsetAt(event.X, event.Y)
	switch event.Kind {
	case gfx.PointerDown:
		v.pauseTypewriter()
		if event.Button != gfx.PointerButtonPrimary {
			// A press that opens a context menu puts the caret where it is, unless it is in
			// the selection, so the menu's actions are about the text pointed at.
			if start, end := v.Selection(); offset < start || offset > end {
				v.anchor, v.caret = offset, offset
				v.clearCursorHistory()
				v.moved()
			}
			// It stays unhandled, so the page can open the context menu on it.
			return gfx.EventResult{Repaint: true, Focus: v.cfg.HitID}, true
		}
		v.clearCursorHistory()
		mods := event.Modifiers
		if mods == gfx.ModifierAlt|gfx.ModifierShift && !v.vim.on {
			v.toggleCaret(offset)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
		}
		if mods == gfx.ModifierAlt && !v.vim.on {
			v.dragging, v.columnDrag = true, true
			v.columnStart = [2]float32{event.X, event.Y}
			v.columnSelect(event.X, event.Y, event.X, event.Y)
			return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
		}
		v.extra = nil
		v.columnDrag = false
		v.dragUnit = min(max(event.ClickCount, 1), 3)
		v.docs.dragBlockID = 0
		from, to := v.dragUnitAt(event.X, event.Y)
		v.dragging = true
		if event.Modifiers&gfx.ModifierShift != 0 && v.dragUnit == 1 {
			v.dragFrom, v.dragTo = v.anchor, v.anchor
		} else {
			v.dragFrom, v.dragTo = from, to
			if v.dragUnit == 1 {
				v.captureProjectedDragAnchor(event.X, event.Y)
			}
		}
		v.dragSelect(from, to)
		v.moved()
		if v.dragUnit == 1 && mods == 0 {
			v.rememberBracketClick(event.X, event.Y, offset)
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	case gfx.PointerMove:
		if v.columnDrag {
			v.columnSelect(v.columnStart[0], v.columnStart[1], event.X, event.Y)
			return handled, true
		}
		if v.dragSelect(v.dragUnitAt(event.X, event.Y)) {
			v.moved()
		}
		return handled, true
	}
	v.dragging, v.columnDrag = false, false
	v.docs.dragBlockID = 0
	return handled, true
}

// unitAt is the character, word or line at offset, by the unit of the drag.
func (v *View) unitAt(offset int) (int, int) {
	switch v.dragUnit {
	case 2:
		return v.clickedWordAt(offset)
	case 3:
		return v.lineRange(v.text.LineOf(offset))
	}
	return offset, offset
}

// dragUnitAt resolves the drag endpoint unit (from, to) at pointer position (x, y).
// Hits on an active rendered doc block stay on the block's top/bottom boundary
// instead of expanding into a word or line on the adjacent source line.
func (v *View) dragUnitAt(x, y float32) (int, int) {
	off, inDocBlock := v.offsetAtWithKind(x, y)
	if inDocBlock {
		return off, off
	}
	return v.unitAt(off)
}

// dragSelect selects from the unit the drag started on to the target unit (from, to)
// and reports whether the selection changed.
func (v *View) dragSelect(from, to int) bool {
	anchorFrom, anchorTo := v.dragFrom, v.dragTo
	if v.dragUnit == 1 && v.docs.dragBlockID != 0 {
		if from < v.docs.dragDownUpstream {
			// Reverse drag from a hidden delimiter boundary anchors on the
			// upstream side (before closing markers) so the reversed selection
			// matches a forward drag symmetrically.
			anchorFrom, anchorTo = v.docs.dragDownUpstream, v.docs.dragDownUpstream
		} else if to > v.docs.dragDownDownstream {
			anchorFrom, anchorTo = v.docs.dragDownDownstream, v.docs.dragDownDownstream
		}
	}
	if from < anchorFrom {
		from, to = anchorTo, from
	} else {
		from, to = anchorFrom, max(to, anchorTo)
	}
	if v.dragUnit == 1 && v.dragging && from != to {
		from, to = v.balanceProjectedSelection(from, to)
	}
	changed := v.anchor != from || v.caret != to
	v.anchor, v.caret = from, to
	v.lastKind = editOther
	return changed
}

// captureProjectedDragAnchor records both upstream and downstream source
// offsets for a PointerDown on a projected doc block so a subsequent forward
// or reverse drag chooses symmetric delimiter boundaries.
func (v *View) captureProjectedDragAnchor(x, y float32) {
	if !v.docs.cb.Inline || v.docs.cb.SourceOffset == nil || !v.hasActiveDocBlocks() {
		return
	}
	row := min(max(v.contentRowAt(y-v.area.Y+v.scroll), 0), max(v.rowCount()-1, 0))
	if v.docs.cb.Flow {
		row = v.flowSpacerHit(row, y-v.area.Y+v.scroll)
	}
	dr := v.displayRowAt(row)
	if dr.kind != displayDocBlock {
		return
	}
	ab := v.docs.active[dr.block]
	entry := &v.docs.blocks[ab.blockIdx]
	if entry.projection == nil || entry.view == nil {
		return
	}
	vis, ok := entry.view.OffsetAt(gfx.Point{X: x, Y: y})
	if !ok {
		return
	}
	start := v.text.LineStart(ab.startLine)
	limit := v.lineEnd(ab.endLine) - start
	clamp := func(local int) int {
		off := start + min(max(local, 0), limit)
		for off > start && inside(v.text, off) {
			off--
		}
		if off > start && off < v.text.Len() && v.text.ByteAt(off) == '\n' && v.text.ByteAt(off-1) == '\r' {
			off--
		}
		return off
	}
	v.docs.dragBlockID = ab.blockID
	v.docs.dragDownUpstream = clamp(entry.projection.SourceOffset(vis, true))
	v.docs.dragDownDownstream = clamp(entry.projection.SourceOffset(vis, false))
}

func (v *View) balanceProjectedSelection(anchor, focus int) (int, int) {
	if !v.docs.cb.Inline || !v.hasActiveDocBlocks() {
		return anchor, focus
	}
	abIdx := v.activeDocBlockAtLine(v.text.LineOf(anchor))
	if abIdx < 0 || abIdx != v.activeDocBlockAtLine(v.text.LineOf(focus)) {
		return anchor, focus
	}
	ab := v.docs.active[abIdx]
	entry := &v.docs.blocks[ab.blockIdx]
	balancer, ok := entry.projection.(DocSelectionBalancer)
	if !ok {
		return anchor, focus
	}
	start := v.text.LineStart(ab.startLine)
	limit := v.lineEnd(ab.endLine) - start
	a, f := balancer.BalanceSelection(anchor-start, focus-start)
	a = start + min(max(a, 0), limit)
	f = start + min(max(f, 0), limit)
	return a, f
}

// offsetAt is the offset of the character edge nearest the point (x, y).
func (v *View) offsetAt(x, y float32) int {
	off, _ := v.offsetAtWithKind(x, y)
	return off
}

func (v *View) offsetAtWithKind(x, y float32) (int, bool) {
	row := min(max(v.contentRowAt(y-v.area.Y+v.scroll), 0), v.rowCount()-1)
	if v.docs.cb.Flow {
		row = v.flowSpacerHit(row, y-v.area.Y+v.scroll)
	}
	dr := v.displayRowAt(row)
	if dr.kind == displayDocBlock {
		ab := v.docs.active[dr.block]
		if locate := v.docs.cb.SourceOffset; locate != nil {
			entry := &v.docs.blocks[ab.blockIdx]
			start := v.text.LineStart(ab.startLine)
			if entry.view == nil {
				return start, false
			}
			visible, ok := entry.view.OffsetAt(gfx.Point{X: x, Y: y})
			if !ok {
				return start, false
			}
			var local int
			if entry.projection != nil {
				local = entry.projection.SourceOffset(visible, v.dragging && v.dragFrom < start+entry.projection.SourceOffset(visible, false))
			} else {
				local = locate(&entry.doc, visible, v.dragging && v.dragFrom < start)
			}
			off := start + min(max(local, 0), v.lineEnd(ab.endLine)-start)
			for off > start && inside(v.text, off) {
				off--
			}
			if off > start && off < v.text.Len() && v.text.ByteAt(off) == '\n' && v.text.ByteAt(off-1) == '\r' {
				off--
			}
			return off, false
		}
		blockTop := v.area.Y + v.rowTop(ab.displayStartRow) - v.scroll
		blockMid := blockTop + ab.height*0.5
		if y >= blockMid {
			if ab.endLine+1 < v.text.LineCount() {
				return v.text.LineStart(ab.endLine + 1), true
			}
			return v.lineEnd(ab.endLine), true
		}
		return v.text.LineStart(ab.startLine), true
	}
	cells := (x - v.textLeft + v.scrollX) / max(v.cellW, 1)
	return v.text.LineStart(dr.line) + v.columnOnRow(dr.line, dr.sub, max(cells, 0)), false
}

// Scroll scrolls the text with the wheel or the trackpad: up and down, and sideways with a
// sideways swipe or with Shift held, over the text, the minimap or a scrollbar. The second
// result is false for an event over another hit.
func (v *View) Scroll(event gfx.ScrollEvent) (gfx.EventResult, bool) {
	if !v.Owns(event.Target) || !v.painted {
		return gfx.EventResult{}, false
	}
	v.pauseTypewriter()
	dx, dy := event.DeltaX, event.DeltaY
	if dx == 0 && event.Modifiers&gfx.ModifierShift != 0 {
		dx, dy = dy, 0
	}
	wheel := !event.Precise && event.Phase == gfx.ScrollPhaseWheel
	if wheel {
		dx, dy = notch(dx, v.lineH), notch(dy, v.lineH)
	}
	beforeX, beforeY := v.scrollX, v.scroll
	c := v.wheelCanvas
	if wheel && !v.dragging && v.grip.kind == gripNone && c != nil && c.HasClock() && !c.ReduceMotion() {
		now := c.Now()
		v.scrollX = v.wheel.x.step(now, v.scrollX, dx, v.maxScrollX())
		v.scroll = v.wheel.y.step(now, v.scroll, dy, v.maxScroll())
	} else {
		v.wheel = wheelMotion{}
		v.scroll += dy
		v.scrollX += dx
		v.clampScroll()
	}
	return gfx.EventResult{Handled: true, Repaint: v.scroll != beforeY || v.scrollX != beforeX}, true
}

// notch makes a mouse wheel's step at least a line, as a trackpad's is exactly what it reports.
func notch(delta, line float32) float32 {
	switch {
	case delta > 0 && delta < line:
		return line
	case delta < 0 && delta > -line:
		return -line
	}
	return delta
}
