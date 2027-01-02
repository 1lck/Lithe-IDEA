package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"
)

func TestTableMutationsAlignRowsColsAndSanitize(t *testing.T) {
	const raw = "| Name | Score |\n| --- | --- |\n| Alice | 95 |\n| Bob | 88 |"

	centered, ok := tableSetColumnAlign(raw, 2, 1, markdown.AlignCenter, "\n")
	if !ok || !strings.Contains(centered, "| --- | :---: |") {
		t.Fatalf("align center failed: ok=%v\n%s", ok, centered)
	}

	right, ok := tableSetColumnAlign(centered, 2, 0, markdown.AlignRight, "\n")
	if !ok || !strings.Contains(right, "| ---: | :---: |") {
		t.Fatalf("align right failed: ok=%v\n%s", ok, right)
	}

	withRow, caret, ok := tableInsertRow(raw, 2, 1, "\n")
	if !ok || caret <= 0 || strings.Count(withRow, "\n") != 4 {
		t.Fatalf("insert row failed: ok=%v caret=%d\n%s", ok, caret, withRow)
	}
	if !strings.Contains(withRow, "| Alice | 95 |\n|  |  |\n| Bob | 88 |") {
		t.Fatalf("unexpected row placement:\n%s", withRow)
	}

	delRow, ok := tableDeleteRow(withRow, 2, 2, "\n")
	if !ok || delRow != raw {
		t.Fatalf("delete row mismatch: ok=%v\n%s", ok, delRow)
	}

	withCol, ok := tableInsertColumn(raw, 2, 0, "Col", "\n")
	if !ok || !strings.Contains(withCol, "| Name | Col | Score |") || !strings.Contains(withCol, "| Alice |  | 95 |") {
		t.Fatalf("insert col failed: ok=%v\n%s", ok, withCol)
	}

	delCol, ok := tableDeleteColumn(withCol, 3, 1, "\n")
	if !ok || delCol != raw {
		t.Fatalf("delete col mismatch: ok=%v\n%s", ok, delCol)
	}

	if got := sanitizeTableCellText("a | b\nc\r\nd \\| e"); got != `a \| b<br>c<br>d \| e` {
		t.Fatalf("sanitizeTableCellText = %q", got)
	}
}

func TestInlineProjectionEmptyBlocksAndAlertBadge(t *testing.T) {
	for _, src := range []string{"# ", "## ", "- ", "1. ", "> first\n> "} {
		t.Run(src, func(t *testing.T) {
			var doc markdown.Document
			doc.Parse(src)
			p := newInlineProjection(&doc, src, "")
			if p == nil {
				t.Fatalf("expected inlineProjection for %q", src)
			}
			p.SetCaret(&doc, len(src))
			spans := doc.Spans(&doc.Blocks[0])
			if len(spans) == 0 {
				t.Fatalf("empty structure %q emitted zero spans (caret would disappear)", src)
			}
			vis := p.VisibleOffset(len(src))
			if got := p.SourceOffset(vis, false); got != len(src) {
				t.Fatalf("round-trip offset for %q: vis=%d -> src=%d, want %d", src, vis, got, len(src))
			}
		})
	}

	t.Run("github alert renders styled badge when inactive and reveals tag on line 0", func(t *testing.T) {
		const alertSrc = "> [!TIP]\n> Helpful guidance"
		var doc markdown.Document
		doc.Parse(alertSrc)
		p := newInlineProjection(&doc, alertSrc, "")
		if p == nil || p.alertKind != "tip" {
			t.Fatalf("alert not detected: %+v", p)
		}
		p.setAlertLabel("Tip")
		p.SetCaret(&doc, -1)
		spans := doc.Spans(&doc.Blocks[0])
		if len(spans) == 0 || spans[0].Text != "Tip" || spans[0].Style&alertStyle == 0 {
			t.Fatalf("inactive alert should render styled badge: %+v", spans)
		}
		// Entering [!TIP] reveals raw source tag.
		if !p.SetCaret(&doc, strings.Index(alertSrc, "TIP")) {
			t.Fatal("entering alert tag did not relayout")
		}
		got := renderPlainSpans(&doc)
		if !strings.HasPrefix(got, "[!TIP]\n") {
			t.Fatalf("active alert should reveal [!TIP]: %q", got)
		}
	})
}

