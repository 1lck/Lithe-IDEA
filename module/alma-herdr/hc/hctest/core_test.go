//go:build unix

package hctest

import (
	"testing"

	"alma-herdr/pty"
)

func TestPaintRestoresCursorPosition(t *testing.T) {
	term := &terminal{screen: pty.NewScreen(40, 5)}
	if _, err := term.screen.Write([]byte("line 0\r\nline 1\r\n")); err != nil {
		t.Fatal(err)
	}

	viewer := pty.NewScreen(40, 5)
	if _, err := viewer.Write(term.paint(100)); err != nil {
		t.Fatal(err)
	}
	if _, err := viewer.Write([]byte("line 2\r\n")); err != nil {
		t.Fatal(err)
	}

	got := viewer.Snapshot().Lines[:3]
	want := []string{"line 0", "line 1", "line 2"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %q, want %q (all: %q)", i, got[i], want[i], got)
		}
	}
}
