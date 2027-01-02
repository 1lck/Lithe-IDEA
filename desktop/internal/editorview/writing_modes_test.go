package editorview

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestFocusModeParagraphBoundsAndSelection(t *testing.T) {
	doc := "para1 line1\npara1 line2\n\npara2 line1\npara2 line2\n\npara3 line1"
	v := newTestView(t, doc)
	v.SetPresentation(Presentation{FocusMode: true})

	// Caret on line 0 covers lines 0..1.
	v.SetSelection(0, 0)
	start, end, ok := v.FocusLineRange()
	if !ok || start != 0 || end != 1 {
		t.Fatalf("paragraph 1 range = (%d,%d,%v), want (0,1,true)", start, end, ok)
	}

	// Caret on blank line 2 focuses just line 2.
	blankAt := v.TextSnapshot().LineStart(2)
	v.SetSelection(blankAt, blankAt)
	start, end, ok = v.FocusLineRange()
	if !ok || start != 2 || end != 2 {
		t.Fatalf("blank line range = (%d,%d,%v), want (2,2,true)", start, end, ok)
	}

	// Caret in paragraph 2 covers lines 3..4.
	p2At := v.TextSnapshot().LineStart(3) + 2
	v.SetSelection(p2At, p2At)
	start, end, ok = v.FocusLineRange()
	if !ok || start != 3 || end != 4 {
		t.Fatalf("paragraph 2 range = (%d,%d,%v), want (3,4,true)", start, end, ok)
	}

	// Selection spanning paragraph 1 into paragraph 2 covers lines 0..4.
	v.SetSelection(3, v.TextSnapshot().LineStart(4)+3)
	start, end, ok = v.FocusLineRange()
	if !ok || start != 0 || end != 4 {
		t.Fatalf("multi-paragraph selection range = (%d,%d,%v), want (0,4,true)", start, end, ok)
	}

	// Custom FocusRangeFunc overrides blank-line scanning (used by live Markdown blocks).
	v.SetFocusRangeFunc(func(selStart, selEnd int) (int, int, bool) {
		return selStart, selEnd + 1, true
	})
	v.SetSelection(p2At, p2At)
	start, end, ok = v.FocusLineRange()
	if !ok || start != 3 || end != 4 {
		t.Fatalf("custom focus range = (%d,%d,%v), want (3,4,true)", start, end, ok)
	}
}

func TestFocusModeFreezesRangeDuringIMEComposition(t *testing.T) {
	v := newTestView(t, "第一段第一行\n第一段第二行\n\n第二段")
	v.SetPresentation(Presentation{FocusMode: true})
	v.SetSelection(0, 0)
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 500, Height: 240}
	v.Paint(canvas, area, Look{Foreground: gfx.RGB24(0x111111), Subtle: gfx.RGB24(0x666666)})

	startBefore, endBefore, ok := v.FocusLineRange()
	if !ok || startBefore != 0 || endBefore != 1 {
		t.Fatalf("initial focus = (%d,%d,%v)", startBefore, endBefore, ok)
	}

	// Start Chinese IME composition.
	v.applyText(app.TextEvent{Kind: app.TextSetMarked, Text: "zhongwen"})
	if !v.IsComposing() {
		t.Fatal("expected composing state")
	}
	// Source and split views have no custom resolver, even during preedit.
	v.SetFocusRangeFunc(nil)
	if !v.writing.focusValid {
		t.Fatal("unchanged focus resolver discarded the composing paragraph")
	}
	startComp, endComp, _ := v.FocusLineRange()
	if startComp != startBefore || endComp != endBefore {
		t.Fatalf("focus drifted during IME: (%d,%d) vs (%d,%d)", startComp, endComp, startBefore, endBefore)
	}

	// Commit Chinese text.
	v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "中文"})
	if v.IsComposing() {
		t.Fatal("expected composition ended after commit")
	}
	startAfter, endAfter, _ := v.FocusLineRange()
	if startAfter != 0 || endAfter != 1 {
		t.Fatalf("focus after IME commit = (%d,%d), want (0,1)", startAfter, endAfter)
	}
}

