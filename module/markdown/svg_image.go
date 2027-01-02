package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/vivaui/viva/gfx"
	"github.com/xo/okage"
	"github.com/xo/okage/svg"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// The first SVG can be a small shield. Avoid a scan of installed fonts on
// that request and share the same faces across image workers.
var svgFonts = sync.OnceValue(func() *svg.FontDatabase {
	db := svg.NewFontDatabase()
	db.LoadFontData(goregular.TTF)
	db.LoadFontData(gobold.TTF)
	db.SetSansSerifFamily("Go")
	db.SetSerifFamily("Go")
	return db
})

// An image may embed its own pixels or a vector logo, but never opens files
// or starts another request. Nested logos have no further image resources.
func svgResources() svg.ImageHrefResolver {
	pixels := maxImagePixels
	return svg.ImageHrefResolver{
		ResolveString: func(string) (svg.ImageKind, bool) { return nil, false },
		ResolveData: func(mime string, data []byte) (svg.ImageKind, bool) {
			if mime == "image/svg+xml" {
				if len(data) > 256<<10 || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
					return nil, false
				}
				nested := svg.ImageHrefResolver{
					ResolveString: func(string) (svg.ImageKind, bool) { return nil, false },
					ResolveData:   func(string, []byte) (svg.ImageKind, bool) { return nil, false },
				}
				tree, err := svg.FromStr(string(data), svg.WithImageHrefResolver(nested), svg.WithMaxDepth(64))
				if err != nil {
					return nil, false
				}
				return svg.ImageKindSVG{Tree: tree}, true
			}
			if len(data) == 0 || data[0] == '<' {
				return nil, false
			}
			cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > pixels/cfg.Height {
				return nil, false
			}
			pixels -= cfg.Width * cfg.Height
			switch kind {
			case "png":
				return svg.ImageKindPNG(data), true
			case "jpeg":
				return svg.ImageKindJPEG(data), true
			case "webp":
				return svg.ImageKindWEBP(data), true
			case "gif":
				return svg.ImageKindGIF(data), true
			}
			return nil, false
		},
	}
}

func decodeSVG(data []byte, targetW int) gfx.Bitmap {
	source := string(data)
	if strings.Contains(source, "<foreignObject") {
		source = foreignLabel.ReplaceAllStringFunc(source, svgTextLabel)
	}
	tree, err := svg.FromStr(source, svg.WithFontResolver(svgFonts()), svg.WithImageHrefResolver(svgResources()), svg.WithMaxDepth(96))
	if err != nil {
		return gfx.Bitmap{}
	}
	size := tree.Size()
	width, height := float64(size.Width()), float64(size.Height())
	if !(width > 0 && height > 0 && width <= 65536 && height <= 65536) {
		return gfx.Bitmap{}
	}
	if targetW <= 0 {
		targetW = max(1, int(math.Round(width)))
	}
	scale := min(float64(targetW*imageDensity)/width, math.Sqrt(maxImagePixels/(width*height)))
	pw, ph := max(1, int(width*scale)), max(1, int(height*scale))
	if pw > maxImagePixels/ph || max(pw, ph) > 8192 {
		return gfx.Bitmap{}
	}
	pixmap, ok := okage.NewPixmap(uint32(pw), uint32(ph))
	if !ok {
		return gfx.Bitmap{}
	}
	dst := pixmap.AsMut()
	svg.Render(tree, okage.TransformFromScale(float32(scale), float32(scale)), &dst)
	return layoutBitmap(imageBitmap(pixmap.AsRGBA()), targetW)
}

// Some badges put a single line of text in an XHTML div. Convert just
// that form to a native SVG text run, without loading an HTML renderer.
var foreignLabel = regexp.MustCompile(`<foreignObject\s+[^<>]*>\s*<div\b[^<>]*>[^<>]*</div>\s*</foreignObject>`)

func svgTextLabel(raw string) string {
	var label struct {
		X     float64 `xml:"x,attr"`
		Y     float64 `xml:"y,attr"`
		Width float64 `xml:"width,attr"`
		Style string  `xml:"style,attr"`
		Text  string  `xml:"div"`
	}
	if err := xml.Unmarshal([]byte(raw), &label); err != nil {
		return raw
	}
	color, anchor, weight := "black", "start", "normal"
	size, leading := 16.0, 1.2
	for prop := range strings.SplitSeq(label.Style, ";") {
		key, value, _ := strings.Cut(prop, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "color":
			color = value
		case "font-size":
			if v, err := strconv.ParseFloat(strings.TrimSuffix(value, "px"), 64); err == nil && v > 0 && v <= 512 {
				size = v
			}
		case "line-height":
			if v, err := strconv.ParseFloat(value, 64); err == nil && v > 0 && v <= 10 {
				leading = v
			}
		case "font-weight":
			weight = value
		case "text-align":
			switch value {
			case "center":
				label.X += label.Width / 2
				anchor = "middle"
			case "right":
				label.X += label.Width
				anchor = "end"
			}
		}
	}
	baseline := label.Y + size*(leading/2+0.35)
	return fmt.Sprintf(`<text x="%g" y="%g" text-anchor="%s" font-family="sans-serif" font-size="%g" font-weight="%s" fill="%s">%s</text>`,
		label.X, baseline, anchor, size, html.EscapeString(weight), html.EscapeString(color), html.EscapeString(strings.TrimSpace(label.Text)))
}
