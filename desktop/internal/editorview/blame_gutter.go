package editorview

import (
	"math"
	"sort"

	"github.com/vivaui/viva/gfx"
)

// BlameBlock is one contiguous run of lines attributed to the same commit (or uncommitted
// local changes) in the editor's annotation gutter column. StartLine and EndLine are
// zero-based and inclusive. Display strings are pre-formatted so Paint allocates nothing
// per frame.
type BlameBlock struct {
	StartLine, EndLine int
	// GroupKey identifies the commit so hovering any block highlights every visible block
	// from the same commit.
	GroupKey string
	// Date is the pre-formatted short date (e.g. "2026/6/23"), empty for uncommitted lines.
	Date string
	// Author is the pre-formatted author name (or localized "Uncommitted changes" when
	// Uncommitted is true).
	Author string
	// Uncommitted marks lines not yet attributed to a commit.
	Uncommitted bool
	// AgeBucket ranks commit recency from 0 (newest) to 7 (oldest) for heatmap tinting.
	AgeBucket uint8
}

// BlameGutterEvent reports a pointer interaction on the annotation gutter column.
type BlameGutterEvent struct {
	// Line is the zero-based source line under the pointer.
	Line int
	// BlockIndex is the index into the active BlameBlocks, or -1 if none covers Line.
	BlockIndex int
	// X, Y are the pointer's window coordinates.
	X, Y float32
	// ColumnLeft and ColumnRight are the horizontal window bounds of the annotation column.
	ColumnLeft, ColumnRight float32
	// LineTop is the window y of the top of Line's first row.
	LineTop float32
}

const (
	// blameAccentWidth is the left color accent bar of each annotation block.
	blameAccentWidth = float32(3)
	// blamePadLeft and blamePadRight pad the text inside the annotation column.
	blamePadLeft  = float32(7)
	blamePadRight = float32(8)
	// blameDateGap separates the date and author sub-columns.
	blameDateGap = float32(8)
	// blameAgeBuckets is the number of age-heatmap color stops.
	blameAgeBuckets = 8
)

// blameGutterState holds the annotation gutter blocks, geometry from the last paint,
// hover state, and host callbacks.
type blameGutterState struct {
	active  bool
	loading string
	blocks  []BlameBlock
	// left and right are the window X bounds of the annotation column from the last paint.
	left, right float32
	// hoverLine and hoverBlock track the line and block currently under the pointer (-1 for none).
	hoverLine  int
	hoverBlock int
	hoverGroup string

	onClick func(BlameGutterEvent)
	onHover func(BlameGutterEvent, bool)
}

// SetBlameGutter shows or hides the annotation gutter column. When active is false the
// column takes zero width and adds no work to Paint. When active is true and loading is
// non-empty with no blocks yet, the column shows the loading label on the first visible line.
// Blocks must be non-overlapping and sorted by StartLine; the slice is copied.
func (v *View) SetBlameGutter(blocks []BlameBlock, active bool, loading string) {
	b := &v.blame
	b.active = active
	b.loading = loading
	b.blocks = b.blocks[:0]
	if active {
		for _, blk := range blocks {
			if blk.StartLine < 0 {
				continue
			}
			if blk.EndLine < blk.StartLine {
				blk.EndLine = blk.StartLine
			}
			if blk.AgeBucket >= blameAgeBuckets {
				blk.AgeBucket = blameAgeBuckets - 1
			}
			b.blocks = append(b.blocks, blk)
		}
		sort.SliceStable(b.blocks, func(i, j int) bool {
			return b.blocks[i].StartLine < b.blocks[j].StartLine
		})
	}
	if !active || b.hoverBlock >= len(b.blocks) {
		b.clearHover()
	} else if b.hoverBlock >= 0 {
		b.hoverGroup = b.blocks[b.hoverBlock].GroupKey
	}
}

// SetBlameGutterHandlers sets the callbacks for primary clicks and pointer hover over the
// annotation gutter column.
func (v *View) SetBlameGutterHandlers(onClick func(BlameGutterEvent), onHover func(BlameGutterEvent, bool)) {
	v.blame.onClick = onClick
	v.blame.onHover = onHover
}

// BlameGutterActive reports whether the annotation gutter column is currently shown.
func (v *View) BlameGutterActive() bool {
	return v.blame.active
}

// BlameGutterAt reports whether window point (x, y) lies inside the annotation gutter column,
// returning the zero-based source line and the index of the covering BlameBlock (-1 if none).
func (v *View) BlameGutterAt(x, y float32) (line, blockIndex int, ok bool) {
	b := &v.blame
	if !b.active || !v.painted || x < b.left || x >= b.right || y < v.area.Y || y >= v.area.Bottom() {
		return 0, -1, false
	}
	row := int((y - v.area.Y + v.scroll) / max(v.lineH, 1))
	if row < 0 || row >= v.rowCount() {
		return 0, -1, false
	}
	line, _ = v.rowLine(row)
	return line, b.blockIndexAt(line), true
}

