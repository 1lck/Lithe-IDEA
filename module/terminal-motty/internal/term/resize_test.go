package term

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func TestResizeReflowsLongLinesInsteadOfClippingThem(t *testing.T) {
	terminal := New(10, 4, 20)
	feed(terminal, "0123456789ABCDE\r\n$ ")
	terminal.Resize(20, 4)
	expectText(t, terminal, "0123456789ABCDE\n$")
	expectCursor(t, terminal, 2, 1)
	terminal.Resize(5, 4)
	expectText(t, terminal, "01234\n56789\nABCDE\n$")
	expectCursor(t, terminal, 2, 3)
	if !terminal.Row(0).Wrapped || !terminal.Row(1).Wrapped || terminal.Row(2).Wrapped {
		t.Fatal("the rows of one line are not marked as continued")
	}
}

func TestResizeRestoresTheTextAfterNarrowingAndWideningAgain(t *testing.T) {
	terminal := New(16, 4, 20)
	feed(terminal, "0123456789ABCDEF\r\nsecond-row-END\r\nprompt> ")
	firstID := terminal.Row(0).ID
	for _, width := range []int{8, 4, 12, 6, 16} {
		terminal.Resize(width, 4)
		checkInvariants(t, terminal)
	}
	expectText(t, terminal, "0123456789ABCDEF\nsecond-row-END\nprompt>")
	expectCursor(t, terminal, 8, 2)
	if terminal.Row(0).ID != firstID {
		t.Fatal("reflowing changed the identity of the first row of a line")
	}
	if terminal.Scrollback() != 0 || terminal.histBytes != terminal.historyBytes() {
		t.Fatalf("scrollback = %d, history bytes %d, counted %d", terminal.Scrollback(), terminal.histBytes, terminal.historyBytes())
	}
}

func TestResizeKeepsCellMetadataThroughAReflow(t *testing.T) {
	terminal := New(16, 3, 20)
	terminal.SetClock(func() int64 { return 123 })
	feed(terminal, "\x1b[31;44mabc界é\x1b]8;;https://example.test\x07LINK\x1b]8;;\x07")
	before := terminal.Row(0)
	cells := append([]Cell(nil), before.Cells...)
	marks := append([]Mark(nil), before.Marks...)
	terminal.Resize(4, 3) // The wide character no longer fits after "abc".
	checkInvariants(t, terminal)
	if row := terminal.Row(1); row.Cells[0].R != '界' || row.Cells[0].Attr&WideHead == 0 {
		t.Fatalf("the wide character did not move to the next row whole: %+v", row.Cells)
	}
	if row := terminal.Row(1); len(row.Marks) != 1 || row.Marks[0] != (Mark{Col: 2, R: '́'}) {
		t.Fatalf("combining mark = %+v", row.Marks)
	}
	if link, ok := terminal.LinksAt(BufferPosition{Line: 1, Column: 3}); !ok || link.Target != "https://example.test" {
		t.Fatalf("narrow OSC 8 link = %+v, %v", link, ok)
	}
	terminal.Resize(16, 3)
	after := terminal.Row(0)
	if !reflect.DeepEqual(after.Cells, cells) || !reflect.DeepEqual(after.Marks, marks) || after.Written != 123 {
		t.Fatalf("rejoined row lost cells, marks or timestamp: %+v", after)
	}
	link, ok := terminal.LinksAt(BufferPosition{Line: 0, Column: 6})
	if !ok || link.Target != "https://example.test" {
		t.Fatalf("rejoined OSC 8 link = %+v, %v", link, ok)
	}
}

func TestResizeRejoinsRowsEditedWhileNarrow(t *testing.T) {
	for _, test := range []struct {
		name, edit, want string
	}{
		// Writing a character at the row's first cell starts a new line instead
		// (see TestResizeDoesNotJoinAProgressLineRewrittenBelowAWrappedRow);
		// erasing, inserting and deleting inside the continuation keep it.
		{"erase", "\r\x1b[2K", "abcd"},
		{"insert", "\r\x1b[@", "abcd EFG"},
		{"delete", "\r\x1b[P", "abcdFGH"},
	} {
		t.Run(test.name, func(t *testing.T) {
			terminal := New(8, 3, 20)
			feed(terminal, "abcdEFGH")
			terminal.Resize(4, 3)
			feed(terminal, test.edit)
			terminal.Resize(8, 3)
			expectText(t, terminal, test.want)
		})
	}
}

