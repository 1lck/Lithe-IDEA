package icons

import "github.com/vivaui/viva/gfx"

// Prebuilt IDEA-style gutter execution and test status icons with light/dark variants.
// Keeping them as package-level values preserves zero-allocation icon cache keys per frame
// and renders colored icons identically in both the editor gutter and action popup menus.
var (
	gutterRunLight         = makeGutterRunIcon(gfx.RGB24(0x208A3C))
	gutterRunDark          = makeGutterRunIcon(gfx.RGB24(0x5FB865))
	gutterRunAllLight      = makeGutterRunAllIcon(gfx.RGB24(0x208A3C))
	gutterRunAllDark       = makeGutterRunAllIcon(gfx.RGB24(0x5FB865))
	gutterDebugLight       = makeGutterDebugIcon(gfx.RGB24(0x208A3C))
	gutterDebugDark        = makeGutterDebugIcon(gfx.RGB24(0x5FB865))
	gutterTestPassedLight  = makeGutterTestPassedIcon(gfx.RGB24(0x208A3C))
	gutterTestPassedDark   = makeGutterTestPassedIcon(gfx.RGB24(0x5FB865))
	gutterTestFailedLight  = makeGutterTestFailedIcon(gfx.RGB24(0xD13B3B))
	gutterTestFailedDark   = makeGutterTestFailedIcon(gfx.RGB24(0xE06C75))
	gutterTestSkippedLight = makeGutterTestSkippedIcon(gfx.RGB24(0x767A8A))
	gutterTestSkippedDark  = makeGutterTestSkippedIcon(gfx.RGB24(0x868A91))
)

// GutterRun returns the green outlined play icon for runnable targets and unrun tests.
func GutterRun(dark bool) gfx.Icon {
	if dark {
		return gutterRunDark
	}
	return gutterRunLight
}

// GutterRunAll returns the green double-play icon for package/suite-level run-all actions.
func GutterRunAll(dark bool) gfx.Icon {
	if dark {
		return gutterRunAllDark
	}
	return gutterRunAllLight
}

// GutterDebug returns the green bug icon for debug actions.
func GutterDebug(dark bool) gfx.Icon {
	if dark {
		return gutterDebugDark
	}
	return gutterDebugLight
}

// GutterTestPassed returns a filled green circle with a white checkmark for passed tests.
func GutterTestPassed(dark bool) gfx.Icon {
	if dark {
		return gutterTestPassedDark
	}
	return gutterTestPassedLight
}

// GutterTestFailed returns a filled red circle with a white cross for failed tests.
func GutterTestFailed(dark bool) gfx.Icon {
	if dark {
		return gutterTestFailedDark
	}
	return gutterTestFailedLight
}

// GutterTestSkipped returns a muted circle with a white dash for skipped tests.
func GutterTestSkipped(dark bool) gfx.Icon {
	if dark {
		return gutterTestSkippedDark
	}
	return gutterTestSkippedLight
}

func makeGutterRunIcon(color gfx.Color) gfx.Icon {
	// Crisp 16x16 outlined play triangle using even-odd cutout, matching IDEA New UI.
	return gfx.Icon{
		ViewBox: 16,
		Layers: []gfx.IconLayer{
			{
				Fill:     color,
				FillRule: gfx.PathFillEvenOdd,
				Commands: []gfx.PathCommand{
					// Outer triangle (x: 3.5..13.5, y: 2.2..13.8)
					gfx.MoveTo(3.5, 2.6),
					gfx.CubicTo(3.5, 2.0, 4.15, 1.65, 4.7, 1.98),
					gfx.LineTo(13.2, 7.38),
					gfx.CubicTo(13.68, 7.68, 13.68, 8.32, 13.2, 8.62),
					gfx.LineTo(4.7, 14.02),
					gfx.CubicTo(4.15, 14.35, 3.5, 14.0, 3.5, 13.4),
					gfx.ClosePath(),
					// Inner cutout (~1.5px stroke weight)
					gfx.MoveTo(5.0, 3.85),
					gfx.LineTo(11.55, 8.0),
					gfx.LineTo(5.0, 12.15),
					gfx.ClosePath(),
				},
			},
		},
	}
}

