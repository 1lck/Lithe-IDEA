//go:build vivahead

package main

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/vivaui/viva/markdown"
)

func TestMilestone2BlockquoteNestedTableAndMultiCellPaste(t *testing.T) {
	t.Run("blockquote nested table projection and mutations", func(t *testing.T) {
		const src = "> | Key | Value |\n> | --- | --- |\n> | a | 1 |"
		var doc markdown.Document
		doc.Parse(src)
		tp := newTableProjection(&doc, src, "")
		if tp == nil {
			t.Fatal("expected tableProjection for blockquote-nested table")
		}
		if tp.quote != 1 || tp.columns != 2 || len(tp.cells) != 4 {
			t.Fatalf("unexpected blockquote table projection: quote=%d cols=%d cells=%d", tp.quote, tp.columns, len(tp.cells))
		}
		next, _, ok := tableInsertRow(src, 2, 1, "\n")
		if !ok {
			t.Fatal("tableInsertRow failed on blockquote table")
		}
		for _, line := range strings.Split(next, "\n") {
			if !strings.HasPrefix(line, "> |") {
				t.Fatalf("inserted row lost blockquote prefix: %q", next)
			}
		}
	})

	t.Run("multi-cell TSV and Markdown paste expands grid", func(t *testing.T) {
		const base = "| A | B |\n| --- | --- |\n| 1 | 2 |"
		tsv := parsePastedTableGrid("x\ty\tz\np\tq\tr")
		if len(tsv) != 2 || len(tsv[0]) != 3 {
			t.Fatalf("parsed TSV grid = %+v", tsv)
		}
		next, nextCols, ok := tablePasteGrid(base, 2, 1, 0, tsv, "\n")
		if !ok || nextCols != 3 {
			t.Fatalf("tablePasteGrid TSV failed: ok=%v cols=%d", ok, nextCols)
		}
		if !strings.Contains(next, "| x | y | z |") || !strings.Contains(next, "| p | q | r |") {
			t.Fatalf("unexpected TSV paste result:\n%s", next)
		}

		mdPaste := parsePastedTableGrid("| H1 | H2 |\n| --- | --- |\n| v1 | v2 |")
		if len(mdPaste) != 2 || mdPaste[0][0] != "H1" || mdPaste[1][1] != "v2" {
			t.Fatalf("parsed Markdown paste grid = %+v", mdPaste)
		}
	})
}

func TestMilestone2AnchoredInlineInspectorEditsLinkAndMath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "See [Docs](https://example.org/old) and $a+b$ here"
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

		// Enter link without expanding raw URL inline; inspector pill appears.
		linkAt := strings.Index(src, "Docs") + 2
		v.SetSelection(linkAt, linkAt)
		check(s.Frame())
		if got, ok := v.RenderedDocBlockText(0); !ok || strings.Contains(got, "https://example.org/old") {
			t.Fatalf("link unexpectedly expanded inline: ok=%v text=%q", ok, got)
		}
		check(s.ClickLabel(tr(w.lang, "inspector.edit")))
		check(s.Frame())
		w.inspectorLabel.SetText("Guide")
		w.inspectorDest.SetText("https://example.org/new")
		check(s.ClickLabel(tr(w.lang, "inspector.apply")))
		h.acceptEdit()
		for len(w.edits) > 0 {
			h.dispatch()
		}
		check(s.Frame())
		if !strings.Contains(w.draftText(), "[Guide](https://example.org/new)") {
			t.Fatalf("inspector did not update link: %q", w.draftText())
		}

		// Enter inline math without exploding into raw text; inspector updates formula.
		mathAt := strings.Index(w.draftText(), "a+b") + 1
		v.SetSelection(mathAt, mathAt)
		check(s.Frame())
		check(s.ClickLabel(tr(w.lang, "inspector.edit")))
		check(s.Frame())
		w.inspectorDest.SetText("x^2 + y^2")
		check(s.ClickLabel(tr(w.lang, "inspector.apply")))
		h.acceptEdit()
		for len(w.edits) > 0 {
			h.dispatch()
		}
		check(s.Frame())
		if !strings.Contains(w.draftText(), "$x^2 + y^2$") {
			t.Fatalf("inspector did not update inline math: %q", w.draftText())
		}
	})
}

