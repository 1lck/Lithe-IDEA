// Package rope is the text of an open document: a persistent B-tree of immutable byte strings
// in which every node knows how many bytes and line breaks it holds.
//
// A Rope never changes. Replace returns a new one that shares every node the edit did not
// touch, so an edit costs O(log n) in the size of the text, and keeping the text as it was
// before an edit, for undo, a background tokenizer or a diff, costs nothing but the pointer.
// Finding where a line starts, or which line an offset is on, walks one path from the root.
//
// Offsets are byte offsets. A line ends at "\n", which belongs to the line it ends; a
// document that uses "\r\n" is normalized before it reaches the rope (see package editor).
package rope

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// The shape of the tree. A leaf holds at most maxLeaf bytes and an inner node at most
// maxChildren children. A leaf below minLeaf bytes, or a node below minChildren children, is
// merged with its neighbour when an edit joins them. Leaves of about a kilobyte keep a
// keystroke's copy small and the tree shallow: a 100 MB document is five levels deep.
const (
	maxLeaf     = 2048
	minLeaf     = 512
	maxChildren = 16
	minChildren = 4
)

// node is a leaf, which holds text, or an inner node, which holds children of one height less.
// Only the lazily computed UTF-16 count can change after construction.
type node struct {
	// height is 0 at a leaf; every leaf of a tree is at the same depth.
	height int
	// length is the number of bytes below the node.
	length int
	// newlines is the number of "\n" bytes below the node.
	newlines int
	// units counts UTF-16 code units, so position lookups can skip subtrees.
	units atomic.Uint64
	// children are an inner node's subtrees, in order; nil at a leaf.
	children []*node
	// text is the exact range of a contiguous subtree, empty on branches
	// spanning multiple strings. A slice keeps its source alive.
	text string
	// source is the entire string retained by a leaf, including bytes outside
	// its slice. A freshly built single-source tree also records it on branches.
	source    string
	storage   *storage
	position  uint64
	structure int
}

// Rope is an immutable text. The zero Rope is empty.
type Rope struct {
	root *node
}

// New returns a rope holding a copy of text.
func New(text []byte) Rope {
	return Rope{root: build(string(text))}
}

// FromString returns a rope holding text, sharing its memory: a string never changes.
func FromString(text string) Rope {
	return Rope{root: build(text)}
}

// Len returns the number of bytes in r.
func (r Rope) Len() int {
	if r.root == nil {
		return 0
	}
	return r.root.length
}

// LineCount returns the number of lines in r: one more than its line breaks, so an empty rope
// has one empty line and a text ending in "\n" has an empty last line.
func (r Rope) LineCount() int {
	if r.root == nil {
		return 1
	}
	return r.root.newlines + 1
}

// Same reports whether r and other are the same version of a text: one was made from the other
// by no edit. Two ropes with equal text made separately are not the same.
func (r Rope) Same(other Rope) bool {
	return r.root == other.root
}

// Equal reports whether r and other hold the same bytes. Two versions of one text share every
// node no edit touched, so Equal skips a node both reach at the same offset and compares bytes
// only along the paths the edits between them made: a keystroke away from the saved text costs
// a few leaves, not the document.
func (r Rope) Equal(other Rope) bool {
	if r.root == other.root {
		return true
	}
	if r.Len() != other.Len() || r.LineCount() != other.LineCount() {
		return false
	}
	return common(r, other, false, r.Len()) == r.Len()
}

// EqualBytes reports whether r holds the bytes of b. It compares a leaf at a time, so it never
// copies r: a check against the bytes of a file costs no memory beyond the file's own.
func (r Rope) EqualBytes(b []byte) bool {
	if r.Len() != len(b) {
		return false
	}
	equal := true
	offset := 0
	r.Chunks(0, r.Len(), func(chunk string) bool {
		if string(b[offset:offset+len(chunk)]) != chunk {
			equal = false
			return false
		}
		offset += len(chunk)
		return true
	})
	return equal
}

