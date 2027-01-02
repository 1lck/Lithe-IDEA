package main

import (
	"sort"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

// Both outlines have fixed-height rows. Measure a painted row so scrolling
// and clipping do not change the source index used for the hit.
type outlineGeometry struct {
	bounds      gfx.Rect
	top, height float32
}

func (g *outlineGeometry) measure(dc *ui.DrawContext) { g.bounds = dc.Rect }

func (w *previewWindow) trackHeading(g *outlineGeometry, row ui.ListRow) {
	if w.editSelections && w.canMove() {
		row.Element.Tooltip(tr(w.lang, "move.section"))
	}
	i := row.Index
	row.Element.Draw(func(dc *ui.DrawContext) {
		g.height = dc.Rect.Height
		g.top = dc.Rect.Y - float32(i)*g.height
	})
}

func insideArea(r gfx.Rect, p gfx.Point) bool {
	return p.X >= r.X && p.X < r.Right() && p.Y >= r.Y && p.Y < r.Bottom()
}

func (g *outlineGeometry) row(p gfx.Point, count int) int {
	if !insideArea(g.bounds, p) || g.height <= 0 || p.Y < g.top {
		return -1
	}
	i := int((p.Y - g.top) / g.height)
	if i >= count {
		return -1
	}
	return i
}

const dragLabelBytes = 192

func shortDragLabel(text string) string {
	return strings.ToValidUTF8(text[:min(len(text), dragLabelBytes)], "")
}

type structureDrag struct {
	label         string
	labelRow      int
	labelAfter    bool
	active, moved bool
	press, point  gfx.Point
	snapshot      moveSnapshot
	menu          sourceUnit
	index         int
	list          *ui.ListState
	geometry      *outlineGeometry
}

type dropPoint struct {
	unit  sourceUnit
	after bool
	lineY float32
	row   int
}

func unitAt(units []sourceUnit, line int) int {
	i := sort.Search(len(units), func(i int) bool { return units[i].last >= line })
	if i == len(units) {
		return -1
	}
	return i
}

func (w *previewWindow) startBlockDrag(first, last int, e gfx.PointerEvent) {
	if !w.canMove() {
		return
	}
	p := gfx.Point{X: e.X, Y: e.Y}
	units := w.movableBlocks()
	i := unitAt(units, first)
	unit := sourceUnit{first, last}
	if i >= 0 && units[i].first <= first && last <= units[i].last {
		unit = units[i]
	} else {
		i = -1
	}
	w.drag = structureDrag{active: true, press: p, point: p, snapshot: w.captureMove(unit), index: i, menu: sourceUnit{first, last}, label: w.blockPreviewLabel(unit.first)}
	w.moveError = ""
}

func (w *previewWindow) startSectionDrag(e gfx.PointerEvent) bool {
	if !w.editSelections || !w.canMove() || w.previewDirty || len(w.headings) == 0 {
		return false
	}
	list, geometry := &w.outlineList, &w.outlineGeometry
	if w.contentsOpen {
		list, geometry = &w.contents, &w.contentsGeometry
	} else if !w.outlinePinned || w.mode == modeSource {
		return false
	}
	p := gfx.Point{X: e.X, Y: e.Y}
	i := geometry.row(p, len(w.headings))
	if i < 0 || e.Target.IsZero() || list.RowID(i) != e.Target {
		return false
	}
	unit := sectionRange(w.headings, i, w.sourceView.TextSnapshot().LineCount())
	w.drag = structureDrag{active: true, press: p, point: p, snapshot: w.captureMove(unit), index: i, list: list, geometry: geometry, labelRow: -1}
	w.moveError = ""
	return true
}

func (w *previewWindow) cancelStructureDrag(changed bool) {
	if !w.drag.active {
		return
	}
	if changed && w.drag.moved {
		w.moveError = "move.changed"
	}
	w.drag = structureDrag{}
	w.wakes.Invalidate()
}

func (w *previewWindow) dragValid() bool {
	d := &w.drag
	if !d.active || !w.canMove() || !d.snapshot.current(w) || w.code.fullscreen.open || w.around.hidden {
		return false
	}
	switch d.list {
	case &w.contents:
		return w.contentsOpen
	case &w.outlineList:
		return w.outlinePinned && !w.contentsOpen && w.mode != modeSource
	default:
		return w.live != nil && !w.contentsOpen && !w.m.settings.get().HideBlockHandle
	}
}

func (w *previewWindow) dragArea() gfx.Rect {
	if g := w.drag.geometry; g != nil {
		return g.bounds
	}
	r := w.sourceArea
	r.X -= blockGutterReserve
	r.Width += blockGutterReserve
	return r
}

func (w *previewWindow) dropAt(p gfx.Point) (dropPoint, bool) {
	d := &w.drag
	if d.index < 0 || !insideArea(w.dragArea(), p) {
		return dropPoint{}, false
	}
	if g := d.geometry; g != nil {
		i := g.row(p, len(w.headings))
		if i < 0 {
			return dropPoint{}, false
		}
		after := p.Y >= g.top+(float32(i)+0.5)*g.height
		at, ok := sectionDrop(w.headings, d.index, i, after)
		if !ok {
			return dropPoint{}, false
		}
		return dropPoint{sectionRange(w.headings, i, d.snapshot.text.LineCount()), after, g.top + float32(at)*g.height, i}, true
	}
	v := w.sourceView
	units := w.movableBlocks()
	if len(units) == 0 {
		return dropPoint{}, false
	}
	line, ok := v.LineAt(p.Y)
	i := unitAt(units, line)
	if !ok || i < 0 {
		if p.Y < v.LineTop(units[0].first) {
			return dropPoint{}, false
		}
		i = len(units) - 1
	}
	u := units[i]
	// Within one list, move a sibling and its children. Outside it, move the complete list.
	if i == d.index && ok {
		from, target := w.flowBlock(d.menu.first), w.flowBlock(line)
		if from == nil || target == nil || from.kind != markdown.Item || target.kind != markdown.Item ||
			from.level != target.level || from.quote != target.quote || from.first == target.first {
			return dropPoint{}, false
		}
		first, last, valid := w.dragBlockSpan(line)
		if !valid {
			return dropPoint{}, false
		}
		y, end := v.LineTop(first), v.LineTop(last+1)
		after := p.Y >= (y+end)*0.5
		if after {
			y = end
		}
		return dropPoint{sourceUnit{first, last}, after, y, i}, true
	}
	y, end := v.LineTop(u.first), v.LineTop(u.last+1)
	after := p.Y >= (y+end)*0.5
	at := i
	if after {
		y = end
		at++
	}
	if at == d.index || at == d.index+1 {
		return dropPoint{}, false
	}
	return dropPoint{u, after, y, i}, true
}

// Intercept the press only for a real outline row. Continue receiving a
// captured drag even after its origin scrolls out of the virtualized list.
func (w *previewWindow) bindStructureInput(cfg *app.Config) {
	pointer, key, lost := cfg.OnPointer, cfg.OnKey, cfg.OnFocusLost
	handled := gfx.EventResult{Handled: true, Repaint: true}
	cfg.OnFocusLost = func() gfx.EventResult {
		w.cancelStructureDrag(false)
		if lost != nil {
			return lost()
		}
		return gfx.EventResult{}
	}
	cfg.OnKey = func(e gfx.KeyEvent) gfx.EventResult {
		if w.drag.active && !e.Release && e.Key == gfx.KeyEscape {
			w.cancelStructureDrag(false)
			return handled
		}
		return key(e)
	}
	cfg.OnPointer = func(e gfx.PointerEvent) gfx.EventResult {
		if w.drag.active && (e.Kind == gfx.PointerDown || e.Kind == gfx.PointerUp) && e.Button != gfx.PointerButtonPrimary {
			return handled
		}
		if e.Kind == gfx.PointerDown {
			w.cancelStructureDrag(false)
			if e.Button == gfx.PointerButtonPrimary && w.startSectionDrag(e) {
				return handled
			}
		}
		if !w.drag.active {
			return pointer(e)
		}
		// The body press went through Page.Pointer. Keep its capture and
		// hover state balanced even though we own the structural drop.
		if w.drag.list == nil {
			pointer(e)
		}
		if e.Kind == gfx.PointerExit || e.Kind == gfx.PointerMove && !e.Captured || !w.dragValid() {
			w.cancelStructureDrag(false)
			return handled
		}
		d := &w.drag
		d.point = gfx.Point{X: e.X, Y: e.Y}
		dx, dy := e.X-d.press.X, e.Y-d.press.Y
		if dx*dx+dy*dy > 25 {
			d.moved = true
			w.gutter.menuOpen = false
		}
		if e.Kind != gfx.PointerUp {
			// A captured move changes the preview even when the hover ID stays put.
			w.wakes.Invalidate()
			return handled
		}
		area := w.dragArea()
		drag := *d
		drop, ok := w.dropAt(d.point)
		w.cancelStructureDrag(false)
		if drag.moved {
			if ok {
				if drag.list == &w.contents {
					w.contentsOpen = false
				}
				if drag.list == nil && drop.row == drag.index {
					w.reorderBlockToLiveIndex(drag.menu.first, drag.menu.last, w.live.lowerBound(drop.unit.first), drop.after)
				} else {
					w.submitMove(drag.snapshot, drop.unit, drop.after)
				}
			}
		} else if insideArea(area, drag.point) {
			if drag.list != nil {
				if drag.geometry.row(drag.point, len(w.headings)) == drag.index {
					w.contentsOpen = false
					w.jumpHeading(drag.index)
				}
			} else {
				w.gutter.menuOpen = !w.gutter.menuOpen
				w.gutter.menuStartLine, w.gutter.menuEndLine = drag.menu.first, drag.menu.last
			}
		}
		return handled
	}
}

func (w *previewWindow) scrollDrag(area gfx.Rect) {
	d := &w.drag
	if !insideArea(area, d.point) {
		return
	}
	direction := 0
	if d.point.Y < area.Y+18 {
		direction = -1
	} else if d.point.Y >= area.Bottom()-18 {
		direction = 1
	}
	if direction == 0 {
		return
	}
	if d.list != nil {
		first, last := d.list.Visible()
		row := first - 1
		if direction > 0 {
			row = last + 1
		}
		if row < 0 || row >= len(w.headings) {
			return
		}
		d.list.ScrollIntoView(row)
	} else {
		v := w.sourceView
		x, y := v.ScrollOffset()
		v.SetScrollOffset(x, y+float32(direction)*v.LineHeight())
		if _, next := v.ScrollOffset(); next == y {
			return
		}
	}
	ui.Canvas().RequestFrame()
}

func (w *previewWindow) contentsDrop() (dropPoint, bool) {
	if w.drag.list != &w.contents || !w.drag.moved {
		return dropPoint{}, false
	}
	return w.dropAt(w.drag.point)
}

// Keep the marker inside its pane, including the first and last drop gaps.
func dropMarkerBounds(area gfx.Rect, y float32) gfx.Rect {
	const size = 6
	return gfx.Rect{
		X:      area.X + size,
		Y:      max(area.Y, min(y-size/2, area.Bottom()-size)),
		Width:  max(0, area.Width-2*size),
		Height: min(size, area.Height),
	}
}

func drawDropMarker(dc *ui.DrawContext, r gfx.Rect, color gfx.Color) {
	if r.Width < r.Height {
		return
	}
	ink := dc.Fade(color)
	radius := r.Height / 2
	dc.Canvas.Rounded(gfx.Rect{X: r.X, Y: r.Y, Width: r.Height, Height: r.Height}, radius, ink)
	dc.Canvas.Rounded(gfx.Rect{X: r.X + radius, Y: r.Y + radius - 1, Width: r.Width - radius, Height: 2}, 1, ink)
}

func (w *previewWindow) updateDropLabel(drop dropPoint) {
	d := &w.drag
	if d.labelRow == drop.row && d.labelAfter == drop.after {
		return
	}
	h := w.headings[drop.row]
	key := "move.before"
	if drop.after {
		key = "move.after"
		if h.next > drop.row+1 {
			key = "move.afterSection"
		}
	}
	d.label = trFormat(w.lang, key, map[string]string{"title": shortDragLabel(h.text)})
	d.labelRow, d.labelAfter = drop.row, drop.after
}

func (w *previewWindow) declareStructureDrag(look windowLook) {
	if !w.drag.active {
		return
	}
	if !w.dragValid() {
		w.cancelStructureDrag(false)
		return
	}
	if !w.drag.moved {
		return
	}
	area := w.dragArea()
	w.scrollDrag(area)
	// The popover paints both the hint and the marker inside its list.
	if w.drag.list == &w.contents {
		return
	}
	drop, ok := w.dropAt(w.drag.point)
	if !ok {
		return
	}
	c := look.Colors
	d := &w.drag
	if d.list != nil {
		w.updateDropLabel(drop)
	}
	// The gutter accepts drops, but the line belongs to the text column.
	lineArea := area
	if d.list == nil {
		left := max(w.sourceArea.X, w.sourceView.TextLeft()-16)
		lineArea.X, lineArea.Width = left, area.Right()-left
	}
	marker := dropMarkerBounds(lineArea, drop.lineY)
	ui.Key("markdown-drag-line")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: marker}).
		Draw(func(dc *ui.DrawContext) { drawDropMarker(dc, dc.Rect, c.Subtle) })
	const height, gap = 28, 4
	label := d.label
	width := max(0, min(float32(240), area.Width-8))
	x := min(w.drag.point.X+12, area.Right()-width-4)
	gy := min(w.drag.point.Y+12, area.Bottom()-height-gap)
	if gy < marker.Bottom()+gap && gy+height > marker.Y-gap {
		gy = marker.Bottom() + gap
		if gy+height > area.Bottom() {
			gy = max(area.Y, marker.Y-gap-height)
		}
	}
	ui.Key("markdown-drag-ghost")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: ui.Rect{X: x, Y: gy, Width: width, Height: height}}).
		Radius(6).Background(c.Panel).Border(1, c.Line.Mix(c.Subtle, 0.55)).Dashed().Shadow(gfx.ShadowSM).PadX(10).Items(ui.Center).Children(func() {
		ui.Text(label).FontSize(12).Color(c.Text).Ellipsis()
	})
}
