// Pure-Go SVG badge & shield rasterizer for README header badges (e.g. shields.io,
// HelloGitHub, Trendshift, AtomGit) without external dependencies.

package main

import (
	"bytes"
	"encoding/xml"
	"image"
	"image/color"
	"image/draw"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bgra"
	"github.com/vivaui/viva/gfx"
)

type svgBadgeSeg struct {
	text string
	bg   color.RGBA
	fg   color.RGBA
}

// decodeSVGBadge parses common SVG badge payloads (such as shields.io / repo badges)
// and rasterizes a crisp rounded pill bitmap so README header badges render natively.
func decodeSVGBadge(raw []byte, srcURL string, targetW int) gfx.Bitmap {
	segs := parseSVGBadgeSegments(raw)
	if len(segs) == 0 {
		segs = fallbackShieldURLSegments(srcURL)
	}
	if len(segs) == 0 {
		return gfx.Bitmap{}
	}
	const (
		scale = 1
		padX  = 7
		charW = 6
		h     = 20
	)
	widths := make([]int, len(segs))
	totalW := 0
	for i, seg := range segs {
		n := len([]rune(seg.text))
		if n < 1 {
			n = 1
		}
		w := padX*2 + n*charW
		widths[i] = w
		totalW += w
	}
	if targetW > 0 && targetW < totalW {
		// Keep compact pill readability without overflowing explicit width.
		totalW = max(totalW, targetW)
	}
	imgW := totalW * scale
	imgH := h * scale
	if imgW <= 0 || imgH <= 0 || imgW > maxImagePixels/imgH {
		return gfx.Bitmap{}
	}
	rgba := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	x := 0
	for i, seg := range segs {
		sw := widths[i] * scale
		draw.Draw(rgba, image.Rect(x, 0, x+sw, imgH), &image.Uniform{C: seg.bg}, image.Point{}, draw.Src)
		textX := x + padX*scale
		textY := (imgH - 7*scale) / 2
		drawPixelText(rgba, seg.text, textX, textY, scale, seg.fg)
		x += sw
	}
	maskRoundedCorners(rgba, 4*scale)
	return bgra.Bitmap(rgba, nextImageID.Add(1))
}

func parseSVGBadgeSegments(raw []byte) []svgBadgeSeg {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	var (
		fills []color.RGBA
		texts []string
		inTxt bool
		cur   strings.Builder
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if name == "rect" || name == "path" {
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "fill") {
						if c, ok := parseSVGColor(a.Value); ok {
							fills = append(fills, c)
						}
					}
				}
			} else if name == "text" || name == "title" {
				inTxt = true
				cur.Reset()
			}
		case xml.CharData:
			if inTxt {
				cur.Write(t)
			}
		case xml.EndElement:
			name := strings.ToLower(t.Name.Local)
			if (name == "text" || name == "title") && inTxt {
				inTxt = false
				val := strings.TrimSpace(cur.String())
				if val != "" && (len(texts) == 0 || texts[len(texts)-1] != val) {
					texts = append(texts, val)
				}
			}
		}
	}
	// Deduplicate shadow/foreground duplicate text pairs used by shields.io.
	dedup := make([]string, 0, len(texts))
	for _, s := range texts {
		if len(dedup) > 0 && dedup[len(dedup)-1] == s {
			continue
		}
		if strings.Contains(s, ":") && len(texts) >= 2 && len(dedup) == 0 {
			// Skip combined <title>label: value</title> when individual <text> tags exist.
			continue
		}
		dedup = append(dedup, s)
	}
	if len(dedup) == 0 && len(texts) > 0 {
		dedup = append(dedup, texts[0])
	}
	if len(dedup) == 0 {
		return nil
	}
	if len(dedup) > 2 {
		dedup = dedup[:2]
	}
	leftBG := color.RGBA{0x47, 0x4c, 0x56, 0xff}
	rightBG := color.RGBA{0x35, 0x74, 0xd4, 0xff}
	if len(fills) == 1 {
		leftBG = fills[0]
		rightBG = fills[0]
	} else if len(fills) >= 2 {
		leftBG = fills[0]
		rightBG = fills[len(fills)-1]
	}
	out := make([]svgBadgeSeg, 0, len(dedup))
	for i, txt := range dedup {
		bg := leftBG
		if i > 0 || len(dedup) == 1 {
			bg = rightBG
		}
		out = append(out, svgBadgeSeg{text: txt, bg: bg, fg: contrastInk(bg)})
	}
	return out
}

