package termview

import (
	"math"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/gfx"
)

// bgSpan is a stretch of cells painted with a background color.
type bgSpan struct {
	from, to int // cell columns, to exclusive
	color    gfx.Color
}

// cellSpan is a stretch of cells of one line, to exclusive. The zero value is
// empty.
type cellSpan struct {
	from, to int
}

// holds reports whether the cell at column is inside the span.
func (span cellSpan) holds(column int) bool { return column >= span.from && column < span.to }

// rowEntry is a terminal line prepared for painting: its text, the colored
// runs of it and the background spans. It stays valid while the line's
// identity, version, cursor, covered cells, the palette and the font's
// ligature setting stay the same, so an unchanged line costs nothing to paint
// again, and a line that only moved (the screen scrolled) is found again by
// its ID. Cells are counted in columns, never in pixels, so the entry does not
// depend on the font's size or spacing.
type rowEntry struct {
	id        uint64
	version   uint32
	cursor    int // the column drawn as the cursor block, or -1
	covered   cellSpan
	epoch     uint32
	ligatures bool    // the runs were built to be shaped with ligatures where they can be
	weight    float32 // the base weight the cells were resolved with
	cols      int
	usedCols  int
	used      uint32 // paint generation that last used the entry
	text      string
	runs      []gfx.TextRun
	spans     []bgSpan
}

// rowCache holds the prepared lines of one terminal.
type rowCache struct {
	entries    map[uint64]*rowEntry
	free       []*rowEntry
	generation uint32
	scratch    []byte
	builds     uint64 // lines prepared so far, to tell reuse from rework
}

// begin starts a paint pass.
func (cache *rowCache) begin() { cache.generation++ }

// end releases the entries the pass did not use, so the cache holds about one
// screenful however long the terminal has run.
func (cache *rowCache) end(visible int) {
	if len(cache.entries) <= visible*2+8 {
		return
	}
	for id, entry := range cache.entries {
		if entry.used != cache.generation {
			delete(cache.entries, id)
			cache.free = append(cache.free, entry)
		}
	}
}

// row returns the prepared form of a terminal line, building it when the line
// is new or changed. cursor is the column to draw as the cursor block, or -1.
// covered is the stretch of cells something else is drawn over, an input
// method's composition: they are left out, text and background, because a
// rectangle painted over a cell does not hide the text already in it.
// ligatures and weight are the font's ligature and weight settings (Font.Ligatures,
// Font.Weight). They are part of what an entry was built for, so a row is built
// again when either changes, though the line did not.
func (cache *rowCache) row(line term.Row, cols, cursor int, covered cellSpan, pal *palette, ligatures bool, weight float32) *rowEntry {
	// The epoch carries the palette's look in its low bit, so a row prepared for the dark
	// colors is never shown for the light ones even if the epochs were ever to meet.
	epoch := uint32(pal.epoch) << 1
	if pal.dark {
		epoch |= 1
	}
	entry := cache.entries[line.ID]
	if entry == nil {
		if cache.entries == nil {
			cache.entries = make(map[uint64]*rowEntry)
		}
		if last := len(cache.free) - 1; last >= 0 {
			entry, cache.free = cache.free[last], cache.free[:last]
		} else {
			entry = &rowEntry{}
		}
		cache.entries[line.ID] = entry
		entry.id = line.ID
		entry.version = ^uint32(0) // never matches: build below
	}
	entry.used = cache.generation
	if entry.version != line.Version || entry.cursor != cursor || entry.covered != covered || entry.epoch != epoch ||
		entry.ligatures != ligatures || entry.weight != weight {
		cache.build(entry, line, cols, cursor, covered, pal, ligatures, weight)
		entry.version, entry.cursor, entry.covered, entry.epoch, entry.ligatures, entry.weight, entry.cols = line.Version, cursor, covered, epoch, ligatures, weight, cols
	} else if entry.cols != cols {
		rebuild := entry.usedCols > min(entry.cols, cols)
		if !rebuild && cols > entry.cols {
			// Row clips history to the viewport. Its hidden background cells
			// survive a resize without changing the line's version, so inspect
			// the newly exposed columns before reusing the narrower rendering.
			for _, cell := range line.Cells[min(entry.cols, len(line.Cells)):min(cols, len(line.Cells))] {
				if cell != (term.Cell{}) {
					rebuild = true
					break
				}
			}
		}
		if rebuild {
			cache.build(entry, line, cols, cursor, covered, pal, ligatures, weight)
		}
		entry.cols = cols
	}
	return entry
}