// A progress meter such as scp or wget redraws its line in place with a
// carriage return. A resize that splits that line under it leaves the cursor on
// the row the split made the continuation, and the program's next update then
// starts there. The row above must stop continuing into it: keeping the link
// would splice the old line and the new one together at the next reflow,
// repeating and shifting text the program had replaced (#2393).
func TestResizeDoesNotJoinAProgressLineRewrittenBelowAWrappedRow(t *testing.T) {
	terminal := New(12, 4, 100)
	feed(terminal, "0123456789AB") // exactly one row, cursor pending at its edge
	terminal.Resize(8, 4)
	expectText(t, terminal, "01234567\n89AB")
	// The update that was in flight for the old width lands on the row the
	// split left as the continuation, starting at its first cell.
	feed(terminal, "\rNEW")
	if terminal.Row(0).Wrapped {
		t.Fatal("the rewritten continuation row still continues the row above")
	}
	terminal.Resize(20, 4)
	expectText(t, terminal, "01234567\nNEWB")
}

func TestResizeReflowsHistory(t *testing.T) {
	terminal := New(8, 2, 20)
	feed(terminal, "ABCDEFGHijkl\r\nmn\r\nx")
	if terminal.Scrollback() != 2 {
		t.Fatalf("scrollback = %d", terminal.Scrollback())
	}
	terminal.Resize(12, 2)
	expectText(t, terminal, "mn\nx")
	if terminal.Scrollback() != 1 {
		t.Fatalf("scrollback = %d after widening, want the joined line", terminal.Scrollback())
	}
	terminal.Resize(4, 2)
	if got := string(terminal.AppendRetainedText(nil)); got != "ABCDEFGHijkl\nmn\nx" {
		t.Fatalf("retained output = %q", got)
	}
	if terminal.Scrollback() != 3 || terminal.histBytes != terminal.historyBytes() {
		t.Fatalf("scrollback = %d, history bytes %d, counted %d", terminal.Scrollback(), terminal.histBytes, terminal.historyBytes())
	}
	if number := terminal.LineNumber(0); number != 4 {
		t.Fatalf("first screen line number = %d, want 4", number)
	}
}

func TestResizeKeepsTheCursorOnItsCharacter(t *testing.T) {
	terminal := New(20, 3, 20)
	feed(terminal, "hello world\r\x1b[6C")
	terminal.Resize(5, 3)
	expectText(t, terminal, "hello\n worl\nd")
	expectCursor(t, terminal, 1, 1)
	terminal.Resize(20, 3)
	expectText(t, terminal, "hello world")
	expectCursor(t, terminal, 6, 0)
}

func TestResizeKeepsABottomPromptAtTheBottom(t *testing.T) {
	terminal := New(10, 3, 20)
	feed(terminal, "one\r\ntwo\r\n0123456789abcdefghij\r\n$ ")
	expectText(t, terminal, "0123456789\nabcdefghij\n$")
	terminal.Resize(20, 3)
	expectText(t, terminal, "two\n0123456789abcdefghij\n$")
	expectCursor(t, terminal, 2, 2)
	terminal.Resize(10, 3)
	expectText(t, terminal, "0123456789\nabcdefghij\n$")
	expectCursor(t, terminal, 2, 2)
}

func TestResizeKeepsTheTopOfAScreenThatIsNotFull(t *testing.T) {
	terminal := New(10, 5, 20)
	feed(terminal, "history\r\n\x1b[2J\x1b[H0123456789abc\r\n$ ")
	terminal.Resize(20, 5)
	expectText(t, terminal, "0123456789abc\n$")
	expectCursor(t, terminal, 2, 1)
}

