package regexp2

import "testing"

func TestLineMaskMandatoryAssertions(t *testing.T) {
	for _, tc := range []struct{ pattern, absent, present string }{
		{`(?<=\.\()\w+(?=\))`, "func(foo)", "x.(foo)"},
		{`(?i)(<)(math)(?=\s|/?>)`, "math", "<MaTh>"},
		{`(?i)abc:xyz`, "abcXYZ", "ABC:xYz"},
		{`(?<=abc)(?:foo|bar)`, "foo", "abcbar"},
		{`(?=foo).*:(?!x)`, "food", "food:y"},
		{`(?:\[foo\]|\[bar\])`, "foo", "[bar]"},
		{`(?i)(?<!:)<\w+(?:=\w+)?`, "abc", "<猫"},
	} {
		re := MustCompile(tc.pattern, Multiline)
		for _, input := range []string{tc.absent, tc.present} {
			var mask LiteralMask
			var prev rune
			for i, r := range input {
				mask.Add(prev, r, i > 0)
				prev = r
			}
			m, err := re.FindStringMatch(input)
			if err != nil || (m != nil) != (input == tc.present) || re.Possible(&mask) != (m != nil) {
				t.Errorf("%s on %q: match=%v possible=%v error=%v", tc.pattern, input, m, re.Possible(&mask), err)
			}
		}
	}
}
