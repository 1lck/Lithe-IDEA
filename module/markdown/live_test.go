package main

import (
	"hash/maphash"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/markdown"
)

func TestLiveSourceOffset(t *testing.T) {
	for _, tt := range []struct {
		source, visiblePrefix, sourcePrefix string
		upstream                            bool
	}{
		{"## 笔记 🙂", "笔记 ", "## 笔记 ", false},
		{"**a** and **a**", "a and ", "**a** and **", false},
		{"**a** and **a**", "a", "**a", true},
		{"[here](https://here.org)here", "here", "[here](https://here.org)", false},
		{"- **甲** 和 甲", "甲 和 甲", "- **甲** 和 甲", false},
		{"1. 1. home", "1", "1. 1", false},
		{"> same\r\n> same", "same\ns", "> same\r\n> s", false},
		{"x &amp; y &amp; z", "x & y &", "x &amp; y &amp;", false},
		{"a \\* literal", "a *", "a \\*", false},
		{"~~~go\r\n中文\r\n# 42\r\n~~~", "中文\n# ", "~~~go\r\n中文\r\n# ", false},
		{"| a | b |\n|---|---|\n| a | **b** |", "a b\na ", "| a | b |\n|---|---|\n| a | **", false},
	} {
		var doc markdown.Document
		doc.Parse(tt.source)
		got := liveSourceOffset(&doc, len(tt.visiblePrefix), tt.upstream)
		if got != len(tt.sourcePrefix) {
			t.Errorf("%q after %q: got byte %d, want %d (%q)", tt.source, tt.visiblePrefix, got, len(tt.sourcePrefix), tt.sourcePrefix)
		}
	}
}

func TestLiveBlockIndexMatchesFullParse(t *testing.T) {
	const body = "# Guide\n\nOne\nTwo\n\n- a\n  - b\n\n~~~md\n# inside\n~~~\n\nEnd\n"
	for _, edit := range []editorview.Edit{
		{StartLine: 2, EndLine: 2, Text: "## 新"},
		{StartLine: 2, EndLine: 2, Text: ""},
		{StartLine: 3, EndLine: 5, Text: "pasted\n\n**text**"},
		{StartLine: 4, EndLine: 4, Text: "extra"},
		{StartLine: 5, EndLine: 6, Text: "1. a\n2. b\n3. c"},
		{StartLine: 6, EndLine: 6, Text: "  - 新"},
		{StartLine: 9, EndLine: 9, Text: "# still code\n## code"},
		{StartLine: 12, EndLine: 12, Text: "A | B\n--- | ---\n1 | 2"},
		{StartLine: 13, EndLine: 13, Text: "new"},
	} {
		var doc markdown.Document
		doc.Parse(body)
		l := liveEditor{seed: maphash.MakeSeed()}
		l.blocks = l.index(&doc, computeLineStarts(body), 0)
		src := rope.FromString(body)
		src = src.Replace(src.LineStart(edit.StartLine), src.LineEnd(edit.EndLine), []byte(edit.Text))
		if !l.reparse(src, edit, 0) {
			t.Fatalf("unexpected full parse for %+v", edit)
		}
		doc.Parse(src.String())
		want := l.index(&doc, computeLineStarts(doc.Source()), 0)
		if !slices.Equal(l.blocks, want) {
			t.Errorf("edit %+v: got %+v, want %+v", edit, l.blocks, want)
		}
	}
}

func TestLiveInvalidatesRemovedLinkDefinition(t *testing.T) {
	const def = "[id]: https://old.example"
	for _, tc := range []struct {
		name, prefix, insert, replacement string
	}{
		{"delete", "", "", ""},
		{"edit after inserting lines", "---\ntitle: Notes\n---\n", "Intro\n\n", "plain text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.prefix + "[Read][id]\n\n" + def + "\n\nEnd"
			h := newTestHost(t)
			w := h.w
			w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: 1, Text: body})
			v := w.ensureSourceEditor()
			w.prepareLiveEditing(v)
			version := 1
			edit := func(start, end int, text string) {
				t.Helper()
				if err := v.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: start, End: end}, Text: text}}); err != nil {
					t.Fatal(err)
				}
				version++
				id, _ := h.request("editor/applyEdits")
				h.reply(id, object{"documentID": "doc", "version": version, "applied": true})
				h.dispatch()
				w.prepareLiveEditing(v)
			}
			start := strings.Index(body, def)
			if tc.insert != "" {
				edit(len(tc.prefix), len(tc.prefix), tc.insert)
				start += len(tc.insert)
			}
			if w.live.refDefs != def {
				t.Fatalf("missing reference before edit: %q", w.live.refDefs)
			}
			edit(start, start+len(def), tc.replacement)
			if w.live.refDefs != "" {
				t.Fatalf("removed reference still active: %q", w.live.refDefs)
			}
		})
	}
}

