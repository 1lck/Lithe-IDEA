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
	for i, b := range x.blocks {
		if len(b.lines) == 0 || len(b.lines) > wrapBlockSize {
			t.Fatalf("block %d holds %d lines", i, len(b.lines))
		}
	}
}

// randomWraps is n lines of zero to three rows; the first takes a row, as an unfolded line does.
func randomWraps(r *rand.Rand, n int) []lineWrap {
	wraps := make([]lineWrap, n)
	for i := range wraps {
		wraps[i] = lineWrap{cells: int32(r.IntN(200)), rows: int32(r.IntN(4))}
	}
	return wraps
}

func TestWrapIndexFollowsEdits(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, size := range []int{1, 2, wrapBlockSize - 1, wrapBlockSize, wrapBlockSize + 1, 5 * wrapBlockSize, 3000} {
		want := randomWraps(r, size)
		want[0].rows = 1
		var x wrapIndex
		x.begin(len(want))
		for _, w := range want {
			x.push(w)
		}
		x.seal()
		checkWrapIndex(t, &x, want)
		for range 300 {
			first := r.IntN(len(want))
			removed := 1 + r.IntN(min(len(want)-first, 3))
			added := 1 + r.IntN(3)
			switch r.IntN(12) {
			case 0: // A deletion across blocks.
				removed = 1 + r.IntN(min(len(want)-first, 3*wrapBlockSize))
			case 1: // A paste of many lines.
				added = 1 + r.IntN(3*wrapBlockSize)
			}
			fresh := randomWraps(r, added)
			if first == 0 {
				fresh[0].rows = 1
			}
			x.replace(first, removed, fresh)
			want = slices.Replace(want, first, first+removed, fresh...)
			checkWrapIndex(t, &x, want)
		}
		x.recount(func(line int, w *lineWrap) { w.rows = int32(1 + line%3) })
		for line := range want {
			want[line].rows = int32(1 + line%3)
		}
		checkWrapIndex(t, &x, want)
	}
}

// Deleting most of a text line by line leaves blocks in proportion to the lines that remain.
func TestWrapIndexDeletionsDoNotLeaveSmallBlocks(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	want := randomWraps(r, 200*wrapBlockSize)
	var x wrapIndex
	x.begin(len(want))
	for _, w := range want {
		x.push(w)
	}
	x.seal()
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