func (b *blameGutterState) clearHover() {
	b.hoverLine = -1
	b.hoverBlock = -1
	b.hoverGroup = ""
}

// blockIndexAt returns the index of the block covering line, or -1 if none does.
func (b *blameGutterState) blockIndexAt(line int) int {
	if len(b.blocks) == 0 {
		return -1
	}
	i := sort.Search(len(b.blocks), func(k int) bool { return b.blocks[k].StartLine > line }) - 1
	if i >= 0 && line <= b.blocks[i].EndLine {
		return i
	}
	return -1
}

// blameGutterColumn is the width of the annotation gutter column in points, or 0 when off.
func (v *View) blameGutterColumn() float32 {
	if !v.blame.active {
		return 0
	}
	// Scale gently with editor font cell width so date + author stay well-proportioned across
	// font sizes, clamped to keep enough room for code.
	w := float32(math.Round(float64(v.cellW * 23)))
	if w < 168 {
		w = 168
	} else if w > 224 {
		w = 224
	}
	return w
}

// blamePalette holds the age-based heatmap base colors (newest to oldest) for dark and light themes.
var (
	blamePaletteDark = [blameAgeBuckets]gfx.Color{
		gfx.RGB24(0xE88A5A), // 0: newest — warm coral-amber
		gfx.RGB24(0xD9A05B), // 1: warm amber
		gfx.RGB24(0x5EB8A0), // 2: fresh sage-teal
		gfx.RGB24(0x589DDF), // 3: clear sky-blue
		gfx.RGB24(0x6C88D4), // 4: muted indigo
		gfx.RGB24(0x887AC4), // 5: soft violet-slate
		gfx.RGB24(0x7A8699), // 6: cool slate
		gfx.RGB24(0x6E7685), // 7: oldest — faint slate
	}
	blamePaletteLight = [blameAgeBuckets]gfx.Color{
		gfx.RGB24(0xD96B38), // 0: newest — warm terracotta
		gfx.RGB24(0xC98A2E), // 1: warm ochre
		gfx.RGB24(0x2B9E83), // 2: fresh teal
		gfx.RGB24(0x2E7DCF), // 3: clear azure
		gfx.RGB24(0x4E6EC2), // 4: soft periwinkle
		gfx.RGB24(0x7365B2), // 5: soft lavender-slate
		gfx.RGB24(0x64748B), // 6: cool mist
		gfx.RGB24(0x64748B), // 7: oldest — faint mist
	}
	blameAlphaDark  = [blameAgeBuckets]float32{0.15, 0.13, 0.12, 0.12, 0.10, 0.08, 0.06, 0.04}
	blameAlphaLight = [blameAgeBuckets]float32{0.12, 0.10, 0.09, 0.09, 0.075, 0.06, 0.045, 0.03}
)

// blameBlockColors returns the background tint and left accent bar color for blk.
func blameBlockColors(look Look, blk BlameBlock, sameGroup, hovered bool) (bg, accent gfx.Color) {
	if blk.Uncommitted {
		base := gutterColor(look, GutterAdded)
		bgAlpha := float32(0.11)
		if look.Dark {
			bgAlpha = 0.14
		}
		accentAlpha := float32(0.72)
		if sameGroup {
			bgAlpha += 0.07
			accentAlpha = 0.92
		}
		if hovered {
			bgAlpha += 0.04
			accentAlpha = 1.0
		}
		return base.WithAlpha(bgAlpha), base.WithAlpha(accentAlpha)
	}
	bucket := blk.AgeBucket
	if bucket >= blameAgeBuckets {
		bucket = blameAgeBuckets - 1
	}
	var base gfx.Color
	var bgAlpha float32
	if look.Dark {
		base = blamePaletteDark[bucket]
		bgAlpha = blameAlphaDark[bucket]
	} else {
		base = blamePaletteLight[bucket]
		bgAlpha = blameAlphaLight[bucket]
	}
	accentAlpha := float32(0.55)
	if bucket <= 1 {
		accentAlpha = 0.75
	} else if bucket >= 6 {
		accentAlpha = 0.32
	}
	if sameGroup {
		bgAlpha += 0.09
		accentAlpha = 0.92
	}
	if hovered {
		bgAlpha += 0.04
		accentAlpha = 1.0
	}
	return base.WithAlpha(bgAlpha), base.WithAlpha(accentAlpha)
}

