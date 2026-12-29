package editorview

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// checkWrapIndex compares every answer of x with the plain list of lines it stands for.
func checkWrapIndex(t *testing.T, x *wrapIndex, want []lineWrap) {
	t.Helper()
	if x.len() != len(want) {
		t.Fatalf("len = %d, want %d", x.len(), len(want))
	}
	row := 0
	for line, w := range want {
		if got := x.at(line); got != w {
			t.Fatalf("at(%d) = %+v, want %+v", line, got, w)
		}
		if got := x.rowsBefore(line); got != row {
			t.Fatalf("rowsBefore(%d) = %d, want %d", line, got, row)
		}
		for sub := range int(w.rows) {
			if l, start, rows := x.lineAt(row + sub); l != line || start != row || rows != int(w.rows) {
				t.Fatalf("lineAt(%d) = %d, %d, %d, want %d, %d, %d", row+sub, l, start, rows, line, row, w.rows)
			}
		}
		row += int(w.rows)
	}
	if x.rowCount() != row || x.rowsBefore(len(want)) != row {
		t.Fatalf("rows = %d and %d, want %d", x.rowCount(), x.rowsBefore(len(want)), row)
	}
	if l, _, _ := x.lineAt(row + 5); l != len(want)-1 {
		t.Fatalf("a row past the last is on line %d, want %d", l, len(want)-1)
	}
	lines, looked := 0, 0
	for _, b := range x.blocks {
		looked += len(b.lines)
	}
	if x.looked != looked {
		t.Fatalf("the index takes %d lines for looked at, and %d are", x.looked, looked)
	}
	for i, b := range x.blocks {
		if b.n == 0 || b.n > wrapBlockSize || (b.lines != nil && len(b.lines) != b.n) {
			t.Fatalf("block %d holds %d lines, %d of them looked at", i, b.n, len(b.lines))
		}
		if first := x.rowsBefore(lines); b.lines == nil && x.rowsBefore(lines+b.n)-first != b.n {
			t.Fatalf("block %d, not looked at, does not take a row a line", i)
		}
		lines += b.n
	}
}

// randomWraps is n lines of zero to three rows.
func randomWraps(r *rand.Rand, n int) []lineWrap {
	wraps := make([]lineWrap, n)
	for i := range wraps {
		wraps[i] = lineWrap{cells: int32(r.IntN(200)), rows: int32(r.IntN(4))}
	}
	return wraps
}

// countAll counts every stale block of x as the lines of want say, and reports how many it
// counted.
func countAll(t *testing.T, x *wrapIndex, want []lineWrap) int {
	t.Helper()
	counted := 0
	for x.pending() > 0 {
		block, first, ok := x.nextStale()
		if !ok {
			t.Fatalf("%d blocks are stale and none was found", x.pending())
		}
		x.count(block, func(lines []lineWrap, fresh bool) { copy(lines, want[first:first+len(lines)]) })
		if x.isStale(block) {
			t.Fatalf("block %d is stale after it was counted", block)
		}
		counted++
	}
	if _, _, ok := x.nextStale(); ok {
		t.Fatal("a stale block was found with none pending")
	}
	return counted
}

// randomEdit is a replacement of lines of a text of lines lines: mostly of a few lines, now and
// then a deletion across blocks or a paste of many lines.
func randomEdit(r *rand.Rand, lines int) (first, removed int, fresh []lineWrap) {
	first = r.IntN(lines)
	removed = 1 + r.IntN(min(lines-first, 3))
	added := 1 + r.IntN(3)
	switch r.IntN(12) {
	case 0:
		removed = 1 + r.IntN(min(lines-first, 3*wrapBlockSize))
	case 1:
		added = 1 + r.IntN(3*wrapBlockSize)
	}
	return first, removed, randomWraps(r, added)
}

var wrapIndexSizes = []int{1, 2, wrapBlockSize - 1, wrapBlockSize, wrapBlockSize + 1, 5 * wrapBlockSize, 3000}

