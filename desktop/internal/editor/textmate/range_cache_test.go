package textmate

import "testing"

func TestBoundedNoMatchDoesNotHideLaterMatch(t *testing.T) {
	g := testGrammar(t, "source.toml")
	tokenizer := g.NewTokenizer()
	p := newPattern(g, `x(?=yz)`)
	line := &text{runes: []rune("abxyz\n"), stamp: stamps.Add(1)}
	if got := tokenizer.find(line, 0, p, true, true, 1); got != nil {
		t.Fatalf("match past bound: %v", got)
	}
	if got := tokenizer.find(line, 0, p, true, true, 4); len(got) < 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("wider search lost the match and its lookahead: %v", got)
	}
}
