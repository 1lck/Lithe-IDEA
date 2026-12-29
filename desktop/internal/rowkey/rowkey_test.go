package rowkey

import "testing"

// A repeated base gets a numbered key, and a numbered key never repeats a base that another
// row of the list was given as it is.
func TestNextKeepsEveryKeyOfAListUnique(t *testing.T) {
	var keys Keys
	got := []string{
		keys.Next("a"),
		keys.Next("a"),
		keys.Next("a\x001"),
		keys.Next("a"),
		keys.Next("b"),
	}
	want := []string{"a", "a\x001", "a\x001\x001", "a\x002", "b"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("key %d = %q, want %q (all %q)", i, got[i], want[i], got)
		}
	}
	seen := map[string]bool{}
	for _, key := range got {
		if seen[key] {
			t.Fatalf("key %q handed out twice: %q", key, got)
		}
		seen[key] = true
	}
}

// The same rows in the same order get the same keys in every paint, so a row keeps its
// identity across paints.
func TestNextIsStableAcrossPaints(t *testing.T) {
	rows := []string{"x", "y", "x", "x"}
	paint := func() []string {
		var keys Keys
		out := make([]string, len(rows))
		for i, row := range rows {
			out[i] = keys.Next(row)
		}
		return out
	}
	first, second := paint(), paint()
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("row %d named %q, then %q", i, first[i], second[i])
		}
	}
}
