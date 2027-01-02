package main

import (
	"context"
	_ "embed"
	"encoding/xml"
	"fmt"
	"image/color"
	"log"
	"math"
	"sort"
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

// New Computer Modern, the family MathJax and LaTeX set formulas in. From CTAN
// fonts/newcomputermodern, sha256
// d66ac1cc91c55c24d3636ae2df1238076debdff51841f9893fc5419cc2df3df7.
//
//go:embed assets/NewCMMath-Regular.otf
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
	maxTechnicalItems  = 128
	maxTechnicalBytes  = 24 << 20
	technicalScheme    = "lithe-technical:"
)

type technicalKey struct {
	kind, body string
	dark       bool
	size       float32 // of the text around a formula, 0 for the default
}
type technicalCache struct {
	labels         map[*gfx.Bitmap][]diagramLabel
	items          map[technicalKey]*gfx.Bitmap
	errors         map[technicalKey]string
	lastUsed       map[technicalKey]uint64
	clock          uint64
	descents       map[*gfx.Bitmap]float32 // how far inline formulas reach below the baseline
	bytes, running int
	cancel         context.CancelFunc
	ctx            context.Context
}

// Reclaim least-recently-used entries down to 75% of budget on edit instead of
// wiping the whole cache and forcing every visible formula/diagram to re-render.
func (c *technicalCache) trimOnEdit() {
	if len(c.items) < maxTechnicalItems && c.bytes < maxTechnicalBytes*3/4 {
		return
	}
	targetItems := maxTechnicalItems * 3 / 4
	targetBytes := maxTechnicalBytes * 3 / 4
	type entry struct {
		key  technicalKey
		used uint64
	}
	entries := make([]entry, 0, len(c.items))
	for k := range c.items {
		entries = append(entries, entry{key: k, used: c.lastUsed[k]})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].used < entries[j].used })
	for _, e := range entries {
		if len(c.items) <= targetItems && c.bytes <= targetBytes {
			break
		}
		slot := c.items[e.key]
		if slot != nil {
			c.bytes = max(0, c.bytes-len(slot.Pix))
			delete(c.labels, slot)
			delete(c.descents, slot)
		}
		delete(c.items, e.key)
		delete(c.errors, e.key)
		delete(c.lastUsed, e.key)
	}
}

func (c *technicalCache) clear() {
	if c.cancel != nil {
		c.cancel()
	}
	c.items = nil
	c.errors = nil
	c.lastUsed = nil
	c.clock = 0
	c.labels = nil
	c.descents = nil
	c.bytes = 0
	c.ctx = nil
	c.cancel = nil
}

func (w *previewWindow) technicalKey(kind, body string) technicalKey {
	key := technicalKey{kind: kind, body: body, dark: w.around.dark()}
	if kind != "mermaid" {
		key.size = w.around.bodyFontSize()
	}
	return key
}

func (w *previewWindow) technicalError(kind, body string) string {
	if kind == "" || body == "" || w.technical.errors == nil {
		return ""
	}
	return w.technical.errors[w.technicalKey(kind, body)]
}