// Diff returns where a and b differ: b is a with the bytes from start to aEnd replaced by those
// of b from start to bEnd, and the bytes before start and after the two ends are the same. As
// Equal does, it passes over a node both texts share without reading it, from the start and
// then from the end, so two versions a few edits apart cost a few leaves, not the document. It
// never cuts a character of valid UTF-8: start, aEnd and bEnd are where characters begin. Equal
// texts give start = aEnd = bEnd = their length.
func Diff(a, b Rope) (start, aEnd, bEnd int) {
	aLen, bLen := a.Len(), b.Len()
	start = common(a, b, false, min(aLen, bLen))
	// The bytes before start are the same in both, so a character cut at start began in them.
	for k := 1; k < utf8.UTFMax && start > 0 && (inside(a, start) || inside(b, start)); k++ {
		start--
	}
	same := common(a, b, true, min(aLen, bLen)-start)
	// The last same bytes are the same in both, so one text says where a character in them starts.
	for k := 1; k < utf8.UTFMax && same > 0 && inside(a, aLen-same); k++ {
		same--
	}
	return start, aLen - same, bLen - same
}

// inside reports whether the byte of r at offset continues a character, so that a character
// would be cut there.
func inside(r Rope, offset int) bool {
	return offset < r.Len() && !utf8.RuneStart(r.ByteAt(offset))
}

// common is how many bytes a and b have in common from their starts, or from their ends when
// back is set, counted up to limit.
func common(a, b Rope, back bool, limit int) int {
	if limit <= 0 {
		return 0
	}
	x := walker{node: a.root, back: back}
	y := walker{node: b.root, back: back}
	n := 0
	// Both walkers are always as far from where they began: they move past a node they share, or
	// past the same number of bytes of the leaves they are in.
	for x.node != nil && y.node != nil && n < limit {
		switch {
		case x.node == y.node && x.skip == 0 && y.skip == 0:
			n += x.node.length
			x.next()
			y.next()
		case x.node.children != nil && (y.node.children == nil || x.node.height >= y.node.height):
			x.down()
		case y.node.children != nil:
			y.down()
		default:
			p, q := x.rest(), y.rest()
			k := min(len(p), len(q))
			var same int
			if back {
				same = sameSuffix(p[len(p)-k:], q[len(q)-k:])
			} else {
				same = samePrefix(p[:k], q[:k])
			}
			if n += same; same < k {
				return min(n, limit)
			}
			if x.skip += k; x.skip == x.node.length {
				x.next()
			}
			if y.skip += k; y.skip == y.node.length {
				y.next()
			}
		}
	}
	// One walker passed its tree's end, or both did; an empty leaf the other may still be at
	// holds no bytes.
	return min(n, limit)
}

// samePrefix is how many bytes p and q, of one length, have in common from their starts.
func samePrefix(p, q string) int {
	if p == q {
		return len(p)
	}
	i := 0
	for i < len(p) && p[i] == q[i] {
		i++
	}
	return i
}

// sameSuffix is how many bytes p and q, of one length, have in common from their ends.
func sameSuffix(p, q string) int {
	if p == q {
		return len(p)
	}
	i := 0
	for i < len(p) && p[len(p)-1-i] == q[len(q)-1-i] {
		i++
	}
	return i
}

// walkDepth bounds the path a walker keeps in place, so that walking allocates nothing. Every
// inner node but the root has at least minChildren children and every leaf of a tree of more
// than one at least minLeaf bytes, so a tree 16 levels deep holds about a terabyte of text.
const walkDepth = 16

// step is an inner node on a walker's path and the child of it the walker is in.
type step struct {
	node  *node
	child int
}

// walker steps through a tree a subtree at a time, so that two walkers can pass over what their
// trees share without visiting it.
type walker struct {
	// path[:depth] is the inner nodes above node, from the root.
	path  [walkDepth]step
	depth int
	// node is the subtree the walker is at; nil past the end.
	node *node
	// skip is how many bytes of node, a leaf, have been passed.
	skip int
	// back makes the walker go from the tree's end to its start; skip then counts from a leaf's
	// end.
	back bool
}

