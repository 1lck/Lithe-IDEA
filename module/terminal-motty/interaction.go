package main

import (
	"bytes"
	"encoding/json"
	"math"
	"runtime"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"lithe.local/mottyterminal/internal/term"
)

// Viva pointer, scroll, and cursor wire constants. native.go checks them
// against capi/viva.h at compile time.
const (
	pointerDown = 1
	pointerMove = 2
	pointerUp   = 3
	pointerExit = 4

	pointerButtonNone      = 0
	pointerButtonPrimary   = 1
	pointerButtonSecondary = 2
	pointerButtonMiddle    = 3

	pointerCaptured  = 1
	pointerOnSurface = 2

	scrollPrecise = 1

	cursorDefault = 0
	cursorText    = 1
	cursorHand    = 2

	wheelStepLimit = 5

	scrollbarWidth    = 10
	scrollbarInset    = 2
	scrollbarMinThumb = 20
)

var interactionPlatform = runtime.GOOS

type pointerEvent struct {
	kind       uint32
	button     uint32
	modifiers  gfx.Modifiers
	flags      uint32
	clickCount uint32
	x, y       float32
}

type scrollEvent struct {
	modifiers      gfx.Modifiers
	flags          uint32
	x, y           float32
	deltaX, deltaY float32
	pages          float32
}

type selectionUnit uint8

const (
	unitCell selectionUnit = iota
	unitWord
	unitLine
)

type terminalSelection struct {
	anchor, focus term.Point
	dragging      bool
	selected      bool
	mark          term.Point
	marked        bool
	unit          selectionUnit
	origin        [2]term.Point
	block         bool
}

type scrollbarState struct {
	dragging bool
	grab     float32
	hover    bool
}