func makeGutterRunAllIcon(color gfx.Color) gfx.Icon {
	// Double outlined play icon: primary triangle on the left + trailing chevron on the right.
	return gfx.Icon{
		ViewBox: 16,
		Layers: []gfx.IconLayer{
			{
				Fill:     color,
				FillRule: gfx.PathFillEvenOdd,
				Commands: []gfx.PathCommand{
					// Left outlined triangle (x: 2.0..10.4, y: 2.5..13.5)
					gfx.MoveTo(2.0, 3.0),
					gfx.CubicTo(2.0, 2.45, 2.6, 2.12, 3.1, 2.42),
					gfx.LineTo(10.1, 7.4),
					gfx.CubicTo(10.52, 7.7, 10.52, 8.3, 10.1, 8.6),
					gfx.LineTo(3.1, 13.58),
					gfx.CubicTo(2.6, 13.88, 2.0, 13.55, 2.0, 13.0),
					gfx.ClosePath(),
					// Inner cutout
					gfx.MoveTo(3.45, 4.35),
					gfx.LineTo(8.55, 8.0),
					gfx.LineTo(3.45, 11.65),
					gfx.ClosePath(),
					// Right trailing chevron (x: 9.2..14.6)
					gfx.MoveTo(9.35, 2.5),
					gfx.LineTo(14.55, 7.45),
					gfx.CubicTo(14.88, 7.76, 14.88, 8.24, 14.55, 8.55),
					gfx.LineTo(9.35, 13.5),
					gfx.LineTo(8.35, 12.45),
					gfx.LineTo(13.0, 8.0),
					gfx.LineTo(8.35, 3.55),
					gfx.ClosePath(),
				},
			},
		},
	}
}

func makeGutterDebugIcon(color gfx.Color) gfx.Icon {
	// Crisp 16x16 outlined bug icon with antennae and six legs.
	return gfx.Icon{
		ViewBox: 16,
		Layers: []gfx.IconLayer{
			{
				Fill:     color,
				FillRule: gfx.PathFillEvenOdd,
				Commands: []gfx.PathCommand{
					// Outer body oval (x: 4.5..11.5, y: 5.0..13.5)
					gfx.MoveTo(8.0, 5.0),
					gfx.CubicTo(10.2, 5.0, 11.5, 6.5, 11.5, 9.1),
					gfx.CubicTo(11.5, 11.8, 10.1, 13.5, 8.0, 13.5),
					gfx.CubicTo(5.9, 13.5, 4.5, 11.8, 4.5, 9.1),
					gfx.CubicTo(4.5, 6.5, 5.8, 5.0, 8.0, 5.0),
					gfx.ClosePath(),
					// Inner cutout for outlined look
					gfx.MoveTo(8.0, 6.35),
					gfx.CubicTo(9.35, 6.35, 10.15, 7.35, 10.15, 9.1),
					gfx.CubicTo(10.15, 11.0, 9.3, 12.15, 8.0, 12.15),
					gfx.CubicTo(6.7, 12.15, 5.85, 11.0, 5.85, 9.1),
					gfx.CubicTo(5.85, 7.35, 6.65, 6.35, 8.0, 6.35),
					gfx.ClosePath(),
				},
			},
			{
				Fill: color,
				Commands: []gfx.PathCommand{
					// Head cap (x: 5.8..10.2, y: 3.3..5.5)
					gfx.MoveTo(5.9, 5.3),
					gfx.CubicTo(5.9, 3.9, 6.8, 3.2, 8.0, 3.2),
					gfx.CubicTo(9.2, 3.2, 10.1, 3.9, 10.1, 5.3),
					gfx.LineTo(8.9, 5.3),
					gfx.CubicTo(8.9, 4.55, 8.5, 4.2, 8.0, 4.2),
					gfx.CubicTo(7.5, 4.2, 7.1, 4.55, 7.1, 5.3),
					gfx.ClosePath(),
					// Left antenna
					gfx.MoveTo(4.9, 2.2),
					gfx.LineTo(6.6, 3.8),
					gfx.LineTo(5.8, 4.55),
					gfx.LineTo(4.1, 2.95),
					gfx.ClosePath(),
					// Right antenna
					gfx.MoveTo(11.1, 2.2),
					gfx.LineTo(11.9, 2.95),
					gfx.LineTo(10.2, 4.55),
					gfx.LineTo(9.4, 3.8),
					gfx.ClosePath(),
					// Left legs (top, mid, bottom)
					gfx.MoveTo(2.4, 5.9),
					gfx.LineTo(5.0, 6.7),
					gfx.LineTo(4.65, 7.75),
					gfx.LineTo(2.05, 6.95),
					gfx.ClosePath(),
					gfx.MoveTo(1.8, 8.65),
					gfx.LineTo(4.8, 8.65),
					gfx.LineTo(4.8, 9.75),
					gfx.LineTo(1.8, 9.75),
					gfx.ClosePath(),
					gfx.MoveTo(2.2, 12.15),
					gfx.LineTo(4.9, 10.95),
					gfx.LineTo(5.35, 11.95),
					gfx.LineTo(2.65, 13.15),
					gfx.ClosePath(),
					// Right legs (top, mid, bottom)
					gfx.MoveTo(13.6, 5.9),
					gfx.LineTo(13.95, 6.95),
					gfx.LineTo(11.35, 7.75),
					gfx.LineTo(11.0, 6.7),
					gfx.ClosePath(),
					gfx.MoveTo(11.2, 8.65),
					gfx.LineTo(14.2, 8.65),
					gfx.LineTo(14.2, 9.75),
					gfx.LineTo(11.2, 9.75),
					gfx.ClosePath(),
					gfx.MoveTo(11.1, 10.95),
					gfx.LineTo(13.8, 12.15),
					gfx.LineTo(13.35, 13.15),
					gfx.LineTo(10.65, 11.95),
					gfx.ClosePath(),
				},
			},
		},
	}
}

