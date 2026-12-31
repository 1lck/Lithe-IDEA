package rope

import (
	"bufio"
	"errors"
	"io"
	"unicode/utf8"
)

// Builder makes a rope from text that arrives a part at a time, as a file is read, so that the
// text is never held as one string beside the rope. The zero Builder is empty.
//
// A leaf is part of the memory of the part it was cut from, as a substring is. Only the bytes
// where two parts meet are copied, to keep a leaf from ending inside a character or being too
// short.
type Builder struct {
	leaves []*node
	runs   []streamRun
	// tail is the end of the text so far, at most 2*maxLeaf bytes, which is cut when the text
	// after it is known.
	tail, source string
	length       int
}

// A run describes whole leaves borrowed from one large append. Its tail
// can be joined with the next part, so it is excluded from the run.
type streamRun struct {
	start int
	text  string
}

// Len returns the number of bytes appended.
func (b *Builder) Len() int { return b.length }

// Append adds part to the end of the text.
func (b *Builder) Append(part string) {
	if part == "" {
		return
	}
	b.length += len(part)
	b.source = part
	if b.tail != "" {
		// The tail and the start of part become leaves of their own, cut where no character
		// is split; the rest of part is then cut as it lies, without a copy.
		k := min(len(part), 2*maxLeaf)
		for i := 0; i < utf8.UTFMax-1 && k > 0 && k < len(part) && !utf8.RuneStart(part[k]); i++ {
			k--
		}
		joined := b.tail + part[:k]
		part = part[k:]
		if part == "" {
			b.source = joined
			b.leaves, b.tail = cutLeaves(b.leaves, joined, joined)
			return
		}
		// More text follows, so joined is longer than a leaf and none of its leaves is short.
		var rest string
		b.leaves, rest = cutLeaves(b.leaves, joined, joined)
		b.leaves = lastLeaves(b.leaves, rest, joined)
	}
	b.leaves, b.tail = cutLeaves(b.leaves, part, b.source)
	// Track runs large enough for a full branch. The index borrows the
	// same storage as the leaves and is needed only while building levels.
	if size := len(part) - len(b.tail); size >= maxChildren*maxLeaf {
		b.runs = append(b.runs, streamRun{b.length - len(part), part[:size]})
	}
}

// Rope returns the text appended so far. The builder may be appended to afterwards; the rope
// returned does not change.
func (b *Builder) Rope() Rope {
	// The tail is cut into a copy of the leaves: the builder keeps its own for what follows.
	leaves := make([]*node, len(b.leaves), len(b.leaves)+2)
	copy(leaves, b.leaves)
	return Rope{root: buildLevels(lastLeaves(leaves, b.tail, b.source), b.runs)}
}

// indexRuns walks the fresh branches of one level in document order.
// Never modify the leaves, which an earlier snapshot may already share.
func indexRuns(level []*node, runs []streamRun) {
	start := 0
	for _, n := range level {
		for len(runs) > 0 && start >= runs[0].start+len(runs[0].text) {
			runs = runs[1:]
		}
		if len(runs) == 0 {
			return
		}
		run := runs[0]
		at := start - run.start
		if at >= 0 && at+n.length <= len(run.text) {
			n.text = run.text[at : at+n.length]
		}
		start += n.length
	}
}

// WriteTo writes all of r to w a leaf at a time, without copying it into one buffer. A writer
// to a file should be buffered: a leaf is about two kilobytes.
func (r Rope) WriteTo(w io.Writer) (int64, error) {
	var written int64
	var err error
	r.Chunks(0, r.Len(), func(chunk string) bool {
		var n int
		n, err = io.WriteString(w, chunk)
		written += int64(n)
		return err == nil
	})
	return written, err
}

// streamBuffer is how much of a reader EqualReader holds at a time.
const streamBuffer = 1 << 20

// EqualReader reports whether src holds exactly the bytes of r. It reads src through a fixed
// buffer and compares a leaf at a time, so checking a file against the text it was read as
// costs no memory in proportion to either. It stops reading at the first difference.
func (r Rope) EqualReader(src io.Reader) (bool, error) {
	reader := bufio.NewReaderSize(src, streamBuffer)
	var buffer [maxLeaf]byte
	equal := true
	var err error
	r.Chunks(0, r.Len(), func(chunk string) bool {
		part := buffer[:len(chunk)]
		if _, err = io.ReadFull(reader, part); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = nil
			}
			equal = false
			return false
		}
		equal = string(part) == chunk
		return equal
	})
	if err != nil || !equal {
		return false, err
	}
	// The reader must end where the rope does.
	switch _, err = reader.ReadByte(); {
	case errors.Is(err, io.EOF):
		return true, nil
	case err != nil:
		return false, err
	}
	return false, nil
}
