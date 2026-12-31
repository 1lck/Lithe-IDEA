package term

import (
	"bytes"
	"encoding/binary"
	"slices"
	"unsafe"
)

// The history is written all the time and hardly ever read, and a Cell takes 16
// bytes. So a line in the history keeps its cells packed, which takes about one byte
// for a plain character, and thaw gives them back when somebody looks. What was
// thawed goes away again with the next Write.
//
// Packed cells are runs of equal style: the length of the run, doubled, plus one when
// it has a style of its own; then that style; then the characters. All of it varints.
// A double-width character is one character of a run, with packedWide added to it.

const packedWide = 1 << 21 // above every rune

// startsWide reports whether cells start with both halves of a double-width character.
func startsWide(cells []Cell) bool {
	if len(cells) < 2 || cells[0].Attr&(WideHead|WideTail) != WideHead {
		return false
	}
	tail := cells[0]
	tail.R, tail.Attr = 0, tail.Attr^(WideHead|WideTail)
	return cells[1] == tail
}

// packedCellBytes is the most that one cell takes: a run of its own.
const packedCellBytes = 1 + 5 + 5 + 3 + 3 + 5

func packCells(dst []byte, cells []Cell) []byte {
	if len(cells) == 0 {
		return dst
	}
	// Each line that scrolls away comes through here. So a cell is compared as two
	// numbers, the first with R and FG and the second with the rest of the style, and
	// eight cells at once while they are ASCII in the style of the run.
	words := unsafe.Slice((*[2]uint64)(unsafe.Pointer(&cells[0])), len(cells))
	at, n := 0, len(dst)
	dst = slices.Grow(dst, packedCellBytes*len(cells)+binary.MaxVarintLen64)
	dst = dst[:cap(dst)]
	for at < len(cells) {
		style := cells[at]
		if startsWide(cells[at:]) {
			style.Attr &^= WideHead
		}
		// Most runs are short enough for the length to take one byte. The place of a
		// longer one is made afterwards.
		head, length := n, uint64(0)
		n++
		if style.R = 0; style != (Cell{}) {
			length = 1
			n += binary.PutUvarint(dst[n:], uint64(style.FG))
			n += binary.PutUvarint(dst[n:], uint64(style.BG))
			n += binary.PutUvarint(dst[n:], uint64(style.Attr))
			n += binary.PutVarint(dst[n:], int64(style.tab))
		}
		same := *(*[2]uint64)(unsafe.Pointer(&style))
		const headBit, tailBit = uint64(WideHead) << 32, uint64(WideTail) << 32
		start, tails, single := at, 0, at
		for at < len(words) {
			if at >= single && at+8 <= len(words) {
				w := (*[8][2]uint64)(words[at:])
				chars := w[0][0] | w[1][0] | w[2][0] | w[3][0] | w[4][0] | w[5][0] | w[6][0] | w[7][0]
				front := (w[0][0] ^ same[0]) | (w[1][0] ^ same[0]) | (w[2][0] ^ same[0]) | (w[3][0] ^ same[0]) |
					(w[4][0] ^ same[0]) | (w[5][0] ^ same[0]) | (w[6][0] ^ same[0]) | (w[7][0] ^ same[0])
				back := (w[0][1] ^ same[1]) | (w[1][1] ^ same[1]) | (w[2][1] ^ same[1]) | (w[3][1] ^ same[1]) |
					(w[4][1] ^ same[1]) | (w[5][1] ^ same[1]) | (w[6][1] ^ same[1]) | (w[7][1] ^ same[1])
				if uint32(chars) < 0x80 && front>>32|back == 0 {
					binary.LittleEndian.PutUint64(dst[n:], w[0][0]&0x7f|w[1][0]&0x7f<<8|w[2][0]&0x7f<<16|w[3][0]&0x7f<<24|
						w[4][0]&0x7f<<32|w[5][0]&0x7f<<40|w[6][0]&0x7f<<48|w[7][0]&0x7f<<56)
					at, n = at+8, n+8
					continue
				}
				single = at + 8
			}
			w := &words[at]
			r := uint32(w[0])
			if (w[0]^same[0])>>32 != 0 {
				break
			}
			if w[1] != same[1] {
				if w[1] != same[1]|headBit || at+1 == len(words) || words[at+1] != [2]uint64{same[0], same[1] | tailBit} {
					break
				}
				// The varint of r|packedWide, which always has four bytes.
				binary.LittleEndian.PutUint32(dst[n:], r&0x7f|r>>7&0x7f<<8|r>>14&0x7f<<16|0x01808080)
				at, tails, n = at+2, tails+1, n+4
				continue
			}
			at++
			if r < 0x80 {
				dst[n] = byte(r)
				n++
			} else {
				n += binary.PutUvarint(dst[n:], uint64(r))
			}
		}
		length |= uint64(at-start-tails) << 1
		if length < 0x80 {
			dst[head] = byte(length)
			continue
		}
		var long [binary.MaxVarintLen64]byte
		more := binary.PutUvarint(long[:], length) - 1
		copy(dst[head+more:n+more], dst[head:n])
		copy(dst[head:], long[:more+1])
		n += more
	}
	return dst[:n]
}

