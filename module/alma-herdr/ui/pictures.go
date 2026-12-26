package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/gif" // pictures in a chat
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

const (
	pictureCheck = 2 * time.Second // between looks at whether a file was written again
	pictureWidth = 2400            // pixels: a wide chat at 2x
	pictureBytes = 64 << 20        // of the pictures kept while they are not on screen
)

// pictureSlots bounds how many pictures are read at once.
var pictureSlots = make(chan struct{}, 3)

// picture is one that the views show. It belongs to the painting thread.
type picture struct {
	bitmap  *gfx.Bitmap // nil until it is read, and when it is not one
	w, h    float32     // its own size in pixels, which the bitmap may be under
	read    bool        // or found not to be one
	reading bool
	version int64 // of the file that was read
	checked time.Time
	used    time.Time
}

// missing says that there is no picture to wait for.
func (pic *picture) missing() bool { return pic.bitmap == nil && (pic.read || pic.version == 0) }

// picture is the one at src, a path or a data URL, shrunk to fit maxW by maxH
// pixels; the middle of it when square. It is read off the painting thread, and
// again when the file is written again: an agent that draws a picture anew under
// the same name shows the new one. key names it.
func (a *App) picture(key, src string, maxW, maxH int, square bool) *picture {
	pic := a.pictures[key]
	if pic == nil {
		pic = &picture{}
		a.pictures[key] = pic
	}
	now := time.Now()
	pic.used = now
	if pic.reading || now.Sub(pic.checked) < pictureCheck {
		return pic
	}
	version := pictureVersion(src)
	pic.checked = now
	if version == pic.version {
		return pic
	}
	pic.version = version
	if version == 0 {
		return pic // the file is gone; what was read of it still shows
	}
	pic.reading = true
	go func() {
		pictureSlots <- struct{}{}
		bm, size := loadPicture(src, maxW, maxH, square)
		<-pictureSlots
		a.later(func() {
			pic.reading, pic.read = false, true
			if bm != nil {
				pic.bitmap, pic.w, pic.h = bm, float32(size.X), float32(size.Y)
				a.forgetPictures()
			}
		})
	}()
	return pic
}

// forgetPictures drops the pictures that are no longer on screen when there are
// too many.
func (a *App) forgetPictures() {
	total := 0
	for _, pic := range a.pictures {
		if pic.bitmap != nil {
			total += len(pic.bitmap.Pix)
		}
	}
	for key, pic := range a.pictures {
		if total <= pictureBytes {
			return
		}
		if pic.bitmap != nil && time.Since(pic.used) > 5*time.Second {
			total -= len(pic.bitmap.Pix)
			delete(a.pictures, key)
		}
	}
}

// pictureVersion changes when the file at src is written; 0 when there is none.
func pictureVersion(src string) int64 {
	if strings.HasPrefix(src, "data:") {
		return 1
	}
	info, err := os.Stat(src)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return max(1, info.ModTime().UnixNano()^info.Size()<<40&math.MaxInt64)
}

// pictureData is what is in the file or the data URL at src.
func pictureData(src string) []byte {
	if head, body, ok := strings.Cut(src, ";base64,"); ok && strings.HasPrefix(head, "data:") {
		data, _ := base64.StdEncoding.DecodeString(body)
		return data
	}
	if info, err := os.Stat(src); err != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return nil
	}
	data, _ := os.ReadFile(src)
	return data
}

