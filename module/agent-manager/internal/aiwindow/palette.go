package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// palette is the window's own colors, the design's tokens: a gray page with white cards in the
// light look, the same layers in grays in the dark one, and one indigo accent.
type palette struct {
	// bg is the page and the sidebar, card the cards on it and card2 a row under the pointer.
	bg, card, card2 gfx.Color
	// pill is a control's track and a row under the pointer in the sidebar, pillHover the same
	// under the pointer.
	pill, pillHover gfx.Color
	// segTrack and segThumb are a segmented control's track and its chosen option.
	segTrack, segThumb gfx.Color
	// line is a card's border, line2 the rule between two rows of a card.
	line, line2 gfx.Color
	// fg is the text, fg2 the text of a sidebar row, muted secondary text, faint the least
	// important, ctlFg a quiet control's ink.
	fg, fg2, muted, faint, ctlFg gfx.Color
	// accent is the indigo of the chosen and the primary, accentSoft its tint, accentFg text on
	// it, sel a chosen row.
	accent, accentSoft, accentFg, sel gfx.Color
	green, greenSoft                  gfx.Color
	red, redSoft                      gfx.Color
	amber, amberSoft                  gfx.Color
	// pop is the floating save bar, fast the color of a quick request's duration.
	pop, fast gfx.Color
	// chart are the series colors of the charts, in order.
	chart [7]gfx.Color
	dark  bool
}

// themedPalette maps the immutable Core result only on a publication change.
func themedPalette(p palette, s *appearance.Snapshot) palette {
	if s == nil {
		return p
	}
	p.bg = s.Color("ai.bg", p.bg)
	p.card = s.Color("ai.card", p.card)
	p.card2 = s.Color("ai.card2", p.card2)
	p.pill = s.Color("ai.pill", p.pill)
	p.pillHover = s.Color("ai.pillHover", p.pillHover)
	p.segTrack = s.Color("ai.segTrack", p.segTrack)
	p.segThumb = s.Color("ai.segThumb", p.segThumb)
	p.line = s.Color("ai.line", p.line)
	p.line2 = s.Color("ai.line2", p.line2)
	p.fg = s.Color("ai.fg", p.fg)
	p.fg2 = s.Color("ai.fg2", p.fg2)
	p.muted = s.Color("ai.muted", p.muted)
	p.faint = s.Color("ai.faint", p.faint)
	p.ctlFg = s.Color("ai.ctlFg", p.ctlFg)
	p.accent = s.Color("ai.accent", p.accent)
	p.accentSoft = s.Color("ai.accentSoft", p.accentSoft)
	p.accentFg = s.Color("ai.accentFg", p.accentFg)
	p.sel = s.Color("ai.sel", p.sel)
	p.green = s.Color("ai.green", p.green)
	p.greenSoft = s.Color("ai.greenSoft", p.greenSoft)
	p.red = s.Color("ai.red", p.red)
	p.redSoft = s.Color("ai.redSoft", p.redSoft)
	p.amber = s.Color("ai.amber", p.amber)
	p.amberSoft = s.Color("ai.amberSoft", p.amberSoft)
	p.pop = s.Color("ai.pop", p.pop)
	p.fast = s.Color("ai.fast", p.fast)
	p.chart[0] = s.Color("ai.chart0", p.chart[0])
	p.chart[1] = s.Color("ai.chart1", p.chart[1])
	p.chart[2] = s.Color("ai.chart2", p.chart[2])
	p.chart[3] = s.Color("ai.chart3", p.chart[3])
	p.chart[4] = s.Color("ai.chart4", p.chart[4])
	p.chart[5] = s.Color("ai.chart5", p.chart[5])
	p.chart[6] = s.Color("ai.chart6", p.chart[6])
	return p
}

