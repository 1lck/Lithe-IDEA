package editorview

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

const (
	// focusDimAlpha is the opacity factor applied to text and decorations outside
	// the active focus range while FocusMode is enabled.
	focusDimAlpha float32 = 0.34
	// focusParagraphScanLimit bounds blank-line paragraph scanning so a document
	// with no blank lines never triggers a full-file walk on the UI thread.
	focusParagraphScanLimit = 256
)

// FocusRangeFunc resolves an inclusive zero-based line range [startLine, endLine]
// to keep at full opacity when the selection covers [selStartLine, selEndLine].
// Returning ok=false falls back to bounded blank-line paragraph detection.
type FocusRangeFunc func(selStartLine, selEndLine int) (startLine, endLine int, ok bool)

type writingState struct {
	focusRangeFunc FocusRangeFunc
	focusValid     bool
	focusRevision  int
	focusSelStart  int
	focusSelEnd    int
	focusStart     int
	focusEnd       int
	rowDimAlpha    float32

	typewriterPaused  bool
	typewriterPending bool
	typewriterMotion  wheelAxis
}

// SetFocusRangeFunc installs an optional owner-provided block resolver for FocusMode
// (for example, live Markdown blocks). Passing nil restores bounded blank-line detection.
func (v *View) SetFocusRangeFunc(fn FocusRangeFunc) {
	if fn == nil && v.writing.focusRangeFunc == nil {
		return
	}
	v.writing.focusRangeFunc = fn
	v.writing.focusValid = false
}

// TypewriterPaused reports whether typewriter scrolling is currently paused by manual
// scrolling or navigation. It returns false when typewriter mode is disabled.
func (v *View) TypewriterPaused() bool {
	return v.presentation.TypewriterMode && v.writing.typewriterPaused
}

// FocusLineRange returns the active inclusive zero-based line range when FocusMode is
// enabled. It returns ok=false when FocusMode is disabled.
func (v *View) FocusLineRange() (start, end int, ok bool) {
	if !v.presentation.FocusMode {
		return 0, 0, false
	}
	s, e := v.resolveFocusLines()
	return s, e, true
}

func (v *View) isLineBlank(line int) bool {
	start, end := v.text.LineSpan(line)
	blank := true
	v.text.Chunks(start, end, func(chunk string) bool {
		for i := 0; i < len(chunk); i++ {
			switch chunk[i] {
			case ' ', '\t', '\r':
			default:
				blank = false
				return false
			}
		}
		return true
	})
	return blank
}

func (v *View) resolveFocusLines() (int, int) {
	w := &v.writing
	lines := v.text.LineCount()
	if lines <= 0 {
		return 0, 0
	}
	// Freeze the active focus paragraph while an IME composition is active so
	// preedit updates never flicker surrounding text.
	if v.preedit.Composing && w.focusValid {
		return min(w.focusStart, lines-1), min(w.focusEnd, lines-1)
	}
	// Include the last selected byte, or the caret itself for an empty
	// selection. An extra caret at column zero belongs to its own line.
	selStart, selEnd := v.Selection()
	if selEnd > selStart {
		selEnd--
	}
	for _, extra := range v.extra {
		start, end := extra.lo(), extra.hi()
		if end > start {
			end--
		}
		selStart, selEnd = min(selStart, start), max(selEnd, end)
	}
	if w.focusValid && w.focusRevision == v.revision && w.focusSelStart == selStart && w.focusSelEnd == selEnd {
		return w.focusStart, w.focusEnd
	}

	startLine := v.text.LineOf(selStart)
	endLine := v.text.LineOf(selEnd)

	focusStart, focusEnd := startLine, endLine
	if w.focusRangeFunc != nil {
		if s, e, ok := w.focusRangeFunc(startLine, endLine); ok {
			focusStart = min(max(s, 0), lines-1)
			focusEnd = min(max(e, focusStart), lines-1)
			w.focusValid = true
			w.focusRevision = v.revision
			w.focusSelStart, w.focusSelEnd = selStart, selEnd
			w.focusStart, w.focusEnd = focusStart, focusEnd
			return focusStart, focusEnd
		}
	}

	// Built-in bounded blank-line paragraph detection (zero heap allocations).
	if startLine == endLine && v.isLineBlank(startLine) {
		focusStart, focusEnd = startLine, startLine
	} else {
		lo := max(startLine-focusParagraphScanLimit, 0)
		for focusStart > lo && !v.isLineBlank(focusStart-1) {
			focusStart--
		}
		hi := min(endLine+focusParagraphScanLimit, lines-1)
		for focusEnd < hi && !v.isLineBlank(focusEnd+1) {
			focusEnd++
		}
	}
	w.focusValid = true
	w.focusRevision = v.revision
	w.focusSelStart, w.focusSelEnd = selStart, selEnd
	w.focusStart, w.focusEnd = focusStart, focusEnd
	return focusStart, focusEnd
}

