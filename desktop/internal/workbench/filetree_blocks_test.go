package workbench

import (
	"slices"
	"testing"
)

func TestTreeRowIndexAcrossSplices(t *testing.T) {
	var tree fileTree
	var want []*treeNode
	replace := func(start, end, size int) {
		t.Helper()
		removed := slices.Clone(want[start:end])
		rows := make([]*treeNode, size)
		for i := range rows {
			rows[i] = &treeNode{}
		}
		want = slices.Concat(want[:start], rows, want[end:])
		tree.spliceRows(start, end, rows)
		if !slices.Equal(tree.rows, want) {
			t.Fatalf("replace [%d:%d] by %d: row order changed", start, end, size)
		}
		for i, n := range want {
			if got := tree.rowIndex(n); got != i {
				t.Fatalf("replace [%d:%d] by %d: row %d resolves to %d", start, end, size, i, got)
			}
		}
		for _, n := range removed {
			if got := tree.rowIndex(n); got != -1 {
				t.Fatalf("removed node resolves to row %d", got)
			}
		}
	}
	const block = treeRowBlockSize
	replace(0, 0, 5*block)
	replace(block-1, block, 2*block+1)
	replace(block-1, 3*block, 1)
	replace(1, block, 1)
	replace(len(want)-block+1, len(want), 1)
	replace(0, len(want), 1)
}
