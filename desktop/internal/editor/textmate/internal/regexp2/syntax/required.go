package syntax

import (
	"slices"
	"unicode/utf8"
)

// This file is a Lithe addition to regexp2.
//
// A backtracking search tries the pattern at every position of the text unless the pattern
// starts with something the prefix analysis can skip to. TextMate grammars often start with
// a lookahead, \b or a lookbehind, so most of their searches walk the whole line, and many
// walk it once per start position. Most of those patterns still need some literal text, as
// (?=\w?[\w\s-]*\b(?:class|interface|enum)\s+) needs "class", "interface" or "enum"; on a
// line that holds none of them after the start of the search, no position can match.

// maxRequiredLiterals bounds the set a pattern is checked against; a larger alternation is
// cheaper to search than to filter.
const maxRequiredLiterals = 32

// maxRequiredLength bounds the literal a counted repetition such as a{1000} is turned into.
const maxRequiredLength = 64

// Required is a set of literals at least one of which occurs, in every match, inside the
// match or inside a lookahead the match makes. A search from a position after which none of
// them occurs finds nothing.
//
// When the match and its lookaheads need no literal, the set may instead come from what its
// lookbehinds need, as (?<=\bconst\b)\s*(\w+) needs "const". A lookbehind reads the text
// before the match, which can lie before the search start, so then anywhere is set and the
// literal can occur anywhere in the text.
type Required struct {
	literals [][]rune
	anywhere bool
	// ascii holds the ASCII runes a literal starts with; other is set when a literal starts
	// with a rune outside ASCII.
	ascii [2]uint64
	other bool
}

// LiteralMask summarizes rune and adjacent-pair presence. Collisions only admit
// extra candidates; the normal matcher still verifies every remaining rule.
type LiteralMask struct {
	chars [2]uint64
	pairs uint64
}

func (m *LiteralMask) Add(prev, r rune, hasPrev bool) {
	m.chars[(uint32(r)>>6)&1] |= 1 << (uint32(r) & 63)
	if hasPrev {
		m.pairs |= 1 << ((uint32(prev)*31 + uint32(r)) & 63)
	}
}

// LineMask combines necessary conditions across all positive assertions,
// including lookbehind: the caller checks the entire line, not a suffix.
func (tree *RegexTree) LineMask() LiteralMask { return mandatoryMask(tree.root) }

func mandatoryMask(n *regexNode) (out LiteralMask) {
	switch n.t {
	case ntOne, ntOnerep, ntOneloop, ntOnelazy, ntMulti:
		if n.t != ntOne && n.t != ntMulti && n.m == 0 {
			return
		}
		literal := n.str
		if n.t != ntMulti {
			literal = []rune{n.ch}
		}
		var prev rune
		paired := false
		for _, r := range literal {
			// Case folding can change letters (including non-ASCII equivalents).
			// Only ASCII nonletters are invariant in an insensitive literal.
			if n.options&IgnoreCase != 0 && (uint32(r) >= 128 || 'a' <= (r|32) && (r|32) <= 'z') {
				paired = false
				continue
			}
			out.Add(prev, r, paired)
			prev, paired = r, true
		}
	case ntLoop, ntLazyloop:
		if n.m == 0 {
			return
		}
		fallthrough
	case ntCapture, ntGroup, ntGreedy, ntRequire, ntConcatenate, ntAlternate:
		for i, child := range n.children {
			m := mandatoryMask(child)
			if n.t == ntAlternate && i != 0 {
				out.chars[0] &= m.chars[0]
				out.chars[1] &= m.chars[1]
				out.pairs &= m.pairs
			} else {
				out.chars[0] |= m.chars[0]
				out.chars[1] |= m.chars[1]
				out.pairs |= m.pairs
			}
		}
	}
	return
}

// Possible never rejects a match just because a branch or optional term is absent.
func (m *LiteralMask) Possible(line *LiteralMask, q *Required) bool {
	if m.chars[0]&^line.chars[0]|m.chars[1]&^line.chars[1]|m.pairs&^line.pairs != 0 {
		return false
	}
	return q == nil || len(q.literals) == 1 || q.other || q.ascii[0]&line.chars[0]|q.ascii[1]&line.chars[1] != 0
}

