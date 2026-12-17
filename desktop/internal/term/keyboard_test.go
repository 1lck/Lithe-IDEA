package term

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

// A reconnect keeps the screen but not the old program: the flags a program
// pushed for its shell must not be inherited by the next one.
func TestResetKeyboardDropsTheModesAndStacksOfBothScreens(t *testing.T) {
	term := newTerm(20, 3)
	feed(term, "\x1b[=1u\x1b[>2u\x1b[>4u")
	if term.KeyboardFlags() != 4 || len(term.scr.kittyStack) != 2 {
		t.Fatalf("flags=%d stack=%d before the reset", term.KeyboardFlags(), len(term.scr.kittyStack))
	}
	feed(term, "\x1b[?1049h\x1b[=8u")
	term.ResetKeyboard()
	for _, screen := range []*screen{&term.main, &term.alt} {
		if screen.kittyFlags != 0 || len(screen.kittyStack) != 0 {
			t.Fatalf("screen kept flags=%d stack=%d", screen.kittyFlags, len(screen.kittyStack))
		}
	}
}

func TestKittyKeyboardFlagsPerScreenAndStack(t *testing.T) {
	term := newTerm(20, 3)
	var replies []string
	term.SetReply(func(b []byte) { replies = append(replies, string(b)) })

	feed(term, "\x1b[=1u\x1b[?u")
	if term.KeyboardFlags() != 1 || len(replies) != 1 || replies[0] != "\x1b[?1u" {
		t.Fatalf("flags=%d replies=%q", term.KeyboardFlags(), replies)
	}
	feed(term, "\x1b[>2u\x1b[?u")
	if term.KeyboardFlags() != 2 || replies[1] != "\x1b[?2u" {
		t.Fatalf("pushed flags=%d replies=%q", term.KeyboardFlags(), replies)
	}
	feed(term, "\x1b[<u\x1b[?u")
	if term.KeyboardFlags() != 0 || replies[2] != "\x1b[?0u" {
		t.Fatalf("popped flags=%d replies=%q", term.KeyboardFlags(), replies)
	}
	feed(term, "\x1b[=1u\x1b[=2;2u")
	if term.KeyboardFlags() != 3 {
		t.Fatalf("set mode 2 left flags %d", term.KeyboardFlags())
	}
	feed(term, "\x1b[=2;3u")
	if term.KeyboardFlags() != 1 {
		t.Fatalf("set mode 3 left flags %d", term.KeyboardFlags())
	}

	feed(term, "\x1b[?1049h")
	if term.KeyboardFlags() != 0 {
		t.Fatalf("the alternate screen inherited flags %d", term.KeyboardFlags())
	}
	feed(term, "\x1b[=8u\x1b[?1049l")
	if term.KeyboardFlags() != 1 {
		t.Fatalf("the main screen lost its flags: %d", term.KeyboardFlags())
	}
	feed(term, "\x1bc")
	if term.KeyboardFlags() != 0 {
		t.Fatalf("full reset kept flags %d", term.KeyboardFlags())
	}
}