func TestInlineProjectionTyporaDelimiterSteppingAndEdgeSafeImages(t *testing.T) {
	const src = "See **bold** and [docs](https://example.org/very/long/url) end"
	var doc markdown.Document
	doc.Parse(src)
	p := newInlineProjection(&doc, src, "")
	if p == nil {
		t.Fatal("expected inlineProjection")
	}
	p.SetCaret(&doc, 0)

	// Right from before `**bold**` (offset 4) jumps directly to `b` (offset 6), skipping `*|*`.
	boldStart := strings.Index(src, "**bold**")
	next, ok := p.StepSource(boldStart, +1, false)
	if !ok || next != boldStart+2 {
		t.Fatalf("enter bold from left: next=%d ok=%v, want %d", next, ok, boldStart+2)
	}
	p.SetCaret(&doc, next)
	// Right from after `bold` (offset 10) jumps cleanly past closing `**` to offset 12.
	next, ok = p.StepSource(boldStart+6, +1, false)
	if !ok || next != boldStart+8 {
		t.Fatalf("exit bold from right: next=%d ok=%v, want %d", next, ok, boldStart+8)
	}

	// Left from right edge of hidden link jumps straight to label end (`docs|`), not `)`.
	linkEndOff := strings.Index(src, " end")
	p.SetCaret(&doc, linkEndOff)
	prev, ok := p.StepSource(linkEndOff, -1, false)
	wantLabelEnd := strings.Index(src, "](https://")
	if !ok || prev != wantLabelEnd {
		t.Fatalf("enter hidden link from right: prev=%d ok=%v, want %d", prev, ok, wantLabelEnd)
	}

	// Edge-safe image reveal: caret touching start/end of an image keeps it rendered.
	const imgSrc = "Before ![demo](./logo.png) after"
	var imgDoc markdown.Document
	imgDoc.Parse(imgSrc)
	ip := newInlineProjection(&imgDoc, imgSrc, "")
	if ip == nil {
		t.Fatal("expected image inlineProjection")
	}
	imgStart := strings.Index(imgSrc, "![demo]")
	imgEnd := imgStart + len("![demo](./logo.png)")
	ip.SetCaret(&imgDoc, imgStart)
	if imgDoc.Spans(&imgDoc.Blocks[0])[1].Image != "./logo.png" {
		t.Fatal("caret at image start edge must not explode image")
	}
	ip.SetCaret(&imgDoc, imgEnd)
	if imgDoc.Spans(&imgDoc.Blocks[0])[1].Image != "./logo.png" {
		t.Fatal("caret at image end edge must not explode image")
	}
	ip.SetCaret(&imgDoc, imgStart+3)
	if imgDoc.Spans(&imgDoc.Blocks[0])[1].Image != "./logo.png" {
		t.Fatal("caret inside image must keep image rendered (zero-jump)")
	}
	if target, ok := ip.targetAt(imgStart + 3); !ok || target.kind != "image" || target.dest != "./logo.png" {
		t.Fatalf("caret inside image must expose inspector target: %+v ok=%v", target, ok)
	}
}

func TestFenceProjectionActiveEmptyBodyAndBlankLines(t *testing.T) {
	const emptySrc = "```go\n\n```"
	var doc markdown.Document
	doc.Parse(emptySrc)
	fp := newFenceProjection(&doc, emptySrc)
	if fp == nil {
		t.Fatal("expected fenceProjection")
	}
	// Body caret on an empty code fence keeps a zero-width placeholder for CaretAt.
	fp.SetCaret(&doc, fp.first)
	if doc.Blocks[0].Text != "\u200b" {
		t.Fatalf("active empty fence body = %q, want zero-width placeholder", doc.Blocks[0].Text)
	}
	if vis := fp.VisibleOffset(fp.first); vis != 0 {
		t.Fatalf("VisibleOffset = %d, want 0", vis)
	}
	if src := fp.SourceOffset(0, false); src != fp.first {
		t.Fatalf("SourceOffset = %d, want %d", src, fp.first)
	}
}
