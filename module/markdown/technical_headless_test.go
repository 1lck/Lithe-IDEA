//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestMarkdownClarity(t *testing.T) {
	const src = "# 写作预览\n\n普通正文 **加粗重点 Bold** 和 ==高亮标记 Highlight==。\n\n能量 $E=mc^2$\n\n```mermaid\nstateDiagram-v2\n [*] --> Draft\n Draft --> Ready\n Ready --> [*]\n```"
	h, s := openLiveEditor(t, src)
	w := h.w
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, theme := range []struct {
		name       string
		appearance app.Appearance
	}{{"light", app.AppearanceLight}, {"dark", app.AppearanceDark}} {
		s.SetSystemAppearance(theme.appearance)
		check(s.Frame())
		check(s.Frame())
		for i := 0; i < 8 && w.technical.running > 0; i++ {
			h.dispatch()
			check(s.Frame())
		}
		if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
			check(s.Screenshot(filepath.Join(dir, "clarity-"+theme.name+".png")))
		}
		if len(w.technical.items) < 2 {
			t.Fatal("missing diagram or formula")
		}
		for k, b := range w.technical.items {
			if k.dark != (theme.appearance == app.AppearanceDark) {
				t.Fatalf("stale %s palette after switching to %s", k.kind, theme.name)
			}
			if b.Width == 0 || b.Stride < 4*(2*b.Width-1) {
				t.Fatalf("%s has no high-resolution backing: width %d stride %d", k.kind, b.Width, b.Stride)
			}
			var canvas gfx.Canvas
			bounds := gfx.Rect{Width: float32(b.Width), Height: float32(b.Height)}
			canvas.DrawBitmap(*b, bounds)
			finishMarkdownPaint(&canvas, 0, 0)
			im := canvas.Images()[0]
			if im.Bounds != bounds || im.Source.Width < bounds.Width*2-1 || im.Source.Height < bounds.Height*2-1 {
				t.Fatalf("%s: unexpected sampling %v into %v", k.kind, im.Source, im.Bounds)
			}
		}
	}
	w.switchViewMode(modeSplit)
	check(s.Frame())
	for _, sp := range w.doc.Spans(&w.doc.Blocks[1]) {
		if sp.Text == "高亮标记 Highlight" && sp.Style&highlightStyle != 0 {
			return
		}
	}
	t.Fatal("split preview lost highlight")
}

func TestTechnicalRender(t *testing.T) {
	for _, item := range slashCatalog {
		if body, ok := mermaidTemplate(item.id, "\n"); ok {
			t.Run(item.id, func(t *testing.T) {
				var labels []diagramLabel
				if bmp := renderTechnical(t.Context(), technicalKey{kind: "mermaid", body: body}, &labels, new(float32)); bmp.Width == 0 {
					t.Fatal("missing template")
				}
			})
		}
	}
	for _, tc := range []technicalKey{{kind: "math", body: `\frac{a^2+b^2}{\sqrt{c}}`}, {kind: "inline", body: `E=mc^2`, dark: true}, {kind: "mermaid", body: "flowchart LR\n A[Start] --> B[End]"}, {kind: "mermaid", body: "sequenceDiagram\n Alice->>Bob: Hello", dark: true}} {
		var labels []diagramLabel
		bmp := renderTechnical(t.Context(), tc, &labels, new(float32))
		if bmp.Width == 0 || bmp.Height == 0 {
			t.Errorf("missing %s %s", tc.kind, tc.body)
		}
	}
}

func TestTechnicalVisual(t *testing.T) {
	const src = "# Technical notes\n\nEnergy $E=mc^2$ and motion.\n\n$$\n\\frac{a^2+b^2}{\\sqrt{c}}\n$$\n\n```mermaid\nflowchart LR\n A[Draft] --> B{Review}\n B --> C[Publish]\n B --> A\n```\n\n```go\nfunc square(x int) int { return x*x }\n```"
	h, s := openLiveEditor(t, strings.NewReplacer("Draft", "草稿", "Review", "审核", "Publish", "发布").Replace(src))
	w := h.w
	for i := 0; i < 8 && w.technical.running > 0; i++ {
		h.dispatch()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	// The two formulas and the diagram (equation numbers render natively as text).
	if len(w.technical.items) != 3 {
		t.Fatalf("render count %d", len(w.technical.items))
	}
	for k, b := range w.technical.items {
		if b.Width == 0 {
			t.Errorf("missing %s: %s", k.kind, k.body)
		}
	}
	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		if err := s.Screenshot(filepath.Join(dir, "technical.png")); err != nil {
			t.Fatal(err)
		}
	}
	at := strings.Index(src, "mc")
	w.sourceView.SetSelection(at, at)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if got, ok := w.sourceView.RenderedDocBlockText(2); !ok || !strings.Contains(got, "$E=mc^2$") {
		t.Errorf("formula editing changed paragraph layout: %q", got)
	}
	w.switchViewMode(modeSplit)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	count := 0
	for i := range w.doc.Blocks {
		for _, sp := range w.doc.Spans(&w.doc.Blocks[i]) {
			if strings.HasPrefix(sp.Image, technicalScheme) {
				count++
			}
		}
	}
	if count != 3 {
		t.Fatalf("split shows %d formulas and diagrams", count)
	}
}

func TestTechnicalLiveEditing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const src = "Intro\r\n\r\n**outer *inside* end** and [**link**](url)\r\n\r\n```go\r\nvar x = 1\r\n\tprintln(x)\r\n```"
		h, s := openLiveEditor(t, src)
		v := h.w.sourceView
		for _, tc := range []struct {
			line       int
			word, want string
		}{{2, "inside", "**outer *inside* end** and link"}, {2, "link", "outer inside end and **link**"}, {4, "println", "var x = 1\n\tprintln(x)"}} {
			at := strings.Index(src, tc.word) + 1
			v.SetSelection(at, at)
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if got, ok := v.RenderedDocBlockText(tc.line); !ok || got != tc.want {
				t.Errorf("inside %q: %q want %q", tc.word, got, tc.want)
			}
		}
		if err := s.Type("新"); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if h.w.draftText() != strings.Replace(src, "println", "p新rintln", 1) || !v.DocBlockRendered(4) {
			t.Fatal(h.w.draftText())
		}
	})
}
