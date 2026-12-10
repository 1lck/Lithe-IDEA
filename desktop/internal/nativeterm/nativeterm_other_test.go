//go:build !darwin

package nativeterm

import "testing"

func TestNonDarwinReadAndANSIReturnEmpty(t *testing.T) {
	if colors, ok := read(); ok || colors != (Colors{}) {
		t.Fatalf("read() = (%+v, %v), want zero Colors and false on non-darwin", colors, ok)
	}
	if got := ANSI(); got != nil {
		t.Fatalf("ANSI() = %+v, want nil on non-darwin", got)
	}
}
