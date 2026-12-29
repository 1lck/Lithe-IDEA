// Package bgra converts decoded images to the bitmaps Viva's canvas draws.
package bgra

import (
	"image"
	"image/draw"

	"github.com/vivaui/viva/gfx"
)

// Bitmap converts an image to the canvas's premultiplied BGRA. id names the bitmap to the
// canvas, which keeps one texture per id and version.
func Bitmap(decoded image.Image, id uint64) gfx.Bitmap {
	bounds := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
	// image.RGBA is premultiplied RGBA; the canvas takes premultiplied BGRA.
	pix := rgba.Pix
	for i := 0; i+3 < len(pix); i += 4 {
		pix[i], pix[i+2] = pix[i+2], pix[i]
	}
	return gfx.Bitmap{Pix: pix, Width: rgba.Rect.Dx(), Height: rgba.Rect.Dy(), Stride: rgba.Stride, ID: id, Version: 1}
}

// Scale turns source into premultiplied BGRA pixels, averaging boxes of source pixels so that its
// longer side is at most edge. An image already that small keeps its size.
func Scale(source image.Image, edge int) (pix []byte, width, height int, err error) {
	bounds := source.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, 0, 0, image.ErrFormat
	}
	width, height = sw, sh
	if long := max(sw, sh); long > edge {
		width, height = max(sw*edge/long, 1), max(sh*edge/long, 1)
	}
	pix = make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		y0, y1 := y*sh/height, max((y+1)*sh/height, y*sh/height+1)
		for x := 0; x < width; x++ {
			x0, x1 := x*sw/width, max((x+1)*sw/width, x*sw/width+1)
			var r, g, b, a, count uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					// RGBA is premultiplied, which the backdrop takes.
					pr, pg, pb, pa := source.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					r, g, b, a, count = r+uint64(pr), g+uint64(pg), b+uint64(pb), a+uint64(pa), count+1
				}
			}
			offset := (y*width + x) * 4
			pix[offset], pix[offset+1], pix[offset+2], pix[offset+3] = byte(b/count>>8), byte(g/count>>8), byte(r/count>>8), byte(a/count>>8)
		}
	}
	return pix, width, height, nil
}
