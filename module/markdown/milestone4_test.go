//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/gfx"
)

func TestMilestone4FindAndReplaceInPreviewAndSplit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "---\ntitle: alpha\n---\n\n# Alpha heading\n\nalpha beta alpha_2 ALPHA\n\n| Col |\n| --- |\n| alpha |\n"
		h, s := openLiveEditor(t, src)
		w := h.w
		v := w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())

		// Host message parser handles generic processView "find" messages.
		action, replace, ok := parseHostFindMessage([]byte(`{"type":"find","replace":true}`))
		if !ok || action != "find" || !replace {
			t.Fatalf("parseHostFindMessage = (%q, %v, %v)", action, replace, ok)
		}

		// Open find bar in Preview mode: hidden Front Matter "alpha" is excluded!
		w.openFindBar(false)
		w.find.query.SetText("alpha")
		w.find.lastRev = -1
		w.recomputeFindMatches(true)
		check(s.Frame())
		// Body matches: "Alpha" (heading), "alpha", "alpha"_2, "ALPHA", "alpha" (table) = 5.
		if len(w.find.matches) != 5 {
			t.Fatalf("case-insensitive body matches = %d, want 5 (%+v)", len(w.find.matches), w.find.matches)
		}
		for _, m := range w.find.matches {
			if m.Start < w.fmOffset {
				t.Fatalf("find matched hidden front matter at %d (fmOffset=%d)", m.Start, w.fmOffset)
			}
		}

		// Whole-word + match-case narrows to exact lowercase "alpha" (2 matches: prose + table).
		w.find.matchCase = true
		w.find.wholeWord = true
		w.recomputeFindMatches(true)
		check(s.Frame())
		if len(w.find.matches) != 2 {
			t.Fatalf("case-sensitive whole-word matches = %d, want 2", len(w.find.matches))
		}
		firstMatch := w.find.matches[0]
		a, b := v.Selection()
		if a != firstMatch.Start || b != firstMatch.End {
			t.Fatalf("active match selection = (%d,%d), want (%d,%d)", a, b, firstMatch.Start, firstMatch.End)
		}

		// Step next lands on table match, step prev wraps cleanly back.
		w.stepFindMatch(1)
		a, b = v.Selection()
		if a != w.find.matches[1].Start || b != w.find.matches[1].End {
			t.Fatalf("second match selection = (%d,%d), want (%d,%d)", a, b, w.find.matches[1].Start, w.find.matches[1].End)
		}
		w.stepFindMatch(-1)

		// Replace All replaces both exact matches in ONE undoable host edit.
		w.find.replace = true
		w.find.replacement.SetText("omega")
		check(s.Frame())
		if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
			if err := s.Screenshot(filepath.Join(dir, "find-replace-bar.png")); err != nil {
				t.Fatal(err)
			}
		}
		if !w.replaceAllFindMatches() {
			t.Fatal("replaceAllFindMatches failed")
		}
		h.acceptEdit()
		for len(w.edits) > 0 {
			h.dispatch()
		}
		check(s.Frame())
		got := w.draftText()
		if !strings.Contains(got, "title: alpha") {
			t.Fatalf("front matter should stay untouched: %q", got)
		}
		if !strings.Contains(got, "omega beta alpha_2 ALPHA") || !strings.Contains(got, "| omega |") {
			t.Fatalf("replaceAll result unexpected: %q", got)
		}

		// Escape closes the find bar cleanly.
		if !w.findShortcut(gfx.KeyEvent{Key: gfx.KeyEscape}) {
			t.Fatal("Escape should close open find bar")
		}
		if w.find.open {
			t.Fatal("find bar stayed open after Escape")
		}
	})
}

func TestMilestone4VisibilitySwitchPreservesStateWithoutReload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b strings.Builder
		for range 40 {
			b.WriteString("Long paragraph content to allow vertical scrolling cleanly.\n\n")
		}
		h, s := openLiveEditor(t, b.String())
		w := h.w
		v := w.sourceView
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())
		v.SetScrollOffset(0, 260)
		_, beforeY := v.ScrollOffset()
		if beforeY < 100 {
			t.Fatalf("expected scrolled offset, got %v", beforeY)
		}

		// Simulate active watch + tab switch hide -> show.
		w.watch = new(lithe.Subscription)
		defer func() { w.watch = nil }()
		w.watchFailed = false
		w.refreshPending = false
		w.m.hearMessage([]byte(`{"type":"visibility","visible":false}`), &w.around)
		if !w.around.hidden {
			t.Fatal("expected hidden=true")
		}
		wasHidden := w.around.hidden
		w.m.hearMessage([]byte(`{"type":"visibility","visible":true}`), &w.around)
		if w.around.hidden {
			t.Fatal("expected hidden=false")
		}
		if wasHidden && !w.around.hidden && w.needsRefreshOnShow() {
			t.Fatal("tab switch with live watch should NOT trigger full reload")
		}
		check(s.Frame())
		_, afterY := v.ScrollOffset()
		if afterY != beforeY {
			t.Fatalf("scroll jumped across tab switch: got %v, want %v", afterY, beforeY)
		}
	})
}