func linkModifier() gfx.Modifiers {
	if interactionPlatform == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

func blockSelectionModifiers() gfx.Modifiers {
	if interactionPlatform == "darwin" || interactionPlatform == "windows" {
		return gfx.ModifierAlt
	}
	return gfx.ModifierControl | gfx.ModifierAlt
}

// opensLinks reports whether modifiers ask to open the link under the pointer. The block chord
// starts a block selection instead: on Linux it contains the link modifier.
func opensLinks(modifiers gfx.Modifiers) bool {
	chord := blockSelectionModifiers()
	if chord&linkModifier() != 0 && modifiers&chord == chord {
		return false
	}
	return modifiers&linkModifier() != 0
}

func (sel *terminalSelection) clear() bool {
	changed := sel.dragging || sel.selected
	*sel = terminalSelection{}
	return changed
}

func (sel *terminalSelection) dismiss() bool {
	mark, marked := sel.mark, sel.marked
	changed := sel.clear()
	sel.mark, sel.marked = mark, marked
	return changed
}

func (sel *terminalSelection) trim(screen *term.Terminal) bool {
	if !sel.selected && !sel.dragging && !sel.marked {
		return false
	}
	first, ok := screen.RetainedFrom()
	if !ok {
		return sel.clear()
	}
	if sel.selected {
		start, end := sel.anchor, sel.focus
		if pointBefore(end, start) {
			start, end = end, start
		}
		if end.Line < first {
			return sel.clear()
		}
	}
	changed := false
	clamp := func(point *term.Point) {
		if point.Line < first {
			*point = term.Point{Line: first}
			changed = true
		}
	}
	clamp(&sel.anchor)
	clamp(&sel.focus)
	clamp(&sel.mark)
	for i := range sel.origin {
		clamp(&sel.origin[i])
	}
	if changed && sel.selected {
		sel.selected = sel.anchor != sel.focus
	}
	return changed
}

func (sel *terminalSelection) begin(point term.Point) bool {
	changed := sel.clear()
	sel.anchor = point
	sel.focus = point
	sel.dragging = true
	sel.mark, sel.marked = point, true
	return changed
}

func (sel *terminalSelection) beginBlock(point term.Point) bool {
	changed := sel.begin(point)
	sel.block = true
	return changed
}

func (sel *terminalSelection) unitRange(screen *term.Terminal, point term.Point) (term.Point, term.Point) {
	if sel.unit == unitLine {
		return screen.LineRange(point)
	}
	return screen.WordRange(point)
}

func (sel *terminalSelection) beginUnit(screen *term.Terminal, point term.Point, unit selectionUnit) {
	sel.clear()
	sel.unit = unit
	sel.origin[0], sel.origin[1] = sel.unitRange(screen, point)
	sel.anchor, sel.focus = sel.origin[0], sel.origin[1]
	sel.dragging, sel.selected = true, true
	sel.mark, sel.marked = sel.origin[0], true
}

func (sel *terminalSelection) extend(point term.Point) bool {
	if !sel.dragging || sel.focus == point {
		return false
	}
	sel.focus = point
	sel.selected = sel.anchor != sel.focus
	return true
}

func (sel *terminalSelection) extendUnit(screen *term.Terminal, point term.Point) bool {
	if sel.unit == unitCell {
		return sel.extend(point)
	}
	if !sel.dragging {
		return false
	}
	start, end := sel.unitRange(screen, point)
	anchor, focus := sel.origin[0], end
	if pointBefore(point, sel.origin[0]) {
		anchor, focus = sel.origin[1], start
	}
	if sel.anchor == anchor && sel.focus == focus {
		return false
	}
	sel.anchor, sel.focus = anchor, focus
	return true
}

func (sel *terminalSelection) extendTo(point term.Point) (changed, ok bool) {
	var anchor term.Point
	switch {
	case sel.selected:
		start, end := sel.anchor, sel.focus
		if pointBefore(end, start) {
			start, end = end, start
		}
		switch {
		case pointBefore(point, start):
			anchor = end
		case pointBefore(end, point):
			anchor = start
		case closerToStart(point, start, end):
			anchor = end
		default:
			anchor = start
		}
	case sel.marked:
		anchor = sel.mark
	default:
		return false, false
	}
	previous := *sel
	sel.anchor, sel.focus = anchor, point
	sel.unit = unitCell
	sel.dragging = true
	sel.selected = anchor != point
	sel.mark, sel.marked = anchor, true
	return previous.anchor != anchor || previous.focus != point || previous.selected != sel.selected, true
}

func pointBefore(left, right term.Point) bool {
	return left.Line < right.Line || left.Line == right.Line && left.Column < right.Column
}

func closerToStart(point, start, end term.Point) bool {
	fromStart, toEnd := point.Line-start.Line, end.Line-point.Line
	if fromStart != toEnd {
		return fromStart < toEnd
	}
	return point.Column-start.Column < end.Column-point.Column
}

func (sel terminalSelection) text(screen *term.Terminal) string {
	if !sel.selected {
		return ""
	}
	if sel.block {
		return screen.BlockRange(sel.anchor, sel.focus)
	}
	return screen.SelectedRange(sel.anchor, sel.focus)
}

func (sel terminalSelection) span(lineNumber uint64, line term.Row, cols int) (int, int, bool) {
	if !sel.selected {
		return 0, 0, false
	}
	start, end := sel.anchor, sel.focus
	if pointBefore(end, start) {
		start, end = end, start
	}
	if lineNumber < start.Line || lineNumber > end.Line {
		return 0, 0, false
	}
	from, to := 0, cols
	if sel.block {
		from, to = min(start.Column, end.Column), max(start.Column, end.Column)+1
	} else {
		if lineNumber == start.Line {
			from = start.Column
		}
		if lineNumber == end.Line {
			to = end.Column + 1
		}
	}
	if from < len(line.Cells) && line.Cells[from].Attr&term.WideTail != 0 && from > 0 {
		from--
	}
	if to > 0 && to <= len(line.Cells) && line.Cells[to-1].Attr&term.WideHead != 0 {
		to++
	}
	return max(from, 0), min(to, cols), from < to
}

func (s *session) copySelection(dst []byte) (int, int) {
	if !s.started || s.closing {
		return 0, gone
	}
	if len(dst) == 0 || len(dst) > maxText {
		return 0, invalid
	}
	s.selection.trim(s.screen)
	if !s.selection.selected {
		return 0, ok
	}
	text := s.selection.text(s.screen)
	// Strip unexpected control runes (host allows only TAB, CR, LF controls).
	var clean bytes.Buffer
	clean.Grow(min(len(text), len(dst)))
	for _, r := range text {
		if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
			continue
		}
		size := utf8.RuneLen(r)
		if size < 0 || clean.Len()+size > len(dst) {
			break
		}
		clean.WriteRune(r)
	}
	return copy(dst, clean.Bytes()), ok
}

