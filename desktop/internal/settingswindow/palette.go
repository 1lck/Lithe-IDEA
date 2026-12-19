package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/gfx"
)

// palette is the settings window's own colors. The window keeps them apart from the
// workbench theme for the same reason the log window does: it is a separate native
// window that must read the same whatever the main window shows, and its values are the
// ones the log window and the macOS client use, so the three look like one product.
type palette struct {
	// window is the content area and the footer; sidebar is the column of pages beside it
	// and titleBar the strip the system's window buttons sit in.
	window, sidebar, titleBar gfx.Color
	// card is the fill of a settings card.
	card gfx.Color
	// line separates the regions and outlines a card; border outlines a control.
	line, border gfx.Color
	// hover is a row or a quiet button under the pointer.
	hover gfx.Color
	// highlight is the background of selected text in a field.
	highlight gfx.Color
	// selection is the fill of a chosen entry while its list has the keyboard focus and
	// selectionIdle while it has not.
	selection, selectionIdle gfx.Color
	// text is ordinary text, muted secondary text and subtle the hints and inactive icons.
	text, muted, subtle gfx.Color
	// accent is the primary button and the focus ring; danger an error.
	accent, danger gfx.Color
	// warning marks a community plugin and its notices; success a running or available
	// one. Both are the colors the macOS plugin page uses for the same badges.
	warning, success gfx.Color
	// white is the glyph on a colored tile and the text on the primary button.
	white gfx.Color
}

// themedPalette maps the immutable Core result only on a publication change.
func themedPalette(p palette, s *appearance.Snapshot) palette {
	if s == nil {
		return p
	}
	p.window = s.Color("settings.window", p.window)
	p.sidebar = s.Color("settings.sidebar", p.sidebar)
	p.titleBar = s.Color("settings.titleBar", p.titleBar)
	p.card = s.Color("settings.card", p.card)
	p.line = s.Color("settings.line", p.line)
	p.border = s.Color("settings.border", p.border)
	p.hover = s.Color("settings.hover", p.hover)
	p.highlight = s.Color("settings.highlight", p.highlight)
	p.selection = s.Color("settings.selection", p.selection)
	p.selectionIdle = s.Color("settings.selectionIdle", p.selectionIdle)
	p.text = s.Color("settings.text", p.text)
	p.muted = s.Color("settings.muted", p.muted)
	p.subtle = s.Color("settings.subtle", p.subtle)
	p.accent = s.Color("settings.accent", p.accent)
	p.danger = s.Color("settings.danger", p.danger)
	p.warning = s.Color("settings.warning", p.warning)
	p.success = s.Color("settings.success", p.success)
	p.white = s.Color("settings.white", p.white)
	return p
}

func lightPalette() palette {
	return palette{
		window: gfx.RGB24(0xf5f5f7), sidebar: gfx.RGB24(0xececee), titleBar: gfx.RGB24(0xffffff),
		card: gfx.RGB24(0xffffff),
		line: gfx.RGB24(0xededf0), border: gfx.RGB24(0xc9ccd6),
		hover:     gfx.RGB24(0xf2f3f5),
		highlight: gfx.RGB24(0xddf4ff),
		selection: gfx.RGB24(0xD0DFFE), selectionIdle: gfx.RGB24(0xE9EAEE),
		text: gfx.RGB24(0x1f2328), muted: gfx.RGB24(0x59636e), subtle: gfx.RGB24(0x8c959f),
		accent: gfx.RGB24(0x3871e1), danger: gfx.RGB24(0xc72d2d),
		warning: gfx.RGB24(0x9a6700), success: gfx.RGB24(0x1a7f37),
		white: gfx.RGB24(0xffffff),
	}
}

func darkPalette() palette {
	return palette{
		window: gfx.RGB24(0x1c1d20), sidebar: gfx.RGB24(0x232427), titleBar: gfx.RGB24(0x191a1c),
		card: gfx.RGB24(0x2b2d30),
		line: gfx.RGB24(0x34363a), border: gfx.RGB24(0x4e5157),
		hover:     gfx.RGB24(0x303136),
		highlight: gfx.RGB24(0x1f2a3a),
		selection: gfx.RGB24(0x2A4371), selectionIdle: gfx.RGB24(0x33353B),
		text: gfx.RGB24(0xdfe1e5), muted: gfx.RGB24(0x8c8d8e), subtle: gfx.RGB24(0x727375),
		accent: gfx.RGB24(0x3871e1), danger: gfx.RGB24(0xea5454),
		warning: gfx.RGB24(0xd29922), success: gfx.RGB24(0x3fb950),
		white: gfx.RGB24(0xffffff),
	}
}

// paletteFor returns the palette of the light or the dark look.
func paletteFor(dark bool) palette {
	if dark {
		return darkPalette()
	}
	return lightPalette()
}