// Literals is the set, for tests and dumps.
func (q *Required) Literals() []string {
	out := make([]string, len(q.literals))
	for i, literal := range q.literals {
		out[i] = string(literal)
	}
	return out
}

// Anywhere reports whether the literals come from lookbehinds and can occur anywhere in the
// text, for tests and dumps.
func (q *Required) Anywhere() bool { return q.anywhere }

// In reports whether one of the literals occurs in text at or after from, or anywhere in text
// when the literals come from lookbehinds.
func (q *Required) In(text []rune, from int) bool {
	if q.anywhere {
		from = 0
	}
	for i := from; i < len(text); i++ {
		r := text[i]
		if uint32(r) < utf8.RuneSelf {
			if q.ascii[r>>6]&(1<<(uint32(r)&63)) == 0 {
				continue
			}
		} else if !q.other {
			continue
		}
		for _, literal := range q.literals {
			if literal[0] == r && len(text)-i >= len(literal) && slices.Equal(text[i:i+len(literal)], literal) {
				return true
			}
		}
	}
	return false
}

// requiredOf is the Required of a tree, nil when the analysis finds no literal every match
// needs or the search runs right to left.
func requiredOf(tree *RegexTree) *Required {
	if tree.options&RightToLeft != 0 {
		return nil
	}
	literals, anywhere := required(tree.root, false), false
	if len(literals) == 0 {
		literals, anywhere = required(tree.root, true), true
	}
	if len(literals) == 0 {
		return nil
	}
	q := &Required{literals: literals, anywhere: anywhere}
	for _, literal := range literals {
		if r := literal[0]; uint32(r) < utf8.RuneSelf {
			q.ascii[r>>6] |= 1 << (uint32(r) & 63)
		} else {
			q.other = true
		}
	}
	return q
}

// required is a set of literals one of which every match of n contains, or nil when there is
// none to rely on. It is conservative: a node it does not understand requires nothing.
//
// A lookbehind reads text before the search start, so it counts only when behind is set and
// the caller checks the whole text. Its literals are in text order, as the parser writes them
// for right-to-left nodes too.
func required(n *regexNode, behind bool) [][]rune {
	if n.options&IgnoreCase != 0 || (!behind && n.options&RightToLeft != 0) {
		// Case-folded text can differ from the literal.
		return nil
	}
	switch n.t {
	case ntOne:
		return [][]rune{{n.ch}}
	case ntMulti:
		if len(n.str) == 0 {
			return nil
		}
		return [][]rune{n.str}
	case ntOnerep, ntOneloop, ntOnelazy:
		if n.m < 1 {
			return nil
		}
		count := min(n.m, maxRequiredLength)
		literal := make([]rune, count)
		for i := range literal {
			literal[i] = n.ch
		}
		return [][]rune{literal}
	case ntLoop, ntLazyloop:
		if n.m < 1 || len(n.children) == 0 {
			return nil
		}
		return required(n.children[0], behind)
	case ntCapture, ntGroup, ntGreedy, ntRequire:
		// A positive lookahead reads text at or after the match start, which is at or after
		// the search start.
		if len(n.children) == 0 {
			return nil
		}
		return required(n.children[0], behind)
	case ntConcatenate:
		var best [][]rune
		for _, child := range n.children {
			if set := required(child, behind); set != nil && (best == nil || moreSelective(set, best)) {
				best = set
			}
		}
		return best
	case ntAlternate:
		var union [][]rune
		for _, child := range n.children {
			set := required(child, behind)
			if set == nil {
				return nil
			}
			for _, literal := range set {
				if !slices.ContainsFunc(union, func(have []rune) bool { return slices.Equal(have, literal) }) {
					union = append(union, literal)
				}
			}
			if len(union) > maxRequiredLiterals {
				return nil
			}
		}
		return union
	}
	// Sets, anchors, back-references, negative lookarounds and conditionals require no
	// literal.
	return nil
}

// moreSelective reports whether a rules out more texts than b: its shortest literal is
// longer, or as long with fewer literals.
func moreSelective(a, b [][]rune) bool {
	shortest := func(set [][]rune) int {
		n := len(set[0])
		for _, literal := range set[1:] {
			n = min(n, len(literal))
		}
		return n
	}
	if sa, sb := shortest(a), shortest(b); sa != sb {
		return sa > sb
	}
	return len(a) < len(b)
}