func (s *session) adjustWide(pos term.Position) term.Position {
	if row := s.screen.Row(pos.Row); pos.Column < len(row.Cells) &&
		row.Cells[pos.Column].Attr&term.WideTail != 0 && pos.Column > 0 {
		pos.Column--
	}
	return pos
}

func (s *session) cursorShape() uint32 {
	if s.bar.dragging || s.bar.hover {
		return cursorDefault
	}
	if s.hoverLinkValid {
		return cursorHand
	}
	if s.screen.Modes().Mouse != term.MouseOff {
		return cursorDefault
	}
	return cursorText
}

func (s *session) scrollbarActive() bool {
	return !s.screen.Modes().AltScreen && s.screen.Scrollback() > 0 && s.view.width > scrollbarWidth && s.view.height > 0
}

func (s *session) scrollbarVisible() bool {
	return s.scrollbarActive() && (s.screen.ViewOffset() > 0 || s.pointerOnSurface || s.bar.dragging)
}

func (s *session) scrollbarGeometry(width, height float32) (track, thumb pixelRect, ok bool) {
	scrollback := s.screen.Scrollback()
	_, rows := s.screen.Size()
	if s.screen.Modes().AltScreen || scrollback <= 0 || rows <= 0 || width <= scrollbarWidth || height <= 0 {
		return pixelRect{}, pixelRect{}, false
	}
	track = pixelRect{x: width - scrollbarWidth, y: 0, w: scrollbarWidth, h: height}
	total := scrollback + rows
	thumbH := min(height, max(scrollbarMinThumb, height*float32(rows)/float32(total)))
	scrollable := height - thumbH
	offset := s.screen.ViewOffset()
	thumbY := scrollable
	if scrollable > 0 && scrollback > 0 {
		thumbY = float32(math.Round(float64(scrollback-offset) / float64(scrollback) * float64(scrollable)))
		thumbY = max(0, min(scrollable, thumbY))
	}
	thumb = pixelRect{x: width - scrollbarWidth + scrollbarInset, y: thumbY, w: scrollbarWidth - 2*scrollbarInset, h: thumbH}
	return track, thumb, true
}

func (s *session) handleScrollbarPointer(e pointerEvent) (handled, changed bool) {
	if !s.scrollbarActive() {
		if s.bar.dragging || s.bar.hover {
			s.bar.dragging, s.bar.hover = false, false
			return false, true
		}
		return false, false
	}
	track, thumb, ok := s.scrollbarGeometry(float32(s.view.width), float32(s.view.height))
	if !ok {
		return false, false
	}
	lx := e.x - s.view.originX
	ly := e.y - s.view.originY
	onTrack := e.kind != pointerExit && lx >= track.x && lx <= track.x+track.w && ly >= 0 && ly <= track.h
	prevHover := s.bar.hover
	s.bar.hover = onTrack || s.bar.dragging
	hoverChanged := prevHover != s.bar.hover

	switch e.kind {
	case pointerDown:
		if !onTrack || (e.button != pointerButtonPrimary && e.button != pointerButtonNone) {
			return false, hoverChanged
		}
		_, rows := s.screen.Size()
		page := max(1, rows-1)
		switch {
		case ly < thumb.y:
			moved := s.screen.Scroll(page)
			return true, moved || hoverChanged
		case ly >= thumb.y+thumb.h:
			moved := s.screen.Scroll(-page)
			return true, moved || hoverChanged
		default:
			s.bar.dragging = true
			s.bar.grab = ly - thumb.y
			s.bar.hover = true
			return true, true
		}
	case pointerMove, pointerUp:
		if !s.bar.dragging {
			return false, hoverChanged
		}
		scrollable := track.h - thumb.h
		scrollback := s.screen.Scrollback()
		moved := false
		if scrollable > 0 && scrollback > 0 {
			desiredY := max(0, min(scrollable, ly-s.bar.grab))
			lineFromTop := int(math.Round(float64(desiredY) / float64(scrollable) * float64(scrollback)))
			target := max(0, min(scrollback, scrollback-lineFromTop))
			moved = s.screen.Scroll(target - s.screen.ViewOffset())
		}
		if e.kind == pointerUp {
			s.bar.dragging = false
			s.bar.hover = onTrack
			return true, true
		}
		return true, moved || hoverChanged
	case pointerExit:
		if !s.bar.dragging {
			return false, hoverChanged
		}
		s.bar.dragging = false
		s.bar.hover = false
		return true, true
	}
	return false, hoverChanged
}