func lightPalette() palette {
	return palette{
		bg: gfx.RGB24(0xf4f4f6), card: gfx.RGB24(0xffffff), card2: gfx.RGB24(0xf9f9fb),
		pill: gfx.RGB24(0xf1f1f4), pillHover: gfx.RGB24(0xe9e9ee),
		segTrack: gfx.RGB24(0xe6e6eb), segThumb: gfx.RGB24(0xffffff),
		line: gfx.RGB24(0xe3e3e8), line2: gfx.RGB24(0xececf0),
		fg: gfx.RGB24(0x1c1c21), fg2: gfx.RGB24(0x4b4b53), muted: gfx.RGB24(0x85858d),
		faint: gfx.RGB24(0xb9b9c2), ctlFg: gfx.RGB24(0x63636b),
		accent: gfx.RGB24(0x4f46e5), accentSoft: gfx.RGB24(0xeeedfd), accentFg: gfx.RGB24(0xffffff),
		sel:   gfx.RGB24(0xecebfb),
		green: gfx.RGB24(0x189a58), greenSoft: gfx.RGB24(0xe4f6ec),
		red: gfx.RGB24(0xd64545), redSoft: gfx.RGB24(0xfbe9e9),
		amber: gfx.RGB24(0xb45309), amberSoft: gfx.RGB24(0xfbf0df),
		pop: gfx.RGB24(0xffffff).WithAlpha(0.94), fast: gfx.RGB24(0x1a7f45),
		chart: [7]gfx.Color{
			gfx.RGB24(0x4f46e5), gfx.RGB24(0x0ea5e9), gfx.RGB24(0x10b981), gfx.RGB24(0xf59e0b),
			gfx.RGB24(0xec4899), gfx.RGB24(0x8b5cf6), gfx.RGB24(0x64748b),
		},
	}
}

func darkPalette() palette {
	return palette{
		bg: gfx.RGB24(0x1a1a1e), card: gfx.RGB24(0x232327), card2: gfx.RGB24(0x1f1f23),
		pill: gfx.RGB24(0x2d2d33), pillHover: gfx.RGB24(0x36363d),
		segTrack: gfx.RGB24(0xffffff).WithAlpha(0.035), segThumb: gfx.RGB24(0xffffff).WithAlpha(0.15),
		line: gfx.RGB24(0x333339), line2: gfx.RGB24(0x2c2c32),
		fg: gfx.RGB24(0xededf1), fg2: gfx.RGB24(0xb9b9c1), muted: gfx.RGB24(0x9c9ca6),
		faint: gfx.RGB24(0x90909a), ctlFg: gfx.RGB24(0xa1a1aa),
		accent: gfx.RGB24(0xa5b4fc), accentSoft: gfx.RGB24(0x2b2c47), accentFg: gfx.RGB24(0x14142a),
		sel:   gfx.RGB24(0x33345a),
		green: gfx.RGB24(0x6fd99b), greenSoft: gfx.RGB24(0x1e3a2b),
		red: gfx.RGB24(0xf28b82), redSoft: gfx.RGB24(0x45272a),
		amber: gfx.RGB24(0xf2b544), amberSoft: gfx.RGB24(0x3f3220),
		pop: gfx.RGB24(0x26262b).WithAlpha(0.96), fast: gfx.RGB24(0x98d8a4),
		chart: [7]gfx.Color{
			gfx.RGB24(0xa5b4fc), gfx.RGB24(0x7dd3fc), gfx.RGB24(0x6ee7b7), gfx.RGB24(0xfcd34d),
			gfx.RGB24(0xf9a8d4), gfx.RGB24(0xc4b5fd), gfx.RGB24(0x94a3b8),
		},
		dark: true,
	}
}

// series is the color of the i-th series of a chart, the colors repeating after the last.
func (p palette) series(i int) gfx.Color { return p.chart[i%len(p.chart)] }

// windowTheme maps the palette onto the theme the Viva controls paint with, so a field, a
// button, a menu or a dialog in the window takes the window's colors.
func windowTheme(p palette) ui.Theme {
	theme := ui.LightTheme()
	if p.dark {
		theme = ui.DarkTheme()
	}
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Background, theme.Foreground = p.bg, p.fg
	theme.Card, theme.CardForeground, theme.CardElevated = p.card, p.fg, p.card
	theme.Popover, theme.PopoverForeground = p.card, p.fg
	theme.Muted, theme.MutedForeground = p.pill, p.muted
	theme.Border, theme.Input, theme.Hover = p.line, p.line, p.pill
	theme.Primary, theme.PrimaryForeground = p.accent, p.accentFg
	theme.Selection, theme.Ring, theme.Danger = p.sel, p.accent, p.red
	theme.Tooltip = uistyle.Tooltip(p.dark)
	return theme
}