// down moves to the first child of node, an inner node, or to its last when going back.
func (w *walker) down() {
	child := 0
	if w.back {
		child = len(w.node.children) - 1
	}
	w.path[w.depth] = step{node: w.node, child: child}
	w.depth++
	w.node = w.node.children[child]
}

// next moves past node to the subtree after it, or before it when going back.
func (w *walker) next() {
	w.skip = 0
	for w.depth > 0 {
		top := &w.path[w.depth-1]
		if w.back {
			top.child--
		} else {
			top.child++
		}
		if top.child >= 0 && top.child < len(top.node.children) {
			w.node = top.node.children[top.child]
			return
		}
		w.depth--
	}
	w.node = nil
}

// rest is the part of node, a leaf, the walker has not passed.
func (w *walker) rest() string {
	if w.back {
		return w.node.text[:w.node.length-w.skip]
	}
	return w.node.text[w.skip:]
}

// LineStart returns the offset at which line (counted from 0) begins. A line past the last one
// begins at Len.
func (r Rope) LineStart(line int) int {
	switch {
	case line <= 0 || r.root == nil:
		return 0
	case line > r.root.newlines:
		return r.root.length
	}
	return newlineOffset(r.root, line) + 1
}

// LineEnd returns the offset of the "\n" that ends line, or Len for the last line.
func (r Rope) LineEnd(line int) int {
	if r.root == nil || line >= r.root.newlines {
		return r.Len()
	}
	if line < 0 {
		line = 0
	}
	return newlineOffset(r.root, line+1)
}

// LineSpan returns LineStart(line) and LineEnd(line). A line that begins and ends in one leaf,
// as most do, is found by walking down the tree once and reading that leaf once, where the two
// calls walk down twice and read the leaf from its start both times.
func (r Rope) LineSpan(line int) (start, end int) {
	if r.root == nil || line <= 0 || line >= r.root.newlines {
		return r.LineStart(line), r.LineEnd(line)
	}
	// The break that ends the line before: the k-th of the tree.
	n, k, offset := r.root, line, 0
	for n.children != nil {
		for _, child := range n.children {
			if k <= child.newlines {
				n = child
				break
			}
			k -= child.newlines
			offset += child.length
		}
	}
	at := n.lineBreak(k)
	start = offset + at + 1
	if next := strings.IndexByte(n.text[at+1:], '\n'); next >= 0 {
		return start, start + next
	}
	return start, r.LineEnd(line)
}

// LineOf returns the line that offset is on. The offset of a "\n" is on the line the break ends;
// an offset past the end is on the last line.
func (r Rope) LineOf(offset int) int {
	if r.root == nil || offset <= 0 || r.root.newlines == 0 {
		return 0
	}
	if offset >= r.root.length {
		return r.root.newlines
	}
	line, _ := r.lineAt(offset)
	return line
}

// lineAt also returns the prefix of the leaf before an in-bounds offset,
// so a caller computing the column can often avoid a second tree search.
func (r Rope) lineAt(offset int) (int, string) {
	line := 0
	n := r.root
	for n.children != nil {
		for _, child := range n.children {
			if offset < child.length {
				n = child
				break
			}
			offset -= child.length
			line += child.newlines
		}
	}
	return line + strings.Count(n.text[:offset], "\n"), n.text[:offset]
}

// lineBreak finds the k-th newline in a leaf, counting from one. Count
// halves in bulk until only a handful of individual searches remain.
func (n *node) lineBreak(k int) int {
	if k == n.newlines && n.text[n.length-1] == '\n' {
		return n.length - 1
	}
	lo, hi := 0, n.length
	for k > 5 && hi-lo > 64 {
		mid := (lo + hi) / 2
		count := strings.Count(n.text[lo:mid], "\n")
		if k <= count {
			hi = mid
		} else {
			k -= count
			lo = mid
		}
	}
	for ; k > 0; k-- {
		lo += 1 + strings.IndexByte(n.text[lo:hi], '\n')
	}
	return lo - 1
}

