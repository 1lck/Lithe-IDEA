package term

import (
	"strconv"
	"strings"
	"testing"
)

func TestInputMoveAcrossPastedNewlinesAndSoftWrap(t *testing.T) {
	screen := promptTerminal(12, "\x1b[?2004h")
	screen.BeginMultilineInput()
	screen.Write([]byte("curl url \\\r\n  -H 'long header'\r\n  -b 你好"))

	for _, tc := range []struct {
		position Position
		want     int
	}{
		{Position{Row: 0, Column: 7}, -32},
		{Position{Row: 0, Column: 11}, -28},
		{Position{Row: 1, Column: 2}, -24},
		{Position{Row: 2, Column: 3}, -11},
		{Position{Row: 3, Column: 6}, -2},
	} {
		if got, ok := screen.InputMove(tc.position); !ok || got != tc.want {
			t.Errorf("click %+v: got %d, %v; want %d, true", tc.position, got, ok, tc.want)
		}
	}

	screen.Write([]byte("\x1b[1;8H")) // The shell moved the cursor back to the URL.
	if got, ok := screen.InputMove(Position{Row: 3, Column: 5}); !ok || got != 30 {
		t.Errorf("move forward across newlines: got %d, %v; want 30, true", got, ok)
	}
	if _, ok := screen.InputMove(Position{Row: 4, Column: 0}); ok {
		t.Error("moved below the editable input")
	}
	screen.Write([]byte("\x1b[?2004l\x1b[?2004h"))
	if _, ok := screen.InputMove(Position{Row: 3, Column: 5}); ok {
		t.Error("reused the old edit buffer after the shell left bracketed paste mode")
	}
}

func TestInputMoveIgnoresRightPromptAcrossPastedNewline(t *testing.T) {
	screen := promptTerminal(24, "\x1b[16CRIGHT\x1b[21D\x1b[?2004h")
	screen.BeginMultilineInput()
	screen.Write([]byte("echo \\\r\n  arg"))
	if got, ok := screen.InputMove(Position{Row: 0, Column: 6}); !ok || got != -8 {
		t.Errorf("move across right prompt row: got %d, %v; want -8, true", got, ok)
	}
	if got, ok := screen.InputMove(Position{Row: 0, Column: 14}); !ok || got != -6 {
		t.Errorf("click past the end of the first row: got %d, %v; want -6, true", got, ok)
	}
}

func TestInputMoveSkipsPaddingBeforeWideCharacterWrap(t *testing.T) {
	screen := promptTerminal(7, "\x1b[?2004h")
	screen.BeginMultilineInput()
	screen.Write([]byte("abcd你z\r\nnext"))
	if got, ok := screen.InputMove(Position{Row: 0, Column: 2}); !ok || got != -11 {
		t.Errorf("move across wide character wrap: got %d, %v; want -11, true", got, ok)
	}
}

// zshEcho renders an edit buffer the way zsh's line editor repaints it after a
// bracketed paste: rows end in CR CR LF, an empty row writes no character, and
// a leading indent is crossed with cursor-right instead of written spaces, so
// the cells it skips stay unwritten.
func zshEcho(lines []string) string {
	var out string
	for i, l := range lines {
		if i > 0 {
			out += "\r\r\n"
		}
		indent := 0
		for indent < len(l) && l[indent] == ' ' {
			indent++
		}
		for range indent {
			out += "\x1b[C"
		}
		if l[indent:] != "" {
			out += l[indent:] + "\x1b[K"
		} else {
			out += "\x1b[K"
		}
	}
	return out
}

// bufferOffset is the index into the joined edit buffer of the character a
// click on (row, column) lands on, clamped to the end of that buffer line. The
// prompt occupies the first row's leading columns.
func bufferOffset(lines []string, prompt, row, column int) (offset int, ok bool) {
	if row < 0 || row >= len(lines) {
		return 0, false
	}
	if row == 0 {
		if column < prompt {
			return 0, false
		}
		column -= prompt
	}
	for _, l := range lines[:row] {
		offset += len(l) + 1
	}
	return offset + min(column, len(lines[row])), true
}

