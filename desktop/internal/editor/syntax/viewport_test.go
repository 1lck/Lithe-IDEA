package syntax

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

func TestHighlighterStopsOutsideRequestedRanges(t *testing.T) {
	for _, language := range []string{"go", "json", "toml", "yaml"} {
		t.Run(language, func(t *testing.T) {
			text := rope.FromString(strings.Repeat("value = 42\n", 100_000))
			h := newHighlighter(testSyntax(t, language), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
			defer h.Close()
			display := &countingTokenSource{lineTokenSource: h.ui.tz}
			background := &countingTokenSource{lineTokenSource: h.worker.tz}
			h.ui.tz, h.worker.tz = display, background
			h.step()
			if got := display.calls.Load() + background.calls.Load(); got != 0 {
				t.Fatalf("an unrequested document tokenized %d lines", got)
			}
			h.PrepareRanges([]LineRange{{0, 5}, {90_000, 90_005}}, nil)
			drain(t, h)
			if got := display.calls.Load() + background.calls.Load(); got > 12+replayLimit+segmentLines {
				t.Fatalf("12 requested lines scanned %d lines", got)
			}
			before := display.calls.Load() + background.calls.Load()
			for range 3 {
				h.step()
			}
			if got := display.calls.Load() + background.calls.Load(); got != before {
				t.Fatalf("idle worker continued tokenizing: %d -> %d", before, got)
			}
			next := text.Insert(0, []byte("# title\n"))
			h.Edit(next, 0, 0, 8)
			drain(t, h)
			if got := display.calls.Load() + background.calls.Load() - before; got > 12+replayLimit+segmentLines {
				t.Fatalf("editing restarted a document-wide scan: %d lines", got)
			}
		})
	}
}

func TestHighlighterDropsOffscreenRequests(t *testing.T) {
	text := rope.FromString(strings.Repeat("var value = 42\n", 10_000))
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{LineLimit: -1}, false)
	defer h.Close()
	count := &countingTokenSource{lineTokenSource: h.ui.tz}
	h.ui.tz = count
	h.Prepare(0, 300)
	h.Prepare(9000, 9005)
	drain(t, h)
	if got := count.calls.Load(); got > 6+replayLimit+segmentLines {
		t.Fatalf("old viewport was still tokenized: %d lines", got)
	}
	if h.cache.has(0) {
		t.Fatal("offscreen placeholder survived the viewport change")
	}
	if got := h.Line(nil, 9000); len(got) <= 1 {
		t.Fatalf("new viewport has no keyword colors: %v", got)
	}
}

func TestHighlighterViewportPreservesNearbyMultilineState(t *testing.T) {
	text := rope.FromString("package main\n/* comment\n" + strings.Repeat("inside comment\n", 80) + "*/\nvar answer = 42\n")
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{LineLimit: -1}, false)
	defer h.Close()
	want := reference(h.Syntax(), text)
	for _, span := range []LineRange{{0, 20}, {50, 70}, {75, 84}} {
		h.Prepare(span.First, span.Last)
		drain(t, h)
		for line := span.First; line <= span.Last; line++ {
			if got := pairs(h.Line(nil, line)); !slices.Equal(got, want[line]) {
				t.Fatalf("line %d lost multiline state: %v, want %v", line, got, want[line])
			}
		}
	}
}

func TestViewportCandidatesDoNotRequestFullDocument(t *testing.T) {
	text := rope.FromString("package main\n" + strings.Repeat("var value = (42)\n", 30_000))
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
	defer h.Close()
	h.Prepare(0, 5)
	drain(t, h)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	got, err := h.Candidates(ctx, text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Brackets) != 10 {
		t.Fatalf("visible candidate snapshot contains %d brackets, want 10", len(got.Brackets))
	}
	if end := uint32(text.LineStart(6)); slices.ContainsFunc(got.Brackets, func(b Bracket) bool { return b.Offset >= end }) {
		t.Fatal("candidate consumer scanned an offscreen suffix")
	}
}

func TestViewportCandidatesClipCachedBatches(t *testing.T) {
	text := rope.FromString("package main\n" + strings.Repeat("var value = (42)\n", 1000))
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
	defer h.Close()
	h.Prepare(0, 63)
	drain(t, h)
	h.PrepareRanges([]LineRange{{20, 25}, {900, 905}}, nil)
	drain(t, h)
	got, err := h.Candidates(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Brackets) != 24 || !slices.Equal(got.BracketGroups, []int{0, 12}) {
		t.Fatalf("cached batches were dropped or joined across hidden code: brackets=%d groups=%v", len(got.Brackets), got.BracketGroups)
	}
	for _, b := range got.Brackets {
		line := text.LineOf(int(b.Offset))
		if !(line >= 20 && line <= 25 || line >= 900 && line <= 905) {
			t.Fatalf("offscreen bracket at line %d", line)
		}
	}
}

func TestViewportCandidatesRetainPartiallyRevisitedBatch(t *testing.T) {
	text := rope.FromString("package main\n" + strings.Repeat("var value = (42)\n", 100))
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: true, CacheLines: 16, LineLimit: -1}, false)
	defer h.Close()
	for _, span := range []LineRange{{0, 15}, {8, 23}, {0, 15}} {
		h.Prepare(span.First, span.Last)
		drain(t, h)
	}
	got, err := h.Candidates(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Brackets) != 30 {
		t.Fatalf("revisiting part of a cached batch lost candidates: %d, want 30", len(got.Brackets))
	}
	at := text.LineStart(10)
	next := text.Insert(at, []byte("// "))
	h.Edit(next, at, at, at+3)
	drain(t, h)
	got, err = h.Candidates(t.Context(), next)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Brackets) != 28 {
		t.Fatalf("editing part of a cached batch lost untouched candidates: %d, want 28", len(got.Brackets))
	}
}

func TestViewportCandidateGroupsStartAfterEmptyBatch(t *testing.T) {
	text := rope.FromString(strings.Repeat("\n", 32) + "var first = (1)\n" + strings.Repeat("\n", 867) + "var second = (2)\n")
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
	defer h.Close()
	h.PrepareRanges([]LineRange{{0, 63}, {900, 900}}, nil)
	drain(t, h)
	got, err := h.Candidates(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Brackets) != 4 || !slices.Equal(got.BracketGroups, []int{0, 2}) {
		t.Fatalf("empty batch lost the first bracket group: brackets=%d groups=%v", len(got.Brackets), got.BracketGroups)
	}
}