// newlineOffset returns the offset of the k-th "\n" below n, counted from 1; n holds at least k.
func newlineOffset(n *node, k int) int {
	offset := 0
	for n.children != nil {
		for _, child := range n.children {
			if k <= child.newlines {
				n = child
				break
			}
			k -= child.newlines
			offset += child.length
		}
	}
	return offset + n.lineBreak(k)
}

// AppendRange appends the bytes from start to end of r to dst. The range is clamped to r.
func (r Rope) AppendRange(dst []byte, start, end int) []byte {
	start, end = max(0, start), min(r.Len(), end)
	if start >= end {
		return dst
	}
	r.root.parts(start, end, func(chunk string) bool {
		dst = append(dst, chunk...)
		return true
	})
	return dst
}

// AppendLine appends line, without the "\n" that ends it, to dst.
func (r Rope) AppendLine(dst []byte, line int) []byte {
	if line < 0 || line >= r.LineCount() {
		return dst
	}
	start, end := r.LineSpan(line)
	return r.AppendRange(dst, start, end)
}

// Line returns line, without the "\n" that ends it. See LineCopied for what it costs.
func (r Rope) Line(line int) string {
	text, _ := r.LineCopied(line)
	return text
}

// LineCopied returns line, without the "\n" that ends it, and whether it had to be copied. A
// line that lies in one leaf, as a line shorter than a quarter of a leaf does unless an edit
// split it, is part of r's own memory and costs nothing, so reading the lines of a screen
// allocates nothing. A line across leaves is joined into a new string; a caller that reads
// it again and again should keep it for as long as r is its text.
func (r Rope) LineCopied(line int) (string, bool) {
	if r.root == nil || line < 0 || line > r.root.newlines {
		return "", false
	}
	return r.Substring(r.LineSpan(line))
}

// Substring returns the bytes from start to end of r, clamped to r, and whether they had to be
// copied: bytes that lie in one leaf are part of r's own memory and cost nothing, and bytes
// across leaves are joined into a new string.
func (r Rope) Substring(start, end int) (string, bool) {
	start, end = max(start, 0), min(end, r.Len())
	if start >= end {
		return "", false
	}
	if text, ok := r.span(start, end); ok {
		return text, false
	}
	var joined strings.Builder
	joined.Grow(end - start)
	r.root.parts(start, end, func(chunk string) bool {
		joined.WriteString(chunk)
		return true
	})
	return joined.String(), true
}

// span returns the bytes from start to end of r, offsets inside r, when one leaf holds them
// all, as part of that leaf's memory.
func (r Rope) span(start, end int) (string, bool) {
	if start >= end {
		return "", true
	}
	n := r.root
	for n.children != nil {
		for _, child := range n.children {
			if start < child.length {
				n = child
				break
			}
			start -= child.length
			end -= child.length
		}
	}
	if end > n.length {
		return "", false
	}
	return n.text[start:end], true
}

// Bytes returns a writable copy of all of r.
func (r Rope) Bytes() []byte {
	return r.AppendRange(make([]byte, 0, r.Len()), 0, r.Len())
}

// String shares a contiguous immutable snapshot. After edits it joins
// the remaining original subtrees and the new text in one allocation.
func (r Rope) String() string {
	if r.root == nil {
		return ""
	}
	if r.root.text != "" {
		return r.root.text
	}
	var b strings.Builder
	b.Grow(r.Len())
	r.root.parts(0, r.Len(), func(part string) bool {
		b.WriteString(part)
		return true
	})
	return b.String()
}

// ByteAt returns the byte at offset, which must be within r.
func (r Rope) ByteAt(offset int) byte {
	n := r.root
	for n.text == "" {
		for _, child := range n.children {
			if offset < child.length {
				n = child
				break
			}
			offset -= child.length
		}
	}
	return n.text[offset]
}

// Chunks calls yield with the bytes from start to end of r, a leaf's worth at a time and in
// order, until yield returns false. The range is clamped to r. A chunk is part of r's own
// memory and costs no copy.
func (r Rope) Chunks(start, end int, yield func(chunk string) bool) {
	start, end = max(start, 0), min(end, r.Len())
	if start >= end {
		return
	}
	r.root.walkRange(start, end, false, yield)
}

