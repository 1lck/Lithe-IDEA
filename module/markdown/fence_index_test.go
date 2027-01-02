package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/markdown"
)

func TestScanFenceBlocksMediaAfterTable(t *testing.T) {
	for _, tc := range []struct {
		src    string
		blocks int
	}{
		{"符号 | 说明\n--- | ---\n~~~ | 波浪线\n\n![[outside.png]]", 2},
		{"> a | b\r\n> --- | ---\r\n> ````go | example\r\n\r\n![[outside.png]]\r\n\r\n![[outside.mp4]]", 3},
	} {
		w := &previewWindow{m: &module{settings: &settingsStore{}}, rawSource: tc.src}
		t.Cleanup(w.close)
		w.rebuildDocument()
		blocks := w.doc.Blocks
		if len(blocks) != tc.blocks || blocks[0].Kind != markdown.Table || blocks[1].Kind != markdown.Paragraph {
			t.Fatalf("expected an image block after the table, got %+v", blocks)
		}
		image := &blocks[1]
		if spans := w.doc.Spans(image); len(spans) != 1 || spans[0].Image != "outside.png" || tc.src[image.Start:image.End] != "![[outside.png]]" {
			t.Fatalf("image in %q: block=%+v spans=%+v", tc.src, image, spans)
		}
		if tc.blocks == 3 && (len(w.videos) != 1 || w.videos[0].src != "outside.mp4" || w.videos[0].docBlockIdx != 2) {
			t.Fatalf("video in %q: %+v", tc.src, w.videos)
		}
	}
}

func TestScanFenceBlocksPipeInInfo(t *testing.T) {
	const block = "~~~md | example\n![[inside.png]]\n![[inside.mp4]]\n~~~\n"
	src := block + "![[outside.png]]"
	if got := preprocessRichMarkdown(src); got != block+"![outside.png](outside.png)" {
		t.Fatalf("pipe in fence info changed media expansion: %q", got)
	}
	if videos := scanVideoBlocks(src, 0); len(videos) != 0 {
		t.Fatalf("video inside fence: %+v", videos)
	}
}

func TestScanFenceBlocksMatchesQuoteDepth(t *testing.T) {
	for _, tc := range []struct {
		name, block, after string
	}{
		{"plain", "~~~md\n> ~~~\n![[inside.png]]\n~~~\n", ""},
		{"video example", "~~~md\n> ~~~\n![[inside.mp4]]\n~~~\n", ""},
		{"quoted", "> ~~~md\n> > ~~~\n> ![[inside.png]]\n> ~~~\n", "> "},
		{"nested", "> > ```md\r\n>> ![[inside.png]]\r\n>> ````\r\n", "> > "},
		{"leaving inner quote", ">> ~~~md\n>> ![[inside.png]]\n", "> "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.block + tc.after + "![[outside.png]]"
			blocks := scanFenceBlocks(src)
			if len(blocks) != 1 || blocks[0].Start != 0 || blocks[0].End != len(tc.block) || blocks[0].Lang != "md" {
				t.Fatalf("expected one md fence ending at byte %d, got %+v", len(tc.block), blocks)
			}
			want := tc.block + tc.after + "![outside.png](outside.png)"
			if got := preprocessRichMarkdown(src); got != want {
				t.Fatalf("preprocessed markdown = %q, want %q", got, want)
			}
		})
	}
}

func TestScanFenceBlocksKeepVideoPlayersOutsideExamples(t *testing.T) {
	src := "~~~md\n> ~~~\n![[inside.mp4]]\n~~~\n\n![[outside.mp4]]"
	videos := scanVideoBlocks(src, 0)
	if len(videos) != 1 || videos[0].src != "outside.mp4" || videos[0].line != 5 {
		t.Fatalf("video players must match expanded slots: %+v", videos)
	}
}

func TestScanFenceBlocksResumeAfterQuotedFence(t *testing.T) {
	const table = "a | b\n--- | ---\n~~~ | sample\n~~~ | another\n\n"
	const example = "~~~go\n![[inside.mp4]]\n~~~\n"
	for _, quote := range []string{
		"> ~~~md\n> > ~~~\n> ~~~\n",
		"> ~~~md\n> code\n",
	} {
		prefix := quote + "\n" + table
		src := prefix + example + "\n![[outside.mp4]]"
		blocks := scanFenceBlocks(src)
		if len(blocks) != 2 || blocks[0].End != len(quote) || blocks[1].Start != len(prefix) ||
			blocks[1].Line != strings.Count(prefix, "\n")+1 || blocks[1].Body != len(prefix)+len("~~~go\n") ||
			blocks[1].End != len(prefix)+len(example) || blocks[1].Lang != "go" {
			t.Fatalf("fences after %q: %+v", quote, blocks)
		}
		if got := preprocessRichMarkdown(src); got != prefix+example+"\n"+videoSlotMarkdown("outside.mp4") {
			t.Fatalf("media after %q: %q", quote, got)
		}
	}
}

func TestScanFenceBlocksStopsVideoAtCode(t *testing.T) {
	const example = "<video>\n~~~html\n<source src=\"inside.mp4\">\n</video>\n~~~\n"
	src := example + "![[outside.mp4]]"
	if got := preprocessRichMarkdown(src); got != example+videoSlotMarkdown("outside.mp4") {
		t.Fatalf("video tag reached into code: %q", got)
	}
	if videos := scanVideoBlocks(src, 0); len(videos) != 1 || videos[0].src != "outside.mp4" || videos[0].line != 5 {
		t.Fatalf("video players must match expanded slots: %+v", videos)
	}
}
