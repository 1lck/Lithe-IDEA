package editorview

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"
)

// The minimap's bars as one picture.
//
// A minimap shows a few thousand bars, and a frame that scrolls far shows other ones than the
// frame before. Painted as rectangles, each is a primitive the window compares with the last
// frame's and draws by itself, which was two thirds of what such a frame cost. They are instead
// drawn here into a bitmap of the minimap's device pixels, and the frame paints that: one
// primitive, compared by its version.
//
// The pixels are the ones the rectangles gave: a bar's edges are put on whole device pixels by
// the rule gfx.Canvas.Fill has (deviceSpan), and its color is laid over what is under it.

// minimapBitmapIDs gives each view's picture its identity for the renderer; the high bytes
// keep them apart from the other bitmaps of the window.
var minimapBitmapIDs atomic.Uint64

const minimapBitmapIDBase = 0x4d696e6900000000

// minimapBarsAsRectangles has the bars painted as rectangles, as they were before the picture.
// Tests set it to compare the two.
var minimapBarsAsRectangles = false

// minimapBitmap is the picture of the bars of the last paint.
type minimapBitmap struct {
	id uint64
	// pix are two buffers used in turn: the window may still hold the frame before, whose
	// bitmap must stay as it was painted.
	pix     [2][]byte
	turn    int
	version uint32
	bitmap  gfx.Bitmap
	key     minimapBitmapKey
}

// minimapPictureLimit is how many views keep the pixels of their picture. A picture is a few
// megabytes on a dense screen, and a tab keeps its view for as long as it is open, so the views
// painted longest ago give theirs up and draw it again when they are next shown. The limit
// leaves room for split editors, comparisons and merges that are on the screen together.
const minimapPictureLimit = 6

// minimapPictures are the pictures that have pixels, the one painted last at the end. Windows
// share it. Its lock guards the fields of every picture.
var minimapPictures struct {
	sync.Mutex
	recent []*minimapBitmap
}

// keepMinimapPicture makes b the picture painted last and takes the pixels of the ones over the
// limit. The caller holds the lock.
func keepMinimapPicture(b *minimapBitmap) {
	recent := minimapPictures.recent
	if n := len(recent); n > 0 && recent[n-1] == b {
		return
	}
	if i := slices.Index(recent, b); i >= 0 {
		recent = slices.Delete(recent, i, i+1)
	}
	recent = append(recent, b)
	for len(recent) > minimapPictureLimit {
		recent[0].releasePixels()
		recent = slices.Delete(recent, 0, 1)
	}
	minimapPictures.recent = recent
}

// dropMinimapPicture releases the picture of a view that closes.
func dropMinimapPicture(b *minimapBitmap) {
	if b == nil {
		return
	}
	minimapPictures.Lock()
	defer minimapPictures.Unlock()
	b.releasePixels()
	if i := slices.Index(minimapPictures.recent, b); i >= 0 {
		minimapPictures.recent = slices.Delete(minimapPictures.recent, i, i+1)
	}
}

// releasePixels lets go of the buffers. A frame that still shows one holds it itself. The
// identity and version stay, so the renderer sees the next picture as a new one.
func (b *minimapBitmap) releasePixels() {
	b.pix = [2][]byte{}
	b.bitmap = gfx.Bitmap{}
}

// minimapBitmapKey is what the picture depends on besides the bars (minimapKey): where the
// rows are, how translucent the bars are, and the device pixels it covers.
type minimapBitmapKey struct {
	bars                minimapKey
	origin, left, alpha float32
	scale               float32
	x, y, width, height int
}

