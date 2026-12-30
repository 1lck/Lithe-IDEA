package main

import (
	"context"
	_ "embed"
	"encoding/xml"
	"fmt"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/caelyreth/untie"
	mathdraw "github.com/caelyreth/untie/encode/raster"
	"github.com/caelyreth/untie/source"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	mermaid "github.com/zkrebbekx/go-mermaid"
	"github.com/zkrebbekx/go-mermaid/raster"
)

// Google Fonts ofl/notosansmath, blob 7e505c9bad286732f4d6daf0165e6b6cbbe57079.
//
//go:embed assets/NotoSansMath-Regular.ttf
var mathFont []byte

var mathRenderer = sync.OnceValues(func() (*untie.Renderer, error) {
	fonts, err := untie.LoadMathFont(mathFont)
	if err != nil {
		return nil, err
	}
	return untie.NewRenderer(fonts, untie.RendererOptions{})
})

const (
	maxTechnicalSource = 8192
	maxTechnicalLines  = 128
	maxTechnicalSide   = 2048
	maxTechnicalJobs   = 2
	maxTechnicalItems  = 64
	maxTechnicalBytes  = 24 << 20
	technicalScheme    = "lithe-technical:"
)

type technicalKey struct {
	kind, body string
	dark       bool
}
type technicalCache struct {
	labels         map[*gfx.Bitmap][]diagramLabel
	items          map[technicalKey]*gfx.Bitmap
	bytes, running int
	cancel         context.CancelFunc
	ctx            context.Context
}

// Do not evict during layout: a page with more formulas than the budget
// would otherwise continuously replace entries and request new frames.
func (c *technicalCache) trimOnEdit() {
	if len(c.items) >= maxTechnicalItems || c.bytes >= maxTechnicalBytes/2 {
		c.clear()
	}
}

func (c *technicalCache) clear() {
	if c.cancel != nil {
		c.cancel()
	}
	c.items = nil
	c.labels = nil
	c.bytes = 0
	c.ctx = nil
	c.cancel = nil
}

// Rendering is requested by layout, never by parsing the entire file. Cache
// identity includes content and theme, so an old job cannot replace new text.
func (w *previewWindow) technicalImage(dest string) (gfx.Bitmap, bool) {
	kind, body, ok := strings.Cut(strings.TrimPrefix(dest, technicalScheme), ":")
	if !ok || len(body) == 0 || len(body) > maxTechnicalSource || w.closed {
		return gfx.Bitmap{}, false
	}
	key := technicalKey{kind, body, w.around.dark()}
	c := &w.technical
	if slot := c.items[key]; slot != nil {
		if labels := c.labels[slot]; len(labels) > 0 {
			full := pixelBitmap(*slot)
			paintDiagramLabels(ui.Canvas(), &full, labels)
			if full.Width == 0 {
				*slot = gfx.Bitmap{}
			}
			delete(c.labels, slot)
		}
		return *slot, slot.Width > 0
	}
	if c.running >= maxTechnicalJobs || len(c.items) >= maxTechnicalItems || c.bytes >= maxTechnicalBytes {
		return gfx.Bitmap{}, false
	}
	if c.items == nil {
		c.items = make(map[technicalKey]*gfx.Bitmap)
		c.ctx, c.cancel = context.WithCancel(context.Background())
	}
	key.body = strings.Clone(body)
	key.kind = strings.Clone(kind)
	slot := new(gfx.Bitmap)
	c.items[key] = slot
	c.running++
	ctx := c.ctx
	go func() {
		var labels []diagramLabel
		bmp := renderTechnical(ctx, key, &labels)
		w.post(func() {
			c.running--
			if w.closed {
				return
			}
			if c.items[key] == slot && c.bytes+len(bmp.Pix) <= maxTechnicalBytes {
				*slot = bmp
				if len(labels) > 0 && bmp.Width > 0 {
					if c.labels == nil {
						c.labels = make(map[*gfx.Bitmap][]diagramLabel)
					}
					c.labels[slot] = labels
				}
				c.bytes += len(bmp.Pix)
			}
			w.invalidateImageLayouts()
			w.wakes.Invalidate()
		})
	}()
	return gfx.Bitmap{}, false
}