func fallbackShieldURLSegments(rawURL string) []svgBadgeSeg {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.Contains(strings.ToLower(u.Host), "shields.io") {
		return nil
	}
	const prefix = "/badge/"
	if !strings.HasPrefix(u.Path, prefix) {
		return nil
	}
	rest := strings.TrimPrefix(u.Path, prefix)
	parts := strings.Split(rest, "-")
	if len(parts) < 2 {
		return nil
	}
	colorStr := parts[len(parts)-1]
	bg, ok := parseSVGColor(colorStr)
	if !ok {
		bg = color.RGBA{0x35, 0x74, 0xd4, 0xff}
	}
	left, _ := url.PathUnescape(parts[0])
	right, _ := url.PathUnescape(strings.Join(parts[1:len(parts)-1], "-"))
	left = strings.ReplaceAll(left, "_", " ")
	right = strings.ReplaceAll(right, "_", " ")
	if right == "" {
		return []svgBadgeSeg{{text: left, bg: bg, fg: contrastInk(bg)}}
	}
	leftBG := color.RGBA{0x47, 0x4c, 0x56, 0xff}
	return []svgBadgeSeg{
		{text: left, bg: leftBG, fg: contrastInk(leftBG)},
		{text: right, bg: bg, fg: contrastInk(bg)},
	}
}

