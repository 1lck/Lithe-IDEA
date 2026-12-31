package rope

import (
	"encoding/binary"
	"math/bits"
	"strings"
	"unicode/utf8"
)

// On a short span decoding the text costs less than traversing its tree.
const directUTF16Bytes = 256

// UTF16Length counts supplementary characters twice and malformed bytes once.
func UTF16Length(s string) int {
	units := asciiPrefix(s)
	for _, r := range s[units:] {
		units++
		if r > 0xffff {
			units++
		}
	}
	return units
}

// asciiPrefix skips full blocks that use one byte per UTF-16 code unit.
func asciiPrefix(s string) int {
	i := 0
	for len(s)-i >= 32 {
		block := []byte(s[i : i+32])
		high := binary.LittleEndian.Uint64(block) | binary.LittleEndian.Uint64(block[8:]) |
			binary.LittleEndian.Uint64(block[16:]) | binary.LittleEndian.Uint64(block[24:])
		if high&0x8080808080808080 != 0 {
			break
		}
		i += 32
	}
	return i
}

// UTF16ByteOffset converts a string column with the same clamping and
// surrogate-pair rules as Rope.UTF16Offset.
func UTF16ByteOffset(s string, units int) (int, bool) {
	if units <= 0 {
		return 0, units == 0
	}
	at := asciiPrefix(s[:min(len(s), units)])
	units -= at
	for units > 0 && at < len(s) {
		if s[at] < utf8.RuneSelf {
			at++
		} else {
			r, size := utf8.DecodeRuneInString(s[at:])
			if r > 0xffff {
				if units == 1 {
					return at, false
				}
				units--
			}
			at += size
		}
		units--
	}
	return at, units == 0
}

// A branch stores one count. A leaf has at most 2048 bytes, so the same
// word fits its total and three prefix counts in 16-bit fields. Each prefix
// ends at the rune boundary just before or at a quarter of the leaf capacity.
// No extra index allocation is retained by undo or background snapshots.
const (
	unitStride = maxLeaf / 4
	decodeLeaf = 1 << 15 // high bit of the total forces rune-by-rune decoding
)

func (n *node) measureLeaf() uint64 {
	// The final partial block can still contain a multibyte rune.
	prefix := asciiPrefix(n.text)
	if n.length-prefix < 32 && prefix+UTF16Length(n.text[prefix:]) == n.length {
		return uint64(n.length)
	}
	var index uint64
	if !utf8.ValidString(n.text[prefix:]) {
		index = decodeLeaf
	}
	units, start := 0, 0
	for k := 1; ; k++ {
		end := n.length
		if k*unitStride < end {
			end = runeBoundary(n.text, k*unitStride, 0, k*unitStride)
		}
		next, count := n.skipUnits(index, start, end, end-start)
		units += count + UTF16Length(n.text[next:end])
		if end == n.length {
			break
		}
		index |= uint64(units) << (16 * k)
		start = end
	}
	if units == n.length {
		return uint64(units)
	}
	return index | uint64(units)
}

// In well-formed UTF-8, count one unit per leading byte and an extra
// unit per four-byte lead, using separate bits in each byte. An eight-byte
// block may end with a four-byte lead, so allow nine units. Its remaining
// continuation bytes belong to that lead even when outside the block.
func (n *node) skipUnits(index uint64, start, end, units int) (int, int) {
	if index&decodeLeaf != 0 || end < n.length && !utf8.RuneStart(n.text[end]) {
		return start, 0
	}
	count := 0
	for units-count >= 9 && end-start >= 8 {
		word := binary.LittleEndian.Uint64([]byte(n.text[start : start+8]))
		high := word & 0x8080808080808080
		continuations := high &^ (word << 1)                    // 10xxxxxx
		pairs := high & (word << 1) & (word << 2) & (word << 3) // 11110xxx
		leads := 0x8080808080808080 ^ continuations
		count += bits.OnesCount64(leads | pairs>>1)
		start += 8
	}
	for start < end && !utf8.RuneStart(n.text[start]) {
		start++
	}
	return start, count
}

// leafPrefix finds the last indexed checkpoint within both bounds.
func (n *node) leafPrefix(index uint64, end, units int) (int, int) {
	for k := min(3, end/unitStride); k > 0; k-- {
		count := int(uint16(index >> (16 * k)))
		if count != 0 && count <= units {
			return runeBoundary(n.text, k*unitStride, 0, k*unitStride), count
		}
	}
	return 0, 0
}

