package editorview

import "slices"

// wrapIndex keeps every line's lineWrap and answers where a line's first row is and which line
// a row is on. An edit of a few lines costs the logarithm of the line count, not the line
// count: a key typed into a wrapped document of a million lines must not add up a million rows.
//
// The lines are kept in blocks of at most wrapBlockSize, and a Fenwick tree over the blocks adds
// up their lines and rows. An edit inside one block changes that block and the tree's entries
// above it. An edit that spans blocks, or overfills one, cuts the lines it touches into new
// blocks and builds the tree again, which costs the number of blocks; an edit of one block
// leads to that only once in as many edits as the block had room for.
//
// The rows of a block are counted when the view asks for them, not when the index is made or
// the width changes: counting reads the lines that may be wider than the view, which for a
// whole document is too much for one frame. A block that is stale answers with what it knew, and
// one whose lines were never looked at answers a row a line. The view counts the blocks it shows
// before it paints and some of the others with each frame (settleRows in wrap.go), so what a
// stale block answers is only ever used for lines out of view: the length of the scrollbar and
// the place of its thumb.
type wrapIndex struct {
	blocks []wrapBlock
	// tree is the Fenwick tree: tree[i] is the sum of the blocks after block i-lowbit(i) up to
	// block i, counting from one. top is the largest power of two that is at most the blocks.
	tree []wrapSum
	top  int
	// lines and rows are the totals; stale is how many blocks are stale.
	lines, rows int
	stale       int
	// looked is how many lines are in blocks whose lines were looked at, which are the lines
	// the index keeps a lineWrap of.
	looked int
	// next is where the search for a stale block goes on.
	next int
}

// wrapBlock is n consecutive lines and the sum of their rows. A block is never empty. lines is
// nil for a block with one estimated row per line or zero rows when fully folded.
type wrapBlock struct {
	lines []lineWrap
	n     int
	rows  int
	// stale says rows, and the rows of lines, were not counted for the view as it is.
	stale bool
}

type wrapSum struct{ lines, rows int }

const (
	// wrapBlockSize is the most lines of a block: locating a line reads at most that many.
	wrapBlockSize = 128
	// wrapBlockFill is how many lines the blocks cut by an edit get, so that the edits which
	// follow have room.
	wrapBlockFill = wrapBlockSize * 3 / 4
)

// len is how many lines the index holds.
func (x *wrapIndex) len() int { return x.lines }

// rowCount is how many rows all the lines take.
func (x *wrapIndex) rowCount() int { return x.rows }

// pending is how many blocks are stale.
func (x *wrapIndex) pending() int { return x.stale }

// bytes is about how much memory the index takes at most.
func (x *wrapIndex) bytes() int {
	return x.looked*12 + cap(x.blocks)*48 + cap(x.tree)*16
}

// reset empties the index.
func (x *wrapIndex) reset() {
	clear(x.blocks)
	x.blocks, x.tree = x.blocks[:0], x.tree[:0]
	x.top, x.lines, x.rows, x.stale, x.next, x.looked = 0, 0, 0, 0, 0, 0
}

// init makes the index one of lines lines, none of them looked at yet. stale says they may take
// other than a row each, so that their rows are to be counted.
//
// It runs in a frame, for a document of any size, so it writes each block and each entry of the
// tree once: blocks that all hold wrapBlockSize lines of a row each, but for the last, have
// sums that need no adding up.
func (x *wrapIndex) init(lines int, stale bool) {
	x.reset()
	n := (lines + wrapBlockSize - 1) / wrapBlockSize
	if n == 0 {
		x.rebuild()
		return
	}
	x.blocks = slices.Grow(x.blocks, n)[:n]
	for i := range x.blocks {
		x.blocks[i] = wrapBlock{n: wrapBlockSize, rows: wrapBlockSize, stale: stale}
	}
	// The last block holds what is left, and only its own entry of the tree reaches it.
	short := n*wrapBlockSize - lines
	x.blocks[n-1].n -= short
	x.blocks[n-1].rows -= short
	x.tree = slices.Grow(x.tree, n+1)[:n+1]
	x.tree[0] = wrapSum{}
	for i := 1; i <= n; i++ {
		sum := (i & -i) * wrapBlockSize
		x.tree[i] = wrapSum{lines: sum, rows: sum}
	}
	x.tree[n].lines -= short
	x.tree[n].rows -= short
	x.lines, x.rows = lines, lines
	if stale {
		x.stale = n
	}
	x.top = 1
	for x.top*2 <= n {
		x.top *= 2
	}
}

