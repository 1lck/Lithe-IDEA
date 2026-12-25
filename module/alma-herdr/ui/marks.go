package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/gif" // attached pictures
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/assets"
	"alma-herdr/core"
	"alma-herdr/theme"
)

// bitmapIDs name the pictures drawn here. The high half keeps them apart from
// those of the application around the views.
var bitmapIDs atomic.Uint64

func init() { bitmapIDs.Store(0x616c6d61 << 32) }

// bitmapOf copies img, shrunk to at most side pixels along its shorter edge.
func bitmapOf(img image.Image, side int) gfx.Bitmap {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	step := max(1, min(w, h)/side)
	w, h = w/step, h/step
	src, ok := img.(*image.RGBA)
	if !ok {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	}
	pix := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			// The mean of the pixels that become this one.
			var sum [4]int
			for dy := range step {
				at := src.PixOffset(src.Rect.Min.X+x*step, src.Rect.Min.Y+y*step+dy)
				for dx := range step {
					for i := range sum {
						sum[i] += int(src.Pix[at+dx*4+i])
					}
				}
			}
			n, to := step*step, (y*w+x)*4
			pix[to], pix[to+1], pix[to+2], pix[to+3] = byte(sum[2]/n), byte(sum[1]/n), byte(sum[0]/n), byte(sum[3]/n)
		}
	}
	return gfx.Bitmap{Pix: pix, Width: w, Height: h, Stride: w * 4, ID: bitmapIDs.Add(1)}
}

func decodeBitmap(data []byte) image.Image {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		panic(err) // these are files of the program
	}
	return img
}

// The marks of the CLIs, as Alma draws them: in their colors for the agent in
// use, in one quiet ink elsewhere.
var (
	markClaude = compileIcon(assets.Claude)
	markPi     = compileIcon(assets.Pi)
	markAgy    = compileIcon(assets.Agy)

	markClaudeInk = inkOnly(markClaude)
	markPiInk     = inkOnly(markPi)

	markCodexColor = sync.OnceValue(func() gfx.Bitmap { return bitmapOf(decodeBitmap(assets.CodexColor), 48) })
	markAgyColor   = sync.OnceValue(func() gfx.Bitmap { return bitmapOf(decodeBitmap(assets.AgyColor), 48) })

	codexTints sync.Map // gfx.Color → gfx.Bitmap
)

// inkOnly is icon with the colors of its layers left to the tint.
func inkOnly(icon gfx.Icon) gfx.Icon {
	var shape []gfx.PathCommand
	for _, l := range icon.Layers {
		shape = append(shape, l.Commands...)
	}
	icon.Layers, icon.Commands, icon.Stroke = nil, append(shape, icon.Commands...), 0
	return icon
}

// codexTinted is the silhouette of Codex's mark in col.
func codexTinted(col gfx.Color) gfx.Bitmap {
	if bm, ok := codexTints.Load(col); ok {
		return bm.(gfx.Bitmap)
	}
	bm := bitmapOf(decodeBitmap(assets.Codex), 48)
	for i := 0; i < len(bm.Pix); i += 4 {
		a := float32(bm.Pix[i+3]) * col.Alpha
		bm.Pix[i], bm.Pix[i+1], bm.Pix[i+2], bm.Pix[i+3] = byte(col.Blue*a+.5), byte(col.Green*a+.5), byte(col.Red*a+.5), byte(a+.5)
	}
	got, _ := codexTints.LoadOrStore(col, bm)
	return got.(gfx.Bitmap)
}

// renderAgentMark draws agent's mark in a square of box pixels; muted in the
// grey of a row that is not the one in use.
func renderAgentMark(p theme.Palette, agent core.AgentKind, box float32, muted bool) {
	grey := p.Foreground.WithAlpha(0.4)
	ui.Container().Size(box, box).Center().Shrink(0).Children(func() {
		switch agent {
		case core.AgentClaude:
			icon := markClaude
			if muted {
				icon = markClaudeInk
			}
			ui.Icon(icon).Size(box-1, box-1).Color(grey)
		case core.AgentCodex:
			bm := markCodexColor()
			if muted {
				bm = codexTinted(grey)
			}
			ui.Image(bm).Size(box, box)
		case core.AgentAgy:
			if muted {
				ui.Icon(markAgy).Size(box-1, box-1).Color(grey)
			} else {
				ui.Image(markAgyColor()).Size(box-1, box-1)
			}
		case core.AgentPi, core.AgentOmp:
			icon := markPi
			if muted {
				icon = markPiInk
			}
			ui.Icon(icon).Size(box-2, box-2).Color(grey)
		default:
			ui.Icon(iconTerminal).Size(box-1, box-1).Color(grey)
		}
	})
}

// loadPicture is the picture at src, a path or a data URL, shrunk to about side
// pixels; nil when it is not one. A square one is the middle of it.
func loadPicture(src string, side int, square bool) *gfx.Bitmap {
	var data []byte
	if head, body, ok := strings.Cut(src, ";base64,"); ok && strings.HasPrefix(head, "data:") {
		data, _ = base64.StdEncoding.DecodeString(body)
	} else if info, err := os.Stat(src); err == nil && info.Mode().IsRegular() && info.Size() < 64<<20 {
		data, _ = os.ReadFile(src)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width*cfg.Height > 100_000_000 || cfg.Width == 0 || cfg.Height == 0 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if square {
		b := img.Bounds()
		edge := min(b.Dx(), b.Dy())
		at := image.Pt(b.Min.X+(b.Dx()-edge)/2, b.Min.Y+(b.Dy()-edge)/2)
		middle := image.NewRGBA(image.Rect(0, 0, edge, edge))
		draw.Draw(middle, middle.Rect, img, at, draw.Src)
		img = middle
	}
	bm := bitmapOf(img, side)
	return &bm
}

// picture is loadPicture, once it has been read off the painting thread. key
// names it.
func (a *App) picture(key, src string, side int, square bool) *gfx.Bitmap {
	picture, asked := a.pictures[key]
	if !asked {
		a.pictures[key] = nil
		go func() {
			if bm := loadPicture(src, side, square); bm != nil {
				a.later(func() { a.pictures[key] = bm })
			}
		}()
	}
	return picture
}
