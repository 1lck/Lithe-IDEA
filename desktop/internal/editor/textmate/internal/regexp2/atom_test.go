package regexp2

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDirectScansAgreeWithVM(t *testing.T) {
	for _, tc := range []struct {
		pattern      string
		atom, prefix bool
	}{
		{`\w+`, true, false}, {`[abc]`, true, false}, {`\\`, true, false}, {`abc`, true, false}, {`世界`, true, false},
		{`([A-Za-z_$][\w$]*)\s*(\()`, false, true}, {`[ab][bc]*(?=x)`, false, true}, {`[ab][bc]*b`, false, true},
		{`([ab][bc]*)\1`, false, false}, {`([ab][bc]{0,2})x`, false, false}, {`(?>[ab][bc]*)b`, false, false},
		{`(?i)foo`, false, false}, {`(?i)[a-z]+`, false, false}, {`(ab)`, false, false}, {`[a-z]*`, false, false},
	} {
		fast := MustCompile(tc.pattern, Multiline)
		plain := MustCompile(tc.pattern, Multiline)
		plain.atom, plain.atomSet, plain.identifierFirst, plain.identifierRest = nil, nil, nil, nil
		if (fast.atomSet != nil || len(fast.atom) != 0) != tc.atom || (fast.identifierFirst != nil) != tc.prefix {
			t.Fatalf("unexpected execution path for %q", tc.pattern)
		}
		for _, s := range []string{"", `\aabc世界`, "abc def( a_bc9(\n", "bbcccx abbbabcaabbx", "世界你好ABC\n"} {
			input := []rune(s)
			for pos := 0; pos <= len(input); pos++ {
				want, matched, err := plain.FindRunesSpans(nil, input, pos)
				if err != nil {
					t.Fatal(err)
				}
				for before := pos; before <= len(input)+1; before++ {
					got, ok, end, err := fast.FindRunesSpansBefore(nil, input, pos, before)
					if err != nil || ok != (matched && want[0] < before) || ok && !slices.Equal(got, want) || !ok && (end < before || matched && end > want[0]) {
						t.Fatalf("%q in %q [%d,%d) got %v %v end %d err %v want %v", tc.pattern, s, pos, before, got, ok, end, err, want)
					}
				}
			}
		}
	}
}

func TestDirectScansHonorCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, pattern := range []string{`abc`, `\w+`, `[a-z][a-z]*!`} {
		re := MustCompile(pattern, Multiline)
		for _, n := range []int{1, 256, 257, 4096} {
			input := []rune(strings.Repeat("a", n))
			if _, _, _, err := re.FindRunesSpansBeforeContext(ctx, time.Time{}, nil, input, 0, n); err != context.Canceled {
				t.Fatalf("%q len %d: %v", pattern, n, err)
			}
			if _, _, _, err := re.FindRunesSpansBeforeContext(t.Context(), time.Unix(1, 0), nil, input, 0, n); err != context.DeadlineExceeded {
				t.Fatalf("%q len %d: %v", pattern, n, err)
			}
		}
	}
}