func TestInputMoveMatchesTheEditBufferOfARecalledHistoryEntry(t *testing.T) {
	const prompt = 2
	lines := []string{
		"curl 'https://example.com/api/v1/test' \\",
		"  -H 'Content-Type: application/json' \\",
		"  -b 'sessionid=xxxxxx; path=/'",
	}
	// The line editor repaints a recalled entry across rows without another
	// bracketed paste: zsh joins rows with CR CR LF, bash with CR LF CR.
	for _, tc := range []struct {
		name string
		echo string
	}{
		{"zsh", zshEcho(lines)},
		{"bash", strings.Join(lines, "\r\n\r")},
	} {
		screen := promptTerminal(60, "\x1b[?2004h")
		screen.Write([]byte(tc.echo))
		cursor, _ := bufferOffset(lines, prompt, len(lines)-1, len(lines[len(lines)-1]))
		for r := 0; r < len(lines)+1; r++ {
			for c := 0; c < 30; c++ {
				want, inside := bufferOffset(lines, prompt, r, c)
				got, ok := screen.InputMove(Position{Row: r, Column: c})
				if !inside {
					if ok {
						t.Errorf("%s: click (%d,%d) outside the buffer moved %d", tc.name, r, c, got)
					}
					continue
				}
				if !ok || got != want-cursor {
					t.Errorf("%s: click (%d,%d) = %d, %v; want %d", tc.name, r, c, got, ok, want-cursor)
				}
			}
		}
		// Editing from a row above the last still reaches the rows below it.
		screen.Write([]byte("\x1b[1;" + strconv.Itoa(prompt+1) + "H"))
		if got, ok := screen.InputMove(Position{Row: 1, Column: 2}); !ok || got != len(lines[0])+1+2 {
			t.Errorf("%s: click on a later row after moving up = %d, %v; want %d", tc.name, got, ok, len(lines[0])+1+2)
		}
	}
}

func TestInputMoveIgnoresCompletionRowsBelowTheInput(t *testing.T) {
	screen := promptTerminal(40, "\x1b[?2004hecho /tmp/alp")
	// zsh prints the completion list below the input, then brings the cursor
	// back up to the line being edited.
	screen.Write([]byte("\r\r\n\x1b[Jalpha  alpine  alps\x1b[A\x1b[0m\r\x1b[2Cecho /tmp/alp\x1b[K"))
	if _, ok := screen.InputMove(Position{Row: 1, Column: 2}); ok {
		t.Error("moved onto a completion list row below the input")
	}
}

func TestInputMoveRefusesRowsTheShellDeleted(t *testing.T) {
	screen := promptTerminal(60, "\x1b[?2004h")
	screen.BeginMultilineInput()
	screen.Write([]byte(zshEcho([]string{"a", "b", "ccc"})))
	if _, ok := screen.InputMove(Position{Row: 2, Column: 1}); !ok {
		t.Fatal("the last row of the pasted input was not reachable")
	}
	// Delete the last row: the shell erases it and goes back to the end of the
	// row above. Nothing is left to click on there, and a cursor key sent for
	// it would be a key the shell cannot honour.
	screen.Write([]byte("\r\x1b[K\x1b[A\x1b[1C"))
	if _, ok := screen.InputMove(Position{Row: 2, Column: 1}); ok {
		t.Error("a click on the row the shell deleted moved the cursor")
	}
	if got, ok := screen.InputMove(Position{Row: 0, Column: 2}); !ok || got != -3 {
		t.Errorf("click on the first row after the delete = %d, %v; want -3, true", got, ok)
	}
	// Typing a new line brings the row back.
	screen.Write([]byte("\r\r\nz"))
	if got, ok := screen.InputMove(Position{Row: 2, Column: 0}); !ok || got != -1 {
		t.Errorf("click on the re-created row = %d, %v; want -1, true", got, ok)
	}
}
