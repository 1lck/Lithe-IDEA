package pty

import (
	"fmt"
	"strings"
	"testing"

	"alma-herdr/core"
)

func kept(s *Screen) []string {
	snap := s.Snapshot()
	var out []string
	for _, row := range s.HistoryRows(snap.AboveFirst, snap.Above) {
		var b strings.Builder
		for _, c := range row {
			if c.Rune != 0 {
				b.WriteRune(c.Rune)
			}
		}
		out = append(out, b.String())
	}
	return out
}

func TestLinesThatLeaveTheScreenAreKept(t *testing.T) {
	s := NewScreen(20, 3)
	s.WriteString("one\r\n\x1b[1;32m二\x1b[0m two\r\nthree\r\nfour\r\nfive")
	if got := kept(s); strings.Join(got, "|") != "one|二 two" {
		t.Fatalf("kept %q", got)
	}
	row := s.HistoryRows(1, 1)[0]
	if c := row[0]; c.Rune != '二' || c.Width != 2 || !c.Bold || c.FG != core.EncodeCellANSI(2) || row[1].Width != 0 || row[3].Bold {
		t.Fatalf("the styles are lost: %+v", row)
	}
	if rows := s.HistoryRows(-1, 4); rows[0] != nil || rows[1] == nil || rows[3] != nil {
		t.Fatalf("lines that are not kept must be nil: %v", rows)
	}
}

func TestOnlyTheTopOfTheMainScreenGoesToTheHistory(t *testing.T) {
	for _, tc := range []struct{ name, output, want string }{
		{"a region at the top", "\x1b[1;2r\x1b[2;1H\r\nnew", "a"},
		{"scroll up", "\x1b[2S", "a|b"},
		{"a region further down", "\x1b[2;3r\x1b[3;1H\r\nnew", ""},
		{"deleted lines", "\x1b[H\x1b[2M", ""},
		{"the alternate screen", "\x1b[?1049h\r\n\r\n\r\n\r\n\x1b[?1049l", ""},
		{"an erased screen", "\x1b[2J", ""},
		{"erased history", "\x1b[2S\x1b[3J", ""},
		{"a reset", "\x1b[2S\x1bc", ""},
	} {
		s := NewScreen(20, 3)
		s.WriteString("a\r\nb\r\nc")
		s.WriteString(tc.output)
		if got := strings.Join(kept(s), "|"); got != tc.want {
			t.Errorf("%s: kept %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestErasingTheHistoryLeavesTheScreen(t *testing.T) {
	s := NewScreen(20, 2)
	s.WriteString("a\r\nb\r\nc\x1b[3J")
	if got := s.PlainText(); got != "b\nc" {
		t.Fatalf("screen %q", got)
	}
}

func TestAScreenThatGetsLowerKeepsItsTop(t *testing.T) {
	s := NewScreen(20, 4)
	s.WriteString("a\r\nb\r\nc\r\nd")
	s.Resize(20, 2)
	if got, screen := strings.Join(kept(s), "|"), s.PlainText(); got != "a|b" || screen != "c\nd" {
		t.Fatalf("kept %q above %q", got, screen)
	}
	s.Resize(20, 4)
	if got := strings.Join(kept(s), "|"); got != "a|b" {
		t.Fatalf("kept %q", got)
	}
}

func TestLineNumbersStayWhenOldLinesAreDropped(t *testing.T) {
	s := NewScreen(20, 2)
	const printed = 3*HistoryLimit + 17
	for i := range printed {
		s.WriteString(fmt.Sprintf("%d\r\n", i))
	}
	snap := s.Snapshot()
	if snap.Above < HistoryLimit || snap.Above > HistoryLimit*9/8 {
		t.Fatalf("%d lines are kept", snap.Above)
	}
	for _, n := range []int{snap.AboveFirst, snap.AboveFirst + snap.Above - 1} {
		var text string
		for _, c := range s.HistoryRows(n, 1)[0] {
			text += string(c.Rune)
		}
		if text != fmt.Sprint(n) {
			t.Errorf("line %d says %q", n, text)
		}
	}
	s.WriteString("\x1b[3J\r\nx\r\n")
	if after := s.Snapshot(); after.AboveFirst < snap.AboveFirst+snap.Above {
		t.Errorf("numbers are used again: %d after %d", after.AboveFirst, snap.AboveFirst+snap.Above)
	}
}

func TestTheWheelInAFullScreenProgram(t *testing.T) {
	const alt = "\x1b[?1049h"
	for _, tc := range []struct {
		name, modes string
		agent       core.AgentKind
		lines       int
		want        string
	}{
		{"tracks the mouse", alt + "\x1b[?1000h\x1b[?1006h", core.AgentCodex, -2, "\x1b[<64;5;7M\x1b[<64;5;7M"},
		{"in the old encoding", alt + "\x1b[?1002h", core.AgentAgy, 1, "\x1b[M" + string([]byte{32 + 65, 32 + 5, 32 + 7})},
		{"presses arrows", alt + "\x1b[?1007h", core.AgentCodex, 2, "\x1b[B\x1b[B"},
		{"presses arrows in application mode", alt + "\x1b[?1007h\x1b[?1h", core.AgentCodex, -1, "\x1bOA"},
		{"says nothing but scrolls", alt, core.AgentClaude, 1, "\x1b[<65;5;7M"},
		{"does not scroll", alt, core.AgentCodex, 1, ""},
		{"stopped tracking", alt + "\x1b[?1000h\x1b[?1000l", core.AgentCodex, 1, ""},
		{"has lines above it", "\x1b[?1000h\x1b[?1006h", core.AgentClaude, 1, ""},
		{"turned far", alt + "\x1b[?1007h", core.AgentCodex, 99, strings.Repeat("\x1b[B", wheelMost)},
	} {
		s := NewScreen(80, 24)
		s.WriteString(tc.modes)
		if got := string(s.WheelInput(tc.agent, tc.lines, 5, 7)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		if takes := s.terminal(tc.agent).TakesWheel; takes != (tc.want != "") {
			t.Errorf("%s: takes the wheel: %v", tc.name, takes)
		}
	}
}

// BenchmarkPrint is what a program's output costs, most of it scrolling off.
func BenchmarkPrint(b *testing.B) {
	s := NewScreen(120, 40)
	line := []byte("\x1b[32m  ✓\x1b[0m internal/server: 48 passed in \x1b[1m0.31s\x1b[0m, nothing to report about it\r\n")
	b.SetBytes(int64(len(line)))
	b.ReportAllocs()
	for b.Loop() {
		_, _ = s.Write(line)
	}
}

func BenchmarkReadHistoryPage(b *testing.B) {
	s := NewScreen(120, 40)
	for range HistoryLimit {
		s.WriteString("\x1b[32m  ✓\x1b[0m internal/server: 48 passed in \x1b[1m0.31s\x1b[0m, nothing to report about it\r\n")
	}
	b.ReportAllocs()
	for b.Loop() {
		s.HistoryRows(100, 40)
	}
}
