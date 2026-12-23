package term

import (
	"strings"
	"testing"
)

// writeSplit feeds data one byte at a time, so every sequence also exercises
// the state that has to survive between writes.
func writeSplit(t *testing.T, terminal *Terminal, data string) {
	t.Helper()
	for index := 0; index < len(data); index++ {
		terminal.Write([]byte{data[index]})
	}
}

// TestC1ControlsRunAsSevenBitForms feeds each C1 control that has a seven-bit
// form, written as UTF-8 as a prompt writes it, and checks it runs like that
// form instead of printing a character: a control character that reaches the
// screen takes a cell the shell did not count, which moves the cursor off the
// prompt the shell drew (issue #2067).
func TestC1ControlsRunAsSevenBitForms(t *testing.T) {
	for _, test := range []struct {
		name  string
		eight string // the C1 control, UTF-8 encoded
		seven string // the form it must run as
		body  string // what follows, completing the sequence
	}{
		{"CSI", "\u009b", "\x1b[", "31m"},
		{"OSC", "\u009d", "\x1b]", "0;a title\x07"},
		{"DCS", "\u0090", "\x1bP", "1$r0m\x1b\\"},
		{"APC", "\u009f", "\x1b_", "Gf=100;AAAA\x1b\\"},
		{"NEL", "\u0085", "\x1bE", ""},
		{"IND", "\u0084", "\x1bD", ""},
		{"RI", "\u008d", "\x1bM", ""},
		{"HTS", "\u0088", "\x1bH", ""},
		{"SOS", "\u0098", "\x1bX", "payload\x1b\\"},
		{"PM", "\u009e", "\x1b^", "payload\x1b\\"},
	} {
		t.Run(test.name, func(t *testing.T) {
			eight := New(20, 4, 10)
			eight.Write([]byte("a" + test.eight + test.body + "b"))
			seven := New(20, 4, 10)
			seven.Write([]byte("a" + test.seven + test.body + "b"))
			if got, want := eight.Cursor(), seven.Cursor(); got.X != want.X || got.Y != want.Y {
				t.Errorf("cursor at (%d,%d), the seven-bit form puts it at (%d,%d)", got.X, got.Y, want.X, want.Y)
			}
			for row := 0; row < 4; row++ {
				if got, want := eight.RowText(row), seven.RowText(row); got != want {
					t.Errorf("row %d is %q, the seven-bit form writes %q", row, got, want)
				}
			}
			if got, want := eight.Title(), seven.Title(); got != want {
				t.Errorf("title is %q, the seven-bit form sets %q", got, want)
			}
		})
	}
}

// TestC1ControlsSplitAcrossWrites checks the C1 code point is still recognized
// when its two UTF-8 bytes arrive in separate writes, or one byte at a time.
func TestC1ControlsSplitAcrossWrites(t *testing.T) {
	const sequence = "a\u009b1;31mb"
	whole := New(20, 4, 10)
	whole.Write([]byte(sequence))
	if got := whole.Cursor(); got.X != 2 || got.Y != 0 {
		t.Fatalf("whole write: cursor at (%d,%d), want (2,0)", got.X, got.Y)
	}
	if got := whole.RowText(0); !strings.HasPrefix(got, "ab") {
		t.Fatalf("whole write: row 0 is %q, want it to start with %q", got, "ab")
	}
	split := New(20, 4, 10)
	writeSplit(t, split, sequence)
	if got, want := split.Cursor(), whole.Cursor(); got.X != want.X || got.Y != want.Y {
		t.Fatalf("split writes: cursor at (%d,%d), want (%d,%d)", got.X, got.Y, want.X, want.Y)
	}
	if got, want := split.RowText(0), whole.RowText(0); got != want {
		t.Fatalf("split writes: row 0 is %q, want %q", got, want)
	}
}