// cellStyle is what a cell looks like once its colors and attributes are
// resolved against the palette.
type cellStyle struct {
	fg        gfx.Color
	bg        gfx.Color
	hasBG     bool
	weight    float32
	italic    bool
	underline bool
	strike    bool
}

// cellKey is the part of a cell that resolveCell reads, so two cells with the
// same key resolve to the same style.
type cellKey struct {
	fg   term.Color
	bg   term.Color
	attr term.Attr
}

// minBackgroundInkContrast is the least contrast a program's background fill
// may have with the text drawn on it before the terminal switches that text to
// the other ground color. A program that paints a background but leaves the
// foreground at the terminal default — Vim's visual selection when its
// colorscheme sets only a background, or a pager's band — expects the default
// ink to read on that fill. When the fill is close to the default ink (a light
// "white" band on a dark scheme whose color7 equals its foreground), the text
// disappears; using the opposite ground restores it. Only cells whose foreground
// the program left at the default are touched, so an explicit ink is never
// overridden.
const minBackgroundInkContrast = 3.0

// resolveCell maps a cell's own colors and attributes through the palette. Bold text is
// drawn in the bright variant of its color and in a bold face, as other terminals do, so
// nothing a program emphasized loses its emphasis.
func resolveCell(cell term.Cell, pal *palette) cellStyle {
	bold := cell.Attr&term.Bold != 0
	fg := cell.FG
	if bold {
		fg = brighten(fg)
	}
	style := cellStyle{fg: pal.termColor(fg, pal.termFG)}
	if cell.BG != 0 {
		style.bg, style.hasBG = pal.termColor(cell.BG, pal.terminal), true
		style.fg = readableInkOnBackground(cell, style.fg, style.bg, pal)
	}
	if cell.Attr&term.Inverse != 0 {
		inkSource := pal.termColor(cell.BG, pal.terminal) // the background becomes the ink
		style.bg, style.hasBG = pal.termColor(cell.FG, pal.termFG), true
		style.fg = inkSource
	}
	if cell.Attr&term.Dim != 0 {
		style.fg.Alpha *= 0.6
	}
	if bold {
		style.weight = gfx.WeightBold
	}
	style.italic = cell.Attr&term.Italic != 0
	style.underline = cell.Attr&term.Underline != 0
	style.strike = cell.Attr&term.Strike != 0
	return style
}

// readableInkOnBackground keeps a program's background fill from swallowing
// text the program left in the terminal's default ink. It applies only when the
// cell's foreground is the default color (an explicit ink is the program's own
// choice and is never changed) and only when that default ink is too close to
// the fill to read. The alternative is the terminal's other ground color — the
// background color used as ink, as reverse video does — which reads on a light
// fill in a dark scheme and on a dark fill in a light one.
func readableInkOnBackground(cell term.Cell, ink, bg gfx.Color, pal *palette) gfx.Color {
	if cell.FG.Kind() != term.DefaultColor {
		return ink
	}
	contrast := contrastRatio(rgb8(ink), rgb8(bg))
	if contrast >= minBackgroundInkContrast {
		return ink
	}
	if contrastRatio(rgb8(pal.terminal), rgb8(bg)) > contrast {
		return pal.terminal
	}
	return ink
}