// paintBlameGutter draws the annotation gutter column for visible lines in v.numbers.
// Allocates nothing per frame.
func (v *View) paintBlameGutter(canvas *gfx.Canvas, area gfx.Rect, look Look, caretLine int) {
	b := &v.blame
	if !b.active || b.right <= b.left {
		return
	}
	colX := b.left
	colW := b.right - b.left

	// Subtle vertical separators on left and right edges of the annotation column.
	sepColor := look.Subtle.WithAlpha(0.16)
	if !look.Dark {
		sepColor = look.Subtle.WithAlpha(0.18)
	}
	canvas.Fill(gfx.Rect{X: colX, Y: area.Y, Width: 1, Height: area.Height}, sepColor)
	canvas.Fill(gfx.Rect{X: b.right - 1, Y: area.Y, Width: 1, Height: area.Height}, sepColor)

	if len(v.numbers) == 0 {
		return
	}
	fontSize := max(v.font.Size-1.5, 10.5)
	if len(b.blocks) == 0 {
		if b.loading != "" {
			rect := gfx.Rect{
				X:      colX + blameAccentWidth + blamePadLeft,
				Y:      v.numbers[0].y,
				Width:  max(colW-blameAccentWidth-blamePadLeft-blamePadRight, 1),
				Height: v.lineH,
			}
			canvas.Label(b.loading, rect, gfx.TextStyle{Size: fontSize, Weight: v.font.Weight, Color: look.Subtle})
		}
		return
	}

	// Inner clip keeps text strictly inside the annotation column between its borders.
	canvas.Clip(gfx.Rect{X: colX + 1, Y: area.Y, Width: max(colW-2, 1), Height: area.Height})
	defer canvas.Unclip()

	dateW := float32(math.Round(float64(fontSize * 5.4)))
	innerX := colX + blameAccentWidth + blamePadLeft
	authorX := innerX + dateW + blameDateGap
	authorW := max(b.right-blamePadRight-authorX, 1)
	fullTextW := max(b.right-blamePadRight-innerX, 1)
	dividerColor := look.Subtle.WithAlpha(0.14)
	if !look.Dark {
		dividerColor = look.Subtle.WithAlpha(0.16)
	}

	// Walk visible lines in order; maintain a forward cursor into b.blocks for O(visible) paint.
	nBlocks := len(b.blocks)
	blkIdx := b.blockIndexAt(v.numbers[0].line)
	if blkIdx < 0 {
		blkIdx = sort.Search(nBlocks, func(k int) bool { return b.blocks[k].StartLine >= v.numbers[0].line })
	}
	lastPaintedBlock := -1
	nVis := len(v.numbers)
	for i, num := range v.numbers {
		for blkIdx < nBlocks && b.blocks[blkIdx].EndLine < num.line {
			blkIdx++
		}
		if blkIdx >= nBlocks || num.line < b.blocks[blkIdx].StartLine {
			lastPaintedBlock = -1
			continue
		}
		blk := b.blocks[blkIdx]
		// Row height extends to the next visible line's top (covering wrapped sub-rows cleanly).
		rowH := v.lineH
		if i+1 < nVis {
			if nextH := v.numbers[i+1].y - num.y; nextH > rowH {
				rowH = nextH
			}
		} else {
			// Last visible line: cover all its wrapped rows.
			rowH = float32(max(v.lineRowEnd(num.line)-v.lineRow(num.line), 1)) * v.lineH
		}

		sameGroup := b.hoverGroup != "" && blk.GroupKey == b.hoverGroup
		hovered := b.hoverBlock == blkIdx
		bg, accent := blameBlockColors(look, blk, sameGroup, hovered)

		// Fill row background and left accent bar.
		canvas.Fill(gfx.Rect{X: colX + 1, Y: num.y, Width: max(colW-2, 1), Height: rowH}, bg)
		canvas.Fill(gfx.Rect{X: colX + 1, Y: num.y, Width: blameAccentWidth, Height: rowH}, accent)

		// Subtle caret-line highlight indicator on the right edge of the annotation cell.
		if num.line == caretLine {
			canvas.Fill(gfx.Rect{X: colX + 1, Y: num.y, Width: max(colW-2, 1), Height: rowH}, look.CurrentLine.WithAlpha(0.35))
		}

		// Paint block separator and label on the first visible line of each block.
		if blkIdx != lastPaintedBlock {
			if num.line > 0 && num.line == blk.StartLine {
				canvas.Fill(gfx.Rect{X: colX + 1, Y: num.y, Width: max(colW-2, 1), Height: 1}, dividerColor)
			}
			labelY := num.y
			if blk.Uncommitted {
				textColor := gutterColor(look, GutterAdded)
				if !hovered {
					textColor = textColor.WithAlpha(0.88)
				}
				canvas.Label(blk.Author, gfx.Rect{
					X: innerX, Y: labelY, Width: fullTextW, Height: v.lineH,
				}, gfx.TextStyle{Size: fontSize, Weight: max(v.font.Weight, gfx.WeightMedium), Color: textColor})
			} else {
				dateColor := look.Subtle
				authorColor := look.Foreground.WithAlpha(0.84)
				if hovered || sameGroup {
					dateColor = look.Foreground.WithAlpha(0.78)
					authorColor = look.Foreground
				}
				if blk.Date != "" {
					canvas.Clip(gfx.Rect{X: innerX, Y: labelY, Width: dateW, Height: v.lineH})
					canvas.Label(blk.Date, gfx.Rect{
						X: innerX, Y: labelY, Width: dateW, Height: v.lineH,
					}, gfx.TextStyle{Size: fontSize, Weight: v.font.Weight, Color: dateColor})
					canvas.Unclip()
				}
				if blk.Author != "" {
					canvas.Clip(gfx.Rect{X: authorX, Y: labelY, Width: authorW, Height: v.lineH})
					canvas.Label(blk.Author, gfx.Rect{
						X: authorX, Y: labelY, Width: authorW, Height: v.lineH,
					}, gfx.TextStyle{Size: fontSize, Weight: v.font.Weight, Color: authorColor})
					canvas.Unclip()
				}
			}
			lastPaintedBlock = blkIdx
		}
	}
}

