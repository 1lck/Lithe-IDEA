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
type wrapIndex struct {
	blocks []wrapBlock
	// tree is the Fenwick tree: tree[i] is the sum of the blocks after block i-lowbit(i) up to
	// block i, counting from one. top is the largest power of two that is at most the blocks.
	tree []wrapSum
	top  int
	// lines and rows are the totals.
	lines, rows int
	// slab is what is left of the memory begin took for the blocks push makes.
	slab []lineWrap
}

// wrapBlock is consecutive lines and the sum of their rows. A block is never empty.
type wrapBlock struct {
	lines []lineWrap
	rows  int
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

// bytes is about how much memory the index takes.
func (x *wrapIndex) bytes() int {
	return x.lines*12 + cap(x.blocks)*32 + cap(x.tree)*16
}

// reset empties the index.
func (x *wrapIndex) reset() {
	clear(x.blocks)
	x.blocks, x.tree, x.slab = x.blocks[:0], x.tree[:0], nil
	x.top, x.lines, x.rows = 0, 0, 0
}

// begin empties the index for lines pushes, which seal must follow.
func (x *wrapIndex) begin(lines int) {
	x.reset()
	x.slab = make([]lineWrap, lines)
}

// push adds w as the next line.
func (x *wrapIndex) push(w lineWrap) {
	if n := len(x.blocks); n == 0 || len(x.blocks[n-1].lines) >= wrapBlockSize {
		take := min(wrapBlockSize, len(x.slab))
		x.blocks = append(x.blocks, wrapBlock{lines: x.slab[:0:take]})
		x.slab = x.slab[take:]
	}
	b := &x.blocks[len(x.blocks)-1]
	b.lines = append(b.lines, w)
	b.rows += int(w.rows)
}

// seal makes the pushed lines the index's.
func (x *wrapIndex) seal() {
	x.slab = nil
	x.rebuild()
}

// rebuild makes the tree and the totals from the blocks.
func (x *wrapIndex) rebuild() {
	n := len(x.blocks)
	x.tree = slices.Grow(x.tree[:0], n+1)[:n+1]
	clear(x.tree)
	x.lines, x.rows = 0, 0
	for i := 1; i <= n; i++ {
		b := &x.blocks[i-1]
		x.lines += len(b.lines)
		x.rows += b.rows
		x.tree[i].lines += len(b.lines)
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
	return x.blocks[block].lines[offset]
}

// rowsBefore is how many rows the lines before line take: line's first row. For a line past the
// last it is the rows of all the lines.
func (x *wrapIndex) rowsBefore(line int) int {
	if line >= x.lines {
		return x.rows
	}
	block, offset, rows := x.locate(line)
	for _, w := range x.blocks[block].lines[:offset] {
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
		last := x.blocks[len(x.blocks)-1].lines
		rows = int(last[len(last)-1].rows)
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
	for _, w := range x.blocks[block].lines {
		if start+int(w.rows) > row {
			return line, start, int(w.rows)
		}
		line++
		start += int(w.rows)
	}
	// Not reached: the block holds the row.
	return x.lines - 1, x.rows, 0
}

// replace puts fresh in the place of the removed lines from first on. Both are at least one
// line, and the removed lines are the index's.
func (x *wrapIndex) replace(first, removed int, fresh []lineWrap) {
	block, offset, _ := x.locate(first)
	b := &x.blocks[block]
	if offset+removed <= len(b.lines) && len(b.lines)-removed+len(fresh) <= wrapBlockSize {
		change := 0
		for _, w := range b.lines[offset : offset+removed] {
			change -= int(w.rows)
		}
		for _, w := range fresh {
			change += int(w.rows)
		}
		b.lines = slices.Replace(b.lines, offset, offset+removed, fresh...)
		b.rows += change
		x.add(block, len(fresh)-removed, change)
		return
	}
	end, endOffset, _ := x.locate(first + removed - 1)
	tail := x.blocks[end].lines[endOffset+1:]
	merged := make([]lineWrap, 0, offset+len(fresh)+len(tail))
	merged = append(append(append(merged, b.lines[:offset]...), fresh...), tail...)
	// Lines too few for a block of their own join the block after them, so that deletions do
	// not leave the index in ever smaller blocks.
	if len(merged) < wrapBlockSize/4 && end+1 < len(x.blocks) {
		end++
		merged = append(merged, x.blocks[end].lines...)
	}
	pieces := (len(merged) + wrapBlockFill - 1) / wrapBlockFill
	size := (len(merged) + pieces - 1) / pieces
	cut := make([]wrapBlock, 0, pieces)
	for len(merged) > 0 {
		n := min(size, len(merged))
		piece := wrapBlock{lines: merged[:n:n]}
		for _, w := range piece.lines {
			piece.rows += int(w.rows)
		}
		cut = append(cut, piece)
		merged = merged[n:]
	}
	x.blocks = slices.Replace(x.blocks, block, end+1, cut...)
	x.rebuild()
}

// recount lets count set anew the rows of every line.
func (x *wrapIndex) recount(count func(line int, w *lineWrap)) {
	line := 0
	for i := range x.blocks {
		b := &x.blocks[i]
		b.rows = 0
		for j := range b.lines {
			count(line, &b.lines[j])
			b.rows += int(b.lines[j].rows)
			line++
		}
	}
	x.rebuild()
}