func (s *session) updateLinkHover(e pointerEvent, pos term.Position) bool {
	if e.kind == pointerExit {
		if s.hoverLinkValid {
			s.hoverLinkValid, s.hoverLink = false, term.Link{}
			return true
		}
		return false
	}
	if e.kind != pointerMove {
		return false
	}
	var link term.Link
	var ok bool
	if e.modifiers&gfx.ModifierShift == 0 && !s.bar.hover && !s.bar.dragging {
		if line := s.screen.ViewLine(pos.Row); line >= 0 {
			bpos := term.BufferPosition{Line: line, Column: pos.Column}
			if found, hit := s.screen.LinksAt(bpos); hit && found.Target != "" {
				link, ok = found, true
			} else if opensLinks(e.modifiers) {
				if token, hit := s.screen.LinkTokenAt(bpos); hit && token != "" {
					if spanLink, hitSpan := s.tokenSpanAt(pos.Row, pos.Column, line, token); hitSpan {
						link, ok = spanLink, true
					}
				}
			}
		}
	}
	if !ok {
		if s.hoverLinkValid {
			s.hoverLinkValid, s.hoverLink = false, term.Link{}
			return true
		}
		return false
	}
	if s.hoverLinkValid && s.hoverLink == link {
		return false
	}
	s.hoverLink, s.hoverLinkValid = link, true
	return true
}

func (s *session) tokenSpanAt(rowIdx, col, line int, token string) (term.Link, bool) {
	row := s.screen.Row(rowIdx)
	if col < 0 || col >= len(row.Cells) {
		return term.Link{}, false
	}
	isSpace := func(c term.Cell) bool {
		return c.R == 0 || unicode.IsSpace(c.R)
	}
	if isSpace(row.Cells[col]) {
		return term.Link{}, false
	}
	start := col
	for start > 0 && !isSpace(row.Cells[start-1]) {
		start--
	}
	end := col + 1
	for end < len(row.Cells) && !isSpace(row.Cells[end]) {
		end++
	}
	return term.Link{
		Start:  term.BufferPosition{Line: line, Column: start},
		End:    term.BufferPosition{Line: line, Column: end},
		Target: token,
	}, start < end
}

func (s *session) emitLinkEvent(kind, key, value string) {
	payload, err := json.Marshal(map[string]string{
		"event": kind,
		key:     value,
	})
	if err != nil {
		return
	}
	s.host.emit(string(payload))
}

func (s *session) openLinkAt(e pointerEvent, pos term.Position) bool {
	if e.kind != pointerDown || e.button != pointerButtonPrimary || !opensLinks(e.modifiers) {
		return false
	}
	line := s.screen.ViewLine(pos.Row)
	if line < 0 {
		return false
	}
	bpos := term.BufferPosition{Line: line, Column: pos.Column}
	if link, ok := s.screen.LinksAt(bpos); ok && link.Target != "" {
		s.emitLinkEvent("openLink", "uri", link.Target)
		return true
	}
	if token, ok := s.screen.LinkTokenAt(bpos); ok && token != "" {
		s.emitLinkEvent("openTextLink", "text", token)
		return true
	}
	return false
}

func terminalMouseButton(button uint32) (term.MouseEventButton, bool) {
	switch button {
	case pointerButtonPrimary:
		return term.MouseButtonLeft, true
	case pointerButtonMiddle:
		return term.MouseButtonMiddle, true
	case pointerButtonSecondary:
		return term.MouseButtonRight, true
	default:
		return term.MouseButtonNone, false
	}
}