func (v *View) typewriterOverscroll() float32 {
	if !v.presentation.TypewriterMode {
		return 0
	}
	return max(v.rowsHeight()/2-v.lineH/2, 0)
}

func (v *View) pauseTypewriter() {
	if !v.presentation.TypewriterMode {
		return
	}
	v.writing.typewriterPaused = true
	v.writing.typewriterPending = false
	v.writing.typewriterMotion = wheelAxis{}
}

func (v *View) activateTypewriter() {
	if !v.presentation.TypewriterMode {
		return
	}
	v.writing.typewriterPaused = false
	v.writing.typewriterPending = true
}

func (v *View) noteTypewriterCaretMove() {
	if !v.presentation.TypewriterMode || v.writing.typewriterPaused {
		return
	}
	v.writing.typewriterPending = true
}

func (v *View) applyTypewriter(canvas *gfx.Canvas) {
	w := &v.writing
	if !v.presentation.TypewriterMode {
		w.typewriterPending = false
		w.typewriterMotion = wheelAxis{}
		return
	}
	maxY := v.maxScroll()
	if w.typewriterPending && !w.typewriterPaused {
		w.typewriterPending = false
		v.wheel = wheelMotion{}
		var center float32
		if caret, ok := v.projectedCaret(v.caret); ok {
			center = caret.Y - v.area.Y + v.scroll + caret.Height/2
		} else {
			l, _, k := v.caretPlace()
			center = float32(v.lineRow(l.line)+k)*v.lineH + v.lineH/2
		}
		target := min(max(center-v.rowsHeight()/2, 0), maxY)
		delta := target - v.scroll
		if delta < -0.5 || delta > 0.5 {
			if canvas != nil && canvas.HasClock() && !canvas.ReduceMotion() {
				// The caret gives an absolute target. Only wheel notches
				// should add their distance to an unfinished animation.
				if w.typewriterMotion.target != target || w.typewriterMotion.last != v.scroll {
					w.typewriterMotion = wheelAxis{}
					v.scroll = w.typewriterMotion.step(v.clock, v.scroll, delta, maxY)
				}
			} else {
				v.scroll = target
				w.typewriterMotion = wheelAxis{}
			}
		} else {
			v.scroll = target
			w.typewriterMotion = wheelAxis{}
		}
	}
	if w.typewriterMotion != (wheelAxis{}) {
		animate := canvas != nil && canvas.HasClock() && !canvas.ReduceMotion()
		v.scroll = w.typewriterMotion.advance(v.clock, v.scroll, maxY, animate)
		if w.typewriterMotion != (wheelAxis{}) && canvas != nil {
			canvas.RequestFrame()
		}
	}
}

func dimMarkdownLook(look components.MarkdownLook, alpha float32) components.MarkdownLook {
	look.Text.Alpha *= alpha
	look.Muted.Alpha *= alpha
	look.Link.Alpha *= alpha
	look.CodeFill.Alpha *= alpha
	look.InlineCodeFill.Alpha *= alpha
	look.Line.Alpha *= alpha
	for i := range look.Code {
		look.Code[i].Alpha *= alpha
	}
	return look
}
