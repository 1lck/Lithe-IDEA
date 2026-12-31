package rope

import "unsafe"

// Retention counts the union of a view's roots twice: all roots, and just the
// current and saved roots. Their difference is exactly what dropping history
// could release. The counts belong to one view, never to the immutable nodes.
type Retention struct {
	nodes   map[*node]references
	sources map[*byte]references
	blocks  map[block]coverage
	bytes   int64
	swap    pinSwap
}

// A swap leaves the set of live roots unchanged. Keep the maps at 'to' and
// answer the reverse move from its exact previous total. Both roots are still
// live; flush before any operation that could release either of them.
type pinSwap struct {
	from, to *node
	before   int64
	reversed bool
}

// references counts incoming edges, not paths. Children need updating only
// when their parent's membership in a set changes.
type references struct {
	all, pinned int
}

func (r references) change(delta references) (references, references) {
	next := references{r.all + delta.all, r.pinned + delta.pinned}
	return next, references{crossing(r.all, next.all), crossing(r.pinned, next.pinned)}
}

func crossing(old, next int) int {
	switch {
	case old == 0 && next != 0:
		return 1
	case old != 0 && next == 0:
		return -1
	}
	return 0
}

// Bytes includes the nodes, child arrays and backing strings reachable only
// from history, not allocator rounding or the accounting maps themselves.
func (h *Retention) Bytes() int64 {
	if h.swap.reversed {
		return h.swap.before
	}
	return h.bytes
}

// Hold and Release add and remove one history root.
func (h *Retention) Hold(r Rope) {
	h.flushSwap()
	h.update(r.root, references{all: 1})
}

func (h *Retention) Release(r Rope) {
	h.flushSwap()
	h.update(r.root, references{all: -1})
}

// Move moves one of the two pins.
func (h *Retention) Move(old, next Rope) {
	if old.Same(next) {
		return
	}
	h.flushSwap()
	h.replace(old.root, next.root, references{-1, -1}, references{1, 1})
}

// MoveAndRelease moves a pin and evicts a history root together. At the
// step limit the new and evicted versions often share most of their tree.
// Transfer the all edge first, then move the pin and drop its old all edge.
func (h *Retention) MoveAndRelease(old, next, evicted Rope) {
	h.flushSwap()
	h.replace(evicted.root, next.root, references{all: -1}, references{all: 1})
	h.replace(old.root, next.root, references{-1, -1}, references{pinned: 1})
}

// Swap exchanges a pin with an existing history root. Unlike Move, this
// changes only pinned membership, not the count of all references.
func (h *Retention) Swap(old, next Rope) {
	if old.Same(next) {
		return
	}
	s := &h.swap
	if s.to == old.root && s.from == next.root && !s.reversed {
		s.reversed = true
		return
	}
	if s.reversed && s.from == old.root && s.to == next.root {
		s.reversed = false
		return
	}
	h.flushSwap()
	*s = pinSwap{from: old.root, to: next.root, before: h.bytes}
	h.replace(old.root, next.root, references{pinned: -1}, references{pinned: 1})
}

func (h *Retention) flushSwap() {
	if h.swap.reversed {
		h.replace(h.swap.to, h.swap.from, references{pinned: -1}, references{pinned: 1})
	}
	h.swap = pinSwap{}
}

func nodeSize(n *node) int {
	return int(unsafe.Sizeof(*n)) + cap(n.children)*int(unsafe.Sizeof(n))
}

