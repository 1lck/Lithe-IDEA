package rope

import (
	"bytes"
	"strings"
)

// Matches reports non-overlapping byte offsets of needle inside [start, end).
// Stop on the first false return. A pattern up to a leaf in size needs
// only a small overlap buffer at joins, even in an edited document.
func (r Rope) Matches(start, end int, needle string, yield func(int) bool) {
	start, end = max(0, start), min(r.Len(), end)
	if needle == "" || start >= end || end-start < len(needle) {
		return
	}
	if r.root.text != "" {
		scanMatches(r.root.text[start:end], start, needle, yield)
		return
	}
	// For selections larger than a leaf, copying the overlap at every join
	// can cost more than joining the entire range once.
	if len(needle) > maxLeaf {
		text, _ := r.Substring(start, end)
		scanMatches(text, start, needle, yield)
		return
	}
	var boundary []byte
	base := start
	r.root.parts(start, end, func(part string) bool {
		offset := base
		base += len(part)
		if len(boundary) > 0 {
			// The retained suffix and new prefix are each shorter than
			// needle. At most one non-overlapping match can cross the join.
			tail := len(boundary)
			boundary = append(boundary, part[:min(len(part), len(needle)-1)]...)
			if i := bytes.Index(boundary, []byte(needle)); i >= 0 {
				if !yield(offset - tail + i) {
					return false
				}
				consumed := i + len(needle) - tail
				offset += consumed
				part = part[consumed:]
			} else if len(part) < len(needle)-1 {
				boundary = append(boundary[:0], boundary[max(0, len(boundary)-len(needle)+1):]...)
				return true
			}
		}
		rest, ok := scanMatches(part, offset, needle, yield)
		if !ok {
			return false
		}
		boundary = append(boundary[:0], rest[max(0, len(rest)-len(needle)+1):]...)
		return true
	})
}

// Short identifiers often start with a common letter. Pick a byte missing
// from a sample so IndexByte can skip unrelated text in bulk. Try a second
// sample in case the first one contains a match.
func matchAnchor(text, needle string) int {
	const sample = 128
	if len(text) < 2*sample || len(needle) == 1 || len(needle) > 32 {
		return -1
	}
	for _, probe := range []string{text[sample : 2*sample], text[:sample]} {
		for i := 0; i < len(needle); i++ {
			if strings.IndexByte(probe, needle[i]) < 0 {
				return i
			}
		}
	}
	return -1
}

// scanMatches returns enough of the unmatched suffix to search across a join.
func scanMatches(text string, base int, needle string, yield func(int) bool) (string, bool) {
	anchor := matchAnchor(text, needle)
	misses := 0
	for len(text) >= len(needle) {
		var i int
		if anchor < 0 {
			i = strings.Index(text, needle)
			if i < 0 {
				break
			}
		} else {
			i = strings.IndexByte(text[anchor:], needle[anchor])
			if i < 0 || i > len(text)-len(needle) {
				break
			}
			if text[i:i+len(needle)] != needle {
				// Bound failed probes when the sample was unrepresentative.
				misses++
				if misses == 8 {
					anchor = -1
				}
				text = text[i+1:]
				base += i + 1
				continue
			}
		}
		if !yield(base + i) {
			return "", false
		}
		base += i + len(needle)
		text = text[i+len(needle):]
	}
	return text, true
}
