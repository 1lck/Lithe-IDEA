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
