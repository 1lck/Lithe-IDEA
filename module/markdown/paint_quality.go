package main

import "github.com/vivaui/viva/gfx"

// MarkdownView sizes images from bitmap dimensions in points. All of the
// module's BGRA buffers are tightly packed. Keep the full rows and stride
// while giving layout the intended point size, including on a 1x display.
const imageDensity = 2

func layoutBitmap(b gfx.Bitmap, width int) gfx.Bitmap {
	if width > 0 && width < b.Width {
		b.Height = max(1, (b.Height*width+b.Width/2)/b.Width)
		b.Width = width
	}
	return b
}

func pixelBitmap(b gfx.Bitmap) gfx.Bitmap {
	if b.Width > 0 && b.Stride > 4*b.Width {
		b.Width, b.Height = b.Stride/4, len(b.Pix)/b.Stride
	}
	return b
}

// Only adjust commands emitted by this Markdown pane, before the frame is
// submitted. Bounds, clips, hit testing and the source mapping stay in points.
func finishMarkdownPaint(c *gfx.Canvas, firstImage, firstText int) {
	images := c.Images()[firstImage:]
	for i := range images {
		im := &images[i]
		if im.Texture != nil || im.Bitmap.Width == 0 || im.Bitmap.Stride <= im.Bitmap.Width*4 {
			continue
		}
		im.Bitmap = pixelBitmap(im.Bitmap)
		im.Source = gfx.Rect{Width: float32(im.Bitmap.Width), Height: float32(im.Bitmap.Height)}
	}
	texts := c.Texts()[firstText:]
	for i := range texts {
		// Viva emits semibold for Markdown strong emphasis on regular text.
		if texts[i].Style.Weight == gfx.WeightSemibold && !texts[i].Style.Mono {
			texts[i].Style.Weight = gfx.WeightBold
		}
	}
}
