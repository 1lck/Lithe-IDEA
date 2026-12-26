package ui

import (
	"bytes"
	"image"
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

	markCodexColor = sync.OnceValue(func() gfx.Bitmap { return bitmapOf(decodeBitmap(assets.CodexColor), 48, 48) })
	markAgyColor   = sync.OnceValue(func() gfx.Bitmap { return bitmapOf(decodeBitmap(assets.AgyColor), 48, 48) })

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
	bm := bitmapOf(decodeBitmap(assets.Codex), 48, 48)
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
