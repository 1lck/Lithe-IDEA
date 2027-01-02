//go:build vivahead

package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/1lck/Lithe-IDEA/desktop/internal/themeslot"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

// minimalLosslessWebP builds a valid 1x1 VP8L lossless WebP image in memory.
func minimalLosslessWebP() []byte {
	payload := []byte{
		'R', 'I', 'F', 'F',
		0x1a, 0x00, 0x00, 0x00, // RIFF chunk size (26 bytes)
		'W', 'E', 'B', 'P',
		'V', 'P', '8', 'L',
		0x0d, 0x00, 0x00, 0x00, // VP8L chunk size (13 bytes)
		0x2f, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11, 0x11, 0x88, 0x88, 0xfe, 0x07,
		0x00, // even-byte pad
	}
	binary.LittleEndian.PutUint32(payload[4:8], uint32(len(payload)-8))
	return payload
}

func TestMilestone3WebPDecodeAndCachedDimensionPlaceholder(t *testing.T) {
	bmp := decodeImageBytes(minimalLosslessWebP(), "image/webp", "pic.webp", 0)
	if bmp.Width != 1 || bmp.Height != 1 {
		t.Fatalf("WebP decode = %dx%d, want 1x1", bmp.Width, bmp.Height)
	}

	w := &previewWindow{}
	w.around.theme = &themeslot.Snapshot{} // Without one, the placeholder asks the system for its look.
	w.cacheImageBitmap("hero.png", gfx.Bitmap{ID: 42, Width: 320, Height: 180, Stride: 320 * 4, Pix: make([]byte, 320*180*4)})
	w.resetImages() // Drops decoded pixels but preserves cached dimensions.
	ph, ok := w.loadingImagePlaceholder("hero.png", 0)
	if !ok || ph.Width != 320 || ph.Height != 180 {
		t.Fatalf("cached placeholder = (%dx%d, ok=%v), want (320x180, true)", ph.Width, ph.Height, ok)
	}
	// Explicit HTML width reserves calm placeholder even before first load.
	phW, ok := w.loadingImagePlaceholder("unseen.png", 240)
	if !ok || phW.Width != 240 || phW.Height <= 0 {
		t.Fatalf("explicit-width placeholder = (%dx%d, ok=%v), want width 240", phW.Width, phW.Height, ok)
	}
}

func TestMilestone3MermaidLiveEditingKeepsDiagramAndSurfacesErrors(t *testing.T) {
	const src = "```mermaid\nflowchart LR\n  A --> B\n```"
	var doc markdown.Document
	doc.Parse(src)
	mp := newMathBlockProjection(&doc, src)
	if mp == nil || mp.kind != "mermaid" {
		t.Fatalf("expected mermaid mathBlockProjection, got %+v", mp)
	}
	// Inactive state renders the Mermaid diagram span.
	if len(doc.Blocks) != 1 || doc.Spans(&doc.Blocks[0])[0].Image != technicalScheme+"mermaid:flowchart LR\n  A --> B" {
		t.Fatalf("inactive mermaid spans = %+v", doc.Spans(&doc.Blocks[0]))
	}
	// Active editing state keeps the editable source AND the anchored diagram below it.
	if !mp.SetCaret(&doc, strings.Index(src, "flowchart")) {
		t.Fatal("entering mermaid block should activate live source+preview projection")
	}
	if len(doc.Blocks) != 2 || doc.Blocks[0].Kind != markdown.Code || doc.Blocks[1].Kind != markdown.Paragraph {
		t.Fatalf("active mermaid blocks = %+v, want [Code, Paragraph]", doc.Blocks)
	}
	if img := doc.Spans(&doc.Blocks[1])[0].Image; !strings.HasPrefix(img, technicalScheme+"mermaid:") {
		t.Fatalf("active mermaid missing anchored diagram preview: %q", img)
	}

	// Syntax error messages are surfaced cleanly for invalid LaTeX & Mermaid.
	var labels []diagramLabel
	if bmp, errMsg := renderTechnicalWithError(t.Context(), technicalKey{kind: "math", body: `\frac{1}{`}, &labels, new(float32)); bmp.Width != 0 || errMsg == "" {
		t.Fatalf("invalid math = (width=%d, err=%q), want width=0 and non-empty error", bmp.Width, errMsg)
	}
	if bmp, errMsg := renderTechnicalWithError(t.Context(), technicalKey{kind: "mermaid", body: "not_a_valid_diagram ???"}, &labels, new(float32)); bmp.Width != 0 || errMsg == "" {
		t.Fatalf("invalid mermaid = (width=%d, err=%q), want width=0 and non-empty error", bmp.Width, errMsg)
	}
}

