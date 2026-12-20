package syntax

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// Interleave a foreground request with the worker deterministically, without
// sleeping or starting a second worker.
type interruptViewportTokenizer struct {
	lineSource
	interrupt func()
}

func (s interruptViewportTokenizer) tokenizeLine(t *lineTokenizer, text rope.Rope, line int, state lexState, long bool) (lexState, bool) {
	s.interrupt()
	return s.lineSource.tokenizeLine(t, text, line, state, long)
}

func TestViewportEditCancelledBeforeCommit(t *testing.T) {
	for _, action := range []string{"edit", "scroll", "reset"} {
		t.Run(action, func(t *testing.T) {
			text := rope.FromString("package main\n" + strings.Repeat("var value = (1)\n", 14))
			var changes [][2]int
			h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{
				CollectCandidates: true, CacheLines: 16, LineLimit: -1,
				OnChange: func(first, last int) { changes = append(changes, [2]int{first, last}) },
			}, false)
			defer h.Close()
			h.Prepare(0, 15)
			drain(t, h)
			changes = nil
			at := text.LineStart(2)
			next := text.Insert(at, []byte("// "))
			h.Edit(next, at, at, at+3)
			if got := pairs(h.Line(nil, 8)); !slices.Equal(got, plainLine[:]) {
				t.Fatalf("unconfirmed suffix returned stale tokens: %v", got)
			}
			source := h.ui.src
			h.ui.src = interruptViewportTokenizer{source, func() {
				h.ui.src = source
				switch action {
				case "edit":
					pos := next.LineStart(5)
					next = next.Insert(pos, []byte("/*"))
					h.Edit(next, pos, pos, pos+2)
				case "scroll":
					h.Prepare(6, 12)
				case "reset":
					next = rope.FromString("package other\nvar fresh = (2)\n")
					h.SetText(next)
				}
			}}
			h.step()
			if h.ui.src != source || len(changes) != 0 {
				t.Fatalf("interrupted worker did not run or published changes: %v", changes)
			}
			if _, err := h.Candidates(t.Context(), text); err != context.Canceled {
				t.Fatalf("obsolete candidate version returned %v", err)
			}
			h.Prepare(0, next.LineCount()-1)
			drain(t, h)
			checkViewportEdit(t, h, next)
			checkCache(t, &h.cache)
			if h.cache.pending != 0 || len(h.viewport.states) > h.cache.capacity || len(h.viewport.parts) > h.cache.capacity {
				t.Fatalf("pending=%d states=%d parts=%d", h.cache.pending, len(h.viewport.states), len(h.viewport.parts))
			}
		})
	}
}

// A warm edit must use the actual input and output states of the edited line,
// even in the middle of a batch. Compare offsets after both growing and shrinking it.
func TestViewportSingleLineEditConverges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		collect bool
	}{{"tokens", false}, {"candidates", true}} {
		t.Run(tc.name, func(t *testing.T) {
			text := rope.FromString("package main\n" + strings.Repeat("var value = (42)\n", 3*segmentLines))
			h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: tc.collect, LineLimit: -1}, false)
			defer h.Close()
			h.Prepare(0, text.LineCount()-1)
			drain(t, h)
			count := &countingTokenSource{lineSource: h.ui.src}
			h.ui.src = count
			for _, change := range []struct {
				line, remove int
				insert       string
			}{{13, 0, "// 界"}, {17, 0, " "}, {13, len("// 界"), ""}, {segmentLines - 1, 3, "var"}} {
				at := text.LineStart(change.line)
				next := text.Replace(at, at+change.remove, []byte(change.insert))
				before := count.calls.Load()
				var changes [][2]int
				h.onChange = func(first, last int) { changes = append(changes, [2]int{first, last}) }
				h.Edit(next, at, at+change.remove, at+len(change.insert))
				h.Prepare(0, next.LineCount()-1)
				if got := pairs(h.Line(nil, 60)); !slices.Equal(got, plainLine[:]) {
					t.Fatalf("suffix read before convergence: %v", got)
				}
				drain(t, h)
				if !covered(changes, 60) {
					t.Fatalf("restored a placeholder without repaint: %v", changes)
				}
				if got := count.calls.Load() - before; got != 1 {
					t.Fatalf("neutral edit on line %d tokenized %d lines, want only the edited line", change.line, got)
				}
				checkViewportEdit(t, h, next)
				text = next
			}
		})
	}
}

func checkViewportEdit(t *testing.T, h *Highlighter, text rope.Rope) {
	t.Helper()
	for line, want := range reference(h.Syntax(), text) {
		if got := pairs(h.Line(nil, line)); !slices.Equal(got, want) {
			t.Fatalf("line %d: tokens %v, want %v", line, got, want)
		}
	}
	if h.collectCandidates {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		got, err := h.Candidates(ctx, text)
		if err != nil {
			t.Fatal(err)
		}
		brackets, variables := RainbowCandidates(ctx, text, h.Syntax(), true, true)
		if !slices.Equal(got.Brackets, brackets) || !slices.Equal(got.Variables, variables) || len(got.Reasons) != 0 {
			t.Fatalf("viewport candidates differ from a fresh pass: brackets=%d/%d variables=%d/%d reasons=%v", len(got.Brackets), len(brackets), len(got.Variables), len(variables), got.Reasons)
		}
	}
}

