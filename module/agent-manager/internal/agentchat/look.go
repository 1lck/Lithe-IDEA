package agentchat

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/gfx"
)

// ownToolButton is the side of an icon button in a tool window of Lithe.
const ownToolButton = 24

// OwnLook is the look of Lithe's own dark or light theme, for a window that was told no other.
func OwnLook(dark bool) Look {
	p := Palette{
		Panel: gfx.RGB24(0xFFFFFF), Editor: gfx.RGB24(0xFFFFFF), Line: gfx.RGB24(0xEBECF0),
		Hover: gfx.RGB24(0xEBECF0), Active: gfx.RGB24(0xDFE1E5), Selection: gfx.RGB24(0xD5E1FF),
		Text: gfx.RGB24(0x1E1F22), Subtle: gfx.RGB24(0x6C707E), Accent: gfx.RGB24(0x3574F0),
		Success: gfx.RGB24(0x208A3C), Warning: gfx.RGB24(0xC27D04),
	}
	theme := gfx.LightTheme()
	border, input := gfx.RGB24(0xDFE1E5), gfx.RGB24(0xC9CCD6)
	if dark {
		p = Palette{
			Dark: true, Panel: gfx.RGB24(0x191A1C), Editor: gfx.RGB24(0x191A1C), Line: gfx.RGB24(0x2E3036),
			Hover: gfx.RGB24(0x393B40), Active: gfx.RGB24(0x43454A), Selection: gfx.RGB24(0x2E436E),
			Text: gfx.RGB24(0xDFE1E5), Subtle: gfx.RGB24(0x868A91), Accent: gfx.RGB24(0x548AF7),
			Success: gfx.RGB24(0x5FB865), Warning: gfx.RGB24(0xE0A33B),
		}
		theme = gfx.DarkTheme()
		theme.Popover = gfx.RGB24(0x28292C)
		border, input = gfx.RGB24(0x393B40), gfx.RGB24(0x4E5157)
	}
	theme.Background, theme.Foreground = p.Editor, p.Text
	theme.Card, theme.CardForeground, theme.PopoverForeground = p.Panel, p.Text, p.Text
	theme.MutedForeground, theme.Border, theme.Hover, theme.Input = p.Subtle, border, p.Hover, input
	theme.Primary, theme.PrimaryForeground = gfx.RGB24(0x3574F0), gfx.RGB24(0xFFFFFF)
	theme.Selection, theme.Accent, theme.Ring, theme.Success = p.Selection, p.Selection, p.Accent, p.Success
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Metrics.FontSizeS = 12
	theme.Transition.Duration = 0
	theme.Tooltip = uistyle.Tooltip(dark)
	return Look{Theme: theme, Colors: p, ToolButton: ownToolButton}
}
