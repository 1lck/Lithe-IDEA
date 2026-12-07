package workbench

import "testing"

func TestInfoExcludeAdditionDeduplicatesCRLFEntries(t *testing.T) {
	existing := []byte("/secret.env\r\n/build/\r\n")
	if addition, ok := infoExcludeAddition(existing, "/secret.env"); ok {
		t.Fatalf("expected CRLF entry to be deduplicated, got addition %q", addition)
	}
	if addition, ok := infoExcludeAddition(existing, "/build/"); ok {
		t.Fatalf("expected CRLF folder entry to be deduplicated, got addition %q", addition)
	}
	addition, ok := infoExcludeAddition(existing, "/new.log")
	if !ok || addition != "/new.log\n" {
		t.Fatalf("got (%q, %v), want (%q, true)", addition, ok, "/new.log\n")
	}
}