func TestEncodeKeyEventFollowsKittyProtocol(t *testing.T) {
	tests := []struct {
		name  string
		event gfx.KeyEvent
		flags uint32
		want  string
	}{
		{"legacy escape", gfx.KeyEvent{Key: gfx.KeyEscape}, 0, "\x1b"},
		{"legacy raw shifted text", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: "x", Typed: "X"}, 0, "X"},
		{"legacy raw release", gfx.KeyEvent{Text: "x", Typed: "x", Release: true}, 0, ""},
		{"kitty escape", gfx.KeyEvent{Key: gfx.KeyEscape}, 1, "\x1b[27u"},
		{"kitty escape release", gfx.KeyEvent{Key: gfx.KeyEscape, Release: true}, 1 | 2, "\x1b[27;1:3u"},
		{"alt x", gfx.KeyEvent{Modifiers: gfx.ModifierAlt, Text: "x"}, 1, "\x1b[120;3u"},
		{"control c", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: "c"}, 1, "\x1b[99;5u"},
		{"control shift c", gfx.KeyEvent{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Text: "c", Typed: "C"}, 1, "\x1b[99;6u"},
		{"shift alt x", gfx.KeyEvent{Modifiers: gfx.ModifierShift | gfx.ModifierAlt, Text: "x", Typed: "X"}, 1, "\x1b[120;4u"},
		{"shift x stays text", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: "x", Typed: "X"}, 1, "X"},
		{"plain x stays text", gfx.KeyEvent{Text: "x", Typed: "x"}, 1, "x"},
		{"all keys x", gfx.KeyEvent{Text: "x", Typed: "x"}, 8, "\x1b[120u"},
		{"all keys shifted x", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: "x", Typed: "X"}, 8 | 4, "\x1b[120:88;2u"},
		{"all keys control c press", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: "c"}, 8 | 2, "\x1b[99;5:1u"},
		{"all keys control c release", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: "c", Release: true}, 8 | 2, "\x1b[99;5:3u"},
		{"text release without all keys", gfx.KeyEvent{Text: "x", Typed: "x", Release: true}, 1 | 2, ""},
		{"enter stays carriage return", gfx.KeyEvent{Key: gfx.KeyEnter}, 1, "\r"},
		{"shift enter is an escape code", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 1, "\x1b[13;2u"},
		{"shift enter with event types", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 1 | 2 | 4, "\x1b[13;2:1u"},
		{"alt enter is an escape code", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt}, 1, "\x1b[13;3u"},
		{"control enter is an escape code", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl}, 1, "\x1b[13;5u"},
		{"shift alt enter is an escape code", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift | gfx.ModifierAlt}, 1, "\x1b[13;4u"},
		{"control alt enter is an escape code", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl | gfx.ModifierAlt}, 1, "\x1b[13;7u"},
		{"shift enter without flags stays carriage return", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 0, "\r"},
		{"control enter without flags stays carriage return", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl}, 0, "\r"},
		{"control shift enter without flags stays carriage return", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl | gfx.ModifierShift}, 0, "\r"},
		{"shift alt enter without flags stays alt return", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift | gfx.ModifierAlt}, 0, "\x1b\r"},
		{"control alt enter without flags stays alt return", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl | gfx.ModifierAlt}, 0, "\x1b\r"},
		{"all keys enter", gfx.KeyEvent{Key: gfx.KeyEnter}, 8, "\x1b[13u"},
		{"all keys enter release", gfx.KeyEvent{Key: gfx.KeyEnter, Release: true}, 8 | 2, "\x1b[13;1:3u"},
		{"arrow", gfx.KeyEvent{Key: gfx.KeyUp}, 1, "\x1b[A"},
		{"control arrow", gfx.KeyEvent{Key: gfx.KeyUp, Modifiers: gfx.ModifierControl}, 1, "\x1b[1;5A"},
		{"control arrow press", gfx.KeyEvent{Key: gfx.KeyUp, Modifiers: gfx.ModifierControl}, 1 | 2, "\x1b[1;5:1A"},
		{"control arrow release", gfx.KeyEvent{Key: gfx.KeyUp, Modifiers: gfx.ModifierControl, Release: true}, 1 | 2, "\x1b[1;5:3A"},
		{"F5 press", gfx.KeyEvent{Key: gfx.KeyF5}, 1 | 2, "\x1b[15;1:1~"},
		{"insert all keys", gfx.KeyEvent{Key: gfx.KeyInsert}, 8, "\x1b[2~"},
		{"space stays text", gfx.KeyEvent{Key: gfx.KeySpace, Text: " "}, 1, " "},
		{"control space", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierControl, Text: " "}, 1, "\x1b[32;5u"},
		{"associated text", gfx.KeyEvent{Text: "x", Typed: "x"}, 8 | 16, "\x1b[120;1;120u"},
		{"shift modifier key", gfx.KeyEvent{Key: gfx.KeyShiftLeft, Modifiers: gfx.ModifierShift}, 8, "\x1b[57441;2u"},
		{"meta modifier key", gfx.KeyEvent{Key: gfx.KeyMetaLeft, Modifiers: gfx.ModifierMeta}, 8, "\x1b[57444;9u"},
		{"command chord", gfx.KeyEvent{Modifiers: gfx.ModifierMeta, Text: "x"}, 8, "\x1b[120;9u"},
		{"command chord disambiguation", gfx.KeyEvent{Modifiers: gfx.ModifierMeta, Text: "x"}, 1, "\x1b[120;9u"},
		{"command press with event types", gfx.KeyEvent{Modifiers: gfx.ModifierMeta, Text: "j"}, 1 | 2, "\x1b[106;9:1u"},
		{"command release with event types", gfx.KeyEvent{Modifiers: gfx.ModifierMeta, Text: "j", Release: true}, 1 | 2, "\x1b[106;9:3u"},
		{"command enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierMeta}, 1, "\x1b[13;9u"},
		{"legacy command chord", gfx.KeyEvent{Modifiers: gfx.ModifierMeta, Text: "x"}, 0, ""},
		{"legacy command left", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta}, 0, "\x01"},
		{"legacy command left release", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta, Release: true}, 0, ""},
		{"kitty command left", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta}, 1, "\x1b[1;9D"},
		{"kitty command right", gfx.KeyEvent{Key: gfx.KeyRight, Modifiers: gfx.ModifierMeta}, 1 | 4, "\x1b[1;9C"},
		{"kitty command backspace repeat", gfx.KeyEvent{Key: gfx.KeyBackspace, Modifiers: gfx.ModifierMeta, Repeat: true}, 1 | 2, "\x1b[127;9:2u"},
		{"kitty command left release", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta, Release: true}, 1 | 2, "\x1b[1;9:3D"},
		{"kitty command shift left", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta | gfx.ModifierShift}, 1, "\x1b[1;10D"},
		{"all keys command left", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta}, 8, "\x1b[1;9D"},
		{"all keys command backspace", gfx.KeyEvent{Key: gfx.KeyBackspace, Modifiers: gfx.ModifierMeta}, 8, "\x1b[127;9u"},
		{"all keys command left press", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta}, 8 | 2, "\x1b[1;9:1D"},
		{"all keys command left release", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta, Release: true}, 8 | 2, "\x1b[1;9:3D"},
		{"all keys command shift left", gfx.KeyEvent{Key: gfx.KeyLeft, Modifiers: gfx.ModifierMeta | gfx.ModifierShift}, 8, "\x1b[1;10D"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := string(EncodeKeyEvent(test.event, test.flags, false, DeleteByte)); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestKittyQueryRoundTripsWithoutBreakingLegacyKeys(t *testing.T) {
	term := newTerm(20, 3)
	var replies []string
	term.SetReply(func(b []byte) { replies = append(replies, string(b)) })
	feed(term, "\x1b[>1u")
	feed(term, "\x1b[?u")
	if strings.Join(replies, "|") != "\x1b[?1u" {
		t.Fatalf("replies = %q", replies)
	}
	if got := string(EncodeKeyEvent(gfx.KeyEvent{Key: gfx.KeyEscape}, term.KeyboardFlags(), false, DeleteByte)); got != "\x1b[27u" {
		t.Fatalf("escape with flags = %q", got)
	}
}

func TestKittySequencesMayBeSplitAcrossWrites(t *testing.T) {
	term := newTerm(20, 3)
	var replies []string
	term.SetReply(func(b []byte) { replies = append(replies, string(b)) })
	for _, part := range []string{"\x1b[=1", "u\x1b[=2;", "2u\x1b[?", "u"} {
		feed(term, part)
	}
	if term.KeyboardFlags() != 3 || strings.Join(replies, "|") != "\x1b[?3u" {
		t.Fatalf("flags=%d replies=%q", term.KeyboardFlags(), replies)
	}
}

func TestModifyOtherKeysNegotiationAndReset(t *testing.T) {
	term := newTerm(20, 3)
	var replies []string
	term.SetReply(func(b []byte) { replies = append(replies, string(b)) })

	feed(term, "\x1b[?4m")
	if term.ModifyOtherKeys() != 0 || strings.Join(replies, "|") != "\x1b[>4;0m" {
		t.Fatalf("initial level=%d replies=%q", term.ModifyOtherKeys(), replies)
	}
	replies = nil

	feed(term, "\x1b[>4;1m\x1b[?4m\x1b[>4;2m\x1b[?4m")
	if term.ModifyOtherKeys() != 2 || strings.Join(replies, "|") != "\x1b[>4;1m|\x1b[>4;2m" {
		t.Fatalf("after set level=%d replies=%q", term.ModifyOtherKeys(), replies)
	}

	// Unrelated resources and out-of-range levels leave modifyOtherKeys intact.
	feed(term, "\x1b[>2;1m\x1b[>4;9m\x1b[>n\x1b[>2n")
	if term.ModifyOtherKeys() != 2 {
		t.Fatalf("unrelated sequences changed level to %d, want 2", term.ModifyOtherKeys())
	}

	// CSI > 4 n ("Disable key modifier options", resource value -1), CSI > 4 m
	// and CSI > m all disable modifyOtherKeys.
	replies = nil
	feed(term, "\x1b[>4n\x1b[?4m")
	if term.ModifyOtherKeys() != 0 || strings.Join(replies, "|") != "\x1b[>4;0m" {
		t.Fatalf("CSI > 4 n left level=%d replies=%q", term.ModifyOtherKeys(), replies)
	}
	feed(term, "\x1b[>4;1m\x1b[>2;4n")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("CSI > 2;4 n left level=%d, want 0", term.ModifyOtherKeys())
	}
	feed(term, "\x1b[>4;2m\x1b[>4m")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("CSI > 4 m left level=%d, want 0", term.ModifyOtherKeys())
	}
	feed(term, "\x1b[>4;2m\x1b[>m")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("CSI > m left level=%d, want 0", term.ModifyOtherKeys())
	}

	// Direction 1: enabling modifyOtherKeys before entering the alternate
	// screen preserves the negotiated mode inside the alternate screen.
	replies = nil
	feed(term, "\x1b[>4;2m\x1b[?1049h\x1b[?4m")
	if term.ModifyOtherKeys() != 2 || strings.Join(replies, "|") != "\x1b[>4;2m" {
		t.Fatalf("alt screen lost modifyOtherKeys: level=%d replies=%q", term.ModifyOtherKeys(), replies)
	}
	// Direction 2: disabling modifyOtherKeys while on the alternate screen
	// keeps it disabled after returning to the main screen (no leak to shell).
	replies = nil
	feed(term, "\x1b[>4n\x1b[?1049l\x1b[?4m")
	if term.ModifyOtherKeys() != 0 || strings.Join(replies, "|") != "\x1b[>4;0m" {
		t.Fatalf("main screen re-enabled modifyOtherKeys after alt disable: level=%d replies=%q", term.ModifyOtherKeys(), replies)
	}

	// Enabling on the alternate screen also persists across leaving it until
	// the program disables it (or a reset / prompt reclaim clears it).
	feed(term, "\x1b[?1049h\x1b[>4;1m\x1b[?1049l")
	if term.ModifyOtherKeys() != 1 {
		t.Fatalf("leaving alt screen dropped modifyOtherKeys: level=%d, want 1", term.ModifyOtherKeys())
	}
	feed(term, "\x1b[>4m")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("CSI > 4 m on main screen left level=%d, want 0", term.ModifyOtherKeys())
	}

	// DECSTR soft reset, ResetKeyboard and RIS full reset all clear modifyOtherKeys.
	feed(term, "\x1b[>4;1m\x1b[!p")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("soft reset left level=%d, want 0", term.ModifyOtherKeys())
	}
	feed(term, "\x1b[>4;2m\x1b[?1049h")
	term.ResetKeyboard()
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("ResetKeyboard left alt level=%d, want 0", term.ModifyOtherKeys())
	}
	feed(term, "\x1b[?1049l")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("ResetKeyboard left main level=%d, want 0", term.ModifyOtherKeys())
	}
	feed(term, "\x1b[>4;2m\x1bc")
	if term.ModifyOtherKeys() != 0 {
		t.Fatalf("full reset left level=%d, want 0", term.ModifyOtherKeys())
	}
}

