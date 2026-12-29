// Package appicon is the Lithe icon of the client's windows. A client started outside an .app
// bundle, as make run starts it, has no icon of its own, and macOS shows a generic one in the
// Dock; giving every window this icon shows Lithe's instead. A packaged client has the same
// image in its bundle.
package appicon

import (
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/assets"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/gfx"
)

// windowIcon decodes once because every native window uses the same image. Decoding the
// 1024 pixel picture takes tens of milliseconds, and the first window cannot be made without
// it, so Preload starts it before the rest of a start.
var windowIcon = sync.OnceValue(func() app.WindowIcon {
	icon, err := iconpng.Decode(assets.Icon)
	if err != nil {
		panic("appicon: could not decode the embedded desktop icon: " + err.Error())
	}
	return icon
})

// Preload starts decoding the icon on another goroutine and returns at once. A start calls it
// early, so the decoding runs while the rest of the start does, and the first window, which
// needs the icon, waits for what is left of it at most. Window and Welcome return the same
// with or without it.
func Preload() { go windowIcon() }

// Window returns the decoded application icon shared by every native window.
func Window() app.WindowIcon { return windowIcon() }

// welcomeSide is the side of the welcome page's copy of the icon, in pixels.
const welcomeSide = 64

// welcomeIcon is a small premultiplied BGRA copy for the welcome page, kept so that no frame
// allocates it or draws from the full-size picture. It is shrunk from the pixels of the window
// icon: the picture is decoded once for both.
var welcomeIcon = sync.OnceValue(func() gfx.Bitmap {
	rgba := shrink(windowIcon(), welcomeSide)
	pix := make([]byte, len(rgba))
	for i := 0; i < len(pix); i += 4 {
		index := i / 4
		coverage := welcomeIconCoverage(index%welcomeSide, index/welcomeSide, welcomeSide)
		alpha := (uint16(rgba[i+3])*coverage + 8) / 16
		pix[i] = byte((uint16(rgba[i+2])*alpha + 127) / 255)
		pix[i+1] = byte((uint16(rgba[i+1])*alpha + 127) / 255)
		pix[i+2] = byte((uint16(rgba[i])*alpha + 127) / 255)
		pix[i+3] = byte(alpha)
	}
	return gfx.Bitmap{Pix: pix, Width: welcomeSide, Height: welcomeSide, Stride: welcomeSide * 4, ID: 0x4c6974686549636f, Version: 1}
})

// shrink returns icon as side x side straight-alpha RGBA pixels. A picture whose side is a
// multiple of side is averaged block by block, each pixel weighing in by its alpha so that a
// transparent pixel lends no color to its neighbours; any other picture is decoded again at
// the size asked for.
func shrink(icon app.WindowIcon, side int) []byte {
	if icon.Size == side {
		return icon.RGBA
	}
	if icon.Size < side || icon.Size%side != 0 {
		fitted, err := iconpng.DecodeFit(assets.Icon, side)
		if err != nil || fitted.Size != side {
			panic("appicon: could not fit the embedded desktop icon to the welcome page")
		}
		return fitted.RGBA
	}
	block := icon.Size / side
	area := uint32(block * block)
	out := make([]byte, side*side*4)
	for y := range side {
		for x := range side {
			var r, g, b, a uint32
			for by := range block {
				row := icon.RGBA[((y*block+by)*icon.Size+x*block)*4:]
				for bx := range block {
					pixel := row[bx*4 : bx*4+4 : bx*4+4]
					alpha := uint32(pixel[3])
					r += uint32(pixel[0]) * alpha
					g += uint32(pixel[1]) * alpha
					b += uint32(pixel[2]) * alpha
					a += alpha
				}
			}
			if a == 0 {
				continue
			}
			at := out[(y*side+x)*4:]
			at[0], at[1], at[2] = byte((r+a/2)/a), byte((g+a/2)/a), byte((b+a/2)/a)
			at[3] = byte((a + area/2) / area)
		}
	}
	return out
}

// welcomeIconCoverage antialiases the 0.24-side corner radius used by the
// native welcome logo. It runs only when the retained icon is first decoded.
func welcomeIconCoverage(x, y, side int) uint16 {
	radius := float64(side) * 0.24
	var count uint16
	for sy := 0; sy < 4; sy++ {
		for sx := 0; sx < 4; sx++ {
			px := float64(x) + (float64(sx)+0.5)/4
			py := float64(y) + (float64(sy)+0.5)/4
			cx := max(radius, min(px, float64(side)-radius))
			cy := max(radius, min(py, float64(side)-radius))
			dx, dy := px-cx, py-cy
			if dx*dx+dy*dy <= radius*radius {
				count++
			}
		}
	}
	return count
}

// Welcome returns the immutable image used in the welcome sidebar.
func Welcome() gfx.Bitmap { return welcomeIcon() }
