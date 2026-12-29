package textmate

import (
	"errors"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate/internal/regexp2"
)

func TestPatternCacheIndependentOfPreviouslyOpenedGrammars(t *testing.T) {
	for i := 0; i < 2; i++ {
		g := &Grammar{}
		p := newPattern(g, `x`)
		if re, slot := p.compiled(true, true); re == nil || slot != 1 {
			t.Fatalf("fresh grammar %d: first compiled pattern got slot %d, want 1", i, slot)
		}
	}
}

func TestPatternCacheCollisionPreservesEarlierWinner(t *testing.T) {
	g := &Grammar{}
	tz := g.NewTokenizer()
	a, b := newPattern(g, `(yz)`), newPattern(g, `(x)`)
	a.compiled(true, true)
	g.patternSlots.Store(maxSearchSlots)
	line := &text{runes: []rune("xyz\n"), stamp: stamps.Add(1)}
	first := tz.find(line, 0, a, true, true, 5)
	second := tz.find(line, 0, b, true, true, 5)
	if len(first) != 4 || len(second) != 4 || first[0] != 1 || first[3] != 3 || second[0] != 0 || second[3] != 1 || cap(tz.cache) > maxSearchSlots {
		t.Fatalf("colliding patterns: first=%v second=%v capacity=%d", first, second, cap(tz.cache))
	}
}

func TestFrozenStateSurvivesScratchReuse(t *testing.T) {
	tz := (&Grammar{}).NewTokenizer()
	root := &StateStack{depth: 1}
	tz.stamp = stamps.Add(1)
	end := root
	n := len(tz.frames) + 3
	for i := 1; i <= n; i++ {
		end = tz.push(end, i, i, 0, false, nil, nil)
	}
	end = tz.freeze(end)
	tz.stamp = stamps.Add(1)
	tz.freeze(tz.push(root, 999, 0, 0, false, nil, nil))
	for i := n; i > 0; i-- {
		if end == nil || end.rule != i {
			t.Fatalf("checkpoint lost rule %d after scratch reuse", i)
		}
		end = end.parent
	}
	if end != root {
		t.Fatal("previous immutable tail was not shared")
	}
}

func TestFrozenFramesRespectDynamicEnds(t *testing.T) {
	tz := (&Grammar{}).NewTokenizer()
	root := &StateStack{depth: 1}
	freeze := func(source string, captured bool) *StateStack {
		tz.stamp = stamps.Add(1)
		frame := tz.push(root, 1, 5, 7, captured, nil, nil)
		frame.hasEndRule, frame.endRule = true, source
		return tz.freeze(frame)
	}
	old := freeze("```", true)
	if next := freeze("```", true); next != old || next.anchorAt(tz.stamp) != -1 || next.enterAt(tz.stamp) != -1 {
		t.Fatal("identical continuation did not share an immutable frame or leaked line-local positions")
	}
	if freeze("~~~", true) == old || freeze("```", false) == old || old.endRule != "```" || !old.beginCapturedEOL {
		t.Fatal("dynamic end or EOL state leaked between snapshots")
	}
}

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