// parts coalesces contiguous subtrees. Chunks still exposes individual
// leaves to callers that rely on bounded chunk sizes.
func (n *node) parts(start, end int, yield func(string) bool) {
	n.walkRange(start, end, true, yield)
}

func (n *node) walkRange(start, end int, coalesce bool, yield func(string) bool) bool {
	if n.children == nil || coalesce && n.text != "" {
		return yield(n.text[max(start, 0):min(end, n.length)])
	}
	offset := 0
	for _, child := range n.children {
		next := offset + child.length
		if next > start {
			if !child.walkRange(start-offset, end-offset, coalesce, yield) {
				return false
			}
		}
		offset = next
		if offset >= end {
			break
		}
	}
	return true
}

// Replace returns r with the bytes from start to end replaced by text; r is unchanged. start and
// end are clamped to r, and end to no less than start.
func (r Rope) Replace(start, end int, text []byte) Rope {
	start = min(max(start, 0), r.Len())
	end = min(max(end, start), r.Len())
	if start == end && len(text) == 0 {
		return r
	}
	if r.root == nil {
		return New(text)
	}
	// Most edits are a keystroke inside one leaf: copy that leaf and the path above it.
	if root, ok := replaceInLeaf(r.root, start, end, text); ok {
		return Rope{root: root}
	}
	left := slice(r.root, 0, start)
	right := slice(r.root, end, r.root.length)
	return Rope{root: concat(concat(left, build(string(text))), right)}
}

// Insert returns r with text inserted at offset.
func (r Rope) Insert(offset int, text []byte) Rope {
	return r.Replace(offset, offset, text)
}

// Delete returns r without the bytes from start to end.
func (r Rope) Delete(start, end int) Rope {
	return r.Replace(start, end, nil)
}

// replaceInLeaf replaces start to end below n with text when the range is inside one leaf and
// the leaf stays between minLeaf and maxLeaf bytes (or is the whole tree). It reports false,
// changing nothing, otherwise.
func replaceInLeaf(n *node, start, end int, text []byte) (*node, bool) {
	if n.children == nil {
		size := n.length - (end - start) + len(text)
		if size == 0 || size > maxLeaf {
			return nil, false
		}
		var b strings.Builder
		b.Grow(size)
		b.WriteString(n.text[:start])
		b.Write(text)
		b.WriteString(n.text[end:])
		return newLeaf(b.String()), true
	}
	offset := 0
	for i, child := range n.children {
		next := offset + child.length
		if start >= offset && end <= next {
			if child.children == nil && n.length-child.length > 0 {
				// A leaf that shrinks below minLeaf is joined with a neighbour instead.
				if size := child.length - (end - start) + len(text); size < minLeaf {
					return nil, false
				}
			}
			replaced, ok := replaceInLeaf(child, start-offset, end-offset, text)
			if !ok {
				return nil, false
			}
			// The copied path owns its child slices. Only one child's totals
			// changed; don't copy the slice again or sum the siblings again.
			children := make([]*node, len(n.children))
			copy(children, n.children)
			children[i] = replaced
			return &node{
				height:   n.height,
				length:   n.length - child.length + replaced.length,
				newlines: n.newlines - child.newlines + replaced.newlines,
				children: children,
			}, true
		}
		if next > start {
			break
		}
		offset = next
	}
	return nil, false
}

// slice returns the part of n from start to end, offsets relative to n, or nil when it is
// empty. It shares every subtree that lies wholly inside the range.
func slice(n *node, start, end int) *node {
	if start <= 0 && end >= n.length {
		return n
	}
	if start >= end {
		return nil
	}
	if n.children == nil {
		start, end = max(start, 0), min(end, n.length)
		return leafOf(n.text[start:end], n.source)
	}
	var out *node
	offset := 0
	for _, child := range n.children {
		next := offset + child.length
		if next > start && offset < end {
			out = concat(out, slice(child, start-offset, end-offset))
		}
		offset = next
		if offset >= end {
			break
		}
	}
	return out
}