// Erase in display keeps the wiped rows in the scrollback, so they are still
// there with the wheel. Growing the window with the cursor anywhere but the
// bottom row adds the rows below the live screen instead of pulling that
// history back in: toggling a side panel must not put a screen a shell cleared
// back on display. The bottom row is the exception, because there a shrink had
// pushed the rows above the cursor into history and growth takes them back.
func TestResizeDoesNotBringClearedRowsBackOntoTheScreen(t *testing.T) {
	terminal := New(20, 4, 100)
	feed(terminal, "one\r\ntwo\r\nthree\r\n$ ")
	feed(terminal, "\x1b[H\x1b[2J$ ")
	if got := terminal.Scrollback(); got != 4 {
		t.Fatalf("scrollback = %d, want the four cleared rows", got)
	}
	terminal.Resize(20, 8)
	expectText(t, terminal, "$")
	expectCursor(t, terminal, 2, 0)
	if !terminal.Scroll(4) {
		t.Fatal("the cleared rows are no longer reachable with the wheel")
	}
	for y, want := range []string{"one", "two", "three", "$"} {
		if got := terminal.RowText(y); got != want {
			t.Errorf("scrollback row %d = %q, want %q", y, got, want)
		}
	}
}

func TestResizeMovesAWideCharacterThatWouldStraddleTheEdge(t *testing.T) {
	terminal := newTerm(6, 2)
	feed(terminal, "ab世")
	terminal.Resize(3, 2)
	checkInvariants(t, terminal)
	expectText(t, terminal, "ab\n世")
	terminal.Resize(1, 2)
	checkInvariants(t, terminal)
	terminal.Resize(6, 2)
	checkInvariants(t, terminal)
}

func TestResizeRetainsBackgroundMainButNotAlternateScreen(t *testing.T) {
	terminal := New(8, 3, 20)
	feed(terminal, "main-END\x1b[?1049h\x1b[Halt-END")
	terminal.Resize(4, 3)
	terminal.Resize(8, 3)
	expectText(t, terminal, "alt-")
	feed(terminal, "\x1b[?1049l")
	expectText(t, terminal, "main-END")
}

func TestResizeReflowsTheMainScreenUnderTheAlternateScreen(t *testing.T) {
	terminal := New(8, 3, 20)
	feed(terminal, "main-END\x1b[?1049h\x1b[Halt")
	terminal.Resize(4, 3)
	feed(terminal, "\x1b[?1049l")
	expectText(t, terminal, "main\n-END")
	checkInvariants(t, terminal)
}

func TestResizeUnderTheAlternateScreenKeepsTheSavedCursorLine(t *testing.T) {
	terminal := New(10, 3, 20)
	feed(terminal, "one\r\n0123456789abc\r\n$ \x1b[?1049h\x1b[Halt")
	terminal.Resize(5, 3)
	feed(terminal, "\x1b[?1049l")
	expectText(t, terminal, "56789\nabc\n$")
	expectCursor(t, terminal, 2, 2)
}

func TestResizeReflowKeepsInvariantsAndText(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	pieces := []string{"word ", "世界", "é", "\x1b[44mblue\x1b[m", "\x1b]8;;https://x.test\x07link\x1b]8;;\x07", "\r\n", "0123456789"}
	for round := 0; round < 200; round++ {
		terminal := New(12, 4, 1000)
		var input strings.Builder
		for range 40 {
			input.WriteString(pieces[random.Intn(len(pieces))])
		}
		feed(terminal, input.String())
		// What a terminal too wide to wrap anything retains, where no space
		// can be mistaken for the end of a wrapped row.
		wide := New(1000, 4, 1000)
		feed(wide, input.String())
		want := string(wide.AppendRetainedText(nil))
		for range 6 {
			// From two columns up, where every character still fits a row.
			terminal.Resize(2+random.Intn(30), 1+random.Intn(8))
			checkInvariants(t, terminal)
		}
		terminal.Resize(1000, 4)
		checkInvariants(t, terminal)
		if got := string(terminal.AppendRetainedText(nil)); got != want {
			t.Fatalf("round %d: input %q\nretained %q\nwant     %q", round, input.String(), got, want)
		}
	}
}

