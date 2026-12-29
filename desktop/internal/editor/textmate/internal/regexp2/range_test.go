package regexp2

import (
	"slices"
	"testing"
)

func TestBoundedSearchPreservesMatchContext(t *testing.T) {
	patterns := []string{
		`x(?=yz)`, `(?<=ab)x`, `x(yz)`, `^.*xyz$`, `x\b`,
		`\Gx|yz`, `(?:ab)*x`, `(x)?y`, `(?=y)`, `z$`,
	}
	inputs := []string{"abxyz", "xyz xyz", "", "x\nyz", "你好xyz"}
	for _, pattern := range patterns {
		re := MustCompile(pattern, Multiline)
		for _, input := range inputs {
			runes := []rune(input)
			for start := 0; start <= len(runes); start++ {
				want, matched, err := re.FindRunesSpans(nil, runes, start)
				if err != nil {
					t.Fatal(err)
				}
				for before := start; before <= len(runes)+1; before++ {
					got, ok, _, err := re.FindRunesSpansBefore(nil, runes, start, before)
					wantOK := matched && want[0] < before
					if err != nil || ok != wantOK || ok && !slices.Equal(got, want) {
						t.Fatalf("%q in %q [%d,%d): got %v, %v, %v; full match %v, %v", pattern, input, start, before, got, ok, err, want, matched)
					}
				}
			}
		}
	}
}