// concat joins a and b, either of which may be nil, into one balanced tree. It is xi-editor's
// rope concatenation (Apache-2.0): the lower tree is joined to the edge of the taller one at
// its own height, and the nodes the join leaves too full are split.
func concat(a, b *node) *node {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	h1, h2 := a.height, b.height
	switch {
	case h1 < h2:
		if h1 == h2-1 && a.ok() {
			return mergeNodes([]*node{a}, b.children)
		}
		joined := concat(a, b.children[0])
		if joined.height == h2-1 {
			return mergeNodes([]*node{joined}, b.children[1:])
		}
		return mergeNodes(joined.children, b.children[1:])
	case h1 == h2:
		if a.ok() && b.ok() {
			return fromNodes([]*node{a, b})
		}
		if h1 == 0 {
			return mergeLeaves(a, b)
		}
		return mergeNodes(a.children, b.children)
	default:
		last := len(a.children) - 1
		if h2 == h1-1 && b.ok() {
			return mergeNodes(a.children, []*node{b})
		}
		joined := concat(a.children[last], b)
		if joined.height == h1-1 {
			return mergeNodes(a.children[:last], []*node{joined})
		}
		return mergeNodes(a.children[:last], joined.children)
	}
}

// ok reports whether n is big enough to be a child as it is.
func (n *node) ok() bool {
	if n.children == nil {
		return n.length >= minLeaf
	}
	return len(n.children) >= minChildren
}

// mergeNodes returns one node over first and then second, all of one height, or two nodes
// under a new one when they are more than a node holds.
func mergeNodes(first, second []*node) *node {
	total := len(first) + len(second)
	all := make([]*node, 0, total)
	all = append(append(all, first...), second...)
	if total <= maxChildren {
		return fromNodes(all)
	}
	split := min(maxChildren, total-minChildren)
	return fromNodes([]*node{fromNodes(all[:split]), fromNodes(all[split:])})
}

// mergeLeaves joins two leaves of which at least one is too small, into one leaf or two that
// are each big enough.
func mergeLeaves(a, b *node) *node {
	var joined strings.Builder
	joined.Grow(a.length + b.length)
	joined.WriteString(a.text)
	joined.WriteString(b.text)
	text := joined.String()
	if len(text) <= maxLeaf {
		return newLeaf(text)
	}
	at := splitPoint(text)
	return fromNodes([]*node{leafOf(text[:at], text), leafOf(text[at:], text)})
}

// fromNodes returns an inner node over a copy of children, which share a height.
func fromNodes(children []*node) *node {
	n := &node{height: children[0].height + 1, children: make([]*node, len(children))}
	copy(n.children, children)
	for _, child := range children {
		n.length += child.length
		n.newlines += child.newlines
	}
	return n
}

// newLeaf returns a leaf over text, which it keeps.
func newLeaf(text string) *node {
	return leafOf(text, text)
}

func leafOf(text, source string) *node {
	return &node{length: len(text), newlines: strings.Count(text, "\n"), text: text, source: source}
}

// build returns a balanced tree over text, which it keeps, or nil when text is empty.
func build(text string) *node {
	if len(text) == 0 {
		return nil
	}
	if len(text) <= maxLeaf {
		return newLeaf(text)
	}
	leaves, rest := cutLeaves(make([]*node, 0, len(text)/(maxLeaf*3/4)+1), text, text)
	root := buildLevels(lastLeaves(leaves, rest, text), nil)
	indexStorage(root, new(storage), 1, text, 0)
	return root
}

// cutLeaves appends to leaves the leaves of the start of text and returns them with the rest of
// text, which is at most 2*maxLeaf bytes: how the rest is cut depends on whether more text
// follows it.
func cutLeaves(leaves []*node, text, source string) ([]*node, string) {
	for len(text) > 2*maxLeaf {
		at := cutPoint(text)
		leaves = append(leaves, leafOf(text[:at], source))
		text = text[at:]
	}
	return leaves, text
}