// markStaleLines says the rows of the lines from first to last are not counted for the view as
// it is now.
func (x *wrapIndex) markStaleLines(first, last int) {
	first, last = max(first, 0), min(last, x.lines-1)
	if first > last {
		return
	}
	block, offset, _ := x.locate(first)
	for line := first - offset; line <= last && block < len(x.blocks); block++ {
		b := &x.blocks[block]
		if !b.stale {
			b.stale = true
			x.stale++
		}
		line += b.n
	}
}

// appendFresh adds blocks of lines lines that were not looked at yet.
func appendFresh(blocks []wrapBlock, lines int) []wrapBlock {
	for lines > 0 {
		n := min(lines, wrapBlockSize)
		blocks = append(blocks, wrapBlock{n: n, rows: n, stale: true})
		lines -= n
	}
	return blocks
}

// markStale says no block's rows are counted for the view as it is now.
func (x *wrapIndex) markStale() {
	for i := range x.blocks {
		x.blocks[i].stale = true
	}
	x.stale = len(x.blocks)
}

// rebuild makes the tree and the totals from the blocks.
func (x *wrapIndex) rebuild() {
	n := len(x.blocks)
	x.tree = slices.Grow(x.tree[:0], n+1)[:n+1]
	clear(x.tree)
	x.lines, x.rows, x.stale, x.looked = 0, 0, 0, 0
	for i := 1; i <= n; i++ {
		b := &x.blocks[i-1]
		x.looked += len(b.lines)
		x.lines += b.n
		x.rows += b.rows
		if b.stale {
			x.stale++
		}
		x.tree[i].lines += b.n
		x.tree[i].rows += b.rows
		if up := i + i&-i; up <= n {
			x.tree[up].lines += x.tree[i].lines
			x.tree[up].rows += x.tree[i].rows
		}
	}
	x.top = 0
	if n > 0 {
		x.top = 1
		for x.top*2 <= n {
			x.top *= 2
		}
	}
	x.next = min(x.next, max(n-1, 0))
}

// add changes the sums of block by lines and rows.
func (x *wrapIndex) add(block, lines, rows int) {
	for i := block + 1; i < len(x.tree); i += i & -i {
		x.tree[i].lines += lines
		x.tree[i].rows += rows
	}
	x.lines += lines
	x.rows += rows
}

// locate is the block line is in, where in the block it is, and the rows of the blocks before
// that one. The line must be one of the index's.
func (x *wrapIndex) locate(line int) (block, offset, rows int) {
	for step := x.top; step > 0; step >>= 1 {
		if next := block + step; next < len(x.tree) && x.tree[next].lines <= line {
			block = next
			line -= x.tree[next].lines
			rows += x.tree[next].rows
		}
	}
	return block, line, rows
}

// at is what the index keeps about line.
func (x *wrapIndex) at(line int) lineWrap {
	block, offset, _ := x.locate(line)
	b := &x.blocks[block]
	if b.lines != nil {
		return b.lines[offset]
	}
	if b.rows == 0 {
		return lineWrap{}
	}
	return lineWrap{rows: 1}
}

// rowsBefore is how many rows the lines before line take: line's first row. For a line past the
// last it is the rows of all the lines.
func (x *wrapIndex) rowsBefore(line int) int {
	if line >= x.lines {
		return x.rows
	}
	block, offset, rows := x.locate(line)
	b := &x.blocks[block]
	if b.lines == nil {
		// Uniform blocks have either one row per line or none at all.
		return rows + min(offset, b.rows)
	}
	for _, w := range b.lines[:offset] {
		rows += int(w.rows)
	}
	return rows
}

// lineAt is the line row is on, that line's first row and how many rows it takes. A row past
// the last is the last line's.
func (x *wrapIndex) lineAt(row int) (line, start, rows int) {
	if x.lines == 0 {
		return 0, 0, 0
	}
	if row >= x.rows {
		rows = int(x.at(x.lines - 1).rows)
		return x.lines - 1, x.rows - rows, rows
	}
	row = max(row, 0)
	block := 0
	for step := x.top; step > 0; step >>= 1 {
		if next := block + step; next < len(x.tree) && start+x.tree[next].rows <= row {
			block = next
			line += x.tree[next].lines
			start += x.tree[next].rows
		}
	}
	b := &x.blocks[block]
	if b.lines == nil {
		return line + row - start, row, 1
	}
	for _, w := range b.lines {
		if start+int(w.rows) > row {
			return line, start, int(w.rows)
		}
		line++
		start += int(w.rows)
	}
	// Not reached: the block holds the row.
	return x.lines - 1, x.rows, 0
}

// blockOf is the block line is in, the first line of that block and how many lines it holds.
func (x *wrapIndex) blockOf(line int) (block, first, n int) {
	block, offset, _ := x.locate(line)
	return block, line - offset, x.blocks[block].n
}

