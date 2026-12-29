package syntax

import "math"

// IdentifierPrefix recognizes a leading ([first][rest]*) or [first][rest]*.
// After a failed attempt, each start inside that run offers only a subset of
// the suffix positions already tried. A suffix that consults captures would
// invalidate that reasoning, as would an atomic or bounded prefix.
func (tree *RegexTree) IdentifierPrefix() (first, rest *CharSet) {
	if tree.options&RightToLeft != 0 || len(tree.root.children) != 1 {
		return nil, nil
	}
	n := tree.root.children[0]
	if n.t != ntConcatenate || len(n.children) < 2 {
		return nil, nil
	}
	parts := n.children
	if group := parts[0]; group.t == ntCapture && group.n == -1 && len(group.children) == 1 && group.children[0].t == ntConcatenate {
		parts = group.children[0].children
	}
	if len(parts) < 2 {
		return nil, nil
	}
	a, b := parts[0], parts[1]
	if a.t != ntSet || b.t != ntSetloop || b.m != 0 || b.n != math.MaxInt32 || (a.options|b.options)&(IgnoreCase|RightToLeft) != 0 || readsCapture(n) {
		return nil, nil
	}
	return a.set, b.set
}

func readsCapture(n *regexNode) bool {
	switch n.t {
	case ntRef, ntTestref, ntTestgroup:
		return true
	case ntCapture:
		if n.n != -1 {
			return true
		}
	}
	for _, c := range n.children {
		if readsCapture(c) {
			return true
		}
	}
	return false
}

// SingleAtom recognizes only a complete, capture-free, consuming expression.
// The caller can scan it directly without invoking the backtracking VM.
func (tree *RegexTree) SingleAtom() (literal []rune, set *CharSet, repeat bool) {
	n := tree.root
	if n.t != ntCapture || n.m != 0 || len(n.children) != 1 || tree.options&RightToLeft != 0 {
		return nil, nil, false
	}
	n = n.children[0]
	if n.options&(RightToLeft|IgnoreCase) != 0 {
		return nil, nil, false
	}
	switch n.t {
	case ntOne:
		return []rune{n.ch}, nil, false
	case ntMulti:
		if len(n.str) <= 16 {
			return n.str, nil, false
		}
	case ntSet:
		return nil, n.set, false
	case ntSetloop:
		if n.m == 1 && n.n == math.MaxInt32 {
			return nil, n.set, true
		}
	}
	return nil, nil, false
}