func terminalMouseModifiers(modifiers gfx.Modifiers) term.MouseModifiers {
	var result term.MouseModifiers
	if modifiers&gfx.ModifierShift != 0 {
		result |= term.MouseModifierShift
	}
	if modifiers&gfx.ModifierAlt != 0 {
		result |= term.MouseModifierMeta
	}
	if modifiers&gfx.ModifierControl != 0 {
		result |= term.MouseModifierControl
	}
	return result
}

func (s *session) sendMouse(ev term.MouseEvent) bool {
	report, ok := term.AppendMouse(s.mouseReport[:0], s.screen.Modes(), ev)
	if !ok {
		return false
	}
	s.mouseReport = report
	changed := s.selection.clear()
	if s.screen.ScrollToBottom() {
		changed = true
	}
	s.input(report)
	return changed
}

func (s *session) mousePointer(e pointerEvent, pos term.Position) (handled, changed bool) {
	if s.selection.dragging {
		return false, false
	}
	if !s.canInput() {
		s.mouseButton, s.mousePosValid = term.MouseButtonNone, false
		return false, false
	}
	modes := s.screen.Modes()
	switch e.kind {
	case pointerDown:
		if modes.Mouse == term.MouseOff || e.modifiers&gfx.ModifierShift != 0 {
			return false, false
		}
		button, ok := terminalMouseButton(e.button)
		if !ok {
			return false, false
		}
		s.mouseButton = button
		s.mousePos = pos
		s.mousePosValid = true
		return true, s.sendMouse(term.MouseEvent{
			Kind: term.MousePress, Button: button, Modifiers: terminalMouseModifiers(e.modifiers),
			Column: pos.Column, Row: pos.Row,
		})
	case pointerMove:
		button := s.mouseButton
		if button == term.MouseButtonNone {
			if modes.Mouse != term.MouseAny || e.modifiers&gfx.ModifierShift != 0 {
				return false, false
			}
		}
		if s.mousePosValid && s.mousePos == pos {
			return true, false
		}
		s.mousePos = pos
		s.mousePosValid = true
		return true, s.sendMouse(term.MouseEvent{
			Kind: term.MouseMotion, Button: button, Modifiers: terminalMouseModifiers(e.modifiers),
			Column: pos.Column, Row: pos.Row,
		})
	case pointerUp:
		button := s.mouseButton
		if button == term.MouseButtonNone {
			return false, false
		}
		s.mouseButton = term.MouseButtonNone
		s.mousePos = pos
		s.mousePosValid = true
		return true, s.sendMouse(term.MouseEvent{
			Kind: term.MouseRelease, Button: button, Modifiers: terminalMouseModifiers(e.modifiers),
			Column: pos.Column, Row: pos.Row,
		})
	case pointerExit:
		button := s.mouseButton
		if button == term.MouseButtonNone {
			return false, false
		}
		s.mouseButton = term.MouseButtonNone
		if s.mousePosValid {
			pos = s.mousePos
		}
		return true, s.sendMouse(term.MouseEvent{
			Kind: term.MouseRelease, Button: button, Modifiers: terminalMouseModifiers(e.modifiers),
			Column: pos.Column, Row: pos.Row,
		})
	}
	return false, false
}

func isInputClick(e pointerEvent) bool {
	return e.kind == pointerUp &&
		(e.button == pointerButtonPrimary || e.button == pointerButtonNone) &&
		(e.modifiers == 0 || e.modifiers == gfx.ModifierAlt)
}

func (s *session) moveInputCursor(pos term.Position) bool {
	if s.look.noClickMove || !s.canInput() || !s.screen.CommandReporting() || s.screen.Modes().AltScreen {
		return false
	}
	moves, ok := s.screen.InputMove(pos)
	if !ok {
		return false
	}
	if moves == 0 {
		return true
	}
	key := gfx.KeyRight
	if moves < 0 {
		key, moves = gfx.KeyLeft, -moves
	}
	press := term.EncodeKey(key, 0, "", s.screen.Modes().AppCursorKeys, term.DeleteByte)
	if len(press) == 0 {
		return false
	}
	return s.input(bytes.Repeat(press, moves))
}