func TestResizeReflowRespectsTheHistoryLimit(t *testing.T) {
	terminal := New(20, 2, 3)
	for index := 0; index < 6; index++ {
		feed(terminal, fmt.Sprintf("line-%d-0123456789\r\n", index))
	}
	terminal.Resize(5, 2)
	checkInvariants(t, terminal)
	if terminal.Scrollback() != 3 {
		t.Fatalf("scrollback = %d, want the limit", terminal.Scrollback())
	}
}

// A program on the alternate screen leaves the main screen's cursor saved on a
// row a shorter window no longer has (vim, less and tmux all do). A width
// change then reflows the main screen, and the saved cursor must be clamped to
// the buffer instead of indexing past it.
func TestResizeKeepsASavedCursorInsideAShrunkenScreen(t *testing.T) {
	terminal := New(10, 40, 20)
	feed(terminal, "0123456789ABCDEF")
	feed(terminal, "\x1b[40;1H")
	feed(terminal, "\x1b[?1049h") // save the cursor on the bottom row, then switch
	terminal.Resize(10, 3)
	terminal.Resize(60, 3)
	checkInvariants(t, terminal)
	if !terminal.onAlt {
		t.Fatal("the resize left the alternate screen")
	}
	feed(terminal, "\x1b[?1049l")
	checkInvariants(t, terminal)
	if terminal.cy > terminal.rows-1 || terminal.cx > terminal.cols-1 {
		t.Fatalf("restored cursor %d,%d is not on a %dx%d screen", terminal.cx, terminal.cy, terminal.cols, terminal.rows)
	}
}

// Shrinking the terminal vertically while a full-screen program (such as vim)
// owns the alternate screen must push top main-screen rows into scrollback
// relative to the saved main-screen cursor instead of discarding the bottom
// rows. Otherwise exiting the alternate screen restores the cursor onto an
// earlier line and the shell's next prompt overwrites it (#2693).
func TestResizeShrinkUnderAlternateScreenPreservesSavedCursorRow(t *testing.T) {
	terminal := New(20, 5, 20)
	feed(terminal, "zero\r\n一二三四五\r\n六七八\r\nvi haha.txt\r\n")
	// Cursor is now on the blank bottom row (row 4, col 0).
	expectCursor(t, terminal, 0, 4)
	feed(terminal, "\x1b[?1049h\x1b[Hvim screen")

	// Shrink height by 2 rows while vim is active.
	terminal.Resize(20, 3)
	checkInvariants(t, terminal)

	// Exit vim and print the next shell prompt without clearing to EOL.
	feed(terminal, "\x1b[?1049l$ ")
	checkInvariants(t, terminal)

	expectText(t, terminal, "六七八\nvi haha.txt\n$")
	expectCursor(t, terminal, 2, 2)
	if terminal.Scrollback() != 2 {
		t.Fatalf("scrollback = %d, want 2", terminal.Scrollback())
	}
}

func TestResizeGrowUnderAlternateScreenRestoresHistoryForSavedCursor(t *testing.T) {
	terminal := New(20, 5, 20)
	feed(terminal, "zero\r\n一二三四五\r\n六七八\r\nvi haha.txt\r\n")
	feed(terminal, "\x1b[?1049h\x1b[Hvim screen")

	// Shrink then grow back to the original height while still in vim.
	terminal.Resize(20, 3)
	terminal.Resize(20, 5)
	checkInvariants(t, terminal)

	feed(terminal, "\x1b[?1049l$ ")
	checkInvariants(t, terminal)

	expectText(t, terminal, "zero\n一二三四五\n六七八\nvi haha.txt\n$")
	expectCursor(t, terminal, 2, 4)
	if terminal.Scrollback() != 0 {
		t.Fatalf("scrollback = %d, want 0", terminal.Scrollback())
	}
}

