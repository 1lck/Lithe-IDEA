package regexp2

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate/internal/regexp2/syntax"
)

func TestAnchoredStartCandidates(t *testing.T) {
	for _, c := range []struct {
		pattern, input string
		anchor         syntax.AnchorLoc
		start, want    int
	}{
		{`(?:(?<=\.)\b\w+|\b\w+)`, "identifier.next", syntax.AnchorBoundary, 2, 11},
		{`(^|\G)[xy]`, "aax\ny", syntax.AnchorBolOrStart, 1, 4},
		{`(\G|^)[xy]`, "aax\ny", syntax.AnchorBolOrStart, 2, 2},
		{`^foo`, "afoo\nfoo", syntax.AnchorBol, 0, 5},
		{`\bfoo`, "afoo foo", syntax.AnchorBoundary, 0, 5},
	} {
		re := MustCompile(c.pattern, Multiline)
		if re.code.Anchors != c.anchor {
			t.Fatalf("%q: got %v, want %v", c.pattern, re.code.Anchors, c.anchor)
		}
		text := []rune(c.input)
		r := runner{code: re.code, runtext: text, runtextend: len(text), runtextpos: c.start, runtextstart: c.start}
		if ok, err := r.findStart(len(text)); err != nil || !ok || r.runtextpos != c.want {
			t.Errorf("%q from %d: candidate %d, %v, %v; want %d", c.pattern, c.start, r.runtextpos, ok, err, c.want)
		}
	}
}

func TestAnchoredStartSpans(t *testing.T) {
	for _, pattern := range []string{
		`(?:(?<=\.)\b(\w+)|\b(\w+))`, `\b`, `\b(\W+)`, `\bfoo(\w*)`,
		`(^|\G)([fx]\w*)`, `((?:^|\G)|(?!)|^)(.*)`, `(^|\G)`, `^foo(.*)`,
		`(^|\G|x)(\w*)`, `(\bfoo|oo)`, `(\bfoo|\Boo)`,
	} {
		for _, opts := range []RegexOptions{Multiline, Multiline | IgnoreCase | ECMAScript} {
			re := MustCompile(pattern, opts)
			plain := MustCompile(pattern, opts)
			plain.code.FcPrefix, plain.code.BmPrefix, plain.code.Anchors, plain.code.Required = nil, nil, 0, nil
			for _, input := range []string{"", "afoo.foo x", "aFoo\r\nFOO\nx\n", "你_x\u0301\u200dfoo.☃x"} {
				text := []rune(input)
				for start := 0; start <= len(text); start++ {
					want, matched, err := plain.FindRunesSpans(nil, text, start)
					if err != nil {
						t.Fatal(err)
					}
					for before := start; before <= len(text)+1; before++ {
						got, ok, end, err := re.FindRunesSpansBefore(nil, text, start, before)
						if err != nil || ok != (matched && want[0] < before) || ok && !slices.Equal(got, want) || !ok && (end < before || matched && end > want[0]) {
							t.Fatalf("%q (%v) in %q [%d,%d): got %v, %v, end %d, %v; plain %v, %v", pattern, opts, input, start, before, got, ok, end, err, want, matched)
						}
					}
				}
			}
		}
	}
}

type cancelDuringSkip struct {
	context.Context
	cancel context.CancelFunc
}

func (c *cancelDuringSkip) Err() error {
	err := c.Context.Err()
	c.cancel()
	return err
}

func TestAnchoredStartCancellation(t *testing.T) {
	text := []rune(strings.Repeat("a", 1024))
	for _, pattern := range []string{`\b\w+`, `(^|\G)[xy]`} {
		re := MustCompile(pattern, Multiline)
		ctx, cancel := context.WithCancel(context.Background())
		_, _, _, err := re.FindRunesSpansBeforeContext(&cancelDuringSkip{ctx, cancel}, time.Time{}, nil, text, 1, len(text))
		cancel()
		if err != context.Canceled {
			t.Errorf("%q: got %v, want cancellation during skip", pattern, err)
		}
	}
}
