package editorview

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// insertSnippet puts text with stops, counted in text, at the start of a view.
func insertSnippet(t *testing.T, after, text string, stops ...TextSpan) *View {
	t.Helper()
	v := newTestView(t, after)
	change := PrepareTextChange(v.TextSnapshot(), text+after, len(text)).WithStops(stops)
	if !v.ApplyTextChange(change) {
		t.Fatal("the snippet was not inserted")
	}
	return v
}

func pressKey(v *View, key gfx.Key, modifiers gfx.Modifiers) {
	v.Key(gfx.KeyEvent{Target: v.cfg.HitID, Key: key, Modifiers: modifiers})
}

func expectSelection(t *testing.T, v *View, start, end int) {
	t.Helper()
	if gotStart, gotEnd := v.Selection(); gotStart != start || gotEnd != end {
		t.Fatalf("selection = %d-%d, want %d-%d in %q", gotStart, gotEnd, start, end, v.text.String())
	}
}

func TestTabVisitsTheStopsOfASnippet(t *testing.T) {
	// f(a, b) with the stops a, b and the end.
	v := insertSnippet(t, "\nrest", "f(a, b)", TextSpan{2, 3}, TextSpan{5, 6}, TextSpan{7, 7})
	expectSelection(t, v, 2, 3)
	v.typeText("first")
	pressKey(v, gfx.KeyTab, 0)
	expectSelection(t, v, 9, 10)
	pressKey(v, gfx.KeyTab, gfx.ModifierShift)
	expectSelection(t, v, 2, 7)
	pressKey(v, gfx.KeyTab, 0)
	v.typeText("x")
	pressKey(v, gfx.KeyTab, 0)
	expectSelection(t, v, 11, 11)
	if got := v.text.String(); got != "f(first, x)\nrest" {
		t.Fatalf("text = %q", got)
	}
	// The last stop ended the snippet, so Tab indents again.
	pressKey(v, gfx.KeyTab, 0)
	if got := v.text.String(); got == "f(first, x)\nrest" {
		t.Fatal("Tab after the last stop typed nothing")
	}
}

func TestASnippetEndsWhenTheUserGoesElsewhere(t *testing.T) {
	stops := []TextSpan{{2, 3}, {5, 6}, {7, 7}}
	for name, leave := range map[string]func(*View){
		"escape":     func(v *View) { pressKey(v, gfx.KeyEscape, 0) },
		"caret":      func(v *View) { v.SetSelection(10, 10) },
		"other edit": func(v *View) { v.ApplyEdits([]TextEdit{{Range: Range{Start: 9, End: 9}, Text: "y"}}) },
		"reload": func(v *View) {
			v.MarkSaved(v.TextSnapshot())
			v.Reload(Prepare([]byte("f(a, b)\nother")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := insertSnippet(t, "\nrest", "f(a, b)", stops...)
			leave(v)
			before := v.text.String()
			pressKey(v, gfx.KeyTab, 0)
			if v.text.String() == before {
				t.Fatalf("Tab still moved between stops in %q", before)
			}
		})
	}
}

func TestReplacingADefaultTextDropsTheStopsInside(t *testing.T) {
	// g(h(b)) with the stops h(b), b inside it, and the end.
	v := insertSnippet(t, "", "g(h(b))", TextSpan{2, 6}, TextSpan{4, 5}, TextSpan{7, 7})
	v.typeText("z")
	pressKey(v, gfx.KeyTab, 0)
	expectSelection(t, v, 3, 3)
	pressKey(v, gfx.KeyTab, 0)
	expectSelection(t, v, 4, 4)
}