func makeGutterTestPassedIcon(badgeColor gfx.Color) gfx.Icon {
	white := gfx.RGB24(0xFFFFFF)
	return gfx.Icon{
		ViewBox: 16,
		Layers: []gfx.IconLayer{
			{Fill: badgeColor, Commands: gutterStatusCircle()},
			{
				Fill: white,
				Commands: []gfx.PathCommand{
					// Crisp checkmark centered inside the circle.
					gfx.MoveTo(4.5, 8.15),
					gfx.LineTo(5.65, 7.0),
					gfx.LineTo(7.15, 8.5),
					gfx.LineTo(10.6, 5.05),
					gfx.LineTo(11.75, 6.2),
					gfx.LineTo(7.15, 10.8),
					gfx.ClosePath(),
				},
			},
		},
	}
}

func makeGutterTestFailedIcon(badgeColor gfx.Color) gfx.Icon {
	white := gfx.RGB24(0xFFFFFF)
	return gfx.Icon{
		ViewBox: 16,
		Layers: []gfx.IconLayer{
			{Fill: badgeColor, Commands: gutterStatusCircle()},
			{
				Fill: white,
				Commands: []gfx.PathCommand{
					// Diagonal \
					gfx.MoveTo(5.65, 4.6),
					gfx.LineTo(11.4, 10.35),
					gfx.LineTo(10.35, 11.4),
					gfx.LineTo(4.6, 5.65),
					gfx.ClosePath(),
					// Diagonal /
					gfx.MoveTo(10.35, 4.6),
					gfx.LineTo(11.4, 5.65),
					gfx.LineTo(5.65, 11.4),
					gfx.LineTo(4.6, 10.35),
					gfx.ClosePath(),
				},
			},
		},
	}
}

func makeGutterTestSkippedIcon(badgeColor gfx.Color) gfx.Icon {
	white := gfx.RGB24(0xFFFFFF)
	return gfx.Icon{
		ViewBox: 16,
		Layers: []gfx.IconLayer{
			{Fill: badgeColor, Commands: gutterStatusCircle()},
			{
				Fill: white,
				Commands: []gfx.PathCommand{
					// Centered horizontal dash.
					gfx.MoveTo(4.8, 7.25),
					gfx.LineTo(11.2, 7.25),
					gfx.LineTo(11.2, 8.75),
					gfx.LineTo(4.8, 8.75),
					gfx.ClosePath(),
				},
			},
		},
	}
}

func gutterStatusCircle() []gfx.PathCommand {
	// Circle centered at (8, 8), radius 6.5 (x/y: 1.5..14.5).
	const (
		cx, cy = float32(8.0), float32(8.0)
		r      = float32(6.5)
		k      = r * 0.55228475
	)
	return []gfx.PathCommand{
		gfx.MoveTo(cx+r, cy),
		gfx.CubicTo(cx+r, cy+k, cx+k, cy+r, cx, cy+r),
		gfx.CubicTo(cx-k, cy+r, cx-r, cy+k, cx-r, cy),
		gfx.CubicTo(cx-r, cy-k, cx-k, cy-r, cx, cy-r),
		gfx.CubicTo(cx+k, cy-r, cx+r, cy-k, cx+r, cy),
		gfx.ClosePath(),
	}
}
