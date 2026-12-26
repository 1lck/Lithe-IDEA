package term

import (
	"strings"
	"testing"
)

func TestLinkTokenAt(t *testing.T) {
	tests := []struct {
		name   string
		cols   int
		text   string
		pos    BufferPosition
		want   string
		wantOK bool
	}{
		{
			name:   "relative path with line and column",
			cols:   60,
			text:   "see src/main.go:12:4 ok",
			pos:    BufferPosition{Line: 0, Column: 6},
			want:   "src/main.go:12:4",
			wantOK: true,
		},
		{
			name:   "compiler trailing colon trimmed",
			cols:   60,
			text:   "src/main.go:12:4: undefined",
			pos:    BufferPosition{Line: 0, Column: 2},
			want:   "src/main.go:12:4",
			wantOK: true,
		},
		{
			name:   "wrapped in parens with trailing comma",
			cols:   60,
			text:   "(src/main.go:12:4),",
			pos:    BufferPosition{Line: 0, Column: 5},
			want:   "src/main.go:12:4",
			wantOK: true,
		},
		{
			name:   "click on trimmed trailing punctuation returns false",
			cols:   60,
			text:   "(src/main.go:12:4),",
			pos:    BufferPosition{Line: 0, Column: 17},
			wantOK: false,
		},
		{
			name:   "click on trimmed opening paren returns false",
			cols:   60,
			text:   "(src/main.go:12:4),",
			pos:    BufferPosition{Line: 0, Column: 0},
			wantOK: false,
		},
		{
			name:   "balanced inner parens preserved",
			cols:   60,
			text:   "src/(group)/page.tsx:12:",
			pos:    BufferPosition{Line: 0, Column: 7},
			want:   "src/(group)/page.tsx:12",
			wantOK: true,
		},
		{
			name:   "unbalanced outer delimiters stripped without stripping inner balanced ones",
			cols:   60,
			text:   "(foo(1).txt:5",
			pos:    BufferPosition{Line: 0, Column: 4},
			want:   "foo(1).txt:5",
			wantOK: true,
		},
		{
			name:   "outer non-matching pair preserved",
			cols:   60,
			text:   "(a)+(b)",
			pos:    BufferPosition{Line: 0, Column: 1},
			want:   "(a)+(b)",
			wantOK: true,
		},
		{
			name:   "quoted path",
			cols:   60,
			text:   `"src/app.go:5"`,
			pos:    BufferPosition{Line: 0, Column: 3},
			want:   "src/app.go:5",
			wantOK: true,
		},
		{
			name:   "file URI",
			cols:   80,
			text:   "open file:///Users/me/My%20Project/a.rs:9",
			pos:    BufferPosition{Line: 0, Column: 12},
			want:   "file:///Users/me/My%20Project/a.rs:9",
			wantOK: true,
		},
		{
			name:   "tilde path",
			cols:   60,
			text:   "~/notes/todo.md:2",
			pos:    BufferPosition{Line: 0, Column: 0},
			want:   "~/notes/todo.md:2",
			wantOK: true,
		},
		{
			name:   "windows path keeps backslashes",
			cols:   60,
			text:   `C:\work\src\main.rs:10:2:`,
			pos:    BufferPosition{Line: 0, Column: 5},
			want:   `C:\work\src\main.rs:10:2`,
			wantOK: true,
		},
		{
			name:   "windows UNC path",
			cols:   60,
			text:   `\\srv\share\f.txt`,
			pos:    BufferPosition{Line: 0, Column: 4},
			want:   `\\srv\share\f.txt`,
			wantOK: true,
		},
		{
			name:   "dot and double-dot preserved",
			cols:   20,
			text:   ". ..",
			pos:    BufferPosition{Line: 0, Column: 2},
			want:   "..",
			wantOK: true,
		},
		{
			name:   "soft wrapped across rows",
			cols:   12,
			text:   "ab src/very/long/file.go:42:3 cd",
			pos:    BufferPosition{Line: 1, Column: 3},
			want:   "src/very/long/file.go:42:3",
			wantOK: true,
		},
		{
			name:   "wide CJK and combining marks",
			cols:   40,
			text:   "看：src/e\u0301/你.go:8，后",
			pos:    BufferPosition{Line: 0, Column: 10},
			want:   "src/e\u0301/你.go:8",
			wantOK: true,
		},
		{
			name:   "click on whitespace returns false",
			cols:   40,
			text:   "one two",
			pos:    BufferPosition{Line: 0, Column: 3},
			wantOK: false,
		},
		{
			name:   "out of range returns false",
			cols:   20,
			text:   "src/a.go",
			pos:    BufferPosition{Line: 5, Column: 0},
			wantOK: false,
		},
		{
			name:   "oversized token rejected",
			cols:   80,
			text:   strings.Repeat("a", maxLinkTokenBytes+1),
			pos:    BufferPosition{Line: 0, Column: 0},
			wantOK: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows := (len(tc.text)+tc.cols-1)/tc.cols + 2
			terminal := New(tc.cols, rows, 8)
			terminal.Write([]byte(tc.text))
			got, ok := terminal.LinkTokenAt(tc.pos)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("LinkTokenAt(%+v) = (%q, %v), want (%q, %v)", tc.pos, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