func TestMilestone3HTMLRelativeLinkOrderAndAlignment(t *testing.T) {
	const htmlSrc = `<p align="center"><a href="./docs/en.md">Docs</a> | <a href="./docs/zh.md">Docs</a></p>`
	var parsed, out markdown.Document
	markdownhtml.Parse(&parsed, htmlSrc)
	applyStudioHTML(&out, &parsed, htmlSrc)
	var links []string
	for i := range out.Blocks {
		for _, sp := range out.Spans(&out.Blocks[i]) {
			if sp.Link != "" {
				links = append(links, sp.Link)
			}
		}
	}
	if len(links) != 2 || links[0] != "./docs/en.md" || links[1] != "./docs/zh.md" {
		t.Fatalf("relative HTML links with duplicate labels = %v, want [./docs/en.md ./docs/zh.md]", links)
	}

	synctest.Test(t, func(t *testing.T) {
		const docSrc = "<p align=\"center\">Centered hero</p>\n\n<div align=\"right\">Right note</div>\n\n<center>Legacy center</center>"
		h, s := openLiveEditor(t, docSrc)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if got := h.w.htmlBlockAlign(0); got != markdown.AlignCenter {
			t.Fatalf("line 0 align = %v, want AlignCenter", got)
		}
		if got := h.w.htmlBlockAlign(2); got != markdown.AlignRight {
			t.Fatalf("line 2 align = %v, want AlignRight", got)
		}
		if got := h.w.htmlBlockAlign(4); got != markdown.AlignCenter {
			t.Fatalf("line 4 align = %v, want AlignCenter", got)
		}
	})
}

func TestMilestone3FontScalingFromHostThemeMessage(t *testing.T) {
	m := &module{}
	var s surroundings
	if got := s.bodyFontSize(); got != liveFontSize {
		t.Fatalf("default bodyFontSize = %v, want %v", got, liveFontSize)
	}
	var ansi strings.Builder
	ansi.WriteString(`"ui.editor":"#1e1f22"`)
	for i := range 16 {
		ansi.WriteString(`,"terminal.ansi` + string(rune('0'+i/10)) + string(rune('0'+i%10)) + `":"#888888"`)
	}
	// Fix single-digit keys 0..9.
	ansi.Reset()
	ansi.WriteString(`"ui.editor":"#1e1f22"`)
	for _, k := range []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15"} {
		ansi.WriteString(`,"terminal.ansi` + k + `":"#888888"`)
	}
	payload := []byte(`{"type":"theme","theme":{"name":"Dark","dark":true,"colors":{` + ansi.String() + `}},"editorFont":{"family":"JetBrains Mono","size":18}}`)
	m.hearMessage(payload, &s)
	if s.fontSize != 18 {
		t.Fatalf("fontSize = %v, want 18", s.fontSize)
	}
	if got := s.bodyFontSize(); got != 19 {
		t.Fatalf("scaled bodyFontSize = %v, want 19", got)
	}
	if got := s.codeFontSize(); got != 18 {
		t.Fatalf("scaled codeFontSize = %v, want 18", got)
	}
}
