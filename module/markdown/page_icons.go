package main

import "github.com/vivaui/viva/gfx"

func strokeIcon(commands ...gfx.PathCommand) gfx.Icon {
	return gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: commands}
}

const missingImageLead = 17

// Table column alignment, and the signs of a warning and of a missing image.
var (
	iconAlignLeft = strokeIcon(
		gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.MoveTo(3, 12), gfx.LineTo(14, 12), gfx.MoveTo(3, 19), gfx.LineTo(18, 19))
	iconAlignCenter = strokeIcon(
		gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.MoveTo(7, 12), gfx.LineTo(17, 12), gfx.MoveTo(5, 19), gfx.LineTo(19, 19))
	iconAlignRight = strokeIcon(
		gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.MoveTo(10, 12), gfx.LineTo(21, 12), gfx.MoveTo(6, 19), gfx.LineTo(21, 19))
	iconWarning = strokeIcon(
		gfx.MoveTo(12, 3.5), gfx.LineTo(22, 20.5), gfx.LineTo(2, 20.5), gfx.ClosePath(),
		gfx.MoveTo(12, 10), gfx.LineTo(12, 14), gfx.MoveTo(12, 17.2), gfx.LineTo(12, 17.3))
	iconMissingImage = strokeIcon(
		gfx.MoveTo(12, 20), gfx.LineTo(3, 20), gfx.LineTo(3, 4), gfx.LineTo(21, 4), gfx.LineTo(21, 11),
		gfx.MoveTo(3, 17), gfx.LineTo(9, 11), gfx.LineTo(13, 15),
		gfx.MoveTo(16, 15), gfx.LineTo(22, 21), gfx.MoveTo(22, 15), gfx.LineTo(16, 21))
)