// packedText borrows a row's plain text with trailing blanks trimmed.
// A single unstyled run with exactly one byte per character is ASCII. Empty
// cells (NUL) need spaces, and combining marks live outside the packed bytes.
func (l *line) packedText(cols int) []byte {
	if len(l.packed) == 0 || len(l.marks) != 0 || l.cells != nil {
		return nil
	}
	length, n := binary.Uvarint(l.packed)
	if n <= 0 || length != uint64(len(l.packed)-n)<<1 {
		return nil
	}
	text := l.packed[n:min(n+cols, len(l.packed))]
	if bytes.IndexByte(text, 0) >= 0 {
		return nil
	}
	return bytes.TrimRight(text, " ")
}

func unpackCells(dst []Cell, packed []byte) []Cell {
	next := func() uint64 {
		v, n := binary.Uvarint(packed)
		packed = packed[n:]
		return v
	}
	for len(packed) > 0 {
		length := next()
		var cell Cell
		if length&1 != 0 {
			cell.FG, cell.BG, cell.Attr = Color(next()), Color(next()), Attr(next())
			tab, n := binary.Varint(packed)
			packed = packed[n:]
			cell.tab = int16(tab)
		}
		// Each remaining character takes at least one byte. Equality means
		// this is the last run and every character is single-byte ASCII.
		if length>>1 == uint64(len(packed)) {
			start := len(dst)
			dst = slices.Grow(dst, len(packed))[:start+len(packed)]
			for i, b := range packed {
				cell.R = rune(b)
				dst[start+i] = cell
			}
			return dst
		}
		for range length >> 1 {
			if b := packed[0]; b < 0x80 {
				cell.R, packed = rune(b), packed[1:]
				dst = append(dst, cell)
				continue
			}
			r := uint32(next())
			if r&^0x1fffff != packedWide {
				cell.R = rune(r)
				dst = append(dst, cell)
				continue
			}
			head, tail := cell, cell
			head.R, head.Attr = rune(r&^packedWide), head.Attr|WideHead
			tail.R, tail.Attr = 0, tail.Attr|WideTail
			dst = append(dst, head, tail)
		}
	}
	return dst
}

// store makes l a history line that holds cells, which may be its own.
func (t *Terminal) store(l *line, cells []Cell) {
	t.packing = packCells(t.packing[:0], cells)
	if need := len(t.packing); l.packed == nil || cap(l.packed) < need || historyCapExcess(cap(l.packed), need) {
		l.packed = make([]byte, need)
	} else {
		l.packed = l.packed[:need]
	}
	copy(l.packed, t.packing)
	l.used, l.cells = len(cells), nil
}

// scanLine borrows one row for a read-only scan until the next row is
// requested. A packed row goes into the terminal's spare buffer, never into
// the view cache. Even a scan that stops mid-row cannot evict a visible Row
// or leave a newly expanded line behind.
func (t *Terminal) scanLine(index int, scratch *line) *line {
	return t.scanCells(t.bufferMeta(index), scratch)
}

func (t *Terminal) scanCells(row, scratch *line) *line {
	if row.packed == nil || row.cells != nil {
		return row
	}
	*scratch = *row
	t.spareCells = unpackCells(t.cellBuffer(row.used), row.packed)
	scratch.cells = t.spareCells
	return scratch
}

// thawedLines is how many lines of the history have their cells at once: more than
// any view shows, and few enough to not matter.
const thawedLines = 1024

// thaw gives a history line its cells until the next Write, or until many others got
// theirs. Other lines have theirs.
func (t *Terminal) thaw(l *line) *line {
	if l.packed != nil && l.cells == nil {
		if len(t.thawed) == thawedLines {
			// Someone may hold a Row of these. That one keeps its cells.
			freeze(t.thawed[:thawedLines/2])
			t.thawed = slices.Delete(t.thawed, 0, thawedLines/2)
		}
		l.cells = unpackCells(t.cellBuffer(l.used), l.packed)
		t.thawed = append(t.thawed, l)
	}
	return l
}

// freeze takes their cells from history lines. It returns the largest buffer.
func freeze(lines []*line) (cells []Cell) {
	for _, l := range lines {
		if l.packed != nil {
			if cap(l.cells) > cap(cells) {
				cells = l.cells
			}
			l.cells = nil
		}
	}
	return cells
}

// own takes l out of the history: from now on its cells can change.
func (t *Terminal) own(l *line) *line {
	if l.packed != nil {
		if l.cells == nil {
			l.cells = unpackCells(t.cellBuffer(l.used), l.packed)
		}
		l.packed = nil
	}
	return l
}

func (t *Terminal) cellBuffer(n int) []Cell {
	if spare := t.spareCells; cap(spare) >= n && spare != nil {
		t.spareCells = nil
		return spare[:0]
	}
	return make([]Cell, 0, n)
}

// release reclaims the view cache when Write or Resize invalidates borrowed rows.
func (t *Terminal) release() {
	if len(t.thawed) == 0 {
		return
	}
	if cells := freeze(t.thawed); cap(cells) > cap(t.spareCells) {
		t.spareCells = cells
	}
	clear(t.thawed)
	t.thawed = t.thawed[:0]
}