func TestWrapIndexFollowsEdits(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, size := range wrapIndexSizes {
		want := randomWraps(r, size)
		var x wrapIndex
		x.init(len(want), true)
		// Before its lines are looked at, the index takes each for one row.
		rows := make([]lineWrap, size)
		for i := range rows {
			rows[i].rows = 1
		}
		checkWrapIndex(t, &x, rows)
		if blocks := countAll(t, &x, want); blocks != (size+wrapBlockSize-1)/wrapBlockSize {
			t.Fatalf("%d lines were counted in %d blocks", size, blocks)
		}
		checkWrapIndex(t, &x, want)
		for range 300 {
			first, removed, fresh := randomEdit(r, len(want))
			x.replace(first, removed, fresh)
			want = slices.Replace(want, first, first+removed, fresh...)
			checkWrapIndex(t, &x, want)
			if x.pending() != 0 {
				t.Fatalf("an edit of counted lines left %d blocks stale", x.pending())
			}
		}
		// Stale blocks answer with what they knew until they are counted again.
		x.markStale()
		if x.pending() != len(x.blocks) {
			t.Fatalf("%d of %d blocks are stale", x.pending(), len(x.blocks))
		}
		checkWrapIndex(t, &x, want)
		for range 50 {
			first, removed, fresh := randomEdit(r, len(want))
			x.replace(first, removed, fresh)
			want = slices.Replace(want, first, first+removed, fresh...)
			checkWrapIndex(t, &x, want)
		}
		for line := range want {
			want[line].rows = int32(1 + line%3)
		}
		countAll(t, &x, want)
		checkWrapIndex(t, &x, want)
	}
}

// Edits of lines that were not looked at yet keep the line count right, and the lines are
// counted as they are after the edits.
func TestWrapIndexFollowsEditsOfLinesNotLookedAt(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, size := range wrapIndexSizes {
		want := randomWraps(r, size)
		var x wrapIndex
		x.init(len(want), true)
		// Some blocks counted, the others not.
		for i := range x.blocks {
			if i%3 == 1 {
				x.count(i, func(lines []lineWrap, fresh bool) { copy(lines, want[i*wrapBlockSize:]) })
			}
		}
		for range 200 {
			first, removed, fresh := randomEdit(r, len(want))
			x.replace(first, removed, fresh)
			want = slices.Replace(want, first, first+removed, fresh...)
			if x.len() != len(want) {
				t.Fatalf("len = %d, want %d", x.len(), len(want))
			}
			// A line of a counted block is the line the list has there.
			for line := 0; line < len(want); line += 1 + r.IntN(40) {
				block, offset, _ := x.locate(line)
				if b := x.blocks[block]; b.lines != nil && b.lines[offset] != want[line] {
					t.Fatalf("line %d is %+v, want %+v", line, b.lines[offset], want[line])
				}
			}
		}
		countAll(t, &x, want)
		checkWrapIndex(t, &x, want)
	}
}

// Deleting most of a text line by line leaves blocks in proportion to the lines that remain.
func TestWrapIndexDeletionsDoNotLeaveSmallBlocks(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	want := randomWraps(r, 200*wrapBlockSize)
	var x wrapIndex
	x.init(len(want), true)
	countAll(t, &x, want)
	for len(want) > 4*wrapBlockSize {
		first := r.IntN(len(want) - 1)
		x.replace(first, 2, want[first:first+1])
		want = slices.Delete(want, first+1, first+2)
	}
	checkWrapIndex(t, &x, want)
	if len(x.blocks) > 4*len(want)/(wrapBlockSize/4)+1 {
		t.Fatalf("%d lines are in %d blocks", len(want), len(x.blocks))
	}
}

// An index made without stale blocks is the one made block by block: a row a line, every sum
// of the tree what adding up the blocks gives.
func TestWrapIndexIsMadeWithTheSumsOfItsBlocks(t *testing.T) {
	for _, size := range append(wrapIndexSizes, 0, 64*wrapBlockSize, 64*wrapBlockSize+7, 1<<20+1) {
		for _, stale := range []bool{false, true} {
			var x wrapIndex
			x.init(size, stale)
			made := slices.Clone(x.tree)
			top, pending := x.top, x.pending()
			x.rebuild()
			if !slices.Equal(made, x.tree) || top != x.top || pending != x.pending() {
				t.Fatalf("%d lines, stale %v: the index was made with other sums than its blocks add up to", size, stale)
			}
			if want := (size + wrapBlockSize - 1) / wrapBlockSize; stale && pending != want || !stale && pending != 0 {
				t.Fatalf("%d lines, stale %v: %d blocks are stale", size, stale, pending)
			}
			if x.len() != size || x.rowCount() != size || x.rowsBefore(size/2) != size/2 {
				t.Fatalf("%d lines: the index holds %d lines of %d rows", size, x.len(), x.rowCount())
			}
		}
	}
}
