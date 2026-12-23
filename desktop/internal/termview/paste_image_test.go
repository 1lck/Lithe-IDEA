package termview

import (
	"errors"
	"testing"
)

func liveTestView(t *testing.T, c Config) (*View, *fakeShell, *peer) {
	t.Helper()
	process := &fakeShell{done: make(chan struct{})}
	c.Open = func(int, int) (Stream, error) { return process, nil }
	v := testView(c)
	t.Cleanup(func() { v.Close() })
	v.Start()
	return v, process, v.native.(*peer)
}
func TestPasteWithoutTextAsksForAPictureFirst(t *testing.T) {
	for _, taken := range []bool{true, false} {
		asked := 0
		v, p, _ := liveTestView(t, Config{Clipboard: func() (string, error) { return "", nil }, PasteImage: func() bool { asked++; return taken }})
		v.PasteClipboard()
		if asked != 1 || len(p.input) != 0 {
			t.Fatalf("taken %v, picture callbacks %d, input %q", taken, asked, p.input)
		}
	}
}
func TestPasteAsksForAPictureOnlyWithoutText(t *testing.T) {
	asked := 0
	v, p, _ := liveTestView(t, Config{Clipboard: func() (string, error) { return "ls", nil }, PasteImage: func() bool { asked++; return false }})
	v.PasteClipboard()
	if asked != 0 || string(p.input) != "ls" {
		t.Fatal("text did not take priority")
	}
	v.cfg.Clipboard = func() (string, error) { return "", errors.New("no text flavor") }
	v.PasteClipboard()
	if asked != 1 || string(p.input) != "ls" {
		t.Fatal("unexpected input after clipboard failure")
	}
	if v.Paste("command\r") || v.Paste("\x1b[200~") {
		t.Fatal("raw paste injected control bytes")
	}
}
func TestEndedTerminalOffersNoPicturePaste(t *testing.T) {
	v, p, _ := liveTestView(t, Config{Clipboard: func() (string, error) { return "", nil }, PasteImage: func() bool { t.Fatal("picture requested after exit"); return false }})
	close(p.done)
	v.Pump()
	v.PasteClipboard()
}
