package editorview

import (
	"slices"
	"sort"

	"github.com/vivaui/viva/gfx"
)

// Per-line icons in the gutter: small icons on a line, such as a plugin's run, debug, test status or
// navigation actions. Each icon takes a slot, a column of the icon area after the line numbers, so a
// line can show one icon per lane side by side. The area exists only while some line has an icon,
// and it is as wide as the slots in use; the fold arrows come after it. A press on an icon calls
// the host with its line and slot, which decides what the icon stands for.

const (
	// lineIconWidth is the width of one slot, lineIconInset the trailing gap inside a slot,
	// and lineIconGap the breathing room between the icon column and the fold arrows.
	lineIconWidth = float32(18)
	lineIconInset = float32(2)
	lineIconGap   = float32(4)
	// lineIconSize caps an icon's side, so a tall line still shows a small one.
	lineIconSize = float32(14)
)

// LineIcon is an icon drawn in the gutter of one zero-based line, in the zero-based slot (column)
// of the icon area. A slot should be used densely: slots 0 to n-1 with no gap.
type LineIcon struct {
	Line  int
	Slot  int
	Icon  gfx.Icon
	Color gfx.Color
}

// SetLineIcons replaces the icons of the gutter. The first icon of a line and slot wins; the slice is
// copied. The icon area is as wide as the highest slot in use.
func (v *View) SetLineIcons(icons []LineIcon) {
	g := &v.gutter
	g.icons = g.icons[:0]
	g.slots = 0
	// Copy into the existing buffer. The common case is already ordered by
	// line and slot, so it needs neither a sort nor a map of every cell.
	ordered := true
	for _, icon := range icons {
		if icon.Line < 0 || icon.Slot < 0 || icon.Icon.ViewBox <= 0 {
			continue
		}
		if n := len(g.icons); n > 0 && compareLineIcons(g.icons[n-1], icon) > 0 {
			ordered = false
		}
		g.icons = append(g.icons, icon)
		g.slots = max(g.slots, icon.Slot+1)
	}
	if !ordered {
		slices.SortStableFunc(g.icons, compareLineIcons)
	}
	g.icons = slices.CompactFunc(g.icons, func(a, b LineIcon) bool { return a.Line == b.Line && a.Slot == b.Slot })
	if len(g.icons) == 0 {
		g.hoverIcon = false
	}
}

func compareLineIcons(a, b LineIcon) int {
	if a.Line != b.Line {
		return a.Line - b.Line
	}
	return a.Slot - b.Slot
}

func (g *gutterState) iconsFrom(line int) []LineIcon {
	i := sort.Search(len(g.icons), func(i int) bool { return g.icons[i].Line >= line })
	return g.icons[i:]
}

// SetLineIconClick makes presses on the line icons call fn with the line and slot of the icon
// and the cell it is drawn in, in window coordinates, for a menu to open under it.
func (v *View) SetLineIconClick(fn func(line, slot int, cell gfx.Rect)) { v.gutter.onIcon = fn }

// lineIconColumn is the width the icon area takes now: zero without icons.
func (v *View) lineIconColumn() float32 {
	if v.gutter.slots == 0 {
		return 0
	}
	return float32(v.gutter.slots)*lineIconWidth + lineIconGap
}

// paintLineIcons draws the icons of the lines firstLine to lastLine, centered in their rows.
func (v *View) paintLineIcons(canvas *gfx.Canvas, area gfx.Rect, look Look, firstLine, lastLine int) {
	side := min(v.lineH-2, lineIconSize)
	g := &v.gutter
	slotInner := lineIconWidth - lineIconInset
	for _, icon := range g.iconsFrom(firstLine) {
		if icon.Line > lastLine || icon.Line >= v.text.LineCount() {
			break
		}
		if v.docBlockHidesLine(icon.Line) {
			continue
		}
		color := icon.Color
		if color.Alpha == 0 {
			color = look.Subtle
		}
		top := area.Y + float32(v.lineRow(icon.Line))*v.lineH - v.scroll
		slotX := v.iconX + float32(icon.Slot)*lineIconWidth
		if g.hoverIcon && icon.Line == g.hoverIconLine && icon.Slot == g.hoverIconSlot {
			hover := look.Subtle
			hover.Alpha = 0.14
			pillSide := min(v.lineH-1, slotInner+2)
			pillX := slotX + (slotInner-pillSide)/2
			pillY := top + (v.lineH-pillSide)/2
			canvas.Rounded(gfx.Rect{X: pillX, Y: pillY, Width: pillSide, Height: pillSide}, 4, hover)
		}
		x := slotX + (slotInner-side)/2
		canvas.DrawIcon(icon.Icon, gfx.Rect{X: x, Y: top + (v.lineH-side)/2, Width: side, Height: side}, color)
	}
}