// TestOSCAcceptsTheUTF8StringTerminator checks an OSC opened and closed with
// C1 controls, ST written as U+009C, keeps its payload and ends where the
// seven-bit form ends, and that a 0xC2 that is plain payload stays payload.
func TestOSCAcceptsTheUTF8StringTerminator(t *testing.T) {
	os := New(20, 4, 10)
	os.Write([]byte("\u009d0;t\u00a0tle\u009cX"))
	if got, want := os.Title(), "t\u00a0tle"; got != want {
		t.Errorf("title is %q, want %q", got, want)
	}
	if got, want := os.RowText(0), "X"; got != want {
		t.Errorf("row 0 is %q, want %q", got, want)
	}
}

// TestOSCStringTerminatorSplitAcrossWrites finishes a payload with the 0xC2 of
// U+009C in one write and its 0x9C in the next: the pair still ends the string,
// and text after it prints.
func TestOSCStringTerminatorSplitAcrossWrites(t *testing.T) {
	terminal := New(20, 4, 10)
	terminal.Write([]byte("\x1b]0;title\xc2"))
	terminal.Write([]byte("\x9cafter"))
	if got, want := terminal.Title(), "title"; got != want {
		t.Fatalf("title is %q, want %q", got, want)
	}
	if got, want := terminal.RowText(0), "after"; got != want {
		t.Fatalf("row 0 is %q, want %q", got, want)
	}
}

// TestRawC1ByteIsNotAControl pins the other half: a lone 0x9B cannot begin a
// UTF-8 sequence, so it is not a CSI. xterm in UTF-8 mode does not read these
// bytes as controls either, and treating a stray continuation byte as one would
// let a broken stream run commands.
func TestRawC1ByteIsNotAControl(t *testing.T) {
	terminal := New(20, 4, 10)
	terminal.Write([]byte("a\x9b31mb"))
	// The replacement character stands where the stray byte was; the rest is
	// ordinary text, so "31m" prints.
	if got, want := terminal.RowText(0), "a\uFFFD31mb"; got != want {
		t.Fatalf("row 0 is %q, want %q", got, want)
	}
}

// zshPromptPlain and zshPromptC1 are one prompt as zsh 5.9 wrote it at 60
// columns with PROMPT_SP off and a wide right prompt, and the same prompt with
// an SGR written as the code point U+009B inside a zero-width block. zsh counts
// the block as no cells, so both must leave the cursor at the end of the left
// prompt and draw the same cells. Confirmed against zsh itself: the two streams
// differ only by those two bytes.
const (
	zshPromptPlain = "\x1b[1m\x1b[7m%\x1b[27m\x1b[1m\x1b[0m                                                           \r \r\r\x1b[0m\x1b[27m\x1b[24m\x1b[J\x1b[33mskyler@skylerdeMacBook-Pro\x1b[39m ~ \x1b[K\x1b[22C12:34:56\x1b[30D"
	zshPromptC1    = "\x1b[1m\x1b[7m%\x1b[27m\x1b[1m\x1b[0m                                                           \r \r\r\x1b[0m\x1b[27m\x1b[24m\x1b[J\x1b[33mskyler@skylerdeMacBook-Pro\x1b[39m\u009b0m ~ \x1b[K\x1b[22C12:34:56\x1b[30D"
)

// TestZeroWidthC1KeepsThePromptCursor replays the two captured prompts: the
// right prompt has to stay on its row and the cursor has to come back to the
// end of the left one, whether or not a zero-width block holds a C1 control.
func TestZeroWidthC1KeepsThePromptCursor(t *testing.T) {
	plain, withC1 := New(60, 3, 0), New(60, 3, 0)
	plain.Write([]byte(zshPromptPlain))
	withC1.Write([]byte(zshPromptC1))
	if got, want := withC1.Cursor(), plain.Cursor(); got.X != want.X || got.Y != want.Y {
		t.Errorf("cursor at (%d,%d), the same prompt without the CSI puts it at (%d,%d)", got.X, got.Y, want.X, want.Y)
	}
	// The cells must sit in the same columns. Their attributes may differ: the
	// control is an SGR, so it turns on the pen the plain prompt never sets.
	for row := 0; row < 3; row++ {
		if got, want := withC1.RowText(row), plain.RowText(row); got != want {
			t.Errorf("row %d is %q, the same row without the CSI is %q", row, got, want)
		}
	}
}