// windowTheme maps the palette onto the theme the Viva controls paint with, so a field, a
// select, a segmented control or a button in the window takes the settings window's
// colors in the compact density the other tool windows use.
func windowTheme(dark bool, p palette) gfx.Theme {
	theme := gfx.LightTheme()
	if dark {
		theme = gfx.DarkTheme()
	}
	theme.Metrics = theme.Metrics.WithDensity(gfx.DensityCompact)
	theme.Background, theme.Foreground = p.window, p.text
	theme.Card, theme.CardForeground, theme.CardElevated = p.card, p.text, p.window
	theme.Popover, theme.PopoverForeground = p.card, p.text
	theme.Muted, theme.MutedForeground = p.hover, p.muted
	theme.Border, theme.Input, theme.Hover = p.line, p.border, p.hover
	theme.Primary, theme.PrimaryForeground = p.accent, p.white
	theme.Selection, theme.Ring, theme.Danger = p.highlight, p.accent, p.danger
	// The chosen row of the sidebar's Tree and a quiet button under the pointer take the
	// tint the macOS client selects with.
	theme.Accent, theme.AccentForeground = p.selection, p.text
	theme.Tooltip = uistyle.Tooltip(dark)
	return theme
}

// tile is the rounded square in front of a page of the sidebar's top level: a glyph in
// white on a color that names the kind of settings.
type tile struct {
	color gfx.Color
	icon  gfx.Icon
}

// tiles are the tiles of the groups and pages on the top level, by page. A page inside a
// group has none and its entry is the zero tile. The colors are the same in both looks
// (a white glyph needs a mid-tone ground to read on in either), and are mid-tones in
// the family of the colors the log window gives its channel chips.
var tiles = [pageCount]tile{
	pageAppearance:     {color: gfx.RGB24(0xa371f7), icon: icons.LayoutGrid},
	pagePlugins:        {color: gfx.RGB24(0xe16f24), icon: icons.Cpu},
	pageVersionControl: {color: gfx.RGB24(0xcf222e), icon: icons.GitBranch},
	pageBuild:          {color: gfx.RGB24(0x2da44e), icon: icons.Play},
	pageLanguages:      {color: gfx.RGB24(0x2f81f7), icon: icons.FileCode},
	pageTools:          {color: gfx.RGB24(0x6e7681), icon: icons.Settings},
	pageAI:             {color: gfx.RGB24(0x8957e5), icon: icons.Sparkles},
	pageAbout:          {color: gfx.RGB24(0x1b7c83), icon: icons.Info},
}

// Buttons, footers and tool pages historically used a second set of
// settings colors. Preserve those exact defaults until their bases change.
func themedControls(p buildPalette, s *appearance.Snapshot) buildPalette {
	if s == nil {
		return p
	}
	p.surface = s.Color("settings.controls.surface", p.surface)
	p.side = s.Color("settings.controls.side", p.side)
	p.sel = s.Color("settings.controls.sel", p.sel)
	p.hover = s.Color("settings.controls.hover", p.hover)
	p.text = s.Color("settings.controls.text", p.text)
	p.sub = s.Color("settings.controls.sub", p.sub)
	p.faint = s.Color("settings.controls.faint", p.faint)
	p.line = s.Color("settings.controls.line", p.line)
	p.accent = s.Color("settings.controls.accent", p.accent)
	p.ok = s.Color("settings.controls.ok", p.ok)
	p.warn = s.Color("settings.controls.warn", p.warn)
	p.err = s.Color("settings.controls.err", p.err)
	p.white = s.Color("settings.controls.white", p.white)
	p.pill = s.Color("settings.controls.pill", p.pill)
	p.chip = s.Color("settings.controls.chip", p.chip)
	p.switchOff = s.Color("settings.controls.switchOff", p.switchOff)
	p.tagGreen = s.Color("settings.controls.tagGreen", p.tagGreen)
	p.tagWarn = s.Color("settings.controls.tagWarn", p.tagWarn)
	p.tagErr = s.Color("settings.controls.tagErr", p.tagErr)
	p.press = s.Color("settings.controls.press", p.press)
	p.boxes[boxWarn].border = s.Color("settings.controls.boxWarn.border", p.boxes[boxWarn].border)
	p.boxes[boxWarn].background = s.Color("settings.controls.boxWarn.background", p.boxes[boxWarn].background)
	p.boxes[boxWarn].text = s.Color("settings.controls.boxWarn.text", p.boxes[boxWarn].text)
	p.boxes[boxErr].border = s.Color("settings.controls.boxErr.border", p.boxes[boxErr].border)
	p.boxes[boxErr].background = s.Color("settings.controls.boxErr.background", p.boxes[boxErr].background)
	p.boxes[boxErr].text = s.Color("settings.controls.boxErr.text", p.boxes[boxErr].text)
	p.boxes[boxNext].border = s.Color("settings.controls.boxNext.border", p.boxes[boxNext].border)
	p.boxes[boxNext].background = s.Color("settings.controls.boxNext.background", p.boxes[boxNext].background)
	p.boxes[boxNext].text = s.Color("settings.controls.boxNext.text", p.boxes[boxNext].text)
	p.boxes[boxInfo] = boxColors{border: p.line, background: p.pill, text: p.sub}
	return p
}