// decodePicture is the picture data holds, or nil.
func decodePicture(data []byte) image.Image {
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width*cfg.Height > 100_000_000 || cfg.Width == 0 || cfg.Height == 0 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

// loadPicture reads what picture returns, and the size the picture has itself.
func loadPicture(src string, maxW, maxH int, square bool) (*gfx.Bitmap, image.Point) {
	img := decodePicture(pictureData(src))
	if img == nil {
		return nil, image.Point{}
	}
	b := img.Bounds()
	if square {
		edge := min(b.Dx(), b.Dy())
		at := image.Pt(b.Min.X+(b.Dx()-edge)/2, b.Min.Y+(b.Dy()-edge)/2)
		middle := image.NewRGBA(image.Rect(0, 0, edge, edge))
		draw.Draw(middle, middle.Rect, img, at, draw.Src)
		img, b = middle, middle.Rect
	}
	scale := min(1, float64(maxW)/float64(b.Dx()), float64(maxH)/float64(b.Dy()))
	bm := bitmapOf(img, max(1, int(math.Round(float64(b.Dx())*scale))), max(1, int(math.Round(float64(b.Dy())*scale))))
	return &bm, b.Size()
}

// share is the part that the pixels of one edge have in one pixel of a smaller
// picture: weights from the pixel at from on.
type share struct {
	from    int
	weights []float32
}

func shares(from, to int) []share {
	out, ratio := make([]share, to), float64(from)/float64(to)
	for i := range out {
		lo, hi := float64(i)*ratio, min(float64(i+1)*ratio, float64(from))
		first := int(lo)
		weights := make([]float32, max(1, min(int(math.Ceil(hi)), from)-first))
		for j := range weights {
			at := float64(first + j)
			weights[j] = float32((min(hi, at+1) - max(lo, at)) / (hi - lo))
		}
		out[i] = share{first, weights}
	}
	return out
}

// bitmapOf copies img, shrunk to w by h pixels: each is the mean of those that
// become it.
func bitmapOf(img image.Image, w, h int) gfx.Bitmap {
	b := img.Bounds()
	src, ok := img.(*image.RGBA)
	if !ok {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Rect, img, b.Min, draw.Src)
	}
	pix := make([]byte, w*h*4)
	if w == b.Dx() && h == b.Dy() {
		for y := range h {
			from := src.Pix[y*src.Stride:]
			for to := y * w * 4; to < (y+1)*w*4; to, from = to+4, from[4:] {
				pix[to], pix[to+1], pix[to+2], pix[to+3] = from[2], from[1], from[0], from[3]
				if to+4 == (y+1)*w*4 {
					break
				}
			}
		}
	} else {
		across, down, row := shares(b.Dx(), w), shares(b.Dy(), h), make([]float32, w*4)
		for y, part := range down {
			clear(row)
			for j, weight := range part.weights {
				line := src.Pix[(part.from+j)*src.Stride:]
				for x, cell := range across {
					var sum [4]float32
					at := cell.from * 4
					for _, k := range cell.weights {
						px := line[at : at+4 : at+4]
						sum[0] += k * float32(px[0])
						sum[1] += k * float32(px[1])
						sum[2] += k * float32(px[2])
						sum[3] += k * float32(px[3])
						at += 4
					}
					for i := range sum {
						row[x*4+i] += weight * sum[i]
					}
				}
			}
			to := pix[y*w*4:]
			for x := range w {
				px := row[x*4 : x*4+4]
				to[x*4], to[x*4+1], to[x*4+2], to[x*4+3] = byte(px[2]+.5), byte(px[1]+.5), byte(px[0]+.5), byte(px[3]+.5)
			}
		}
	}
	return gfx.Bitmap{Pix: pix, Width: w, Height: h, Stride: w * 4, ID: bitmapIDs.Add(1)}
}

// pictureName is what a picture goes by: the name of its file.
func pictureName(src string) string {
	if strings.HasPrefix(src, "data:") {
		return i18n.T("lithe.picture.name", "Picture")
	}
	return filepath.Base(src)
}

// renderPicture draws the picture at src, a path or a data URL, at most height
// high, and at most width wide unless that is 0. A click opens it large, among
// the others of the chat. What is not a picture is left out.
func (a *App) renderPicture(p theme.Palette, ps *paneState, key, src string, height, width float32) *picture {
	if rest, ok := strings.CutPrefix(src, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			src = filepath.Join(home, rest)
		}
	}
	pic := a.picture(key, src, pictureWidth, int(height)*2, false)
	if pic.missing() {
		return pic
	}
	w, h := height*4/3, height // until its size is known
	if pic.bitmap != nil {
		w, h = pic.w, pic.h
		ps.shown = append(ps.shown, shownPicture{key, src})
	}
	scale := min(1, height/h)
	if width > 0 {
		scale = min(scale, (width-2)/w)
	}
	ui.Key("picture-" + key)
	frame := ui.ButtonBase(i18n.T("lithe.picture.open", "Open {{name}}", "name", pictureName(src))).Radius(pictureRadius).
		Border(1, p.Border.WithAlpha(.6)).Background(p.Muted.WithAlpha(.4)).Clip().Shrink(0).Size(w*scale+2, h*scale+2)
	frame.Children(func() {
		if pic.bitmap != nil {
			ui.Image(*pic.bitmap).Size(w*scale, h*scale).Radius(pictureRadius - 1)
		}
	})
	if frame.Clicked() && pic.bitmap != nil {
		a.openViewer(ps, key)
	}
	return pic
}

// renderStrip draws the pictures a tool gave back side by side. The row scrolls
// sideways where they do not fit.
func (a *App) renderStrip(p theme.Palette, ps *paneState, tools []*core.ToolCall, top, right, bottom, left float32) {
	var pictures []shownPicture
	for _, t := range tools {
		for i, im := range t.ResultImages {
			key := t.ID + "/" + strconv.Itoa(i)
			if im.URL != "" {
				pictures = append(pictures, shownPicture{key, im.URL})
			}
		}
	}
	if len(pictures) == 0 {
		return
	}
	ui.Key("strip-" + pictures[0].key)
	ui.Scroll().Sideways().FillWidth().MinWidth(0).MaxHeight(stripHeight + 2 + top + bottom).Shrink(0).Children(func() {
		ui.Row().Gap(6.5).PadSides(top, right, bottom, left).Children(func() {
			for _, pic := range pictures {
				a.renderPicture(p, ps, pic.key, pic.src, stripHeight, 0)
			}
		})
	})
}

const (
	stripHeight   = 200
	pictureRadius = 9
)