func TestFocusModeDimsOutsideParagraphInPaint(t *testing.T) {
	v := newTestView(t, "active paragraph\n\ndim paragraph")
	v.SetPresentation(Presentation{FocusMode: true})
	v.SetSelection(0, 0)
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 500, Height: 240}
	v.Paint(canvas, area, Look{
		Background: gfx.RGB24(0xffffff),
		Foreground: gfx.RGB24(0x111111),
		Subtle:     gfx.RGB24(0x666666),
	})

	var activeAlpha, dimAlpha float32
	for _, lbl := range canvas.Texts() {
		runs := canvas.TextRuns(lbl)
		if strings.Contains(lbl.Value, "active") && len(runs) > 0 {
			activeAlpha = runs[0].Color.Alpha
		}
		if strings.Contains(lbl.Value, "dim") && len(runs) > 0 {
			dimAlpha = runs[0].Color.Alpha
		}
	}
	if activeAlpha < 0.9 {
		t.Fatalf("expected active paragraph full alpha, got %v", activeAlpha)
	}
	if dimAlpha == 0 || dimAlpha >= activeAlpha*0.6 {
		t.Fatalf("expected outside paragraph dimmed, got active=%v dim=%v", activeAlpha, dimAlpha)
	}
}

func TestFocusModeBoundedScanOnLongParagraph(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 600; i++ {
		b.WriteString("line without blank break\n")
	}
	v := newTestView(t, b.String())
	v.SetPresentation(Presentation{FocusMode: true})
	mid := v.TextSnapshot().LineStart(300)
	v.SetSelection(mid, mid)
	start, end, ok := v.FocusLineRange()
	if !ok {
		t.Fatal("expected focus range")
	}
	if start != 300-focusParagraphScanLimit || end != 300+focusParagraphScanLimit {
		t.Fatalf("unbounded scan: got (%d,%d), want (%d,%d)", start, end, 300-focusParagraphScanLimit, 300+focusParagraphScanLimit)
	}
}

func TestTypewriterModeCenteringOverscrollPauseAndResume(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 80; i++ {
		b.WriteString("line content for typewriter scroll\n")
	}
	v := newTestView(t, b.String())
	canvas := new(gfx.Canvas)
	area := gfx.Rect{Width: 600, Height: 240}
	look := Look{Background: gfx.RGB24(0xffffff), Foreground: gfx.RGB24(0x111111), Subtle: gfx.RGB24(0x666666)}

	// Enable both focus and typewriter modes together.
	v.SetPresentation(Presentation{FocusMode: true, TypewriterMode: true})
	v.Paint(canvas, area, look)

	// 1. First line clamps naturally at scroll = 0 (no blank top void).
	v.SetSelection(0, 0)
	v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "A"})
	paintAgain(v, canvas, area)
	if _, scrollY := v.ScrollOffset(); scrollY != 0 {
		t.Fatalf("first line scrollY = %v, want 0", scrollY)
	}

	// 2. Middle line typing centers the caret row near viewport middle.
	midLine := 40
	midOff := v.TextSnapshot().LineStart(midLine)
	v.SetSelection(midOff, midOff)
	if !v.TypewriterPaused() {
		t.Fatal("SetSelection (search jump) must pause typewriter mode")
	}
	v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "B"})
	if v.TypewriterPaused() {
		t.Fatal("typing must resume typewriter mode")
	}
	paintAgain(v, canvas, area)
	caretY := v.LineTop(midLine) + v.LineHeight()/2
	midViewY := area.Y + v.rowsHeight()/2
	if math.Abs(float64(caretY-midViewY)) > float64(v.LineHeight()) {
		t.Fatalf("middle line not centered: caretY=%v midViewY=%v lineH=%v", caretY, midViewY, v.LineHeight())
	}

	// 3. Manual wheel scroll pauses typewriter mode without snapping back.
	_, beforeWheel := v.ScrollOffset()
	res, handled := v.Scroll(gfx.ScrollEvent{Target: v.cfg.HitID, DeltaY: -80, Precise: true})
	if !handled || !res.Repaint {
		t.Fatalf("expected manual scroll handled: %+v %v", res, handled)
	}
	if !v.TypewriterPaused() {
		t.Fatal("manual scroll must pause typewriter mode")
	}
	_, afterWheel := v.ScrollOffset()
	if afterWheel >= beforeWheel {
		t.Fatalf("manual scroll did not move up: before=%v after=%v", beforeWheel, afterWheel)
	}
	paintAgain(v, canvas, area)
	if _, settled := v.ScrollOffset(); settled != afterWheel {
		t.Fatalf("paused typewriter snapped scroll from %v to %v", afterWheel, settled)
	}

	// 4. GoToLine / navigation also pauses typewriter mode.
	v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "C"})
	paintAgain(v, canvas, area)
	v.GoToLine(10)
	if !v.TypewriterPaused() {
		t.Fatal("GoToLine must pause typewriter mode")
	}

	// 5. Last line uses bottom half-viewport overscroll so it centers cleanly.
	endOff := v.TextSnapshot().Len()
	v.SetSelection(endOff, endOff)
	v.applyText(app.TextEvent{Kind: app.TextInsert, Text: "末尾续写"})
	paintAgain(v, canvas, area)
	lastLine := v.TextSnapshot().LineCount() - 1
	lastCaretY := v.LineTop(lastLine) + v.LineHeight()/2
	if math.Abs(float64(lastCaretY-midViewY)) > float64(v.LineHeight()) {
		t.Fatalf("last line not centered with overscroll: lastCaretY=%v midViewY=%v scroll=%v maxScroll=%v",
			lastCaretY, midViewY, v.scroll, v.maxScroll())
	}

	// 6. Disabling typewriter mode immediately clamps overscroll back to standard bounds.
	_, overscrolled := v.ScrollOffset()
	v.SetPresentation(Presentation{FocusMode: true, TypewriterMode: false})
	_, clamped := v.ScrollOffset()
	if clamped >= overscrolled {
		t.Fatalf("disabling typewriter should clamp overscroll: before=%v after=%v", overscrolled, clamped)
	}
}