func TestLiveRebuildsAfterChangingFence(t *testing.T) {
	const body = "# One\n\n~~~\n# Inside\n~~~\n\n# Two"
	h := newTestHost(t)
	w := h.w
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "notes.md", Version: 1, Text: body})
	v := w.ensureSourceEditor()
	w.prepareLiveEditing(v)
	end := strings.LastIndex(body, "~~~")
	if err := v.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: end, End: end + 3}}}); err != nil {
		t.Fatal(err)
	}
	id, _ := h.request("editor/applyEdits")
	h.reply(id, object{"documentID": "doc", "version": 2, "applied": true})
	h.dispatch()
	w.prepareLiveEditing(v)
	if len(w.headings) != 1 || len(w.live.blocks) != 2 || w.live.blocks[1].last != 6 {
		t.Fatalf("unclosed fence exposed a heading: %+v", w.headings)
	}
}

func TestLiveFocusRangeRespectsSelectedSeparators(t *testing.T) {
	w := previewWindow{live: &liveEditor{blocks: []liveBlock{{first: 0, last: 1}, {first: 3, last: 4}, {first: 6, last: 7}}}}
	for _, tc := range []struct{ start, end, first, last int }{
		{2, 2, 2, 2}, {2, 3, 2, 4}, {4, 5, 3, 5}, {1, 6, 0, 7},
	} {
		first, last, ok := w.liveFocusRange(tc.start, tc.end)
		if !ok || first != tc.first || last != tc.last {
			t.Fatalf("selection [%d,%d] resolved to [%d,%d], ok=%v", tc.start, tc.end, first, last, ok)
		}
	}
}

func renderPlainSpans(doc *markdown.Document) string {
	var b strings.Builder
	for i := range doc.Blocks {
		for _, sp := range doc.Spans(&doc.Blocks[i]) {
			b.WriteString(sp.Text)
		}
	}
	return b.String()
}

