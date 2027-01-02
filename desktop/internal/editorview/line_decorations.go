package editorview

import (
	"slices"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

// providerBarWidth is the width of a provider's bar at the right edge of the gutter, away from the
// host's change marks at its left edge.
const providerBarWidth = float32(3)

// LineDecoration colors the whole lines StartLine to EndLine, both included and counted from zero.
// The colors are #RRGGBB strings.
type LineDecoration struct {
	StartLine, EndLine int
	Light, Dark        string
}

// lineBand is one run of lines in one color, an index into the palette.
type lineBand struct {
	first, last int32
	color       uint32
}

// PreparedLineDecorations is the line backgrounds and gutter bars of the immutable text it names.
type PreparedLineDecorations struct {
	text        rope.Rope
	backgrounds []lineBand
	bars        []lineBand
	palette     []colorPair
}

// PrepareLineDecorations parses each distinct pair of colors once, away from the window thread.
// Core sorts the lines of each channel and makes them disjoint; an entry that breaks that order, a
// malformed color and a line past the text are dropped, so the bands the view paints from are
// always sorted and disjoint.
func PrepareLineDecorations(text rope.Rope, backgrounds, bars []LineDecoration) PreparedLineDecorations {
	prepared := PreparedLineDecorations{text: text}
	type colorKey struct{ light, dark string }
	palette := make(map[colorKey]uint32)
	bands := func(decorations []LineDecoration) []lineBand {
		if len(decorations) == 0 {
			return nil
		}
		result := make([]lineBand, 0, len(decorations))
		next, lines := 0, text.LineCount()
		for _, d := range decorations {
			if d.StartLine < next || d.EndLine < d.StartLine || d.EndLine >= lines {
				continue
			}
			key := colorKey{d.Light, d.Dark}
			color, seen := palette[key]
			if !seen {
				light, lightOK := syntax.ParseColor(d.Light)
				dark, darkOK := syntax.ParseColor(d.Dark)
				if !lightOK || !darkOK {
					continue
				}
				color = uint32(len(prepared.palette))
				prepared.palette = append(prepared.palette, colorPair{light: uiColor(light), dark: uiColor(dark)})
				palette[key] = color
			}
			result = append(result, lineBand{first: int32(d.StartLine), last: int32(d.EndLine), color: color})
			next = d.EndLine + 1
		}
		return result
	}
	prepared.backgrounds, prepared.bars = bands(backgrounds), bands(bars)
	return prepared
}

// CloneFor prepares independent bands for a mirrored view's equal snapshot on the worker.
func (p PreparedLineDecorations) CloneFor(text rope.Rope) PreparedLineDecorations {
	if !p.text.Equal(text) {
		return PreparedLineDecorations{}
	}
	p.text, p.backgrounds, p.bars = text, slices.Clone(p.backgrounds), slices.Clone(p.bars)
	return p
}

// SetPreparedLineDecorations applies the bands only when they were prepared for the live text, and
// the view owns them from then on.
func (v *View) SetPreparedLineDecorations(prepared PreparedLineDecorations) bool {
	if !v.text.Same(prepared.text) {
		return false
	}
	v.decor.lineBacks, v.decor.lineBars, v.decor.linePalette = prepared.backgrounds, prepared.bars, prepared.palette
	if v.cfg.Notify != nil {
		v.cfg.Notify()
	}
	return true
}

// ClearLineDecorations removes the bands when their provider is withdrawn.
func (v *View) ClearLineDecorations() {
	if len(v.decor.lineBacks) == 0 && len(v.decor.lineBars) == 0 {
		return
	}
	v.forgetLineDecorations()
	if v.cfg.Notify != nil {
		v.cfg.Notify()
	}
}

// forgetLineDecorations drops the bands, as a replacement of the whole text does.
func (v *View) forgetLineDecorations() {
	v.decor.lineBacks, v.decor.lineBars, v.decor.linePalette = nil, nil, nil
}

// shiftLineDecorations keeps the bands on their lines when the lines first to oldLast become the
// lines first to newLast, until the provider answers for the new text.
func (v *View) shiftLineDecorations(first, oldLast, newLast int) {
	if oldLast == newLast {
		return
	}
	v.decor.lineBacks = shiftBands(v.decor.lineBacks, first, oldLast, newLast)
	v.decor.lineBars = shiftBands(v.decor.lineBars, first, oldLast, newLast)
}

// shiftBands moves the bands after the edit by the lines it added or removed. A band that reaches
// into the edited lines from before them grows and shrinks with the edit, one that starts inside
// keeps the part after it, and one that lies inside goes, because its lines did.
func shiftBands(bands []lineBand, first, oldLast, newLast int) []lineBand {
	from := sort.Search(len(bands), func(i int) bool { return int(bands[i].last) >= first })
	kept := bands[:from]
	delta := newLast - oldLast
	for _, band := range bands[from:] {
		start, end := int(band.first), int(band.last)
		switch {
		case start > oldLast:
			start += delta
		case start > first:
			if end <= oldLast {
				continue
			}
			start = newLast + 1
		}
		if end >= oldLast {
			end += delta
		} else {
			end = min(end, newLast)
		}
		kept = append(kept, lineBand{first: int32(start), last: int32(end), color: band.color})
	}
	return kept
}

// paintLineBands fills the bands that reach the lines firstLine to lastLine, from x over width. It
// seeks the first by binary search, so a frame's cost does not grow with the bands it does not show.
func (v *View) paintLineBands(canvas *gfx.Canvas, bands []lineBand, x, width float32, firstLine, lastLine int) {
	lines := v.text.LineCount()
	for i := sort.Search(len(bands), func(i int) bool { return int(bands[i].last) >= firstLine }); i < len(bands); i++ {
		band := bands[i]
		if int(band.first) > lastLine || int(band.first) >= lines {
			return
		}
		top := v.area.Y + v.rowTop(v.lineRow(int(band.first))) - v.scroll
		bottom := v.area.Y + v.rowTop(v.lineRowEnd(min(int(band.last), lines-1))) - v.scroll
		if bottom <= top {
			continue // Every line of it is folded away.
		}
		color := v.decor.linePalette[band.color].light
		if v.themeDark {
			color = v.decor.linePalette[band.color].dark
		}
		canvas.Fill(gfx.Rect{X: x, Y: top, Width: width, Height: bottom - top}, color)
	}
}
