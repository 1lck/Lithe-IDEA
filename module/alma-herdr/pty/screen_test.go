package pty

import (
	"strings"
	"testing"
)

func TestScreenBasicAndCursorMovement(t *testing.T) {
	sc := NewScreen(40, 10)
	sc.WriteString("Hello, world!\r\nSecond line")
	snap := sc.Snapshot()

	if snap.Lines[0] != "Hello, world!" {
		t.Fatalf("row 0 = %q, want %q", snap.Lines[0], "Hello, world!")
	}
	if snap.Lines[1] != "Second line" {
		t.Fatalf("row 1 = %q, want %q", snap.Lines[1], "Second line")
	}
	if snap.CursorRow != 1 || snap.CursorCol != 11 {
		t.Fatalf("cursor = (%d,%d), want (1,11)", snap.CursorRow, snap.CursorCol)
	}

	// Move cursor to row 1 col 8 and overwrite "world" -> "herdr"
	sc.WriteString("\x1b[1;8Hherdr\x1b[K")
	snap = sc.Snapshot()
	if snap.Lines[0] != "Hello, herdr" {
		t.Fatalf("row 0 after CUP+EL = %q, want %q", snap.Lines[0], "Hello, herdr")
	}
}

func TestScreenSGRDimAndColorsPreserved(t *testing.T) {
	sc := NewScreen(60, 5)
	sc.WriteString("❯ \x1b[2mrun go test ./...\x1b[0m\r\n")
	sc.WriteString("\x1b[1;38;2;191;146;124mBlocked\x1b[0m")

	snap := sc.Snapshot()
	if snap.Lines[0] != "❯ run go test ./..." {
		t.Fatalf("plain row 0 = %q", snap.Lines[0])
	}
	if !strings.Contains(snap.ANSILines[0], "\x1b[2mrun go test ./...\x1b[0m") {
		t.Fatalf("ansi row 0 = %q, want dim SGR preserved", snap.ANSILines[0])
	}
	c := snap.Grid[1][0]
	if c.Rune != 'B' || !c.Style.Bold || c.Style.Fg.Kind != ColorRGB || c.Style.Fg.R != 191 || c.Style.Fg.G != 146 || c.Style.Fg.B != 124 {
		t.Fatalf("cell (1,0) = %+v, want bold RGB(191,146,124)", c)
	}
}

func TestScreenAltBufferAndOSC(t *testing.T) {
	sc := NewScreen(40, 6)
	sc.WriteString("\x1b]2;Claude Code — repo\x07")
	sc.WriteString("primary line")
	if sc.Title() != "Claude Code — repo" {
		t.Fatalf("title = %q, want %q", sc.Title(), "Claude Code — repo")
	}

	// Enter alt screen
	sc.WriteString("\x1b[?1049h\x1b[?25l\x1b[?2004h\x1b[?1h")
	sc.WriteString("\x1b[1;1Halt screen content")
	snap := sc.Snapshot()
	if !snap.AltScreen || snap.CursorVisible {
		t.Fatalf("alt=%v visible=%v", snap.AltScreen, snap.CursorVisible)
	}
	if !sc.BracketedPaste() || !sc.AppCursorKeys() {
		t.Fatalf("bracketed=%v appCursor=%v", sc.BracketedPaste(), sc.AppCursorKeys())
	}
	if snap.Lines[0] != "alt screen content" {
		t.Fatalf("alt row 0 = %q", snap.Lines[0])
	}

	// Leave alt screen: primary content restored
	sc.WriteString("\x1b[?1049l\x1b[?25h")
	snap = sc.Snapshot()
	if snap.AltScreen || !snap.CursorVisible {
		t.Fatalf("after exit alt=%v visible=%v", snap.AltScreen, snap.CursorVisible)
	}
	if snap.Lines[0] != "primary line" {
		t.Fatalf("primary row 0 = %q, want %q", snap.Lines[0], "primary line")
	}
}

func TestScreenWideCharsAndSplitUTF8(t *testing.T) {
	sc := NewScreen(10, 4)
	// Feed a 3-byte CJK rune split across multiple Write calls.
	s := "中文测试"
	raw := []byte(s)
	for i := 0; i < len(raw); i++ {
		_, _ = sc.Write(raw[i : i+1])
	}
	snap := sc.Snapshot()
	if snap.Lines[0] != "中文测试" {
		t.Fatalf("row 0 = %q, want %q", snap.Lines[0], "中文测试")
	}
	if snap.Grid[0][0].Width != 2 || !snap.Grid[0][1].Continuation {
		t.Fatalf("wide cell metadata invalid: %+v %+v", snap.Grid[0][0], snap.Grid[0][1])
	}
}

func TestScreenScrollAndResize(t *testing.T) {
	sc := NewScreen(20, 4)
	sc.WriteString("line1\r\nline2\r\nline3\r\nline4\r\nline5")
	snap := sc.Snapshot()
	want := []string{"line2", "line3", "line4", "line5"}
	for i, w := range want {
		if snap.Lines[i] != w {
			t.Fatalf("row %d = %q, want %q", i, snap.Lines[i], w)
		}
	}

	sc.Resize(30, 6)
	snap = sc.Snapshot()
	if snap.Cols != 30 || snap.Rows != 6 {
		t.Fatalf("resized dims = %dx%d, want 30x6", snap.Cols, snap.Rows)
	}
	if snap.Lines[0] != "line2" || snap.Lines[3] != "line5" {
		t.Fatalf("content lost on resize: %v", snap.Lines)
	}
}

func TestScreenAnswersQueries(t *testing.T) {
	sc := NewScreen(20, 4)
	sc.WriteString("ab\r\ncd")
	if got := sc.TakeReplies(); got != nil {
		t.Fatalf("unasked reply %q", got)
	}
	for ask, want := range map[string]string{
		"\x1b[6n":         "\x1b[2;3R",
		"\x1b[c":          "\x1b[?62;22c",
		"\x1b]11;?\x1b\\": "\x1b]11;rgb:1b1b/1c1c/2020\x1b\\",
		"\x1b]10;?\x07":   "\x1b]10;rgb:e4e4/e4e4/eaea\x1b\\",
		"\x1b]11;#fff\a":  "",
		"\x1b[?2004h":     "",
	} {
		sc.WriteString(ask)
		if got := string(sc.TakeReplies()); got != want {
			t.Errorf("asked %q: got %q, want %q", ask, got, want)
		}
	}
	if got := sc.PlainText(); !strings.HasPrefix(got, "ab\ncd") {
		t.Errorf("a query changed the screen: %q", got)
	}
}