func TestInlineProjectionHeadingsQuotesEscapesNestedAndLinks(t *testing.T) {
	t.Run("headings H1-H6 and ATX closing hashes", func(t *testing.T) {
		for level := 1; level <= 6; level++ {
			src := strings.Repeat("#", level) + " Heading Title ##"
			var doc markdown.Document
			doc.Parse(src)
			p := newInlineProjection(&doc, src, "")
			if p == nil {
				t.Fatalf("level %d: expected non-nil projection for %q", level, src)
			}
			p.SetCaret(&doc, -1)
			if got := renderPlainSpans(&doc); got != "Heading Title" {
				t.Fatalf("level %d hidden: got %q, want %q", level, got, "Heading Title")
			}
			if doc.Blocks[0].Kind != markdown.Heading || doc.Blocks[0].Level != level {
				t.Fatalf("level %d block kind/level mismatch: %+v", level, doc.Blocks[0])
			}
			// Moving into leading `# ` reveals `# ` while preserving heading level.
			p.SetCaret(&doc, 0)
			if got := renderPlainSpans(&doc); got != strings.Repeat("#", level)+" Heading Title" {
				t.Fatalf("level %d leading reveal: got %q", level, got)
			}
			if doc.Blocks[0].Kind != markdown.Heading || doc.Blocks[0].Level != level {
				t.Fatalf("level %d lost heading style on reveal: %+v", level, doc.Blocks[0])
			}
			// Moving into trailing ` ##` reveals closing hashes.
			p.SetCaret(&doc, len(src))
			if got := renderPlainSpans(&doc); got != "Heading Title ##" {
				t.Fatalf("level %d trailing reveal: got %q", level, got)
			}
		}
	})

	t.Run("multiline and nested blockquote prefix reveal syncs Quote=0", func(t *testing.T) {
		src := "> First **bold**\n> Second *italic*"
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, "")
		if p == nil {
			t.Fatal("expected non-nil projection for multiline blockquote")
		}
		p.SetCaret(&doc, -1)
		if got := renderPlainSpans(&doc); got != "First bold\nSecond italic" || doc.Blocks[0].Quote != 1 {
			t.Fatalf("hidden multiline quote: text=%q quote=%d", got, doc.Blocks[0].Quote)
		}
		// Entering line 2's `> ` prefix reveals ALL quote prefixes and drops Quote bar.
		line2Prefix := strings.Index(src, "\n> ") + 1
		p.SetCaret(&doc, line2Prefix)
		if got := renderPlainSpans(&doc); got != "> First bold\n> Second italic" || doc.Blocks[0].Quote != 0 {
			t.Fatalf("line2 quote prefix reveal: text=%q quote=%d", got, doc.Blocks[0].Quote)
		}
		// Leaving back to body text restores Quote=1 and hides `> `.
		p.SetCaret(&doc, -1)
		if doc.Blocks[0].Quote != 1 || strings.Contains(renderPlainSpans(&doc), "> ") {
			t.Fatalf("quote did not restore: text=%q quote=%d", renderPlainSpans(&doc), doc.Blocks[0].Quote)
		}

		// Nested blockquote `> > nested`.
		nested := "> > Nested quote"
		doc.Parse(nested)
		pn := newInlineProjection(&doc, nested, "")
		if pn == nil {
			t.Fatal("expected non-nil projection for nested blockquote")
		}
		pn.SetCaret(&doc, -1)
		if got := renderPlainSpans(&doc); got != "Nested quote" || doc.Blocks[0].Quote != 2 {
			t.Fatalf("hidden nested quote: text=%q quote=%d", got, doc.Blocks[0].Quote)
		}
		pn.SetCaret(&doc, 1)
		if got := renderPlainSpans(&doc); got != "> > Nested quote" || doc.Blocks[0].Quote != 0 {
			t.Fatalf("revealed nested quote: text=%q quote=%d", got, doc.Blocks[0].Quote)
		}
	})

	t.Run("backslash escapes stay projected and do not falsely highlight", func(t *testing.T) {
		src := `a \*not italic\* and \==not highlight== and ===nope=== and \\`
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, "")
		if p == nil {
			t.Fatalf("escaped paragraph lost inline projection: %q", src)
		}
		p.SetCaret(&doc, -1)
		got := renderPlainSpans(&doc)
		want := `a *not italic* and ==not highlight== and ===nope=== and \`
		if got != want {
			t.Fatalf("escaped hidden text = %q, want %q", got, want)
		}
		for _, sp := range doc.Spans(&doc.Blocks[0]) {
			if sp.Style&(markdown.Italic|highlightStyle) != 0 {
				t.Fatalf("escaped span falsely styled: %+v", sp)
			}
		}
		// Entering right after `\` in `\*` reveals the backslash.
		slashPos := strings.Index(src, `\*`) + 1
		p.SetCaret(&doc, slashPos)
		if got := renderPlainSpans(&doc); !strings.Contains(got, `\*not italic*`) {
			t.Fatalf("escape caret reveal = %q", got)
		}
	})

	t.Run("nested formatting, highlights, reference links, and inline code isolation", func(t *testing.T) {
		refDefs := "[id]: https://ref.example.org"
		for _, piece := range []string{
			"***boldit***",
			"==**hlbold**==",
			"[**boldlink**](https://example.org)",
			"[ref][id]",
			"`` `**no** ==no== [x](y)` ``",
		} {
			var d markdown.Document
			d.Parse(piece)
			if newInlineProjection(&d, piece, refDefs) == nil {
				t.Errorf("piece %q returned nil projection", piece)
			}
		}
		src := "***boldit*** and ==**hlbold**== and [**boldlink**](https://example.org) and [ref][id] and `` `**no** ==no== [x](y)` ``"
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, refDefs)
		if p == nil {
			t.Fatal("expected non-nil projection for complex nested paragraph")
		}
		p.SetCaret(&doc, -1)
		got := renderPlainSpans(&doc)
		want := "boldit and hlbold and boldlink and ref and `**no** ==no== [x](y)`"
		if got != want {
			t.Fatalf("complex hidden text = %q, want %q", got, want)
		}
		// Verify reference link has Link destination and inline code has no highlight/bold/link.
		var sawRefLink, sawHLBold, sawCode bool
		for _, sp := range doc.Spans(&doc.Blocks[0]) {
			if sp.Text == "ref" && sp.Link == "https://ref.example.org" {
				sawRefLink = true
			}
			if sp.Text == "hlbold" && sp.Style&(highlightStyle|markdown.Bold) == (highlightStyle|markdown.Bold) {
				sawHLBold = true
			}
			if strings.Contains(sp.Text, "**no**") {
				sawCode = true
				if sp.Style != markdown.Mono || sp.Link != "" {
					t.Fatalf("code span leaked styling: %+v", sp)
				}
			}
		}
		if !sawRefLink || !sawHLBold || !sawCode {
			t.Fatalf("missing expected styles: ref=%v hlbold=%v code=%v", sawRefLink, sawHLBold, sawCode)
		}
		// Caret inside `boldit` reveals all 3 asterisks (`***boldit***`).
		p.SetCaret(&doc, strings.Index(src, "boldit")+2)
		if got := renderPlainSpans(&doc); !strings.HasPrefix(got, "***boldit*** and ") {
			t.Fatalf("triple emphasis reveal = %q", got)
		}
		// Caret inside `hlbold` reveals both `==` and `**`.
		p.SetCaret(&doc, strings.Index(src, "hlbold")+2)
		if got := renderPlainSpans(&doc); !strings.Contains(got, "==**hlbold**==") {
			t.Fatalf("highlight+bold reveal = %q", got)
		}
		// Caret inside `boldlink` reveals both `**` and `[` + `](https://example.org)`.
		p.SetCaret(&doc, strings.Index(src, "boldlink")+2)
		if got := renderPlainSpans(&doc); !strings.Contains(got, "[**boldlink**](https://example.org)") {
			t.Fatalf("nested link reveal = %q", got)
		}
		// Caret inside `ref` reveals `[ref][id]`.
		p.SetCaret(&doc, strings.Index(src, "[ref]")+2)
		if got := renderPlainSpans(&doc); !strings.Contains(got, "[ref][id]") {
			t.Fatalf("ref link reveal = %q", got)
		}
	})

	t.Run("unclosed markers stay literal and stepper skips hidden URL", func(t *testing.T) {
		for _, src := range []string{"**unclosed", "*open", "~~half", "==open", "[lbl](https://unclosed", "`unclosed"} {
			var doc markdown.Document
			doc.Parse(src)
			p := newInlineProjection(&doc, src, "")
			if p == nil {
				t.Fatalf("unclosed %q returned nil projection", src)
			}
			p.SetCaret(&doc, -1)
			if got := renderPlainSpans(&doc); got != src {
				t.Fatalf("unclosed %q rendered as %q", src, got)
			}
		}

		src := "a [link](https://example.org/very/long/path/segment) z"
		var doc markdown.Document
		doc.Parse(src)
		p := newInlineProjection(&doc, src, "")
		if p == nil {
			t.Fatal("missing projection for long link")
		}
		p.SetCaret(&doc, -1)
		// Stepping left with extend=true from right after the link must land inside "link" in ONE step.
		afterLink := strings.Index(src, ") z") + 1
		next, ok := p.StepSource(afterLink, -1, true)
		if !ok || src[next:strings.Index(src, "](")] != "k" {
			t.Fatalf("StepSource left across hidden URL landed at %d (%q)", next, src[next:])
		}
		// Deleting full visible label expands to include `[` and `](url)`.
		lo, hi, exp := p.expandDeletedLink(strings.Index(src, "link"), strings.Index(src, "]("))
		if !exp || src[lo:hi] != "[link](https://example.org/very/long/path/segment)" {
			t.Fatalf("expandDeletedLink = (%d,%d,%v) -> %q", lo, hi, exp, src[lo:hi])
		}
	})

	t.Run("CRLF StepSource, hard break reveal, autolink safety, highlights, and table isolation", func(t *testing.T) {
		// 1. CRLF StepSource never lands between '\r' and '\n'.
		crlf := "> line1\r\n> line2"
		var doc markdown.Document
		doc.Parse(crlf)
		p := newInlineProjection(&doc, crlf, "")
		if p == nil {
			t.Fatal("missing projection for CRLF quote")
		}
		p.SetCaret(&doc, -1)
		line2Body := strings.Index(crlf, "line2")
		next, ok := p.StepSource(line2Body, -1, true)
		if !ok || (next > 0 && next < len(crlf) && crlf[next] == '\n' && crlf[next-1] == '\r') {
			t.Fatalf("CRLF StepSource landed on CRLF seam: next=%d ok=%v", next, ok)
		}

		// 2. Top-level hard break `\` reveals at end of line 1 and hides elsewhere.
		hb := "line1\\\nline2"
		doc.Parse(hb)
		p = newInlineProjection(&doc, hb, "")
		if p == nil {
			t.Fatal("missing projection for hard break")
		}
		p.SetCaret(&doc, -1)
		if got := renderPlainSpans(&doc); got != "line1\nline2" {
			t.Fatalf("hidden hard break = %q, want %q", got, "line1\nline2")
		}
		p.SetCaret(&doc, strings.Index(hb, "\n"))
		if got := renderPlainSpans(&doc); got != hb {
			t.Fatalf("revealed hard break = %q, want %q", got, hb)
		}

		// 3. AutoLink rejects unsafe schemes and normalizes email links to mailto:.
		unsafe := "<javascript:alert(1)>"
		doc.Parse(unsafe)
		if newInlineProjection(&doc, unsafe, "") != nil {
			t.Fatal("expected unsafe autolink scheme to fall back to source")
		}
		email := "contact <user@example.com>"
		doc.Parse(email)
		p = newInlineProjection(&doc, email, "")
		if p == nil {
			t.Fatal("missing projection for email autolink")
		}
		p.SetCaret(&doc, -1)
		var sawMailto bool
		for _, sp := range doc.Spans(&doc.Blocks[0]) {
			if sp.Text == "user@example.com" && sp.Link == "mailto:user@example.com" {
				sawMailto = true
			}
		}
		if !sawMailto {
			t.Fatalf("email autolink missing mailto: destination: %+v", doc.Spans(&doc.Blocks[0]))
		}

		// 4. Highlights cover escaped punctuation and survive inner unclosed/nested `==`.
		escHL := `==a \* b==`
		doc.Parse(escHL)
		p = newInlineProjection(&doc, escHL, "")
		if p == nil {
			t.Fatal("missing projection for highlight with escape")
		}
		p.SetCaret(&doc, -1)
		for _, sp := range doc.Spans(&doc.Blocks[0]) {
			if sp.Style&highlightStyle == 0 {
				t.Fatalf("escape inside highlight lost highlightStyle: %+v", sp)
			}
		}
		nestedHL := `==outer **==unclosed** outer==`
		doc.Parse(nestedHL)
		p = newInlineProjection(&doc, nestedHL, "")
		if p == nil {
			t.Fatal("missing projection for highlight wrapping inner unclosed ==")
		}
		p.SetCaret(&doc, -1)
		if got := renderPlainSpans(&doc); got != "outer ==unclosed outer" {
			t.Fatalf("highlight wrapping inner unclosed == rendered %q, want %q", got, "outer ==unclosed outer")
		}

		// 5. tableProjection must not inherit paragraph-only stepping/selection interfaces,
		// and its own DocCompositionProjection implementation must preserve the table block.
		tblSrc := "| A | B |\n| --- | --- |\n| 1 | 2 |"
		doc.Parse(tblSrc)
		tp := newTableProjection(&doc, tblSrc, "")
		if tp == nil {
			t.Fatal("missing tableProjection")
		}
		var proj editorview.DocProjection = tp
		if comp, ok := proj.(editorview.DocCompositionProjection); ok {
			comp.SetComposition(&doc, strings.Index(tblSrc, "1"), "ceshi")
			if len(doc.Blocks) != 1 || doc.Blocks[0].Kind != markdown.Table {
				t.Fatalf("tableProjection.SetComposition corrupted table block: %+v", doc.Blocks)
			}
		}
		if _, ok := proj.(editorview.DocVisualStepper); ok {
			t.Fatal("tableProjection unexpectedly implements DocVisualStepper")
		}
		if _, ok := proj.(editorview.DocSelectionBalancer); ok {
			t.Fatal("tableProjection unexpectedly implements DocSelectionBalancer")
		}
	})
}