func TestEncodeKeyEventModifyOtherKeys(t *testing.T) {
	tests := []struct {
		name  string
		event gfx.KeyEvent
		kitty uint32
		mok   uint8
		want  string
	}{
		// Level 0: legacy encoding (no ;2u / ;5u leak in plain shells).
		{"legacy shift enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 0, 0, "\r"},
		{"legacy ctrl enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl}, 0, 0, "\r"},
		{"legacy alt enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt}, 0, 0, "\x1b\r"},
		{"legacy shift space named key", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierShift}, 0, 0, " "},
		{"legacy shift space text key", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: " ", Typed: " "}, 0, 0, " "},

		// Level 1: chords without a distinct legacy encoding.
		{"mok1 shift enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 0, 1, "\x1b[27;2;13~"},
		{"mok1 ctrl enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl}, 0, 1, "\x1b[27;5;13~"},
		{"mok1 ctrl shift enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl | gfx.ModifierShift}, 0, 1, "\x1b[27;6;13~"},
		{"mok1 alt enter stays legacy", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt}, 0, 1, "\x1b\r"},
		{"mok1 plain enter stays carriage return", gfx.KeyEvent{Key: gfx.KeyEnter}, 0, 1, "\r"},
		{"mok1 shift tab stays backtab", gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}, 0, 1, "\x1b[Z"},
		{"mok1 ctrl tab", gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierControl}, 0, 1, "\x1b[27;5;9~"},
		{"mok1 shift space named key", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierShift}, 0, 1, "\x1b[27;2;32~"},
		{"mok1 shift space text key", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: " ", Typed: " "}, 0, 1, "\x1b[27;2;32~"},
		{"mok1 ctrl space named key stays legacy", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierControl}, 0, 1, "\x00"},
		{"mok1 ctrl space text key stays legacy", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: " "}, 0, 1, "\x00"},
		{"mok1 ctrl shift space named key", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierControl | gfx.ModifierShift}, 0, 1, "\x1b[27;6;32~"},
		{"mok1 ctrl shift space text key", gfx.KeyEvent{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Text: " ", Typed: " "}, 0, 1, "\x1b[27;6;32~"},
		{"mok1 ctrl shift a", gfx.KeyEvent{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Text: "a", Typed: "A"}, 0, 1, "\x1b[27;6;65~"},
		{"mok1 ctrl 1", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: "1"}, 0, 1, "\x1b[27;5;49~"},
		{"mok1 ctrl c stays legacy", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: "c"}, 0, 1, "\x03"},
		{"mok1 ctrl underscore stays legacy", gfx.KeyEvent{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Text: "_", Typed: "_"}, 0, 1, "\x1f"},
		{"mok1 shift a stays text", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: "a", Typed: "A"}, 0, 1, "A"},

		// Level 2: all modified special and printable keys except bare Shift text and Shift+Tab.
		{"mok2 shift enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 0, 2, "\x1b[27;2;13~"},
		{"mok2 alt enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt}, 0, 2, "\x1b[27;3;13~"},
		{"mok2 ctrl enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierControl}, 0, 2, "\x1b[27;5;13~"},
		{"mok2 shift tab stays backtab", gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierShift}, 0, 2, "\x1b[Z"},
		{"mok2 alt tab", gfx.KeyEvent{Key: gfx.KeyTab, Modifiers: gfx.ModifierAlt}, 0, 2, "\x1b[27;3;9~"},
		{"mok2 ctrl backspace", gfx.KeyEvent{Key: gfx.KeyBackspace, Modifiers: gfx.ModifierControl}, 0, 2, "\x1b[27;5;127~"},
		{"mok2 shift space named key", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierShift}, 0, 2, "\x1b[27;2;32~"},
		{"mok2 shift space text key", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: " ", Typed: " "}, 0, 2, "\x1b[27;2;32~"},
		{"mok2 shift space typed only", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Typed: " "}, 0, 2, "\x1b[27;2;32~"},
		{"mok2 ctrl space named key", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierControl}, 0, 2, "\x1b[27;5;32~"},
		{"mok2 ctrl space text key", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: " "}, 0, 2, "\x1b[27;5;32~"},
		{"mok2 alt space named key", gfx.KeyEvent{Key: gfx.KeySpace, Modifiers: gfx.ModifierAlt}, 0, 2, "\x1b[27;3;32~"},
		{"mok2 alt space text key", gfx.KeyEvent{Modifiers: gfx.ModifierAlt, Text: " "}, 0, 2, "\x1b[27;3;32~"},
		{"mok2 plain space text key", gfx.KeyEvent{Text: " ", Typed: " "}, 0, 2, " "},
		{"mok2 ctrl c", gfx.KeyEvent{Modifiers: gfx.ModifierControl, Text: "c"}, 0, 2, "\x1b[27;5;99~"},
		{"mok2 ctrl underscore", gfx.KeyEvent{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Text: "_", Typed: "_"}, 0, 2, "\x1b[27;6;95~"},
		{"mok2 alt x", gfx.KeyEvent{Modifiers: gfx.ModifierAlt, Text: "x"}, 0, 2, "\x1b[27;3;120~"},
		{"mok2 shift a stays text", gfx.KeyEvent{Modifiers: gfx.ModifierShift, Text: "a", Typed: "A"}, 0, 2, "A"},
		{"mok2 release ignored", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift, Release: true}, 0, 2, ""},
		{"mok2 modifier key ignored", gfx.KeyEvent{Key: gfx.KeyShiftLeft, Modifiers: gfx.ModifierShift}, 0, 2, ""},

		// Kitty protocol takes precedence over modifyOtherKeys when both are set.
		{"kitty overrides mok2 shift enter", gfx.KeyEvent{Key: gfx.KeyEnter, Modifiers: gfx.ModifierShift}, 1, 2, "\x1b[13;2u"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := string(EncodeKeyEventWithModifyOtherKeys(test.event, test.kitty, test.mok, false, DeleteByte))
			if got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func BenchmarkEncodeKittyKey(b *testing.B) {
	event := gfx.KeyEvent{Modifiers: gfx.ModifierControl | gfx.ModifierShift, Text: "c", Typed: "C"}
	b.ReportAllocs()
	for b.Loop() {
		_ = EncodeKeyEvent(event, 1|2|8|16, false, DeleteByte)
	}
}

// The byte a host chose for Backspace is the key's legacy form, so it is kept
// by every keyboard mode that still sends legacy bytes.
func TestKittyModesKeepTheHostsBackspaceByte(t *testing.T) {
	press := gfx.KeyEvent{Key: gfx.KeyBackspace}
	for _, test := range []struct {
		flags uint32
		want  string
	}{
		{0, "\b"},
		{1 | 2 | 4, "\b"},
		{8, "\x1b[127u"},
	} {
		if got := string(EncodeKeyEvent(press, test.flags, false, CtrlHByte)); got != test.want {
			t.Errorf("flags %d: got %q, want %q", test.flags, got, test.want)
		}
	}
}
