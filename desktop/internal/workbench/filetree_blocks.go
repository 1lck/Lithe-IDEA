package workbench

import "slices"

// The flat slice supports direct viewport and range access. Index and width metadata
// move in blocks: a splice shifts the suffix pointers, not every node's index, and
// only the blocks intersecting the splice need new width maxima.
const treeRowBlockSize = 128

type treeRowBlock struct {
	start, end int
	widest     float32
}

func (t *fileTree) rowIndex(n *treeNode) int {
	if n == nil || n.block == nil {
		return -1
	}
	i := n.block.start + n.row
	if i < 0 || i >= len(t.rows) || t.rows[i] != n {
		return -1
	}
	return i
}

// spliceRows replaces one nonempty interval (or the initial empty tree). Repack
// the boundary blocks together, borrowing a neighbor if a collapse would leave a
// tiny block. Apart from a short tree, blocks stay at least half full.
func (t *fileTree) spliceRows(start, end int, rows []*treeNode) {
	lo, hi := start, end
	delta := len(rows) - (end - start)
	if start < end && (start != 0 || end != len(t.rows)) {
		lo, hi = t.rows[start].block.start, t.rows[end-1].block.end
		if hi-lo+delta < treeRowBlockSize/2 {
			if hi < len(t.rows) {
				hi = t.rows[hi].block.end
			} else if lo > 0 {
				lo = t.rows[lo-1].block.start
			}
		}
	}
	for _, n := range t.rows[start:end] {
		n.block, n.row = nil, -1
	}
	for _, n := range rows {
		n.width = 0
	}
	t.rows = slices.Replace(t.rows, start, end, rows...)
	hi += delta
	count := (hi - lo + treeRowBlockSize - 1) / treeRowBlockSize
	for count > 0 {
		block := &treeRowBlock{start: lo, end: lo + (hi-lo)/count}
		for i, n := range t.rows[lo:block.end] {
			n.block, n.row = block, i
		}
		lo = block.end
		count--
	}
	if delta != 0 {
		for i := hi; i < len(t.rows); {
			block := t.rows[i].block
			block.start, block.end = i, block.end+delta
			i = block.end
		}
	}
	t.measureDirty = true
}