// replace follows copied paths together. Shared siblings receive only the
// net edge change: usually none on a merged edit, or one all edge when the
// previous version is kept for undo. A bulk block has no outgoing edges here.
func (h *Retention) replace(old, next *node, remove, add references) {
	if old == next {
		delta := references{remove.all + add.all, remove.pinned + add.pinned}
		if delta != (references{}) {
			h.update(next, delta)
		}
		return
	}
	if old == nil || next == nil || old.height != next.height {
		h.update(next, add)
		h.update(old, remove)
		return
	}
	add = h.change(next, add)
	remove = h.change(old, remove)
	if add == (references{}) || remove == (references{}) || len(old.children) != len(next.children) {
		h.children(next, add)
		h.children(old, remove)
		return
	}
	// Only pair a single copied path. On a rebalance a subtree might have
	// moved between siblings; add all new edges before dropping old ones.
	changed := -1
	for i, child := range next.children {
		if child != old.children[i] {
			if changed >= 0 {
				h.children(next, add)
				h.children(old, remove)
				return
			}
			changed = i
		}
	}
	shared := references{remove.all + add.all, remove.pinned + add.pinned}
	if shared != (references{}) {
		for i, child := range next.children {
			if i != changed {
				h.update(child, shared)
			}
		}
	}
	if changed >= 0 {
		h.replace(old.children[changed], next.children[changed], remove, add)
	}
}

func (h *Retention) update(n *node, delta references) {
	if n != nil {
		h.children(n, h.change(n, delta))
	}
}

func (h *Retention) children(n *node, edges references) {
	if edges != (references{}) {
		for _, child := range n.children {
			h.update(child, edges)
		}
	}
}

// change accounts for n itself and returns the change to its child edges.
func (h *Retention) change(n *node, delta references) references {
	if h.nodes == nil {
		h.nodes = make(map[*node]references)
		h.sources = make(map[*byte]references)
	}
	next, edges := h.nodes[n].change(delta)
	if next.all == 0 {
		delete(h.nodes, n)
	} else {
		h.nodes[n] = next
	}
	if edges == (references{}) {
		return edges
	}
	if n.storage != nil {
		h.cover(n, edges)
	} else {
		h.bytes += int64(nodeSize(n)) * int64(edges.all-edges.pinned)
	}
	if n.source != "" {
		// StringData identifies storage without hashing text or confusing equal
		// copies. Only the original, unsliced input supplies the key and size.
		key := unsafe.StringData(n.source)
		refs, change := h.sources[key].change(edges)
		if refs.all == 0 {
			delete(h.sources, key)
		} else {
			h.sources[key] = refs
		}
		h.bytes += int64(len(n.source)) * int64(change.all-change.pinned)
		return references{}
	}
	return edges
}

// A bulk build from a single string is one block. An edit can later reference
// a subtree of that block directly. Give it a path (one base-16 digit per
// level) and a byte subtotal during construction, not on the first edit.
// The identity has no pointer back to the root: a surviving leaf cannot pin
// the discarded branches. The supported rope depth fits in 64 bits.
type storage struct{ id byte }

type block struct {
	owner *storage
	path  uint64
}

func indexStorage(n *node, owner *storage, path uint64, source string, start int) {
	n.text = source[start : start+n.length]
	n.storage, n.position, n.source = owner, path, source
	n.structure = nodeSize(n)
	for i, child := range n.children {
		indexStorage(child, owner, path*maxChildren+uint64(i), source, start)
		start += child.length
		n.structure += child.structure
	}
}

// Each sparse entry tracks direct coverage and the union below it, so
// removing an ancestor reveals only the descendants still held independently.
type coverage struct {
	all, pinned           bool
	belowAll, belowPinned int
}

func (h *Retention) cover(n *node, edges references) {
	if h.blocks == nil {
		h.blocks = make(map[block]coverage)
	}
	key := block{n.storage, n.position}
	c := h.blocks[key]
	all := edges.all * (n.structure - c.belowAll)
	pinned := edges.pinned * (n.structure - c.belowPinned)
	if edges.all != 0 {
		c.all = edges.all > 0
	}
	if edges.pinned != 0 {
		c.pinned = edges.pinned > 0
	}
	for {
		if c == (coverage{}) {
			delete(h.blocks, key)
		} else {
			h.blocks[key] = c
		}
		key.path /= maxChildren
		if key.path == 0 {
			h.bytes += int64(all - pinned)
			return
		}
		c = h.blocks[key]
		c.belowAll += all
		c.belowPinned += pinned
		if c.all {
			all = 0
		}
		if c.pinned {
			pinned = 0
		}
	}
}
