package main

import (
	"runtime"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// moveKey moves the caret's table row, list item or block. Table columns have
// keys of their own on macOS.
func (w *previewWindow) moveKey(e gfx.KeyEvent) bool {
	if w.mode != modePreview {
		return false
	}
	tableOnly := runtime.GOOS == "darwin" && e.Modifiers == gfx.ModifierMeta|gfx.ModifierControl
	if !tableOnly && e.Modifiers != gfx.ModifierAlt {
		return false
	}
	step := -1
	switch e.Key {
	case gfx.KeyUp:
	case gfx.KeyDown:
		step = 1
	case gfx.KeyLeft, gfx.KeyRight:
		if e.Key == gfx.KeyRight {
			step = 1
		}
		return tableOnly && w.moveTableColumn(step)
	default:
		return false
	}
	if _, _, _, _, _, _, ok := w.activeTableCell(); ok {
		return w.moveTableRow(step)
	}
	return !tableOnly && w.moveCaretBlock(step)
}

func (w *previewWindow) moveTableRow(step int) bool {
	w.mutateActiveTable(func(raw string, cols, row, col int, nl string) (string, int, bool) {
		rows := parseTableRows(raw, cols)
		// The line under the header only holds the alignment.
		at := func(row int) int { return row + min(row, 1) }
		to := row + step
		if to < 0 || at(to) >= len(rows) {
			return "", 0, false
		}
		rows[at(row)], rows[at(to)] = rows[at(to)], rows[at(row)]
		next := joinTableRows(rows, nl)
		return next, tableCellCaretOffset(next, cols, to, col), true
	})
	return true // also at the edge, where there is nowhere to go
}

func (w *previewWindow) moveTableColumn(step int) bool {
	if _, _, _, _, _, _, ok := w.activeTableCell(); !ok {
		return false
	}
	w.mutateActiveTable(func(raw string, cols, row, col int, nl string) (string, int, bool) {
		to := col + step
		if to < 0 || to >= cols {
			return "", 0, false
		}
		rows := parseTableRows(raw, cols)
		for _, cells := range rows {
			cells[col], cells[to] = cells[to], cells[col]
		}
		next := joinTableRows(rows, nl)
		return next, tableCellCaretOffset(next, cols, row, to), true
	})
	return true
}

// blockSpan is a run of live blocks that moves as one.
type blockSpan struct{ first, last int }

// moveCaretBlock swaps what holds the caret with its neighbor: an item with
// its siblings, then the list, quote or block with the one next to it.
func (w *previewWindow) moveCaretBlock(step int) bool {
	p, ok := w.editPointAnywhere()
	if !ok || p.block == nil {
		return false
	}
	blocks := w.live.blocks
	own := blockSpan{p.blockIndex, p.blockIndex}
	sameList := func(i int) bool {
		return i >= 0 && i < len(blocks) && blocks[i].inList() && blocks[i].quote == p.block.quote
	}
	if p.block.inList() {
		// Out from the caret's item, until one has a sibling on that side.
		item := p.blockIndex
		for {
			for item >= 0 && blocks[item].kind != markdown.Item {
				item--
			}
			if item < 0 {
				return true
			}
			level := blocks[item].level
			own = blockSpan{item, itemEnd(blocks, item)}
			if step > 0 {
				if next := own.last + 1; sameList(next) && blocks[next].kind == markdown.Item && blocks[next].level == level {
					return w.swapSpans(&p, own, blockSpan{next, itemEnd(blocks, next)}, true, false)
				}
			} else {
				above := item - 1
				for sameList(above) && (blocks[above].kind != markdown.Item || blocks[above].level > level) {
					above--
				}
				if sameList(above) && blocks[above].level == level {
					return w.swapSpans(&p, blockSpan{above, item - 1}, own, false, false)
				}
			}
			if level == 0 {
				break
			}
			for item >= 0 && (blocks[item].kind != markdown.Item || blocks[item].level >= level) {
				item--
			}
		}
		own = w.listSpan(own.first)
	}
	if p.block.quote > 0 {
		if other, ok := w.neighborSpan(own, step); ok && sameQuote(p.src, &blocks[min(own.last, other.last)], &blocks[max(own.first, other.first)]) {
			return w.swapInOrder(&p, own, other)
		}
		for own.first > 0 && sameQuote(p.src, &blocks[own.first-1], &blocks[own.first]) {
			own.first--
		}
		for own.last+1 < len(blocks) && sameQuote(p.src, &blocks[own.last], &blocks[own.last+1]) {
			own.last++
		}
	}
	other, ok := w.neighborSpan(own, step)
	if !ok {
		return true
	}
	if q := blocks[other.first].quote; q > 0 && p.block.quote == 0 {
		for other.first > 0 && sameQuote(p.src, &blocks[other.first-1], &blocks[other.first]) {
			other.first--
		}
		for other.last+1 < len(blocks) && sameQuote(p.src, &blocks[other.last], &blocks[other.last+1]) {
			other.last++
		}
	}
	return w.swapInOrder(&p, own, other)
}

// editPointAnywhere is editPoint that also works inside code.
func (w *previewWindow) editPointAnywhere() (editPoint, bool) {
	if p, ok := w.editPoint(); ok {
		return p, true
	}
	v := w.sourceView
	if w.mode != modePreview || w.live == nil || v == nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() {
		return editPoint{}, false
	}
	start, end := v.Selection()
	p, ok := w.editPointAt(start)
	if !ok || w.live.blocks[p.blockIndex].first > p.line {
		return editPoint{}, false
	}
	p.end, p.block = end, &w.live.blocks[p.blockIndex]
	return p, true
}

// itemEnd is the last block inside the item at i.
func itemEnd(blocks []liveBlock, i int) int {
	end := i
	for end+1 < len(blocks) {
		b := &blocks[end+1]
		if !b.inList() || b.quote != blocks[i].quote || b.kind == markdown.Item && b.level <= blocks[i].level || b.kind != markdown.Item && b.indent <= blocks[i].level {
			break
		}
		end++
	}
	return end
}

// listSpan is the whole list around block i.
func (w *previewWindow) listSpan(i int) blockSpan {
	blocks := w.live.blocks
	s := blockSpan{i, i}
	for s.first > 0 && blocks[s.first-1].inList() && blocks[s.first-1].quote == blocks[i].quote && !startsList(&blocks[s.first-1], &blocks[s.first]) {
		s.first--
	}
	for s.last+1 < len(blocks) && blocks[s.last+1].inList() && blocks[s.last+1].quote == blocks[i].quote && !startsList(&blocks[s.last], &blocks[s.last+1]) {
		s.last++
	}
	return s
}

func (w *previewWindow) neighborSpan(own blockSpan, step int) (blockSpan, bool) {
	blocks := w.live.blocks
	i := own.last + 1
	if step < 0 {
		i = own.first - 1
	}
	if i < 0 || i >= len(blocks) {
		return blockSpan{}, false
	}
	if blocks[i].inList() {
		return w.listSpan(i), true
	}
	return blockSpan{i, i}, true
}

func (w *previewWindow) swapInOrder(p *editPoint, own, other blockSpan) bool {
	if other.first > own.last {
		return w.swapSpans(p, own, other, true, true)
	}
	return w.swapSpans(p, other, own, false, true)
}

// swapSpans exchanges the source of two neighbors and keeps what lies between
// them. The caret stays in its text, which is in a when ownFirst is set. apart
// puts a blank line between two blocks that had none, as they could run
// together the other way around.
func (w *previewWindow) swapSpans(p *editPoint, a, b blockSpan, ownFirst, apart bool) bool {
	blocks := w.live.blocks
	fromA, toA := p.src.LineStart(blocks[a.first].first), p.contentEnd(blocks[a.last].last)
	fromB, toB := p.src.LineStart(blocks[b.first].first), p.contentEnd(blocks[b.last].last)
	if toA >= fromB {
		return false
	}
	textA, _ := p.src.Substring(fromA, toA)
	between, _ := p.src.Substring(toA, fromB)
	textB, _ := p.src.Substring(fromB, toB)
	if apart && blocks[b.first].first == blocks[a.last].last+1 {
		quote := ""
		if blocks[a.last].quote > 0 && blocks[b.first].quote > 0 {
			quote = strings.TrimRight(quotePrefixOf(p.lineText(blocks[b.first].first)), " ")
		}
		between += quote + p.nl
	}
	// The numbers of ordered items stay where they are.
	itemA, okA := parseItemLine(p.lineText(blocks[a.first].first))
	itemB, okB := parseItemLine(p.lineText(blocks[b.first].first))
	grownA, grownB := 0, 0
	if okA && okB && itemA.number != "" && itemB.number != "" {
		textA = swapNumber(textA, itemA, itemB.number)
		textB = swapNumber(textB, itemB, itemA.number)
		grownA = len(itemB.number) - len(itemA.number)
		grownB = -grownA
	}
	var caret int
	if ownFirst {
		caret = fromA + len(textB) + len(between) + p.start - fromA + grownA
	} else {
		caret = fromA + p.start - fromB + grownB
	}
	return w.replaceLines(p.src, fromA, toB, textB+between+textA, caret)
}

func swapNumber(text string, it itemLine, number string) string {
	at := len(it.quote) + len(it.indent)
	return text[:at] + number + text[at+len(it.number):]
}

// toggleCaretTask checks or unchecks the task around the caret.
func (w *previewWindow) toggleCaretTask() bool {
	p, ok := w.editPoint()
	return ok && p.block != nil && p.block.task && w.toggleTaskOnLine(p.block.first)
}

// selectBlock selects the whole block at the caret.
func (w *previewWindow) selectBlock() bool {
	p, ok := w.editPointAnywhere()
	if !ok || p.block == nil {
		return false
	}
	from := w.bodyStart(&p, p.block, p.block.first)
	return w.sourceView.SetSelection(from, p.contentEnd(p.block.last))
}

func (w *previewWindow) deleteSelected(selected bool) bool {
	if !selected {
		return false
	}
	start, end := w.sourceView.Selection()
	return start < end && w.replaceSource(start, end, "", start, start)
}

// deleteCaretLine deletes the line of text or the table row at the caret.
func (w *previewWindow) deleteCaretLine() bool {
	if _, _, _, _, _, _, ok := w.activeTableCell(); ok {
		return w.deleteActiveTableRow()
	}
	return w.deleteSelected(w.selectLine())
}

func (w *previewWindow) deleteCaretBlock() bool {
	p, ok := w.editPointAnywhere()
	return ok && p.block != nil && w.deleteBlock(p.block.first, p.block.last)
}

// copyMarkdown copies the selection's source alone.
func (w *previewWindow) copyMarkdown() bool {
	text := strings.TrimRight(w.sourceView.SelectedText(), "\r\n")
	return text != "" && app.SetClipboardText(text) == nil
}
