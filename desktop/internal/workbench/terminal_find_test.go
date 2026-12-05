package workbench

import (
	"strings"
	"testing"
)

// Find matches within a line, so a selection across a line break is no query; a long one
// is cut to the field's limit; trailing blanks are dropped.
func TestTerminalFindQueryFromASelection(t *testing.T) {
	long := strings.Repeat("界", terminalFindMaxQuery+10)
	tests := []struct {
		name, selected, want string
	}{
		{"word", "needle", "needle"},
		{"trailing blanks", "needle \t ", "needle"},
		{"two lines", "one\ntwo", ""},
		{"carriage return", "one\rtwo", ""},
		{"empty", "", ""},
		{"long", long, strings.Repeat("界", terminalFindMaxQuery)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := terminalFindQuery(test.selected); got != test.want {
				t.Fatalf("query %q, want %q", got, test.want)
			}
		})
	}
}
