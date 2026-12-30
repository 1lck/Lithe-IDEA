//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func TestTechnicalRender(t *testing.T) {
	for _, item := range slashCatalog {
		if body, ok := mermaidTemplate(item.id, "\n"); ok {
			t.Run(item.id, func(t *testing.T) {
				var labels []diagramLabel
				if bmp := renderTechnical(t.Context(), technicalKey{"mermaid", body, false}, &labels); bmp.Width == 0 {
					t.Fatal("missing template")
				}
			})
		}
	}
	for _, tc := range []technicalKey{{"math", `\frac{a^2+b^2}{\sqrt{c}}`, false}, {"inline", `E=mc^2`, true}, {"mermaid", "flowchart LR\n A[Start] --> B[End]", false}, {"mermaid", "sequenceDiagram\n Alice->>Bob: Hello", true}} {
		var labels []diagramLabel
		bmp := renderTechnical(t.Context(), tc, &labels)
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
		}{{2, "inside", "**outer *inside* end** and link"}, {2, "link", "outer inside end and [**link**](url)"}, {4, "println", "var x = 1\n\tprintln(x)"}} {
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