func TestTypewriterRetargetsAnAbsoluteRowDuringRapidTyping(t *testing.T) {
	r := newWheelRig(t)
	r.SetPresentation(Presentation{TypewriterMode: true})
	const line = 45
	offset := r.TextSnapshot().LineStart(line)
	r.SetSelection(offset, offset)
	for i := 0; i < 5; i++ {
		r.applyText(app.TextEvent{Kind: app.TextInsert, Text: "a"})
		r.frame(16 * time.Millisecond)
	}
	r.frame(time.Second)
	if got, want := r.LineTop(line)+r.LineHeight()/2, r.bounds.Y+r.rowsHeight()/2; !near(got, want) {
		t.Fatalf("repeated keypresses moved the caret past center: got %v, want %v", got, want)
	}
}

func TestFocusModeIncludesExtraCarets(t *testing.T) {
	v := newTestView(t, "alpha\n\nbeta\n\ngamma")
	v.SetPresentation(Presentation{FocusMode: true})
	v.SetSelection(0, 0)
	v.FocusLineRange()
	offset := v.TextSnapshot().LineStart(4)
	v.extra = []span{{anchor: offset, caret: offset}}
	if first, last, ok := v.FocusLineRange(); !ok || first != 0 || last != 4 {
		t.Fatalf("focus bounds %d..%d omitted the extra caret", first, last)
	}
}

func TestTypewriterPendingFrameKeepsTheExistingDestination(t *testing.T) {
	r := newWheelRig(t)
	r.SetPresentation(Presentation{TypewriterMode: true})
	const line = 36
	at := r.text.LineStart(line)
	r.SetSelection(at, at)
	r.scroll = 40
	r.activateTypewriter()
	r.applyTypewriter(&r.canvas)
	first := r.writing.typewriterMotion.target
	if first <= r.scroll {
		t.Fatalf("first frame must still be moving: pos=%v target=%v", r.scroll, first)
	}
	r.clock += 16 * time.Millisecond
	r.activateTypewriter()
	r.applyTypewriter(&r.canvas)
	if second := r.writing.typewriterMotion.target; !near(first, second) {
		t.Fatalf("retargeting the same line changed its destination: %v -> %v", first, second)
	}
}