// LineIconAt returns the zero-based line, slot and cell bounds of the gutter icon under window
// coordinates (x, y), if any. It allocates nothing and requires the view to have been painted.
func (v *View) LineIconAt(x, y float32) (line, slot int, cell gfx.Rect, ok bool) {
	g := &v.gutter
	if !v.painted || len(g.icons) == 0 || x < v.iconX || y < v.area.Y || y >= v.area.Y+v.area.Height {
		return 0, 0, gfx.Rect{}, false
	}
	offset := x - v.iconX
	slot = int(offset / lineIconWidth)
	if slot < 0 || slot >= g.slots || offset-float32(slot)*lineIconWidth >= lineIconWidth-lineIconInset {
		return 0, 0, gfx.Rect{}, false
	}
	rows := v.rowCount()
	if rows <= 0 {
		return 0, 0, gfx.Rect{}, false
	}
	row := int((y - v.area.Y + v.scroll) / max(v.lineH, 1))
	row = min(max(row, 0), rows-1)
	line, _ = v.rowLine(row)
	// paintLineIcons draws each icon only on a wrapped line's first visual row.
	if row != v.lineRow(line) {
		return 0, 0, gfx.Rect{}, false
	}
	for _, icon := range g.iconsFrom(line) {
		if icon.Line != line {
			break
		}
		if icon.Slot == slot {
			top := v.area.Y + float32(row)*v.lineH - v.scroll
			cell = gfx.Rect{X: v.iconX + float32(slot)*lineIconWidth, Y: top, Width: lineIconWidth, Height: v.lineH}
			return line, slot, cell, true
		}
	}
	return 0, 0, gfx.Rect{}, false
}

// lineIconHoverPointer tracks which gutter line icon is under the pointer so the view can
// show a hand cursor and subtle hover pill. It reports whether the hover state changed.
func (v *View) lineIconHoverPointer(event gfx.PointerEvent) bool {
	g := &v.gutter
	switch event.Kind {
	case gfx.PointerMove:
		if event.Target != v.cfg.HitID || !v.painted || len(g.icons) == 0 {
			if g.hoverIcon {
				g.hoverIcon = false
				return true
			}
			return false
		}
		line, slot, _, ok := v.LineIconAt(event.X, event.Y)
		if !ok {
			if g.hoverIcon {
				g.hoverIcon = false
				return true
			}
			return false
		}
		if g.hoverIcon && g.hoverIconLine == line && g.hoverIconSlot == slot {
			return false
		}
		g.hoverIcon = true
		g.hoverIconLine = line
		g.hoverIconSlot = slot
		return true
	case gfx.PointerExit, gfx.PointerDown:
		if g.hoverIcon {
			g.hoverIcon = false
			return true
		}
	}
	return false
}

// lineIconPointer takes a press on a line icon. It reports whether the press was consumed.
func (v *View) lineIconPointer(event gfx.PointerEvent) bool {
	g := &v.gutter
	if g.onIcon == nil || len(g.icons) == 0 || event.Button != gfx.PointerButtonPrimary {
		return false
	}
	line, slot, cell, ok := v.LineIconAt(event.X, event.Y)
	if !ok {
		return false
	}
	g.hoverIcon = false
	g.onIcon(line, slot, cell)
	return true
}
