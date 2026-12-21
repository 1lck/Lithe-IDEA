package localshell

import (
	"slices"
	"testing"
)

func TestApplyTerminalEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name            string
		base            []string
		unset           []string
		overrides       []string
		caseInsensitive bool
		want            []string
	}{
		{
			name: "unix replaces inherited defaults",
			base: []string{"PATH=/bin", "TERM=vt100", "COLORTERM=24bit"},
			want: []string{"PATH=/bin", "TERM=xterm-256color", "COLORTERM=truecolor"},
		},
		{
			name:  "unix unset is case sensitive",
			base:  []string{"PATH=/bin", "TERM=vt100"},
			unset: []string{"term"},
			want:  []string{"PATH=/bin", "TERM=xterm-256color", "COLORTERM=truecolor"},
		},
		{
			name:      "unix unset removes defaults and env still wins",
			base:      []string{"PATH=/bin", "TERM=vt100", "COLORTERM=24bit"},
			unset:     []string{"TERM", "COLORTERM"},
			overrides: []string{"TERM=dumb"},
			want:      []string{"PATH=/bin", "TERM=dumb"},
		},
		{
			name:            "windows unset is case insensitive",
			base:            []string{"Path=C:\\Windows", "term=vt100", "ColorTerm=24bit"},
			unset:           []string{"TERM", "colorterm"},
			caseInsensitive: true,
			want:            []string{"Path=C:\\Windows"},
		},
		{
			name:            "windows replaces twins and honors override after unset",
			base:            []string{"PROMPT=$P$G", "term=vt100"},
			unset:           []string{"TERM"},
			overrides:       []string{"prompt=custom>", "term=dumb"},
			caseInsensitive: true,
			want:            []string{"COLORTERM=truecolor", "prompt=custom>", "term=dumb"},
		},
		{
			name:            "windows preserves drive cwd entries",
			base:            []string{"=C:=C:\\work"},
			unset:           []string{"TERM"},
			caseInsensitive: true,
			want:            []string{"=C:=C:\\work", "COLORTERM=truecolor"},
		},
		{
			name:            "windows override replaces default without unset",
			base:            []string{"Path=C:\\Windows"},
			overrides:       []string{"term=dumb", "COLORTERM="},
			caseInsensitive: true,
			want:            []string{"Path=C:\\Windows", "term=dumb", "COLORTERM="},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := slices.Clone(tc.base)
			got := applyTerminalEnvironment(tc.base, tc.unset, tc.overrides, tc.caseInsensitive)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if !slices.Equal(tc.base, original) {
				t.Fatalf("base mutated: got %q, want %q", tc.base, original)
			}
		})
	}
}
