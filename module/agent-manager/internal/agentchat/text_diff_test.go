package agentchat

import (
	"fmt"
	"strings"
	"testing"
)

// unified writes a comparison as git diff does, with the numbers of both sides.
func unified(file DiffFile) string {
	var out strings.Builder
	number := func(line *int) string {
		if line == nil {
			return "-"
		}
		return fmt.Sprint(*line)
	}
	for _, line := range file.Lines {
		sign := map[string]string{"context": " ", "removed": "-", "added": "+"}[line.LineType]
		fmt.Fprintf(&out, "%s%s|%s,%s\n", sign, line.Content, number(line.OldLine), number(line.NewLine))
	}
	return out.String()
}

func TestCompareTexts(t *testing.T) {
	for _, test := range []struct{ name, before, after, want string }{
		{"a changed line", "a\nb\nc\n", "a\nB\nc\n", " a|1,1\n-b|2,-\n+B|-,2\n c|3,3\n"},
		{"a new file", "", "a\n\n", "+a|-,1\n+|-,2\n"},
		{"an emptied file", "a\nb", "", "-a|1,-\n-b|2,-\n"},
		{"only the line ends", "a\r\nb\rc", "a\nb\nc\n", " a|1,1\n b|2,2\n c|3,3\n"},
		{"repeated lines", "x\nx\ny\n", "x\ny\ny\n", " x|1,1\n-x|2,-\n+y|-,2\n y|3,3\n"},
		// The unique lines hold together, where the fewest changes would tear on the braces.
		{"a function added before another", "func b() {\n}\n", "func a() {\n}\n\nfunc b() {\n}\n",
			"+func a() {|-,1\n+}|-,2\n+|-,3\n func b() {|1,4\n }|2,5\n"},
		{"unique lines that swap", "one\ntwo\nthree\n", "three\none\ntwo\n", "+three|-,1\n one|1,2\n two|2,3\n-three|3,-\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := compareTexts(test.before, test.after)
			if unified(got) != test.want {
				t.Fatalf("compared as\n%swant\n%s", unified(got), test.want)
			}
			if added, removed := strings.Count("\n"+test.want, "\n+"), strings.Count("\n"+test.want, "\n-"); got.Additions != added || got.Deletions != removed {
				t.Fatalf("counted +%d -%d, want +%d -%d", got.Additions, got.Deletions, added, removed)
			}
		})
	}
}

// Two long texts without a line unique to both are not aligned line by line.
func TestCompareTextsBoundsItsWork(t *testing.T) {
	got := compareTexts(strings.Repeat("a\nb\n", 3000), strings.Repeat("b\nc\n", 3000))
	if got.Deletions != 6000 || got.Additions != 6000 {
		t.Fatalf("counted +%d -%d, want both texts whole", got.Additions, got.Deletions)
	}
}