// Count only subtrees actually crossed by a query. An edit replaces its
// path and leaves all summaries in shared siblings valid. Nodes are nonempty
// and immutable, so zero means unmeasured and concurrent counts agree.
func (n *node) unitCount() int {
	index := n.units.Load()
	if n.children == nil {
		if index == 0 {
			index = n.measureLeaf()
			n.units.Store(index)
		}
		return int(index & (decodeLeaf - 1))
	}
	if index != 0 {
		return int(index)
	}
	count := 0
	for _, child := range n.children {
		count += child.unitCount()
	}
	n.units.Store(uint64(count))
	return count
}

// UTF16Position returns the line and UTF-16 column at a clamped byte offset.
func (r Rope) UTF16Position(offset int) (int, int) {
	if offset <= 0 || r.root == nil {
		return 0, 0
	}
	if r.root.newlines == 0 {
		return 0, r.UTF16Units(0, offset)
	}
	if offset >= r.root.length {
		line := r.root.newlines
		return line, r.UTF16Units(r.LineStart(line), r.Len())
	}
	line, prefix := r.lineAt(offset)
	if i := strings.LastIndexByte(prefix, '\n'); i >= 0 {
		return line, UTF16Length(prefix[i+1:])
	}
	return line, r.UTF16Units(r.LineStart(line), offset)
}

// UTF16Units counts code units in the clamped byte range [start, end).
func (r Rope) UTF16Units(start, end int) int {
	start, end = max(0, start), min(r.Len(), end)
	if start >= end {
		return 0
	}
	return r.root.rangeUnits(start, end)
}

func (n *node) rangeUnits(start, end int) int {
	if start == 0 && end == n.length {
		return n.unitCount()
	}
	index := n.units.Load()
	if index == uint64(n.length) {
		return end - start
	}
	if n.children == nil && start == 0 && index != 0 {
		at, units := n.leafPrefix(index, end, n.length)
		next, count := n.skipUnits(index, at, end, end-at)
		return units + count + UTF16Length(n.text[next:end])
	}
	if n.text != "" && (n.children == nil || end-start <= directUTF16Bytes) {
		return UTF16Length(n.text[start:end])
	}
	units := 0
	for _, child := range n.children {
		if start <= 0 && end >= child.length {
			units += child.unitCount()
		} else if start < child.length {
			units += child.rangeUnits(max(start, 0), min(end, child.length))
		}
		if end <= child.length {
			break
		}
		start -= child.length
		end -= child.length
	}
	return units
}

// UTF16Offset moves units UTF-16 code units from start towards end. It
// returns the preceding byte boundary and false inside a surrogate pair,
// or the nearer endpoint and false outside the clamped byte range.
func (r Rope) UTF16Offset(start, end, units int) (int, bool) {
	start = min(max(start, 0), r.Len())
	end = min(end, r.Len())
	if units <= 0 || start >= end {
		return start, units == 0
	}
	return r.root.offsetUnits(start, end, units)
}

func (n *node) offsetUnits(start, end, units int) (int, bool) {
	index := n.units.Load()
	if index == uint64(n.length) {
		return start + min(units, end-start), units <= end-start
	}
	if n.text != "" && (n.children == nil || end-start <= directUTF16Bytes || units <= directUTF16Bytes/3) {
		if n.children == nil && start == 0 && index != 0 {
			at, prefix := n.leafPrefix(index, end, units)
			var skipped int
			start, skipped = n.skipUnits(index, at, end, units-prefix)
			units -= prefix + skipped
		}
		offset, ok := UTF16ByteOffset(n.text[start:end], units)
		return start + offset, ok
	}
	base := 0
	for _, child := range n.children {
		next := base + child.length
		if start < next {
			from := max(0, start-base)
			// One UTF-16 unit covers at most three UTF-8 bytes. If the
			// requested column must lie here, avoid measuring the rest
			// of a potentially large subtree on the first lookup.
			if end > next && units > (child.length-from)/3 {
				span := child.rangeUnits(from, child.length)
				if units > span {
					units -= span
					base = next
					continue
				}
			}
			at, ok := child.offsetUnits(from, min(child.length, end-base), units)
			return base + at, ok
		}
		base = next
	}
	return end, false
}
