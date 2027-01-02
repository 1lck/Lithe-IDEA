package workbench

import (
	"fmt"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func largeTOCBenchmarkMarkdown(count int) string {
	var b strings.Builder
	b.Grow(count * 64)
	for i := range count {
		if i%4 == 0 {
			fmt.Fprintf(&b, "# Section %d\n\nIntro for section %d.\n\n", i/4+1, i/4+1)
		} else {
			fmt.Fprintf(&b, "## Topic %d\n\nDetails for topic %d.\n\n", i, i)
		}
	}
	return b.String()
}

// BenchmarkMarkdownNativeTOC1200 measures full-frame paint, scroll with fold overlays,
// and TOC search input on a 1,200-heading Markdown document.
func BenchmarkMarkdownNativeTOC1200(b *testing.B) {
	src := largeTOCBenchmarkMarkdown(1200)
	h := newHarness(b, &testKernel{Client: core.NewClient()})
	d := openMarkdown(b, h, src)
	s := d.markdown
	lang := h.app.language()
	h.click(center(h.hitLabeled(i18n.Shared(lang, "editor.markdownPreviewView"))))
	h.settle()

	b.Run("PaintClosedOverlays", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			h.app.invalidator.Invalidate()
			if err := h.driver.Pump(); err != nil {
				b.Fatal(err)
			}
		}
	})

	h.click(center(h.hitLabeled(i18n.Shared(lang, "desktop.markdown.contents"))))
	h.settle()

	b.Run("PaintOpen", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			h.app.invalidator.Invalidate()
			if err := h.driver.Pump(); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("Scroll", func(b *testing.B) {
		pt := center(s.area)
		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			dy := float32(120)
			if i%2 == 1 {
				dy = -120
			}
			if err := h.driver.Scroll(gfx.ScrollEvent{X: pt.X, Y: pt.Y, DeltaY: dy, Precise: true}); err != nil {
				b.Fatal(err)
			}
			if err := h.driver.Pump(); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("SearchInput", func(b *testing.B) {
		queries := []string{"Topic 99", "Section 250", ""}
		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			q := queries[i%len(queries)]
			h.app.post(func(a *App) {
				s.toc.filter = q
				a.scheduleMarkdownTOC(a.project, d, s)
			})
			h.settleChain()
		}
	})
}