func TestResizeAdjustsMainSavedCursorWithHistoryShifts(t *testing.T) {
	terminal := New(20, 5, 20)
	feed(terminal, "row0\r\nrow1\r\nrow2\x1b7\r\nrow3\r\nrow4")
	// Saved cursor is on row 2 ("row2"), live cursor is on row 4 ("row4").
	terminal.Resize(20, 3)
	// Rows 0 and 1 scrolled into history, so "row2" is now row 0.
	feed(terminal, "\x1b8")
	expectCursor(t, terminal, 4, 0)
	if got := terminal.RowText(terminal.Cursor().Y); got != "row2" {
		t.Fatalf("restored cursor row = %q, want %q", got, "row2")
	}
}

func TestResizeShrinkGrowRoundTripPreservesSavedCursorAboveActive(t *testing.T) {
	terminal := New(20, 5, 20)
	feed(terminal, "row0\r\nrow1\x1b7\r\nrow2\r\nrow3\r\nrow4")
	// Saved cursor is on row 1 ("row1"), active cursor is lower on row 4 ("row4").
	terminal.Resize(20, 3)
	checkInvariants(t, terminal)
	// Row 1 moved into scrollback; growing back pulls it back to row 1.
	terminal.Resize(20, 5)
	checkInvariants(t, terminal)
	feed(terminal, "\x1b8")
	expectCursor(t, terminal, 4, 1)
	if got := terminal.RowText(terminal.Cursor().Y); got != "row1" {
		t.Fatalf("restored cursor row = %q, want %q", got, "row1")
	}

	// Restoring while the saved row is still in scrollback clamps safely to row 0.
	feed(terminal, "\x1b[5;1H")
	terminal.Resize(20, 3)
	checkInvariants(t, terminal)
	feed(terminal, "\x1b8")
	checkInvariants(t, terminal)
	expectCursor(t, terminal, 4, 0)
}

func TestResizeShrinkGrowRoundTripPreservesSavedCursorBelowActive(t *testing.T) {
	terminal := New(20, 5, 20)
	feed(terminal, "row0\r\nrow1\r\nrow2\r\nrow3\r\nrow4")
	// Save cursor on bottom row 4, then move active cursor up to row 1.
	feed(terminal, "\x1b[5;1H\x1b7\x1b[2;1H")

	terminal.Resize(20, 3)
	checkInvariants(t, terminal)
	terminal.Resize(20, 5)
	checkInvariants(t, terminal)

	// Restoring must return to row 4 instead of landing on row 2 and overwriting it.
	feed(terminal, "\x1b8NEW")
	checkInvariants(t, terminal)
	expectCursor(t, terminal, 3, 4)
	if got := terminal.RowText(2); got != "row2" {
		t.Fatalf("row 2 = %q, want %q", got, "row2")
	}
	if got := terminal.RowText(4); got != "NEW" {
		t.Fatalf("row 4 = %q, want %q", got, "NEW")
	}
}

func TestResizeShrinkScrollGrowPreservesSavedCursorInHistory(t *testing.T) {
	terminal := New(20, 5, 20)
	feed(terminal, "row0\r\nrow1\x1b7\r\nrow2\r\nrow3\r\nrow4")
	// Shrink pushes row0 and row1 into scrollback (saved row1 is at -1).
	terminal.Resize(20, 3)
	checkInvariants(t, terminal)

	// Normal output scrolling pushes row2 into scrollback too (saved row1 is now at -2).
	feed(terminal, "\r\nrow5")
	checkInvariants(t, terminal)

	// Growing back pulls row1 and row2 onto rows 0 and 1; restoring must land on row1.
	terminal.Resize(20, 5)
	checkInvariants(t, terminal)
	feed(terminal, "\x1b8")
	checkInvariants(t, terminal)
	expectCursor(t, terminal, 4, 0)
	if got := terminal.RowText(terminal.Cursor().Y); got != "row1" {
		t.Fatalf("restored cursor row = %q, want %q", got, "row1")
	}
}