func (s *session) pointer(e pointerEvent) bool {
	if !s.view.visible || s.closing {
		return false
	}
	wasOnSurface := s.pointerOnSurface
	switch e.kind {
	case pointerExit:
		s.pointerOnSurface = false
	default:
		s.pointerOnSurface = true
	}
	surfaceChanged := wasOnSurface != s.pointerOnSurface && s.scrollbarActive()

	if handled, barChanged := s.handleScrollbarPointer(e); handled {
		if barChanged || surfaceChanged {
			s.invalidate()
		}
		return true
	}

	rawPos := s.positionAt(e.x, e.y)
	pos := s.adjustWide(rawPos)
	hoverChanged := s.updateLinkHover(e, pos)

	if s.openLinkAt(e, pos) {
		if hoverChanged || surfaceChanged {
			s.invalidate()
		}
		return true
	}

	if handled, mouseChanged := s.mousePointer(e, rawPos); handled {
		if mouseChanged || hoverChanged || surfaceChanged {
			s.invalidate()
		}
		return true
	}

	sel := &s.selection
	switch e.kind {
	case pointerDown:
		if e.button != pointerButtonPrimary && e.button != pointerButtonNone {
			if hoverChanged || surfaceChanged {
				s.invalidate()
			}
			return false
		}
		if e.clickCount >= 2 {
			unit := unitWord
			if e.clickCount >= 3 {
				unit = unitLine
			}
			sel.beginUnit(s.screen, s.screen.PointAt(pos), unit)
			s.invalidate()
			return true
		}
		if e.modifiers&gfx.ModifierShift != 0 {
			if changed, ok := sel.extendTo(s.screen.PointAt(pos)); ok {
				if changed || hoverChanged || surfaceChanged {
					s.invalidate()
				}
				return true
			}
		}
		var changed bool
		if chord := blockSelectionModifiers(); e.modifiers&chord == chord {
			changed = sel.beginBlock(s.screen.PointAt(pos))
		} else {
			changed = sel.begin(s.screen.PointAt(pos))
		}
		if changed || hoverChanged || surfaceChanged {
			s.invalidate()
		}
		return true
	case pointerMove:
		if !sel.dragging || e.flags&pointerCaptured == 0 {
			if hoverChanged || surfaceChanged {
				s.invalidate()
				return true
			}
			return false
		}
		changed := sel.extendUnit(s.screen, s.screen.PointAt(pos))
		if changed || hoverChanged || surfaceChanged {
			s.invalidate()
		}
		return true
	case pointerUp, pointerExit:
		if !sel.dragging {
			if hoverChanged || surfaceChanged {
				s.invalidate()
				return true
			}
			return e.flags&pointerCaptured != 0
		}
		changed := false
		if e.kind == pointerUp {
			changed = sel.extendUnit(s.screen, s.screen.PointAt(pos))
		}
		sel.dragging = false
		if !sel.selected {
			changed = sel.dismiss() || changed
			if isInputClick(e) && s.moveInputCursor(pos) {
				changed = true
			}
		}
		if changed || hoverChanged || surfaceChanged {
			s.invalidate()
		}
		return true
	}
	return false
}

func scrollStep(delta, unit float32, precise bool) float32 {
	switch {
	case precise || delta == 0 || unit <= 0:
		return delta
	case delta > 0:
		return max(delta, unit)
	default:
		return min(delta, -unit)
	}
}