func TestViewportEditPropagatesChangedStates(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, suffix string
	}{
		{"comment", "//", "/*", strings.Repeat("var hidden = (1)\n", segmentLines+2) + "*/\n"},
		{"accessor", "object+", "object.", strings.Repeat("\n", segmentLines+2) + "field\n"},
		{"same line count", "//\n//", "//\n/*", "var hidden = (1)\n*/\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := rope.FromString("package main\n" + tc.before + "\n" + tc.suffix + "var visible = (2)\n")
			h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
			defer h.Close()
			h.Prepare(0, text.LineCount()-1)
			drain(t, h)
			at := text.LineStart(1)
			next := text.Replace(at, at+len(tc.before), []byte(tc.after))
			h.Edit(next, at, at+len(tc.before), at+len(tc.after))
			drain(t, h)
			checkViewportEdit(t, h, next)
		})
	}
}

func TestHighlighterStopsOutsideRequestedRanges(t *testing.T) {
	for _, language := range []string{"go", "json", "toml", "yaml"} {
		t.Run(language, func(t *testing.T) {
			text := rope.FromString(strings.Repeat("value = 42\n", 100_000))
			h := newHighlighter(testSyntax(t, language), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
			defer h.Close()
			display := &countingTokenSource{lineSource: h.ui.src}
			background := &countingTokenSource{lineSource: h.worker.src}
			h.ui.src, h.worker.src = display, background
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
	count := &countingTokenSource{lineSource: h.ui.src}
	h.ui.src = count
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

// Revealing an earlier line must update a cached member even when the selector's
// state crosses several batches or the old batch was only partly revisited.
func TestViewportCandidateStatesConvergeWhenScrollingUp(t *testing.T) {
	for _, tc := range []struct {
		name    string
		padding int
		views   []LineRange
	}{
		{"member", 0, []LineRange{{2, 2}, {1, 2}}},
		{"several batches", 64, []LineRange{{66, 66}, {1, 66}}},
		{"partial batch", 64, []LineRange{{2, 66}, {1, 10}, {1, 66}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := rope.FromString("package main\nobject.\n" + strings.Repeat("\n", tc.padding) + "field\n")
			options := HighlighterOptions{CollectCandidates: true, LineLimit: -1}
			h := newHighlighter(testSyntax(t, "go"), text, options, false)
			defer h.Close()
			for _, span := range tc.views {
				h.Prepare(span.First, span.Last)
				drain(t, h)
			}
			got, err := h.Candidates(t.Context(), text)
			if err != nil {
				t.Fatal(err)
			}
			fresh := newHighlighter(h.Syntax(), text, options, false)
			defer fresh.Close()
			last := tc.views[len(tc.views)-1]
			fresh.Prepare(last.First, last.Last)
			drain(t, fresh)
			want, err := fresh.Candidates(t.Context(), text)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(want.Variables, func(v Variable) bool { return v.Name == "field" }) {
				t.Fatal("fresh contiguous request colored an accessor member")
			}
			if !slices.Equal(got.Variables, want.Variables) {
				t.Fatalf("scrolling up kept stale variable colors: %v, want %v", got.Variables, want.Variables)
			}
		})
	}
}

func TestViewportCandidateStatePropagationStopsOutsideRequest(t *testing.T) {
	text := rope.FromString("package main\nobject.\n" + strings.Repeat("\n", 64) + "field\n")
	h := newHighlighter(testSyntax(t, "go"), text, HighlighterOptions{CollectCandidates: true, LineLimit: -1}, false)
	defer h.Close()
	h.Prepare(2, 66)
	drain(t, h)
	// Lines 11 onward are cached but not requested. They must not be recolored merely
	// because the newly visible selector changed the preceding batch's output state.
	count := &countingTokenSource{lineSource: h.ui.src}
	h.ui.src = count
	h.Prepare(1, 10)
	drain(t, h)
	if got := count.calls.Load(); got != 11 {
		t.Fatalf("revealing 10 lines tokenized %d lines, want 10 plus the package prefix", got)
	}
	before := count.calls.Load()
	for range 3 {
		h.step()
	}
	if got := count.calls.Load(); got != before {
		t.Fatalf("idle candidate propagation tokenized more lines: %d -> %d", before, got)
	}
	h.Prepare(1, 66)
	drain(t, h)
	got, err := h.Candidates(t.Context(), text)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(got.Variables, func(v Variable) bool { return v.Name == "field" }) {
		t.Fatalf("revisiting stale candidates kept a member variable: %v", got.Variables)
	}
}
