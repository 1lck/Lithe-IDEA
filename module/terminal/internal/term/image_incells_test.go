package term

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

// yaziSixel is what yazi's Sixel driver writes for an opaque WxH picture: the
// raster attributes, a palette, and one sixel row per scanline.
func yaziSixel(width, height int) string {
	var b strings.Builder
	b.WriteString("\x1bP9;1q\"1;1;" + strconv.Itoa(width) + ";" + strconv.Itoa(height))
	b.WriteString("#0;2;100;0;0")
	for y := 0; y < height; y++ {
		pattern := byte('?' + 1<<(y%6))
		if width > 1 {
			b.WriteString("#0!" + strconv.Itoa(width))
		} else {
			b.WriteString("#0")
		}
		b.WriteByte(pattern)
		b.WriteString("$")
		if y%6 == 5 {
			b.WriteString("-")
		}
	}
	b.WriteString("\x1b\\")
	return b.String()
}

// yaziErase is yazi's Sixel driver clearing the area an image covered: the
// background, a row of spaces per image row, and the attribute reset.
func yaziErase(x, y, cols, rows int) string {
	var b strings.Builder
	for row := y; row < y+rows; row++ {
		b.WriteString("\x1b[" + strconv.Itoa(row+1) + ";" + strconv.Itoa(x+1) + "H" + strings.Repeat(" ", cols))
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func imageBottomRow(t *testing.T, terminal *Terminal) int {
	t.Helper()
	placements := terminal.Images()
	if len(placements) != 1 || placements[0].Image == nil {
		t.Fatalf("placements = %+v, want exactly one with pixels", placements)
	}
	row, ok := terminal.ImageRow(placements[0].LineID)
	if !ok || row < 0 {
		t.Fatalf("image row = %d,%v", row, ok)
	}
	return row + terminal.imageSpanRows(placements[0]) - 1
}

// yazi clears a Sixel preview by writing over its cells. The image belongs to
// those cells, so the next preview, image or text, must not stack on it (#3015).
func TestSixelImageIsClearedByTextWrittenOverItsCells(t *testing.T) {
	terminal := newTerm(40, 12)
	terminal.SetCellPixels(10, 20)
	// 60x60 pixels: 6 columns, 3 rows.
	feed(terminal, "\x1b[2;1H"+yaziSixel(60, 60))
	terminal.WaitImages()
	if got := imageBottomRow(t, terminal); got != 3 {
		t.Fatalf("image bottom row = %d, want 3", got)
	}

	feed(terminal, yaziErase(0, 1, 6, 3))
	if len(terminal.Images()) != 0 {
		t.Fatalf("spaces written over the image left it: %+v", terminal.Images())
	}
	feed(terminal, "\x1b[2;1H"+yaziSixel(180, 40))
	terminal.WaitImages()
	placements := terminal.Images()
	if len(placements) != 1 || placements[0].Image.Height != 40 {
		t.Fatalf("the shorter image stacks on the cleared one: %+v", placements)
	}
	feed(terminal, yaziErase(0, 1, 18, 2)+"\x1b[2;1HChr00 53725")
	if len(terminal.Images()) != 0 {
		t.Fatalf("text preview stacks on the cleared image: %+v", terminal.Images())
	}
	if row := terminal.Row(1).Cells[0].R; row != 'C' {
		t.Fatalf("preview text = %q, want %q", row, 'C')
	}
}

// chafa relies on the Sixel scrolling mode: the cursor ends on the row below
// the image, so its linefeed and the following prompt land under the picture,
// not inside it (#3015).
func TestSixelScrollingMovesTheCursorBelowTheImage(t *testing.T) {
	terminal := newTerm(40, 12)
	terminal.SetCellPixels(10, 20)
	feed(terminal, "root:~$ chafa a.png\r\n\x1b[?80l\x1b[?8452l"+yaziSixel(200, 140)+"\n")
	// 140 pixels are 7 rows from row 1; chafa's linefeed parks on row 9.
	expectCursor(t, terminal, 0, 9)
	terminal.WaitImages()
	feed(terminal, "root:~$ ")
	if bottom := imageBottomRow(t, terminal); bottom != 7 {
		t.Fatalf("image bottom row = %d, want 7", bottom)
	}
	if got := terminal.scr.lines[9].text(terminal.cols); got != "root:~$" {
		t.Fatalf("prompt row 9 = %q", got)
	}
}

// With the display mode set (DECSDM) the picture is pinned to the top left and
// leaves the cursor alone, which is what chafa --pin and lsix expect.
func TestSixelDisplayModePinsTheImageAndKeepsTheCursor(t *testing.T) {
	terminal := newTerm(40, 12)
	terminal.SetCellPixels(10, 20)
	feed(terminal, "\x1b[3;5H\x1b[?80h"+yaziSixel(60, 60))
	terminal.WaitImages()
	expectCursor(t, terminal, 4, 2)
	if row, ok := terminal.ImageRow(terminal.Images()[0].LineID); !ok || row != 0 {
		t.Fatalf("pinned image row = %d,%v, want 0", row, ok)
	}
	var reply strings.Builder
	terminal.SetReply(func(value []byte) { reply.Write(value) })
	feed(terminal, "\x1b[?80$p\x1b[?80l\x1b[?80$p")
	if got := reply.String(); got != "\x1b[?80;1$y\x1b[?80;2$y" {
		t.Fatalf("DECRQM replies = %q", got)
	}
}

// viuer sends a Kitty picture in chunks with the default cursor policy and
// leaves the cursor for the shell right after it. One placement must survive
// the chunked transfer, and the shell's next prompt must not erase the picture.
func TestKittyChunkedImageLeavesOnePlacementAndMovesTheCursorAfterIt(t *testing.T) {
	terminal := newTerm(40, 12)
	var reply strings.Builder
	terminal.SetReply(func(value []byte) { reply.Write(value) })
	raw := base64.StdEncoding.EncodeToString(make([]byte, 4*100*40))
	chunk := func(m int, part string) string {
		return "\x1b_Gm=" + strconv.Itoa(m) + ";" + part + "\x1b\\"
	}
	stream := "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\\x1b[c" +
		"\x1b[1;1H\x1b_Gf=32,a=T,t=d,s=100,v=40,c=40,r=6,m=1;" + raw[:4096] + "\x1b\\" +
		chunk(1, raw[4096:8192]) + chunk(1, raw[8192:12288]) + chunk(0, raw[12288:])
	feed(terminal, stream)
	if got := terminal.Images(); len(got) != 1 {
		t.Fatalf("placements during the chunked transfer = %+v, want one", got)
	}
	terminal.WaitImages()
	// A picture reaching the right edge puts the cursor on the next row.
	expectCursor(t, terminal, 0, 6)
	feed(terminal, "\r\x1b[2Kroot:~$ ")
	if len(terminal.Images()) != 1 {
		t.Fatalf("the prompt's line erase removed the picture: %+v", terminal.Images())
	}
	if got := terminal.scr.lines[6].text(terminal.cols); got != "root:~$" {
		t.Fatalf("prompt row 6 = %q", got)
	}

	// Narrower pictures leave the cursor on their bottom row, right of them,
	// where viuer's linefeed starts the next row.
	feed(terminal, "\x1b[1;1H\x1b_Gf=32,a=T,t=d,s=100,v=40,c=10,r=3,q=2;"+base64.StdEncoding.EncodeToString(make([]byte, 4*100*40))+"\x1b\\\n")
	terminal.WaitImages()
	expectCursor(t, terminal, 10, 3)
}

// A picture taller than the rows left below the cursor scrolls the screen for
// itself on the main screen, and the rows that leave the alternate screen take
// their picture with them.
func TestTallSixelScrollsForItself(t *testing.T) {
	terminal := newTerm(40, 6)
	terminal.SetCellPixels(10, 20)
	// 200 pixels are 10 rows from row 6: all ten scroll into the scrollback,
	// leaving the cursor under the picture's bottom row on the last row.
	feed(terminal, "\x1b[6;1H"+yaziSixel(60, 200))
	terminal.WaitImages()
	expectCursor(t, terminal, 0, 5)
	row, ok := terminal.ImageRow(terminal.Images()[0].LineID)
	if !ok || row != -5 {
		t.Fatalf("scrolled image row = %d,%v, want -5", row, ok)
	}
	if got := terminal.Scrollback(); got != 10 {
		t.Fatalf("scrollback = %d lines, want 10", got)
	}

	feed(terminal, "\x1b[?1049h\x1b[6;1H"+yaziSixel(60, 200))
	terminal.WaitImages()
	if got := len(terminal.Images()); got != 1 {
		t.Fatalf("placements = %d, want the main-screen one alone", got)
	}
}

// Text over a Sixel picture removes it from any of its rows, not only the row
// it is anchored to.
func TestSixelImageIsClearedFromAnyOfItsRows(t *testing.T) {
	terminal := newTerm(40, 12)
	terminal.SetCellPixels(10, 20)
	feed(terminal, "\x1b[2;1H"+yaziSixel(60, 60))
	terminal.WaitImages()
	feed(terminal, "\x1b[3;1H\x1b[2K")
	if len(terminal.Images()) != 0 {
		t.Fatalf("erasing the picture's middle row left it: %+v", terminal.Images())
	}

	feed(terminal, "\x1b[2;1H"+yaziSixel(60, 60))
	terminal.WaitImages()
	feed(terminal, "\x1b[4;3Hx")
	if len(terminal.Images()) != 0 {
		t.Fatalf("one character over the picture's bottom row left it: %+v", terminal.Images())
	}
}

// A picture scrolled up into the history still owns the rows its height reaches
// down over, and text printed into one of those rows takes it away. The rows are
// matched by line identity around the row being written, so a picture anchored
// above the screen is found without walking the scrollback for every cell.
func TestCellPictureAnchoredInScrollbackIsClearedFromTheRowsItCovers(t *testing.T) {
	terminal := newTerm(40, 4)
	terminal.SetCellPixels(10, 20)
	// 60x60 pixels: 6 columns, 3 rows from row 1 (screen row 0 is the first).
	feed(terminal, "\x1b[1;1H"+yaziSixel(60, 60))
	terminal.WaitImages()
	// Two linefeeds scroll the picture's anchor row above the screen, leaving the
	// rows it reaches down over on the screen.
	feed(terminal, "\r\n\r\n")
	if got := terminal.Images(); len(got) != 1 {
		t.Fatalf("placements = %+v, want the picture kept", got)
	}
	anchor, ok := terminal.ImageRow(terminal.Images()[0].LineID)
	if !ok || anchor >= 0 {
		t.Fatalf("anchor row = %d,%v, want a row in the scrollback above the screen", anchor, ok)
	}
	if bottom := anchor + terminal.imageSpanRows(terminal.Images()[0]) - 1; bottom < 0 {
		t.Fatalf("picture covers only rows above the screen: %d", bottom)
	}

	// Text to the right of the picture, on the row it reaches down to, is not over it.
	feed(terminal, "\x1b[1;20H"+strings.Repeat("x", 20))
	if len(terminal.Images()) != 1 {
		t.Fatalf("text beside the picture removed it: %+v", terminal.Images())
	}
	// Columns the picture covers, on a row below its anchor: the picture goes.
	feed(terminal, "\x1b[1;2H"+strings.Repeat("x", 200))
	if len(terminal.Images()) != 0 {
		t.Fatalf("text over the picture's row left it: %+v", terminal.Images())
	}
	if got := terminal.Row(0).Cells[0].R; got != 'x' {
		t.Fatalf("printed cell = %q, want %q", got, 'x')
	}
}