func (s *session) scroll(e scrollEvent) bool {
	if !s.view.visible || s.closing {
		return false
	}
	modes := s.screen.Modes()
	cellWidth, cellHeight := s.look.cellW, s.look.cellH
	precise := e.flags&scrollPrecise != 0
	if modes.Mouse != term.MouseOff && s.canInput() && e.modifiers&gfx.ModifierShift == 0 {
		pos := s.positionAt(e.x, e.y)
		mods := terminalMouseModifiers(e.modifiers)
		changed := false
		report := func(button term.MouseEventButton, count int) {
			for range min(count, wheelStepLimit) {
				if s.sendMouse(term.MouseEvent{
					Kind: term.MouseWheel, Button: button, Modifiers: mods,
					Column: pos.Column, Row: pos.Row,
				}) {
					changed = true
				}
			}
		}
		s.wheelY += scrollStep(e.deltaY, cellHeight, precise) / cellHeight
		vertical := int(s.wheelY)
		s.wheelY -= float32(vertical)
		button := term.MouseWheelDown
		if vertical < 0 {
			button, vertical = term.MouseWheelUp, -vertical
		}
		report(button, vertical)

		s.wheelX += scrollStep(e.deltaX, cellWidth, precise) / cellWidth
		horizontal := int(s.wheelX)
		s.wheelX -= float32(horizontal)
		button = term.MouseWheelRight
		if horizontal < 0 {
			button, horizontal = term.MouseWheelLeft, -horizontal
		}
		report(button, horizontal)
		if changed {
			s.invalidate()
		}
		return true
	}

	// Leave primary-modifier wheel unclaimed for host zoom when mouse tracking is off.
	if e.modifiers&linkModifier() != 0 && e.modifiers&gfx.ModifierShift == 0 {
		return false
	}

	if modes.AltScreen && (modes.Mouse != term.MouseOff || !modes.AlternateScroll) {
		return true
	}

	if s.unwraps() {
		// Shift+wheel, or the sideways part of a trackpad's gesture.
		sideways := e.deltaX
		if e.modifiers&gfx.ModifierShift != 0 && sideways == 0 {
			sideways, e.deltaY = e.deltaY, 0
		}
		s.wheelX += scrollStep(sideways, cellWidth, precise) / cellWidth
		cells := int(s.wheelX)
		s.wheelX -= float32(cells)
		if s.scrollSideways(cells) {
			s.invalidate()
		}
	}

	stepY := scrollStep(e.deltaY, cellHeight, precise)
	if e.pages != 0 && e.deltaY != 0 && s.view.height > 0 {
		pages := e.pages
		if pages < 0 {
			pages = -pages
		}
		units := float32(max(1, int(pages*float32(s.view.height)*7/8/cellHeight)))
		stepY = units * cellHeight
		if e.deltaY < 0 {
			stepY = -stepY
		}
	}
	s.wheelY += stepY / cellHeight
	lines := int(s.wheelY)
	if lines == 0 {
		return true
	}
	s.wheelY -= float32(lines)

	if modes.AltScreen {
		key := gfx.KeyDown
		if lines < 0 {
			key, lines = gfx.KeyUp, -lines
		}
		press := term.EncodeKey(key, 0, "", modes.AppCursorKeys, term.DeleteByte)
		if len(press) > 0 {
			s.input(bytes.Repeat(press, min(lines, wheelStepLimit)))
		}
		return true
	}

	if s.screen.Scroll(-lines) {
		s.invalidate()
	}
	return true
}

func (s *session) paintHoverLink(dst canvas) int {
	if !s.hoverLinkValid {
		return ok
	}
	cols, rows := s.screen.Size()
	for y := range rows {
		line := s.screen.ViewLine(y)
		if line < s.hoverLink.Start.Line || line > s.hoverLink.End.Line {
			continue
		}
		from, to := 0, cols
		if line == s.hoverLink.Start.Line {
			from = s.hoverLink.Start.Column
		}
		if line == s.hoverLink.End.Line {
			to = s.hoverLink.End.Column
		}
		if r, visible := s.cells(y, from, to); visible {
			if rc := dst.rect(pixelRect{r.x, r.y + r.h - 1, r.w, 1}, s.frame.look.foreground); rc != ok {
				return rc
			}
		}
	}
	return ok
}

// The scrollbar has no track of its own. Its thumb is the ink of the terminal,
// so it shows on every theme, and gets stronger under the pointer.
func (s *session) paintScrollbar(dst canvas, width, height float32) int {
	if !s.scrollbarVisible() {
		return ok
	}
	_, thumb, shown := s.scrollbarGeometry(width, height)
	if !shown {
		return ok
	}
	alpha := uint8(56)
	if s.bar.hover || s.bar.dragging {
		alpha = 140
	}
	return dst.rect(thumb, withAlpha(s.frame.look.foreground, alpha))
}