// Rendering is requested by layout, never by parsing the entire file. Cache
// identity includes content and theme, so an old job cannot replace new text.
func (w *previewWindow) technicalImage(dest string) (gfx.Bitmap, bool) {
	kind, body, ok := strings.Cut(strings.TrimPrefix(dest, technicalScheme), ":")
	if !ok || len(body) == 0 || len(body) > maxTechnicalSource || w.closed {
		return gfx.Bitmap{}, false
	}
	key := w.technicalKey(kind, body)
	c := &w.technical
	if slot := c.items[key]; slot != nil {
		c.clock++
		if c.lastUsed == nil {
			c.lastUsed = make(map[technicalKey]uint64)
		}
		c.lastUsed[key] = c.clock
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
		c.lastUsed = make(map[technicalKey]uint64)
		c.ctx, c.cancel = context.WithCancel(context.Background())
	}
	key.body = strings.Clone(body)
	key.kind = strings.Clone(kind)
	slot := new(gfx.Bitmap)
	c.items[key] = slot
	c.clock++
	c.lastUsed[key] = c.clock
	c.running++
	ctx := c.ctx
	go func() {
		var labels []diagramLabel
		descent := float32(0)
		bmp, errMsg := renderTechnicalWithError(ctx, key, &labels, &descent)
		w.post(func() {
			c.running--
			if w.closed {
				return
			}
			if c.items[key] == slot && c.bytes+len(bmp.Pix) <= maxTechnicalBytes {
				*slot = bmp
				if errMsg != "" {
					if c.errors == nil {
						c.errors = make(map[technicalKey]string)
					}
					c.errors[key] = errMsg
				} else {
					delete(c.errors, key)
				}
				if key.kind == "inline" && bmp.Width > 0 {
					if c.descents == nil {
						c.descents = make(map[*gfx.Bitmap]float32)
					}
					c.descents[slot] = descent
				}
				if len(labels) > 0 && bmp.Width > 0 {
					if c.labels == nil {
						c.labels = make(map[*gfx.Bitmap][]diagramLabel)
					}
					c.labels[slot] = labels
				}
				c.bytes += len(bmp.Pix)
			}
			w.invalidateTechnicalBlockLayouts(key.kind)
			w.wakes.Invalidate()
		})
	}()
	return gfx.Bitmap{}, false
}

func trimTechnicalError(msg string) string {
	msg = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(msg, "\r\n", " "), "\n", " "))
	if len(msg) > 160 {
		msg = strings.ToValidUTF8(msg[:157], "") + "..."
	}
	return msg
}

// Invalid or incomplete input keeps the original Markdown as alternate text.
func renderTechnical(parent context.Context, k technicalKey, labels *[]diagramLabel, descent *float32) gfx.Bitmap {
	bmp, _ := renderTechnicalWithError(parent, k, labels, descent)
	return bmp
}