// Invalid or incomplete input keeps the original Markdown as alternate text.
func renderTechnical(parent context.Context, k technicalKey, labels *[]diagramLabel) gfx.Bitmap {
	if len(k.body) > maxTechnicalSource || strings.Count(k.body, "\n") >= maxTechnicalLines || parent.Err() != nil {
		return gfx.Bitmap{}
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	switch k.kind {
	case "math", "inline":
		renderer, err := mathRenderer()
		if err != nil {
			return gfx.Bitmap{}
		}
		req := untie.RenderRequest{Mode: untie.Display, Style: untie.Style{Size: 22}}
		options := mathdraw.DefaultOptions()
		if k.kind == "inline" {
			req.Mode = untie.Inline
			req.Style.Size = 16
			options.Padding = 2
		}
		if k.dark {
			options.Palette.Ink = color.NRGBA{R: 233, G: 236, B: 241, A: 255}
		}
		result, err := renderer.Render(ctx, k.body, req)
		if err != nil || result.Box == nil {
			return gfx.Bitmap{}
		}
		for _, d := range result.Diagnostics {
			if d.Severity == source.SeverityError {
				return gfx.Bitmap{}
			}
		}
		b := result.Box.Bounds()
		if b.Width > maxTechnicalSide || b.Height > maxTechnicalSide {
			return gfx.Bitmap{}
		}
		if max(b.Width, b.Height)+2*options.Padding <= maxTechnicalSide/imageDensity {
			options.Scale = imageDensity
			options.Padding *= imageDensity
		}
		img, err := mathdraw.Encode(result.Box, &options)
		if err != nil {
			return gfx.Bitmap{}
		}
		bitmap := bgra.Bitmap(img, nextImageID.Add(1))
		bitmap.Width = int(math.Ceil(float64(bitmap.Width) / float64(options.Scale)))
		bitmap.Height = int(math.Ceil(float64(bitmap.Height) / float64(options.Scale)))
		return bitmap
	case "mermaid":
		theme := mermaid.Default
		if k.dark {
			theme = mermaid.Dark
		}
		svg, err := mermaid.Render(k.body, mermaid.WithTheme(theme), mermaid.WithTransparentBackground())
		if err != nil || ctx.Err() != nil {
			return gfx.Bitmap{}
		}
		var root struct {
			ViewBox string `xml:"viewBox,attr"`
		}
		if err := xml.Unmarshal(svg, &root); err != nil {
			return gfx.Bitmap{}
		}
		box := strings.Fields(root.ViewBox)
		if len(box) != 4 {
			return gfx.Bitmap{}
		}
		var width, height float64
		if _, err := fmt.Sscan(box[2], &width); err != nil {
			return gfx.Bitmap{}
		}
		if _, err := fmt.Sscan(box[3], &height); err != nil {
			return gfx.Bitmap{}
		}
		if !(width > 0 && height > 0 && width < 1e6 && height < 1e6) {
			return gfx.Bitmap{}
		}
		scale := min(imageDensity, maxTechnicalSide/math.Max(width, height))
		svg = extractDiagramLabels(svg, float32(scale), labels)
		png, err := raster.RasterizeSVG(svg, scale)
		if err != nil || ctx.Err() != nil {
			return gfx.Bitmap{}
		}
		bitmap := decodeImageBytes(png, "image/png", "", 0)
		if bitmap.Width > 0 && scale > 1 {
			bitmap.Width = max(1, int(width))
			bitmap.Height = max(1, int(height))
		}
		return bitmap
	}
	return gfx.Bitmap{}
}

func technicalSpan(kind, body, raw string) markdown.Span {
	return markdown.Span{Text: raw, Image: technicalScheme + kind + ":" + body}
}

// Preserve block count and source ranges: scroll sync and code actions use
// indices from the original document. Append only the replacement span data.
func technicalBlocks(doc *markdown.Document, src string, splitPreview bool) bool {
	changed := false
	for i, b := range doc.Blocks {
		if b.End > len(src) || b.Start < 0 || b.End <= b.Start || b.End-b.Start > maxLiveBlockBytes {
			continue
		}
		raw := src[b.Start:b.End]
		var spans []markdown.Span
		switch b.Kind {
		case markdown.Code:
			kind := strings.ToLower(firstInfoWord(b.Info))
			if kind == "latex" || kind == "tex" {
				kind = "math"
			}
			if (kind == "mermaid" || kind == "math") && len(b.Text) <= maxTechnicalSource {
				spans = []markdown.Span{technicalSpan(kind, b.Text, raw)}
			}
		case markdown.Paragraph, markdown.Heading, markdown.Item:
			highlight := splitPreview && strings.Contains(raw, "==")
			if !highlight && !strings.Contains(raw, "$") {
				continue
			}
			trimmed := strings.TrimSpace(raw)
			if len(trimmed) > 4 && strings.HasPrefix(trimmed, "$$") && strings.HasSuffix(trimmed, "$$") && !strings.Contains(trimmed[2:len(trimmed)-2], "$$") {
				body := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
				if len(body) > 0 && len(body) <= maxTechnicalSource {
					spans = []markdown.Span{technicalSpan("math", body, raw)}
				}
			} else if strings.Contains(raw, "$") && !strings.Contains(raw, `\$`) {
				spans = inlineMath(doc.Spans(&b))
			}
			if highlight {
				if spans == nil {
					spans = doc.Spans(&b)
				}
				spans = highlightPreview(spans)
			}
		}
		if len(spans) == 0 {
			continue
		}
		n := len(doc.Blocks)
		switch b.Kind {
		case markdown.Heading:
			doc.AppendHeading(b.Quote, b.Level, spans)
		case markdown.Item:
			doc.AppendItem(b.Quote, b.Level, b.Number, spans)
		default:
			doc.AppendParagraph(b.Quote, b.Level, spans)
		}
		doc.Blocks[i] = doc.Blocks[n]
		doc.Blocks[i].Start, doc.Blocks[i].End = b.Start, b.End
		doc.Blocks = doc.Blocks[:n]
		changed = true
	}
	return changed
}

func (p *inlineProjection) addInlineMath() {
	var runs []inlineRun
	for i, r := range p.runs {
		if (r.kind == runText || r.kind == runInline) && r.start == r.body && r.span.Style&markdown.Mono == 0 && strings.Contains(r.span.Text, "$") {
			if parts := inlineMath([]markdown.Span{r.span}); len(parts) > 0 {
				if runs == nil {
					runs = append(make([]inlineRun, 0, len(p.runs)+2), p.runs[:i]...)
				}
				at := r.start
				for _, s := range parts {
					runs = append(runs, inlineRun{start: at, body: at, end: at + len(s.Text), span: s, kind: r.kind, group: r.group})
					at += len(s.Text)
				}
				if at != r.end || len(runs) > maxInlineRuns {
					return
				}
				continue
			}
		}
		if runs != nil {
			runs = append(runs, r)
		}
	}
	if runs != nil && len(runs) <= maxInlineRuns {
		p.runs = runs
	}
}

func inlineMath(input []markdown.Span) []markdown.Span {
	var out []markdown.Span
	for i, s := range input {
		if s.Image == "" && s.Link == "" && s.Style&markdown.Mono == 0 {
			for len(out) < maxInlineRuns {
				before, tail, found := strings.Cut(s.Text, "$")
				if !found {
					break
				}
				body, after, closed := strings.Cut(tail, "$")
				if !closed || body == "" || len(body) > maxTechnicalSource || strings.TrimSpace(body) != body || strings.ContainsAny(body, "\n\r") || len(after) > 0 && after[0] >= '0' && after[0] <= '9' {
					break
				}
				if out == nil {
					out = append(make([]markdown.Span, 0, len(input)+2), input[:i]...)
				}
				if before != "" {
					part := s
					part.Text = before
					out = append(out, part)
				}
				out = append(out, technicalSpan("inline", body, "$"+body+"$"))
				s.Text = after
			}
		}
		if out != nil && s.Text != "" {
			out = append(out, s)
		}
	}
	return out
}