// build turns a terminal line into text, runs and background spans.
//
// Runs hold what is visible. Blank cells need no text: an ASCII run that ends
// where a blank begins swallows it; otherwise it is a gap between runs and
// costs nothing. Every non-ASCII character is a run of its own, placed at its
// cell by the renderer, so a wide or fallback-font glyph can never push the
// text after it off its column. ligatures lets the runs that can take them
// ask for ligatures (see row). weight is the lightest weight the cells are drawn in.
func (cache *rowCache) build(entry *rowEntry, line term.Row, cols, cursor int, covered cellSpan, pal *palette, ligatures bool, weight float32) {
	cache.builds++
	entry.runs = entry.runs[:0]
	entry.spans = entry.spans[:0]
	text := cache.scratch[:0]
	cells := line.Cells
	count := min(len(cells), cols)

	if cursor >= 0 && cursor < count && cells[cursor].Attr&term.WideTail != 0 && cursor > 0 {
		cursor-- // the cursor sits on the head of a wide character
	}
	if covered.from > 0 && covered.from < count && cells[covered.from].Attr&term.WideTail != 0 {
		covered.from-- // the cover starts on the tail of a wide character: take its head too
	}
	cursorStyle := cellStyle{fg: pal.terminal, bg: pal.cursor, hasBG: true}

	run := -1 // index into entry.runs of the run that may still grow
	runASCII := false
	usedCols := 0
	marks := line.Marks
	// Resolving a cell is the expensive half of a row: it maps the cell's own
	// colors through the palette. A row is long stretches of one style, so the
	// style is resolved where a stretch starts, not for every cell of it. The
	// key is the part of a cell resolveCell reads, so the comparison stays one
	// comparison however the cell changes.
	var (
		key    cellKey
		style  cellStyle
		styled bool
	)
	var (
		spanFrom  = -1
		spanTo    int
		spanColor gfx.Color
	)
	closeSpan := func() {
		if spanFrom >= 0 {
			entry.spans = append(entry.spans, bgSpan{from: spanFrom, to: spanTo, color: spanColor})
			spanFrom = -1
		}
	}

	for x := 0; x < count; x++ {
		cell := cells[x]
		if cell.Attr&term.WideTail != 0 {
			continue
		}
		width := 1
		if cell.Attr&term.WideHead != 0 {
			width = 2
		}
		if cell != (term.Cell{}) {
			usedCols = x + width
		}
		if covered.holds(x) {
			closeSpan()
			continue
		}
		if k := (cellKey{fg: cell.FG, bg: cell.BG, attr: cell.Attr}); !styled || k != key {
			key, style, styled = k, resolveCell(cell, pal), true
		}
		ink := style
		if x == cursor {
			ink = cursorStyle
		}
		if ink.weight == gfx.WeightRegular {
			ink.weight = weight
		} else {
			ink.weight = max(ink.weight, weight)
		}

		switch {
		case !ink.hasBG:
			closeSpan()
		case spanFrom >= 0 && spanColor == ink.bg && spanTo == x:
			spanTo = x + width
		default:
			closeSpan()
			spanFrom, spanTo, spanColor = x, x+width, ink.bg
		}

		character := cell.R
		if character < 0x20 || (character >= 0x7f && character < 0xa0) {
			character = 0
		}
		blank := character == 0 || character == ' ' || cell.Attr&term.Hidden != 0
		if blank && !ink.underline && !ink.strike {
			// An invisible cell: swallow it into an ASCII run that ends here.
			// A non-ASCII character must stay on its own so the renderer keeps
			// centering it within its cells, even when blanks follow it.
			// A decorated run (underline, strike) draws across its cells, so
			// blanks must not stretch it.
			if run >= 0 && runASCII && !entry.runs[run].Underline && !entry.runs[run].Strike &&
				int(entry.runs[run].Column+entry.runs[run].Cells) == x {
				for range width {
					text = append(text, ' ')
				}
				entry.runs[run].Bytes += int32(width)
				entry.runs[run].Cells += int32(width)
			}
			continue
		}
		if blank {
			character = ' '
		}

		for len(marks) > 0 && int(marks[0].Col) < x {
			marks = marks[1:]
		}
		// A character with combining marks is shaped on its own, like any
		// non-ASCII one.
		ascii := width == 1 && character < 0x7f && !(len(marks) > 0 && int(marks[0].Col) == x)
		if run >= 0 && ascii && runASCII && int(entry.runs[run].Column+entry.runs[run].Cells) == x &&
			sameRunInk(entry.runs[run], ink) {
			entry.runs[run].Bytes++
			entry.runs[run].Cells++
			text = append(text, byte(character))
			continue
		}
		before := len(text)
		if blank && width > 1 {
			for range width {
				text = append(text, ' ')
			}
		} else {
			text = utf8.AppendRune(text, character)
		}
		for len(marks) > 0 && int(marks[0].Col) == x {
			text = utf8.AppendRune(text, marks[0].R)
			marks = marks[1:]
		}
		entry.runs = append(entry.runs, gfx.TextRun{
			Column: int32(x), Bytes: int32(len(text) - before), Cells: int32(width),
			Color: ink.fg, Weight: ink.weight, Italic: ink.italic, Underline: ink.underline, Strike: ink.strike,
		})
		run = len(entry.runs) - 1
		runASCII = ascii
	}
	closeSpan()
	for x := count; x < len(cells); x++ {
		if cells[x] != (term.Cell{}) {
			usedCols = x + 1
		}
	}
	// The cursor may sit past the last stored cell of a short line.
	if cursor >= count && cursor >= 0 {
		entry.spans = append(entry.spans, bgSpan{from: cursor, to: cursor + 1, color: pal.cursor})
	}
	if cursor >= 0 && cursor+1 > usedCols {
		usedCols = cursor + 1
	}
	if covered.to > usedCols {
		usedCols = covered.to
	}
	entry.usedCols = usedCols

	// Blanks at the end of the last run are not worth drawing.
	for run = len(entry.runs) - 1; run >= 0; run = len(entry.runs) - 1 {
		last := &entry.runs[run]
		if len(text) == 0 || text[len(text)-1] != ' ' || last.Underline || last.Strike {
			break
		}
		text = text[:len(text)-1]
		last.Bytes--
		last.Cells--
		if last.Bytes == 0 {
			entry.runs = entry.runs[:run]
		}
	}
	cache.scratch = text
	entry.text = string(text)
	// A run of plain ASCII with room for a substitution is shaped as one line
	// by Viva, so a programming font's ligatures appear, when the font has them
	// on. Single cells and non-ASCII runs keep the one-glyph-per-cell path, and
	// so does every run of a font with ligatures off.
	offset := 0
	for index := range entry.runs {
		run := &entry.runs[index]
		end := offset + int(run.Bytes)
		run.Ligatures = ligatures && run.Cells >= 2 && run.Bytes == run.Cells && asciiOnly(entry.text[offset:end])
		offset = end
	}
}

// asciiOnly reports whether value is printable ASCII, the only text a
// fixed-pitch ligature run may hold.
func asciiOnly(value string) bool {
	for index := 0; index < len(value); index++ {
		if value[index] < 0x20 || value[index] >= 0x7f {
			return false
		}
	}
	return true
}

// sameRunInk reports whether a cell drawn with style can extend run: they must agree on
// every property a run carries as a whole.
func sameRunInk(run gfx.TextRun, style cellStyle) bool {
	return run.Color == style.fg && run.Weight == style.weight &&
		run.Italic == style.italic && run.Underline == style.underline && run.Strike == style.strike
}

// snap rounds a length to half a pixel, so cell edges land on physical pixels
// at 2x and neighbouring background spans meet without seams.
func snap(value float32) float32 { return float32(math.Round(float64(value)*2) / 2) }

// displayCells is how many terminal cells text occupies.
func displayCells(value string) int {
	cells := 0
	for _, r := range value {
		cells += term.Width(r)
	}
	return cells
}