func parseSVGColor(raw string) (color.RGBA, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "none" || strings.HasPrefix(s, "url(") {
		return color.RGBA{}, false
	}
	named := map[string]color.RGBA{
		"brightgreen": {0x4c, 0xc1, 0x1e, 0xff},
		"green":       {0x2e, 0x9b, 0x75, 0xff},
		"blue":        {0x35, 0x74, 0xd4, 0xff},
		"orange":      {0xd9, 0x77, 0x06, 0xff},
		"yellow":      {0xea, 0xb3, 0x08, 0xff},
		"red":         {0xd4, 0x44, 0x44, 0xff},
		"lightgrey":   {0x6d, 0x73, 0x7c, 0xff},
		"grey":        {0x55, 0x55, 0x55, 0xff},
		"gray":        {0x55, 0x55, 0x55, 0xff},
		"black":       {0x18, 0x19, 0x1c, 0xff},
		"white":       {0xff, 0xff, 0xff, 0xff},
	}
	if c, ok := named[s]; ok {
		return c, true
	}
	s = strings.TrimPrefix(s, "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return color.RGBA{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	return color.RGBA{byte(v >> 16), byte(v >> 8), byte(v), 0xff}, true
}

func contrastInk(bg color.RGBA) color.RGBA {
	lum := 0.299*float64(bg.R) + 0.587*float64(bg.G) + 0.114*float64(bg.B)
	if lum > 155 {
		return color.RGBA{0x18, 0x19, 0x1c, 0xff}
	}
	return color.RGBA{0xff, 0xff, 0xff, 0xff}
}

func maskRoundedCorners(img *image.RGBA, radius int) {
	b := img.Bounds()
	r := float64(radius)
	for y := 0; y < radius; y++ {
		for x := 0; x < radius; x++ {
			dx := r - float64(x) - 0.5
			dy := r - float64(y) - 0.5
			if math.Hypot(dx, dy) > r {
				img.SetRGBA(b.Min.X+x, b.Min.Y+y, color.RGBA{})
				img.SetRGBA(b.Max.X-1-x, b.Min.Y+y, color.RGBA{})
				img.SetRGBA(b.Min.X+x, b.Max.Y-1-y, color.RGBA{})
				img.SetRGBA(b.Max.X-1-x, b.Max.Y-1-y, color.RGBA{})
			}
		}
	}
}

// Compact 5x7 ASCII bitmap font for crisp pure-Go badge text rendering.
var font5x7 = map[byte][7]byte{
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	'+': {0x00, 0x04, 0x04, 0x1f, 0x04, 0x04, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1f, 0x00, 0x00, 0x00},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0c, 0x0c},
	'/': {0x01, 0x02, 0x04, 0x08, 0x10, 0x00, 0x00},
	':': {0x00, 0x0c, 0x0c, 0x00, 0x0c, 0x0c, 0x00},
	'|': {0x04, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'0': {0x0e, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0e},
	'1': {0x04, 0x0c, 0x04, 0x04, 0x04, 0x04, 0x0e},
	'2': {0x0e, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1f},
	'3': {0x1e, 0x01, 0x01, 0x0e, 0x01, 0x01, 0x1e},
	'4': {0x02, 0x06, 0x0a, 0x12, 0x1f, 0x02, 0x02},
	'5': {0x1f, 0x10, 0x1e, 0x01, 0x01, 0x11, 0x0e},
	'6': {0x0e, 0x10, 0x1e, 0x11, 0x11, 0x11, 0x0e},
	'7': {0x1f, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0e, 0x11, 0x11, 0x0e, 0x11, 0x11, 0x0e},
	'9': {0x0e, 0x11, 0x11, 0x0f, 0x01, 0x02, 0x0c},
	'A': {0x0e, 0x11, 0x11, 0x1f, 0x11, 0x11, 0x11},
	'B': {0x1e, 0x11, 0x11, 0x1e, 0x11, 0x11, 0x1e},
	'C': {0x0e, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0e},
	'D': {0x1c, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1c},
	'E': {0x1f, 0x10, 0x10, 0x1e, 0x10, 0x10, 0x1f},
	'F': {0x1f, 0x10, 0x10, 0x1e, 0x10, 0x10, 0x10},
	'G': {0x0e, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0f},
	'H': {0x11, 0x11, 0x11, 0x1f, 0x11, 0x11, 0x11},
	'I': {0x0e, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0e},
	'J': {0x07, 0x02, 0x02, 0x02, 0x12, 0x12, 0x0c},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1f},
	'M': {0x11, 0x1b, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0e, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0e},
	'P': {0x1e, 0x11, 0x11, 0x1e, 0x10, 0x10, 0x10},
	'Q': {0x0e, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0d},
	'R': {0x1e, 0x11, 0x11, 0x1e, 0x14, 0x12, 0x11},
	'S': {0x0f, 0x10, 0x10, 0x0e, 0x01, 0x01, 0x1e},
	'T': {0x1f, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0e},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0a, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1b, 0x11},
	'X': {0x11, 0x11, 0x0a, 0x04, 0x0a, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0a, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1f, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1f},
}

func drawPixelText(dst *image.RGBA, text string, x, y, scale int, ink color.RGBA) {
	cx := x
	for _, r := range text {
		var b byte
		if r >= 'a' && r <= 'z' {
			b = byte(r - 'a' + 'A')
		} else if r < 128 {
			b = byte(r)
		} else {
			b = ' '
		}
		glyph, ok := font5x7[b]
		if !ok {
			glyph = font5x7[' ']
		}
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for col := 0; col < 5; col++ {
				if bits&(1<<(4-col)) == 0 {
					continue
				}
				px := cx + col*scale
				py := y + row*scale
				draw.Draw(dst, image.Rect(px, py, px+scale, py+scale), &image.Uniform{C: ink}, image.Point{}, draw.Src)
			}
		}
		cx += 6 * scale
	}
}