func TestMilestone2NestedListDragTightSpacingAndRenumber(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "1. First\n   - child a\n   - child b\n2. Second\n3. Third\n"
		h, s := openLiveEditor(t, src)
		w := h.w
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		check(s.Frame())

		// Verify dragBlockSpan includes nested child list items under "1. First".
		first, last, ok := w.dragBlockSpan(0)
		if !ok || first != 0 || last != 2 {
			t.Fatalf("dragBlockSpan(0) = (%d, %d, %v), want (0, 2, true)", first, last, ok)
		}
		// Move item 1 (lines 0..2) after item 2 (line 3): tight list preserved & ordered renumbered.
		hoverLine(t, h, s, 0)
		hit, err := s.Locate(tr(w.lang, "block.actions"))
		check(err)
		x, y := hit.Bounds.X+6, w.sourceView.LineTop(4)-2
		check(s.Press(x, hit.Bounds.Y+8))
		check(s.Move(x, y))
		check(s.Release(x, y))
		h.acceptEdit()
		check(s.Frame())
		got := w.draftText()
		want := "1. Second\n2. First\n   - child a\n   - child b\n3. Third\n"
		if got != want {
			t.Fatalf("nested list reorder:\n got %q\nwant %q", got, want)
		}
	})
}

func TestMilestone2CodeHeaderAndFrontMatterGuard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "---\ntitle: Doc\ntags:\n  - alpha\n  - beta\n---\n\n```go\nfmt.Println(\"hi\")\n```\n"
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

		// Multi-line YAML array cannot be flattened by single-line key-value update.
		if w.updateFrontMatterProperty("tags", "flattened") {
			t.Fatal("updateFrontMatterProperty should guard multi-line YAML lists")
		}
		if !strings.Contains(w.draftText(), "  - alpha\n  - beta") {
			t.Fatalf("multi-line YAML list was corrupted: %q", w.draftText())
		}

		// Activate code block and toggle wrap & line numbers in reserved top header.
		codeAt := strings.Index(src, "fmt.Println")
		v.SetSelection(codeAt, codeAt)
		check(s.Frame())
		check(s.ClickLabel(tr(w.lang, "code.lineNumbers")))
		check(s.Frame())
		check(s.ClickLabel(tr(w.lang, "code.wrap")))
		check(s.Frame())
		opt := w.codeOptions(codeBlockKey{start: strings.Index(src, "```go")})
		if !opt.numbers || !opt.nowrap {
			t.Fatalf("code options after header toggles = %+v, want numbers=true nowrap=true", opt)
		}

		// The choice belongs to the block, so writing above it must not reset it.
		above := strings.Index(src, "\n```go")
		v.SetSelection(above, above)
		w.focusSource = true
		check(s.Frame())
		for _, text := range []string{"新", "x"} {
			check(s.Type(text))
			check(s.Frame())
		}
		moved := strings.Index(w.draftText(), "```go")
		if moved <= strings.Index(src, "```go") {
			t.Fatalf("typing did not move the code block: %q", w.draftText())
		}
		if opt := w.codeOptions(codeBlockKey{start: moved}); !opt.numbers || !opt.nowrap {
			t.Fatalf("typing above the code block reset its options to %+v", opt)
		}
	})
}

func TestLongCodeBlockKeepsActionsWhenScrolled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := "# Title\n\n```go\n" + strings.Repeat("fmt.Println(1)\n", 120) + "```\n\nAfter\n"
		h, s := openLiveEditor(t, src)
		w := h.w
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		caret := strings.Index(src, "fmt.Println") + 80*len("fmt.Println(1)\n")
		w.sourceView.SetSelection(caret, caret)
		check(s.Frame())
		check(s.Frame())
		bounds, ok := w.sourceView.DocBlockBounds(2)
		if !ok || bounds.Y >= w.sourceArea.Y {
			t.Fatalf("the top of the block is still on screen: %+v in %+v", bounds, w.sourceArea)
		}
		button, err := s.Locate(tr(w.lang, "code.copy"))
		check(err)
		if button.Bounds.Y < w.sourceArea.Y || button.Bounds.Y > w.sourceArea.Y+40 {
			t.Fatalf("copy is at %+v, want the top of %+v", button.Bounds, w.sourceArea)
		}
	})
}
