package main

import (
	"bytes"
	"encoding/xml"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
)

// The Mermaid rasterizer's built-in Latin font has no CJK glyphs. Retain
// layout coordinates and let Viva resolve those labels with OS font fallback.
type diagramLabel struct {
	text, anchor string
	x, y, size   float32
	ink          gfx.Color
}

func extractDiagramLabels(svg []byte, scale float32, labels *[]diagramLabel) []byte {
	if len(svg) == utf8.RuneCount(svg) {
		return svg
	}
	type state struct {
		diagramLabel
		dx, dy float32
		inText bool
	}
	stack := []state{{diagramLabel: diagramLabel{size: 14, ink: gfx.RGB(40, 40, 40)}}}
	decoder := xml.NewDecoder(bytes.NewReader(svg))
	var out bytes.Buffer
	last := int64(0)
	for {
		start := decoder.InputOffset()
		token, err := decoder.Token()
		if err != nil {
			break
		}
		s := stack[len(stack)-1]
		switch tag := token.(type) {
		case xml.StartElement:
			if tag.Name.Local == "text" {
				s.inText = true
			}
			for _, a := range tag.Attr {
				if a.Name.Local == "transform" && strings.HasPrefix(a.Value, "translate(") {
					fields := strings.Fields(strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(a.Value, "translate("), ")"), ",", " "))
					if len(fields) == 2 {
						s.dx += diagramNumber(fields[0])
						s.dy += diagramNumber(fields[1])
					}
				}
				if !s.inText && tag.Name.Local != "svg" {
					continue
				}
				switch a.Name.Local {
				case "x":
					s.x = diagramNumber(a.Value)
				case "y":
					s.y = diagramNumber(a.Value)
				case "dy":
					s.y += diagramNumber(a.Value)
				case "font-size":
					s.size = diagramNumber(a.Value)
				case "text-anchor":
					s.anchor = a.Value
				case "fill":
					if c, ok := parseSVGColor(a.Value); ok {
						s.ink = gfx.RGB(c.R, c.G, c.B)
					}
				}
			}
			stack = append(stack, s)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if !s.inText || len(tag) == utf8.RuneCount(tag) {
				continue
			}
			if len(*labels) >= 256 {
				*labels = nil
				return svg
			}
			l := s.diagramLabel
			l.text = string(tag)
			l.x = (s.dx + s.x) * scale
			l.y = (s.dy + s.y) * scale
			l.size = min(40, max(6, s.size*scale))
			*labels = append(*labels, l)
			out.Write(svg[last:start])
			last = decoder.InputOffset()
		}
	}
	if last == 0 {
		return svg
	}
	out.Write(svg[last:])
	return out.Bytes()
}

func diagramNumber(val string) float32 {
	n, err := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 32)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return float32(n)
}

func paintDiagramLabels(canvas *gfx.Canvas, dst *gfx.Bitmap, labels []diagramLabel) {
	for _, l := range labels {
		style := gfx.TextStyle{Size: l.size, Weight: gfx.WeightRegular, Color: l.ink}
		w := min(dst.Width, int(canvas.TextWidthStyle(l.text, style)+2))
		h := int(l.size*1.5 + 1)
		glyphs, err := canvas.RasterizeText(l.text, style, 1, w, h)
		if err != nil {
			dst.Width = 0
			return
		}
		x, y := int(l.x), int(l.y-l.size*1.1)
		switch l.anchor {
		case "middle":
			x -= w / 2
		case "end":
			x -= w
		}
		for row := max(0, -y); row < min(glyphs.Height, dst.Height-y); row++ {
			for col := max(0, -x); col < min(glyphs.Width, dst.Width-x); col++ {
				src := glyphs.Pix[row*glyphs.Stride+col*4:]
				target := dst.Pix[(y+row)*dst.Stride+(x+col)*4:]
				for c := range 4 {
					target[c] = src[c] + byte((int(target[c])*int(255-src[3])+127)/255)
				}
			}
		}
	}
}
