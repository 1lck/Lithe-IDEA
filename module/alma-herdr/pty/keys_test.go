package pty

import (
	"bytes"
	"testing"
)

func TestEncodeKey(t *testing.T) {
	cases := []struct {
		key       string
		appCursor bool
		want      []byte
	}{
		{"enter", false, []byte{'\r'}},
		{"esc", false, []byte{0x1b}},
		{"space", false, []byte{' '}},
		{"tab", false, []byte{'\t'}},
		{"shift+tab", false, []byte("\x1b[Z")},
		{"up", false, []byte("\x1b[A")},
		{"down", false, []byte("\x1b[B")},
		{"up", true, []byte("\x1bOA")},
		{"down", true, []byte("\x1bOB")},
		{"ctrl+k", false, []byte{0x0b}},
		{"ctrl+q", false, []byte{0x11}},
		{"ctrl+c", false, []byte{0x03}},
		{"alt+j", false, []byte{0x1b, 'j'}},
		{"1", false, []byte{'1'}},
		{"y", false, []byte{'y'}},
		{"Y", false, []byte{'Y'}},
		{"f5", false, []byte("\x1b[15~")},
	}
	for _, tc := range cases {
		got := EncodeKey(tc.key, tc.appCursor)
		if !bytes.Equal(got, tc.want) {
			t.Errorf("EncodeKey(%q, %v) = %x, want %x", tc.key, tc.appCursor, got, tc.want)
		}
	}
}

func TestEncodePaste(t *testing.T) {
	if got := string(EncodePaste("hello", false)); got != "hello" {
		t.Fatalf("single line unbracketed = %q", got)
	}
	if got := string(EncodePaste("hello", true)); got != "\x1b[200~hello\x1b[201~" {
		t.Fatalf("single line bracketed = %q", got)
	}
	if got := string(EncodePaste("a\r\nb\nc", false)); got != "\x1b[200~a\rb\rc\x1b[201~" {
		t.Fatalf("multiline paste = %q", got)
	}
}

func TestTerminalKeyInput(t *testing.T) {
	in := TerminalKeyInput(KeyPress{Key: "ArrowUp"})
	if in == nil || len(in.Keys) != 1 || in.Keys[0] != "up" {
		t.Fatalf("ArrowUp = %+v", in)
	}
	in = TerminalKeyInput(KeyPress{Key: "k", Code: "KeyK", Ctrl: true})
	if in == nil || len(in.Keys) != 1 || in.Keys[0] != "ctrl+k" {
		t.Fatalf("Ctrl+K = %+v", in)
	}
	in = TerminalKeyInput(KeyPress{Key: "a", Code: "KeyA"})
	if in != nil {
		t.Fatalf("plain char should return nil, got %+v", in)
	}
	in = TerminalKeyInput(KeyPress{Key: "ArrowLeft", Meta: true})
	if in == nil || len(in.Keys) != 1 || in.Keys[0] != "ctrl+a" {
		t.Fatalf("Meta+Left = %+v", in)
	}
}