func renderTechnicalWithError(parent context.Context, k technicalKey, labels *[]diagramLabel, descent *float32) (gfx.Bitmap, string) {
	if len(k.body) > maxTechnicalSource || strings.Count(k.body, "\n") >= maxTechnicalLines || parent.Err() != nil {
		return gfx.Bitmap{}, ""
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	switch k.kind {
	case "math", "inline":
		renderer, err := mathRenderer()
		if err != nil {
			return gfx.Bitmap{}, trimTechnicalError(err.Error())
		}
		// Typora's formulas are as tall as the text around them, by x-height.
		size := k.size
		if size == 0 {
			size = liveFontSize
		}
		req := untie.RenderRequest{Mode: untie.Display, Style: untie.Style{Size: size * 1.16}}
		options := mathdraw.DefaultOptions()
		options.Padding = 8 // scaled with the formula
		if k.kind == "inline" {
			req.Mode = untie.Inline
			options.Padding = 0.5
		}
		if k.dark {
			options.Palette.Ink = color.NRGBA{R: 233, G: 236, B: 241, A: 255}
		}
		result, err := renderer.Render(ctx, k.body, req)
		if err != nil || result.Box == nil {
			log.Printf("markdown: math render failed kind=%s reason=render_error", k.kind)
			if err != nil {
				return gfx.Bitmap{}, trimTechnicalError(err.Error())
			}
			return gfx.Bitmap{}, "LaTeX render error"
		}
		for _, d := range result.Diagnostics {
			if d.Severity == source.SeverityError {
				log.Printf("markdown: math render failed kind=%s reason=syntax_error", k.kind)
				msg := trimTechnicalError(d.Message)
				if msg == "" {
					msg = "LaTeX syntax error"
				}
				return gfx.Bitmap{}, msg
			}
		}
		b := result.Box.Bounds()
		if b.Width > maxTechnicalSide || b.Height > maxTechnicalSide {
			log.Printf("markdown: math render failed kind=%s reason=oversized", k.kind)
			return gfx.Bitmap{}, "Formula exceeds maximum render size"
		}
		*descent = b.Y + b.Height + options.Padding
		if max(b.Width, b.Height)+2*options.Padding <= maxTechnicalSide/imageDensity {
			options.Scale = imageDensity
		}
		img, err := mathdraw.Encode(result.Box, &options)
		if err != nil {
			return gfx.Bitmap{}, trimTechnicalError(err.Error())
		}
		bitmap := bgra.Bitmap(img, nextImageID.Add(1))
		bitmap.Width = int(math.Ceil(float64(bitmap.Width) / float64(options.Scale)))
		bitmap.Height = int(math.Ceil(float64(bitmap.Height) / float64(options.Scale)))
		return bitmap, ""
	case "mermaid":
		theme := mermaid.Default
		if k.dark {
			theme = mermaid.Dark
		}
		svg, err := mermaid.Render(k.body, mermaid.WithTheme(theme), mermaid.WithTransparentBackground())
		if err != nil || ctx.Err() != nil {
			if err != nil {
				return gfx.Bitmap{}, trimTechnicalError(err.Error())
			}
			return gfx.Bitmap{}, ""
		}
		var root struct {
			ViewBox string `xml:"viewBox,attr"`
		}
		if err := xml.Unmarshal(svg, &root); err != nil {
			return gfx.Bitmap{}, trimTechnicalError(err.Error())
		}
		box := strings.Fields(root.ViewBox)
		if len(box) != 4 {
			return gfx.Bitmap{}, "Invalid Mermaid SVG viewBox"
		}
		var width, height float64
		if _, err := fmt.Sscan(box[2], &width); err != nil {
			return gfx.Bitmap{}, ""
		}
		if _, err := fmt.Sscan(box[3], &height); err != nil {
			return gfx.Bitmap{}, ""
		}
		if !(width > 0 && height > 0 && width < 1e6 && height < 1e6) {
			return gfx.Bitmap{}, ""
		}
		scale := min(imageDensity, maxTechnicalSide/math.Max(width, height))
		svg = extractDiagramLabels(svg, float32(scale), labels)
		png, err := raster.RasterizeSVG(svg, scale)
		if err != nil || ctx.Err() != nil {
			if err != nil {
				return gfx.Bitmap{}, trimTechnicalError(err.Error())
			}
			return gfx.Bitmap{}, ""
		}
		bitmap := decodeImageBytes(png, "image/png", "", 0)
		if bitmap.Width > 0 && scale > 1 {
			bitmap.Width = max(1, int(width))
			bitmap.Height = max(1, int(height))
		}
		return bitmap, ""
	}
	return gfx.Bitmap{}, ""
}

// imageDescent stands inline formulas on the baseline of the text around them.
func (w *previewWindow) imageDescent(dest string) (float32, bool) {
	kind, body, ok := strings.Cut(strings.TrimPrefix(dest, technicalScheme), ":")
	if !ok || kind != "inline" || !strings.HasPrefix(dest, technicalScheme) {
		return 0, false
	}
	slot := w.technical.items[w.technicalKey(kind, body)]
	descent, ok := w.technical.descents[slot]
	return descent, ok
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
			if isDisplayMathText(raw) {
				trimmed := strings.TrimSpace(raw)
				body := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
				spans = []markdown.Span{technicalSpan("math", body, raw)}
			} else if strings.Contains(raw, "$") {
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

func inlineMath(input []markdown.Span) []markdown.Span {
	var out []markdown.Span
	for i, s := range input {
		if s.Image == "" && s.Link == "" && s.Style&markdown.Mono == 0 && strings.ContainsRune(s.Text, '$') {
			ranges := findInlineMathRanges(s.Text)
			if len(ranges) > 0 {
				if out == nil {
					out = append(make([]markdown.Span, 0, len(input)+len(ranges)*2), input[:i]...)
				}
				cur := 0
				for _, r := range ranges {
					if len(out) >= maxInlineRuns {
						break
					}
					if r.start > cur {
						part := s
						part.Text = s.Text[cur:r.start]
						out = append(out, part)
					}
					raw := s.Text[r.start:r.end]
					out = append(out, technicalSpan("inline", raw[1:len(raw)-1], raw))
					cur = r.end
				}
				if cur < len(s.Text) {
					part := s
					part.Text = s.Text[cur:]
					out = append(out, part)
				}
				continue
			}
		}
		if out != nil {
			out = append(out, s)
		}
	}
	return out
}