// paintBars paints the minimap's bars, whose row 0 is at origin and column 0 at left, within
// rect, which the canvas is clipped to.
func (v *View) paintBars(canvas *gfx.Canvas, rect gfx.Rect, origin, left, alpha float32) {
	scale := canvas.PixelScale()
	if scale <= 0 || minimapBarsAsRectangles {
		for _, m := range v.mm.marks {
			y := origin + float32(m.row)*minimapRowH
			canvas.Fill(gfx.Rect{X: left + float32(m.col)*minimapCell, Y: y, Width: float32(m.cells) * minimapCell, Height: minimapInk}, m.color.WithAlpha(alpha))
		}
		return
	}
	x0, y0 := deviceEdge(rect.X, scale), deviceEdge(rect.Y, scale)
	width, height := deviceEdge(rect.X+rect.Width, scale)-x0, deviceEdge(rect.Y+rect.Height, scale)-y0
	if width <= 0 || height <= 0 {
		return
	}
	key := minimapBitmapKey{bars: v.mm.key, origin: origin, left: left, alpha: alpha, scale: scale, x: x0, y: y0, width: width, height: height}
	if v.mm.picture == nil {
		v.mm.picture = new(minimapBitmap)
	}
	b := v.mm.picture
	minimapPictures.Lock()
	keepMinimapPicture(b)
	if key != b.key || b.bitmap.Width == 0 {
		b.key = key
		b.draw(v.mm.marks, key)
	}
	bitmap := b.bitmap
	minimapPictures.Unlock()
	// The corner is on a device pixel already, so the picture's pixels are the screen's.
	canvas.DrawBitmapPixels(bitmap, gfx.Point{X: float32(x0) / scale, Y: float32(y0) / scale})
}

// draw makes the picture of marks for key in the buffer the frame before does not hold.
func (b *minimapBitmap) draw(marks []minimapMark, key minimapBitmapKey) {
	if b.id == 0 {
		b.id = minimapBitmapIDBase | minimapBitmapIDs.Add(1)&0xffffffff
	}
	b.turn = 1 - b.turn
	size := key.width * key.height * 4
	pix := b.pix[b.turn]
	if cap(pix) < size {
		pix = make([]byte, size)
	} else {
		pix = pix[:size]
		clear(pix)
	}
	b.pix[b.turn] = pix
	stride := key.width * 4
	// Bars of one color follow each other, so its bytes are made once for them.
	var color gfx.Color
	var blue, green, red, opaque byte
	var keep uint32
	for i, m := range marks {
		top, rows := deviceSpan(key.origin+float32(m.row)*minimapRowH, minimapInk, key.scale)
		top -= key.y
		bottom := min(top+rows, key.height)
		top = max(top, 0)
		if top >= bottom {
			continue
		}
		start, cells := deviceSpan(key.left+float32(m.col)*minimapCell, float32(m.cells)*minimapCell, key.scale)
		start -= key.x
		end := min(start+cells, key.width)
		start = max(start, 0)
		if start >= end {
			continue
		}
		if i == 0 || m.color != color {
			color = m.color
			a := min(max(key.alpha, 0), 1)
			blue, green, red = premultiplied(color.Blue, a), premultiplied(color.Green, a), premultiplied(color.Red, a)
			opaque = premultiplied(1, a)
			keep = 255 - uint32(opaque)
		}
		for y := top; y < bottom; y++ {
			row := pix[y*stride+start*4 : y*stride+end*4]
			for p := 0; p < len(row); p += 4 {
				if row[p+3] == 0 {
					row[p], row[p+1], row[p+2], row[p+3] = blue, green, red, opaque
					continue
				}
				// A bar over another: the color over what is there.
				row[p] = blue + byte((uint32(row[p])*keep+127)/255)
				row[p+1] = green + byte((uint32(row[p+1])*keep+127)/255)
				row[p+2] = red + byte((uint32(row[p+2])*keep+127)/255)
				row[p+3] = opaque + byte((uint32(row[p+3])*keep+127)/255)
			}
		}
	}
	b.version++
	b.bitmap = gfx.Bitmap{Pix: pix, Width: key.width, Height: key.height, Stride: stride, ID: b.id, Version: b.version}
}

// premultiplied is a channel of a color at alpha as a byte of a premultiplied pixel.
func premultiplied(channel, alpha float32) byte {
	return byte(min(max(channel*alpha, 0), 1)*255 + 0.5)
}

// deviceEdge is the device pixel nearest value at scale.
func deviceEdge(value, scale float32) int {
	return int(math.Floor(float64(value)*float64(scale) + 0.5))
}

// deviceSpan is the device pixels a span of a rectangle takes that gfx.Canvas.Fill paints: its
// first pixel and how many. A span of up to two points starts on the nearest pixel and is a
// whole number of pixels thick, rounded down and at least one; a longer one has both its edges
// on the nearest pixels.
func deviceSpan(origin, length, scale float32) (start, size int) {
	start = deviceEdge(origin, scale)
	if length <= 2 {
		return start, int(math.Max(math.Floor(float64(length)*float64(scale)+1e-3), 1))
	}
	return start, deviceEdge(origin+length, scale) - start
}
