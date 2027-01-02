//go:build vivahead

package main

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func TestInspectorChangesOnlyWhatTheUserEdited(t *testing.T) {
	const refs = "[ref]: https://ref.example \"RT\"\n"
	for _, tc := range []struct{ raw, label, dest, width, want string }{
		{`[a **b**](https://x.y/z "Title")`, "a **b**", "https://x.y/z", "", `[a **b**](https://x.y/z "Title")`},
		{`[a **b**](https://x.y/z "Title")`, "new", "https://x.y/z", "", `[new](https://x.y/z "Title")`},
		{`[a](https://x.y/z "Title")`, "a", "https://new.example", "", `[a](https://new.example "Title")`},
		{`[a](https://x.y/z)`, "a", "", "", "a"},
		{`[a](https://x.y/z)`, "a", "notes/b c.md", "", "[a](<notes/b c.md>)"},
		{`[a](https://x.y/z)`, "a", "a_(b).md", "", "[a](a_(b).md)"},
		{`[text][ref]`, "new", "https://ref.example", "", "[new][ref]"},
		{`[ref]`, "new", "https://ref.example", "", "[new][ref]"},
		{`[ref][]`, "new", "https://ref.example", "", "[new][ref]"},
		{`[text][ref]`, "text", "https://x.y", "", "[text](https://x.y)"},
		{`<https://x.y/z>`, "https://x.y/z", "https://x.y/w", "", "<https://x.y/w>"},
		{`https://x.y/z`, "https://x.y/z", "https://x.y/w", "", "https://x.y/w"},
		{`https://x.y/z`, "site", "https://x.y/z", "", "[site](https://x.y/z)"},
		{`![alt](pic.png "T")`, "alt", "new.png", "", `![alt](new.png "T")`},
		{`![alt](pic.png "T")`, `a "b"`, "pic.png", "480", `<img src="pic.png" alt="a &#34;b&#34;" title="T" width="480">`},
		{`![alt](pic.png)`, "alt", "pic.png", "wide", "!"},
		{`![alt](pic.png)`, "alt", "", "", "!"},
		{`$x^2$`, "", "x^3", "", "$x^3$"},
	} {
		t.Run(fmt.Sprint(tc.raw, tc.label, tc.dest, tc.width), func(t *testing.T) {
			src := "see " + tc.raw + " end"
			var doc markdown.Document
			doc.Parse(src)
			p := newInlineProjection(&doc, src, refs)
			if p == nil {
				t.Fatal("no projection")
			}
			target, ok := p.targetAt(len("see ") + 2)
			if !ok || target.raw != tc.raw {
				t.Fatalf("target = %+v, %v", target, ok)
			}
			got, ok := target.rewrite(tc.label, tc.dest, tc.width)
			if !ok {
				got = "!"
			}
			if got != tc.want {
				t.Fatalf("rewrite = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReorderingPartOfAnOrderedListKeepsItsNumbers(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		from, to  int
		after     bool
		want      string
	}{
		{"up in the middle", "1. a\n2. b\n3. c\n4. d\n5. e\n", 3, 2, false, "1. a\n2. b\n3. d\n4. c\n5. e\n"},
		{"down in the middle", "1. a\n2. b\n3. c\n4. d\n5. e\n", 1, 2, true, "1. a\n2. c\n3. b\n4. d\n5. e\n"},
		{"starts at five", "5. a\n6. b\n7. c\n", 0, 1, true, "5. b\n6. a\n7. c\n"},
		{"repeated ones", "1. a\n1. b\n1. c\n", 0, 2, true, "1. b\n1. c\n1. a\n"},
		{"another list", "1. a\n2. b\n\ntext\n\n1. x\n2. y\n", 1, 5, true, "1. a\ntext\n\n1. x\n2. b\n2. y\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, s := openLiveEditor(t, tc.src)
			w := h.w
			if !w.reorderBlockToLiveIndex(tc.from, tc.from, w.live.lowerBound(tc.to), tc.after) {
				t.Fatal("not moved")
			}
			h.acceptEdit()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if got := w.draftText(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWideTablePasteKeepsEveryColumn(t *testing.T) {
	row := strings.Split(strings.Repeat("v,", 20)+"last", ",")
	got, cols, ok := tablePasteGrid("| a | b |\n| --- | --- |\n| 1 | 2 |", 2, 1, 1, [][]string{row}, "\n")
	if !ok || cols != 22 || !strings.Contains(got, "last") {
		t.Fatalf("cols=%d ok=%v: %s", cols, ok, got)
	}
}

func TestFindTypesOnAndReplacesEveryMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := "foo fob " + strings.Repeat("x ", maxFindMatches+50) + "词语 词 语"
		h, _ := openLiveEditor(t, src)
		w := h.w
		w.sourceView.SetSelection(0, 0)
		w.openFindBar(true)
		for _, query := range []string{"f", "fo", "foo"} {
			w.find.query.SetText(query)
			w.recomputeFindMatches(true)
			if start, _ := w.sourceView.Selection(); start != 0 {
				t.Fatalf("typing %q moved on to the match at %d", query, start)
			}
		}
		w.find.query.SetText("fo")
		w.recomputeFindMatches(true)
		w.stepFindMatch(1)
		if start, _ := w.sourceView.Selection(); start != 4 {
			t.Fatalf("next match at %d, want 4", start)
		}
		w.find.query.SetText("x")
		w.find.replacement.SetText("y")
		if !w.replaceAllFindMatches() || strings.Contains(w.draftText(), "x") {
			t.Fatal("Replace All left matches behind")
		}
		if matches, _, _ := findMatchesInText("词语 词 语", "词", 0, 10, false, true, false); len(matches) != 1 || matches[0].Start != 7 {
			t.Fatalf("whole word matches = %v", matches)
		}
	})
}

func TestFindMarksMatchesInRenderedText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, s := openLiveEditor(t, "# 项目\n\n正文 **项** [项](https://example.org/项)\n\n```go\n// 项\n```\n\n| 项 | b |\n| --- | --- |\n| a | b |\n")
		w := h.w
		fills := func() int {
			t.Helper()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			look := lookFromSurroundings(&w.around).liveEditorLook()
			color := look.Selection
			color.Alpha *= 0.45
			var canvas gfx.Canvas
			w.sourceView.Paint(&canvas, w.sourceArea, look)
			n := 0
			for _, r := range canvas.Rectangles() {
				if r.Color == color {
					n++
				}
			}
			return n
		}
		before := fills()
		w.openFindBar(false)
		w.find.query.SetText("项")
		w.find.lastRev = -1
		// The one in the hidden address of the link has nowhere to show.
		if got := fills() - before; len(w.find.matches) != 6 || got != 5 {
			t.Fatalf("%d matches have %d marks, want 6 and 5", len(w.find.matches), got)
		}
	})
}

func TestFrontMatterCardScrollsWithTheText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := "---\ntitle: Doc\n---\n\nFirst\n\n" + strings.Repeat("Paragraph\n\n", 80)
		h, s := openLiveEditor(t, src)
		w := h.w
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())
		check(s.Frame())
		label := tr(w.lang, "fm.expand")
		card, err := s.Locate(label)
		check(err)
		top := w.sourceView.LineTop(4)
		if card.Bounds.Bottom() > top {
			t.Fatalf("card %+v covers the text at %v", card.Bounds, top)
		}
		area := w.sourceArea
		for range 30 {
			// Over the card at first, then over the text that replaces it.
			check(s.Scroll(gfx.ScrollEvent{X: card.Bounds.X + 40, Y: card.Bounds.Y + 8, DeltaY: 6, Precise: true}))
			check(s.Frame())
			check(s.Frame())
			if w.sourceArea != area {
				t.Fatalf("scrolling resized the text area from %+v to %+v", area, w.sourceArea)
			}
			_, scroll := w.sourceView.ScrollOffset()
			if got := w.sourceView.LineTop(4); got-(top-scroll) > 0.5 || (top-scroll)-got > 0.5 {
				t.Fatalf("at scroll %v the text is at %v, want %v", scroll, got, top-scroll)
			}
			if moved, err := s.Locate(label); err == nil {
				// The visible part is cut at the top of the pane.
				if d := moved.Bounds.Bottom() - (card.Bounds.Bottom() - scroll); d > 0.5 || d < -0.5 {
					t.Fatalf("at scroll %v the card ends at %v, want %v", scroll, moved.Bounds.Bottom(), card.Bounds.Bottom()-scroll)
				}
			}
		}
		if _, scroll := w.sourceView.ScrollOffset(); scroll < 150 {
			t.Fatalf("the wheel stopped over the card at %v", scroll)
		}
		if _, err := s.Locate(label); err == nil {
			t.Fatal("the card is still on screen")
		}
	})
}