// lastLeaves appends to leaves the leaves of rest, the end of a text, which is at most 2*maxLeaf
// bytes. A rest too short to be a leaf beside others is joined with the leaf before it, so
// leaves must not share its memory with a slice that is still in use.
func lastLeaves(leaves []*node, rest, source string) []*node {
	if len(rest) < minLeaf && len(leaves) > 0 {
		last := leaves[len(leaves)-1]
		var joined strings.Builder
		joined.Grow(last.length + len(rest))
		joined.WriteString(last.text)
		joined.WriteString(rest)
		leaves, rest = leaves[:len(leaves)-1], joined.String()
		source = rest
	}
	if len(rest) > 2*maxLeaf-utf8.UTFMax {
		// Two leaves of so long a rest must each be all but full, which leaves no choice of
		// where to cut and may split a character; a first leaf cut as any other leaves room.
		at := cutPoint(rest)
		leaves = append(leaves, leafOf(rest[:at], source))
		rest = rest[at:]
	}
	switch {
	case len(rest) == 0:
	case len(rest) <= maxLeaf:
		leaves = append(leaves, leafOf(rest, source))
	default:
		at := splitPoint(rest)
		leaves = append(leaves, leafOf(rest[:at], source), leafOf(rest[at:], source))
	}
	return leaves
}

// buildLevels returns a balanced tree over leaves, in order, or nil when there are none. It
// does not change leaves.
func buildLevels(leaves []*node, runs []streamRun) *node {
	if len(leaves) == 0 {
		return nil
	}
	for len(leaves) > 1 {
		parents := (len(leaves) + maxChildren - 1) / maxChildren
		level := make([]*node, 0, parents)
		for i := range parents {
			level = append(level, fromNodes(leaves[i*len(leaves)/parents:(i+1)*len(leaves)/parents]))
		}
		if len(runs) > 0 {
			indexRuns(level, runs)
		}
		leaves = level
	}
	return leaves[0]
}

// splitPoint is where text of more than maxLeaf and at most 2*maxLeaf bytes splits into two
// leaves that are each between minLeaf and maxLeaf: after the line break nearest the middle
// when there is one in range, at the middle otherwise, never inside a UTF-8 sequence.
func splitPoint(text string) int {
	lo := max(minLeaf, len(text)-maxLeaf)
	hi := min(maxLeaf, len(text)-minLeaf)
	mid := min(max(len(text)/2, lo), hi)
	best := -1
	if i := strings.IndexByte(text[mid:hi], '\n'); i >= 0 {
		best = mid + i + 1
	}
	if i := strings.LastIndexByte(text[lo:mid], '\n'); i >= 0 {
		if at := lo + i + 1; best < 0 || mid-at < best-mid {
			best = at
		}
	}
	if best >= lo && best <= hi {
		return best
	}
	return runeBoundary(text, mid, lo, hi)
}

// cutPoint is where the first leaf of text, which is longer than 2*maxLeaf, ends: after the
// last line break in its last quarter, or at maxLeaf, never inside a UTF-8 sequence.
func cutPoint(text string) int {
	lo := maxLeaf - maxLeaf/4
	// Skip the backwards byte loop on long lines. IndexByte scans in blocks.
	if strings.IndexByte(text[lo:maxLeaf], '\n') >= 0 {
		return lo + strings.LastIndexByte(text[lo:maxLeaf], '\n') + 1
	}
	return runeBoundary(text, maxLeaf, lo, maxLeaf)
}

// runeBoundary moves at back to the start of the UTF-8 sequence it is in, or forward past it
// when going back would leave lo. Invalid UTF-8 is split anywhere after three tries.
func runeBoundary(text string, at, lo, hi int) int {
	for i := 0; i < utf8.UTFMax && at-i > lo; i++ {
		if utf8.RuneStart(text[at-i]) {
			return at - i
		}
	}
	for i := 1; i < utf8.UTFMax && at+i < hi; i++ {
		if utf8.RuneStart(text[at+i]) {
			return at + i
		}
	}
	return at
}
