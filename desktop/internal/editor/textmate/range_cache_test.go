package textmate

import (
	"errors"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate/internal/regexp2"
)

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

func TestBacktrackLimitDoesNotInterruptOtherPatterns(t *testing.T) {
	g := testGrammar(t, "source.toml")
	tokenizer := g.NewTokenizer()
	capped := newPattern(g, `(a+)+b|!`)
	re, slot := capped.compiled(true, true)
	re.BacktrackLimit = 8
	line := &text{runes: []rune("aaaaaaaaaaaaaaaa! # comment\n"), stamp: stamps.Add(1)}
	if _, _, _, err := re.FindRunesSpansBeforeContext(t.Context(), time.Time{}, nil, line.runes, 0, len(line.runes)+1); !errors.Is(err, regexp2.ErrBacktrackLimit) {
		t.Fatalf("fixture did not reach the pattern limit: %v", err)
	}
	comment := newPattern(g, `#.*`)
	rule, match := tokenizer.search(line, 0, true, true, []entry{{rule: 1, pat: capped}, {rule: 2, pat: comment}}, entry{}, false)
	if tokenizer.interrupted || rule != 2 || len(match) < 2 || match[0] != 18 {
		t.Fatalf("capped rule stopped the later comment: interrupted=%v rule=%d match=%v", tokenizer.interrupted, rule, match)
	}
	if tokenizer.cache[slot].stamp == line.stamp {
		t.Fatal("incomplete pattern search was cached as a proven result")
	}
	// The same text must be searched again once the pattern has enough budget.
	re.BacktrackLimit = backtrackLimit
	if match := tokenizer.find(line, 0, capped, true, true, len(line.runes)+1); len(match) < 2 || match[0] != 16 || match[1] != 17 {
		t.Fatalf("incomplete search hid a later successful retry: %v", match)
	}
}