func TestResizeUnderAlt47And1047IgnoresUnrelatedOldSavedCursor(t *testing.T) {
	for _, tc := range []struct {
		name       string
		enter      string
		leave      string
		scrollback int
	}{
		{name: "47_with_history", enter: "\x1b[?47h", leave: "\x1b[?47l", scrollback: 2},
		{name: "47_zero_history", enter: "\x1b[?47h", leave: "\x1b[?47l", scrollback: 0},
		{name: "1047_with_history", enter: "\x1b[?1047h", leave: "\x1b[?1047l", scrollback: 2},
		{name: "1047_zero_history", enter: "\x1b[?1047h", leave: "\x1b[?1047l", scrollback: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			terminal := New(20, 5, tc.scrollback)
			// Fill history if enabled so any spurious push would evict older output.
			if tc.scrollback > 0 {
				feed(terminal, "hist0\r\nhist1\r\n\r\n\r\n\r\n\r\n")
				if terminal.Scrollback() != tc.scrollback {
					t.Fatalf("initial scrollback = %d, want %d", terminal.Scrollback(), tc.scrollback)
				}
			}
			beforeScrolled := terminal.scrolled
			// Save an unrelated cursor on the bottom row, then clear screen and
			// write two rows at the top leaving the bottom rows empty.
			feed(terminal, "\x1b[5;1H\x1b7")
			feed(terminal, "\x1b[H\x1b[0Jtop0\r\ntop1")
			feed(terminal, tc.enter+"\x1b[Halt")

			terminal.Resize(20, 3)
			checkInvariants(t, terminal)
			if terminal.scrolled != beforeScrolled {
				t.Fatalf("unrelated saved cursor pushed %d rows into history", terminal.scrolled-beforeScrolled)
			}

			feed(terminal, tc.leave)
			checkInvariants(t, terminal)
			expectText(t, terminal, "top0\ntop1")
		})
	}
}

func TestResizeHorizontalUnderAlternateScreenPreservesMainCursorColumn(t *testing.T) {
	t.Run("narrow_then_exit", func(t *testing.T) {
		terminal := New(20, 5, 20)
		feed(terminal, "abcdefghijklmnop\x1b[?1049h\x1b[Halt")

		terminal.Resize(8, 5)
		checkInvariants(t, terminal)

		feed(terminal, "\x1b[?1049lX")
		checkInvariants(t, terminal)

		expectText(t, terminal, "abcdefgh\nijklmnop\nX")
		expectCursor(t, terminal, 1, 2)
	})

	t.Run("midline_cursor_narrow_then_exit", func(t *testing.T) {
		terminal := New(20, 5, 20)
		feed(terminal, "abcdefghijklmnop\x1b[11G\x1b[?1049h\x1b[Halt")

		terminal.Resize(8, 5)
		checkInvariants(t, terminal)

		feed(terminal, "\x1b[?1049l")
		checkInvariants(t, terminal)

		expectText(t, terminal, "abcdefgh\nijklmnop")
		expectCursor(t, terminal, 2, 1)
	})

	t.Run("narrow_then_widen_before_exit", func(t *testing.T) {
		terminal := New(20, 5, 20)
		feed(terminal, "abcdefghijklmnop\x1b[?1049h\x1b[Halt")

		terminal.Resize(8, 5)
		terminal.Resize(20, 5)
		checkInvariants(t, terminal)

		feed(terminal, "\x1b[?1049lX")
		checkInvariants(t, terminal)

		expectText(t, terminal, "abcdefghijklmnopX")
		expectCursor(t, terminal, 17, 0)
	})

	t.Run("narrow_and_shrink_height_then_exit", func(t *testing.T) {
		terminal := New(20, 5, 20)
		feed(terminal, "r0\r\nr1\r\nr2\r\nr3\r\nabcdefghijklmnop\x1b[?1049h\x1b[Halt")

		terminal.Resize(8, 3)
		checkInvariants(t, terminal)

		feed(terminal, "\x1b[?1049l$ ")
		checkInvariants(t, terminal)

		expectText(t, terminal, "abcdefgh\nijklmnop\n$")
		expectCursor(t, terminal, 2, 2)
	})

	t.Run("1048_saved_cursor_under_1047_narrow_then_exit", func(t *testing.T) {
		terminal := New(20, 5, 20)
		feed(terminal, "abcdefghijklmnop\x1b[15G\x1b[?1048h\r\nnext\x1b[?1047h\x1b[Halt")

		terminal.Resize(8, 5)
		checkInvariants(t, terminal)

		feed(terminal, "\x1b[?1047l\x1b[?1048l")
		checkInvariants(t, terminal)

		expectCursor(t, terminal, 6, 1)
	})

	t.Run("pending_wrap_clears_across_width_change", func(t *testing.T) {
		terminal := New(8, 5, 20)
		feed(terminal, "01234567\x1b[?1049h\x1b[Halt")

		terminal.Resize(20, 5)
		checkInvariants(t, terminal)

		feed(terminal, "\x1b[?1049lX")
		checkInvariants(t, terminal)
		if terminal.Row(0).Wrapped {
			t.Fatal("row 0 remained soft-wrapped after widening cleared pending wrap")
		}
		expectText(t, terminal, "0123456X")
	})
}