// blameGutterPointer handles pointer move, exit, and primary press in the annotation column.
// Returns (result, true) when the event is consumed by the annotation gutter.
func (v *View) blameGutterPointer(event gfx.PointerEvent) (gfx.EventResult, bool) {
	b := &v.blame
	if !b.active || !v.painted {
		return gfx.EventResult{}, false
	}
	switch event.Kind {
	case gfx.PointerExit:
		if b.hoverBlock >= 0 || b.hoverLine >= 0 {
			b.clearHover()
			if b.onHover != nil {
				b.onHover(BlameGutterEvent{Line: -1, BlockIndex: -1}, false)
			}
			return gfx.EventResult{Repaint: true}, false
		}
		return gfx.EventResult{}, false
	case gfx.PointerMove:
		if event.Target != v.cfg.HitID || v.dragging {
			if b.hoverBlock >= 0 || b.hoverLine >= 0 {
				b.clearHover()
				if b.onHover != nil {
					b.onHover(BlameGutterEvent{Line: -1, BlockIndex: -1}, false)
				}
				return gfx.EventResult{Repaint: true}, false
			}
			return gfx.EventResult{}, false
		}
		line, idx, inCol := v.BlameGutterAt(event.X, event.Y)
		if !inCol || idx < 0 {
			if b.hoverBlock >= 0 || b.hoverLine >= 0 {
				b.clearHover()
				if b.onHover != nil {
					b.onHover(BlameGutterEvent{Line: -1, BlockIndex: -1}, false)
				}
				return gfx.EventResult{Repaint: true}, false
			}
			return gfx.EventResult{}, false
		}
		changed := b.hoverLine != line || b.hoverBlock != idx
		b.hoverLine = line
		b.hoverBlock = idx
		b.hoverGroup = b.blocks[idx].GroupKey
		if changed && b.onHover != nil {
			b.onHover(BlameGutterEvent{
				Line:        line,
				BlockIndex:  idx,
				X:           event.X,
				Y:           event.Y,
				ColumnLeft:  b.left,
				ColumnRight: b.right,
				LineTop:     v.area.Y + float32(v.lineRow(line))*v.lineH - v.scroll,
			}, true)
		}
		return gfx.EventResult{Repaint: changed}, false
	case gfx.PointerDown:
		if event.Target != v.cfg.HitID || event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}, false
		}
		line, idx, inCol := v.BlameGutterAt(event.X, event.Y)
		if !inCol {
			return gfx.EventResult{}, false
		}
		if idx >= 0 && b.onClick != nil {
			b.onClick(BlameGutterEvent{
				Line:        line,
				BlockIndex:  idx,
				X:           event.X,
				Y:           event.Y,
				ColumnLeft:  b.left,
				ColumnRight: b.right,
				LineTop:     v.area.Y + float32(v.lineRow(line))*v.lineH - v.scroll,
			})
		}
		return gfx.EventResult{Handled: true, Repaint: true, Focus: v.cfg.HitID}, true
	}
	return gfx.EventResult{}, false
}
