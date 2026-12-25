package prompt

import (
	"regexp"
	"strings"
)

// reHcOpen matches `<hc>` or `<hc from="t6k">` inter-agent notes echoed into a
// pane's scrollback so their contents (such as another agent's "Esc to cancel"
// footer) are never misparsed as an active prompt in this pane.
var reHcOpen = regexp.MustCompile(`<hc(\s[^>]*)?>`)

// blankHcNotes blanks rows inside `<hc>...</hc>` blocks while preserving row count.
func blankHcNotes(lines []string) []string {
	var out []string
	in := false
	for i, l := range lines {
		blank := false
		if in {
			if isRule(trimFrame(l)) {
				in = false
			} else {
				blank = true
				in = !strings.Contains(l, "</hc>")
			}
		} else if loc := reHcOpen.FindStringIndex(l); loc != nil {
			blank = true
			in = !strings.Contains(l[loc[1]:], "</hc>")
		}
		if blank {
			if out == nil {
				out = append([]string(nil), lines...)
			}
			out[i] = ""
		}
	}
	if out == nil {
		return lines
	}
	return out
}