// The same clamp for a DECSC saved cursor on the main screen.
func TestResizeClampsASavedCursorTheShrunkScreenDoesNotHave(t *testing.T) {
	terminal := New(20, 40, 20)
	feed(terminal, "\x1b[40;1H\x1b7")
	terminal.Resize(20, 3)
	terminal.Resize(60, 3)
	feed(terminal, "\x1b8")
	checkInvariants(t, terminal)
	if terminal.cy > terminal.rows-1 || terminal.cx > terminal.cols-1 {
		t.Fatalf("restored cursor %d,%d is not on a %dx%d screen", terminal.cx, terminal.cy, terminal.cols, terminal.rows)
	}
}

// A program that fills the rest of a row writes spaces to the edge: top pads
// its column header in reverse video and each process row in the default
// colors, then erases to the end of the line. That padding is the row's width,
// not text, so narrowing the terminal rewraps only the text: no row of blanks
// is added under each process row and no reverse-video stub under the header,
// while the header stays filled to the edge of the rows it is shown on (#1824).
func TestResizeDoesNotRewrapTheBlanksAProgramFilledARowWith(t *testing.T) {
	const tail = "\x1b(B\x1b[m\x1b[39;49m\x1b[K\r\n"
	pad := func(text string) string { return text + strings.Repeat(" ", 30-len(text)) }
	input := "\x1b[7m" + pad("  PID USER     COMMAND") + tail +
		"\x1b(B\x1b[m" + pad("    1 root     systemd") + tail +
		"\x1b(B\x1b[m" + pad("    2 root     kthreadd") + tail + "$ "
	for _, chunk := range []int{1, 7, len(input)} {
		terminal := New(30, 8, 20)
		for at := 0; at < len(input); at += chunk {
			feed(terminal, input[at:min(at+chunk, len(input))])
		}
		terminal.Resize(24, 8)
		expectText(t, terminal, "  PID USER     COMMAND\n    1 root     systemd\n    2 root     kthreadd\n$")
		expectCursor(t, terminal, 2, 3)
		for x, c := range terminal.Row(0).Cells {
			if c.Attr&Inverse == 0 {
				t.Fatalf("chunk %d: the header's reverse video stops at column %d of 24", chunk, x)
			}
		}
		// The header's text no longer fits: it wraps, and only its text does.
		terminal.Resize(12, 8)
		expectText(t, terminal, "  PID USER\n   COMMAND\n    1 root\n   systemd\n    2 root\n   kthreadd\n$")
		if terminal.Row(1).Wrapped || !terminal.Row(0).Wrapped {
			t.Fatalf("chunk %d: the header wraps into %v rows", chunk, []bool{terminal.Row(0).Wrapped, terminal.Row(1).Wrapped})
		}
		checkInvariants(t, terminal)
	}
}