// isStale reports whether block's rows are not counted.
func (x *wrapIndex) isStale(block int) bool { return x.blocks[block].stale }

// nextStale is a stale block and its first line, looking on from the one it found last and
// around; ok is false when no block is stale.
func (x *wrapIndex) nextStale() (block, first int, ok bool) {
	if x.stale == 0 {
		return 0, 0, false
	}
	for range x.blocks {
		if x.next >= len(x.blocks) {
			x.next = 0
		}
		if x.blocks[x.next].stale {
			block = x.next
			for i := block; i > 0; i -= i & -i {
				first += x.tree[i].lines
			}
			return block, first, true
		}
		x.next++
	}
	return 0, 0, false
}

// skipFolded keeps a fully hidden block as a zero sum. Reopening marks
// the block stale, so its first visible count will measure the current text.
func (x *wrapIndex) skipFolded(block, first int, fold *foldState) bool {
	b := &x.blocks[block]
	if fold.nextVisible(first) < first+b.n {
		return false
	}
	x.looked -= len(b.lines)
	b.lines = nil
	x.setRows(block, 0)
	return true
}

// count has the rows of block counted: count is given the block's lines to set the rows of, and
// fresh says the lines were never looked at, so that it has everything about them to set.
func (x *wrapIndex) count(block int, count func(lines []lineWrap, fresh bool)) {
	b := &x.blocks[block]
	fresh := b.lines == nil
	if fresh {
		b.lines = make([]lineWrap, b.n)
		x.looked += b.n
	}
	count(b.lines, fresh)
	rows := 0
	for _, w := range b.lines {
		rows += int(w.rows)
	}
	x.setRows(block, rows)
}

func (x *wrapIndex) setRows(block, rows int) {
	b := &x.blocks[block]
	change := rows - b.rows
	b.rows = rows
	if b.stale {
		b.stale = false
		x.stale--
	}
	if change != 0 {
		x.add(block, 0, change)
	}
}

// replace puts fresh in the place of the removed lines from first on. Both are at least one
// line, and the removed lines are the index's. In blocks whose lines were never looked at the
// new lines are not kept: they are counted with their block.
func (x *wrapIndex) replace(first, removed int, fresh []lineWrap) {
	block, offset, _ := x.locate(first)
	b := &x.blocks[block]
	size := b.n - removed + len(fresh)
	if offset+removed <= b.n && size <= wrapBlockSize {
		if b.lines == nil {
			// An edit can reach a previously folded block before its recount.
			if b.rows == 0 && !b.stale {
				b.stale = true
				x.stale++
			}
			x.add(block, size-b.n, size-b.rows)
			b.n, b.rows = size, size
			return
		}
		change := 0
		for _, w := range b.lines[offset : offset+removed] {
			change -= int(w.rows)
		}
		for _, w := range fresh {
			change += int(w.rows)
		}
		b.lines = slices.Replace(b.lines, offset, offset+removed, fresh...)
		x.looked += len(fresh) - removed
		b.n = len(b.lines)
		b.rows += change
		x.add(block, len(fresh)-removed, change)
		return
	}
	end, endOffset, _ := x.locate(first + removed - 1)
	total, stale, looked := -removed+len(fresh), false, true
	for i := block; i <= end; i++ {
		total += x.blocks[i].n
		stale = stale || x.blocks[i].stale
		looked = looked && x.blocks[i].lines != nil
	}
	var cut []wrapBlock
	if !looked {
		// Some of the lines were never looked at: the block is counted as a whole later.
		cut = appendFresh(nil, total)
	} else {
		tail := x.blocks[end].lines[endOffset+1:]
		merged := make([]lineWrap, 0, total)
		merged = append(append(append(merged, b.lines[:offset]...), fresh...), tail...)
		// Lines too few for a block of their own join the block after them, so that deletions
		// do not leave the index in ever smaller blocks.
		if len(merged) < wrapBlockSize/4 && end+1 < len(x.blocks) && x.blocks[end+1].lines != nil {
			end++
			merged = append(merged, x.blocks[end].lines...)
			stale = stale || x.blocks[end].stale
		}
		pieces := (len(merged) + wrapBlockFill - 1) / wrapBlockFill
		size := (len(merged) + pieces - 1) / pieces
		cut = make([]wrapBlock, 0, pieces)
		for len(merged) > 0 {
			n := min(size, len(merged))
			piece := wrapBlock{lines: merged[:n:n], n: n, stale: stale}
			for _, w := range piece.lines {
				piece.rows += int(w.rows)
			}
			cut = append(cut, piece)
			merged = merged[n:]
		}
	}
	x.blocks = slices.Replace(x.blocks, block, end+1, cut...)
	x.rebuild()
}
