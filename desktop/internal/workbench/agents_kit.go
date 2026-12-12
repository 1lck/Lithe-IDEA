package workbench

import (
	"hash/fnv"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The parts several regions of the Agent conversation share, drawn once here so the header, the
// stream and the dock draw them alike: an agent's badge, the three kinds of button and the count
// pill. Each copies its class in the Agent UI prototype value for value.

// agentOnAccent is the text on a solid accent fill (the prototype's literal #fff).
var agentOnAccent = gfx.RGB24(0xFFFFFF)

// The agent badge's box (the prototype's .agent-badge): a square with rounded corners, tinted, and
// the icon drawn in it.
const (
	agentBadgeSize     float32 = 17
	agentBadgeRadius   float32 = 4
	agentBadgeIconSize float32 = 11
)

// agentBadgeTint is the fill and the ink of an agent badge.
type agentBadgeTint struct {
	background, ink gfx.Color
}

// The prototype's seven badge tints (.agent-badge.claude, .codex, .gemini, .cursor, .qwen, .aider
// and .special), in that order, on the dark and on the light palette. The host does not know which
// agent a tint was drawn for and must not: an agent gets one by its key (agentBadgeTintIndex), so
// no agent is told apart by its name or its plugin.
var (
	agentBadgeTintsDark = [...]agentBadgeTint{
		{gfx.RGBA(217, 119, 87, 0.20), gfx.RGB24(0xE58C6B)},
		{gfx.RGBA(82, 186, 151, 0.18), gfx.RGB24(0x63CFA9)},
		{gfx.RGBA(77, 139, 248, 0.20), gfx.RGB24(0x74A9FF)},
		{gfx.RGBA(169, 112, 255, 0.20), gfx.RGB24(0xC296FF)},
		{gfx.RGBA(235, 169, 55, 0.20), gfx.RGB24(0xF0BC5E)},
		{gfx.RGBA(236, 109, 138, 0.20), gfx.RGB24(0xF28BA8)},
		{gfx.RGBA(42, 172, 184, 0.20), gfx.RGB24(0x56CBD6)},
	}
	agentBadgeTintsLight = [...]agentBadgeTint{
		{gfx.RGBA(217, 119, 87, 0.15), gfx.RGB24(0xB85232)},
		{gfx.RGBA(20, 150, 110, 0.14), gfx.RGB24(0x127B58)},
		{gfx.RGBA(53, 116, 240, 0.14), gfx.RGB24(0x245CD1)},
		{gfx.RGBA(122, 62, 201, 0.13), gfx.RGB24(0x7A3EC9)},
		{gfx.RGBA(184, 121, 20, 0.14), gfx.RGB24(0x94600B)},
		{gfx.RGBA(209, 59, 59, 0.13), gfx.RGB24(0xB52A2A)},
		{gfx.RGBA(18, 132, 145, 0.14), gfx.RGB24(0x0E6F7A)},
	}
)

// agentBadgeTintIndex picks the badge tint of the agent with key (agents.CatalogAgent.Key): the
// FNV-1a hash of the key over the seven tints, so an agent keeps its tint across launches, on
// every computer, whatever other agents are installed.
func agentBadgeTintIndex(key string) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() % uint32(len(agentBadgeTintsDark)))
}

// agentBadgeTintOf is the badge tint of the agent with key on the palette shown.
func (a *App) agentBadgeTintOf(key string) agentBadgeTint {
	if a.colors.Dark {
		return agentBadgeTintsDark[agentBadgeTintIndex(key)]
	}
	return agentBadgeTintsLight[agentBadgeTintIndex(key)]
}

// agentBadge declares the badge of the agent with key: its icon (agentIcon, the generic agent icon
// for an agent not in the catalog) in the ink of its tint, on the tint's fill. An icon with colors
// of its own keeps them; the ink paints only what has none.
func (a *App) agentBadge(c ui.C, key string) {
	tint := a.agentBadgeTintOf(key)
	ui.Row(c).Size(agentBadgeSize, agentBadgeSize).Radius(agentBadgeRadius).Background(tint.background).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Icon(c, a.agentIcon(key)).Size(agentBadgeIconSize, agentBadgeIconSize).Color(tint.ink)
	})
}

// agentButtonKind is one of the prototype's three button classes.
type agentButtonKind uint8

const (
	// agentButtonPrimary is .btn-primary: the accent fill and white text, the accent's hover
	// color under the pointer.
	agentButtonPrimary agentButtonKind = iota
	// agentButtonSecondary is .btn-secondary: the surface fill, outlined, the hover surface and
	// the strong outline under the pointer.
	agentButtonSecondary
	// agentButtonDangerGhost is .btn-danger-ghost: no fill and secondary text, the danger tint
	// and danger text under the pointer.
	agentButtonDangerGhost
)

// The prototype's button box: 27 high, its text 12 points, its corners the small radius.
const (
	agentButtonHeight   float32 = 27
	agentButtonFontSize float32 = 12
)

// agentButtonStyle is what a place that draws a button changes of its class, as the prototype's
// inline styles do. A zero field keeps the class's value.
type agentButtonStyle struct {
	// height replaces agentButtonHeight.
	height float32
	// fontSize replaces agentButtonFontSize.
	fontSize float32
	// grow makes the button share its row's width with the other growing buttons and centers
	// its text (the prototype's flex: 1; justify-content: center).
	grow bool
	// fillWidth makes the button as wide as its column and centers its text.
	fillWidth bool
	disabled  bool
	marginTop float32
	tooltip   string
}

// agentButton declares a button of kind showing label, styled as its prototype class with the
// changes in style, and reports a click on it.
func (a *App) agentButton(c ui.C, kind agentButtonKind, label string, style agentButtonStyle) bool {
	_, clicked := a.agentButtonBox(c, kind, label, style)
	return clicked
}

// agentButtonBox also returns the button as an anchor for a popover.
func (a *App) agentButtonBox(c ui.C, kind agentButtonKind, label string, style agentButtonStyle) (ui.Box, bool) {
	t := a.agentTokens()
	height := agentButtonHeight
	if style.height > 0 {
		height = style.height
	}
	size := agentButtonFontSize
	if style.fontSize > 0 {
		size = style.fontSize
	}
	focused := components.ButtonRecipe(a.theme, components.ButtonGhost, gfx.State{FocusVisible: true})
	button := ui.ButtonBase(c, label).Height(height).Radius(agentRadiusSM).Items(ui.Center).Justify(ui.Start).
		MarginTop(style.marginTop).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if style.disabled {
		// Keep disabled controls visible at the opacity in prototype.html:1318.
		button = button.Disabled(true).Opacity(0.35)
	}
	if style.tooltip != "" {
		button = button.Tooltip(style.tooltip)
	}
	switch {
	case style.grow:
		button = button.Grow(1).Shrink(1).MinWidth(0).Justify(ui.Center)
	case style.fillWidth:
		button = button.FillWidth().Justify(ui.Center)
	default:
		button = button.Shrink(0)
	}
	var ink, hoverInk gfx.Color
	weight := gfx.WeightMedium
	switch kind {
	case agentButtonPrimary:
		button = button.PadX(11).Gap(5).Background(t.accent).Hover(ui.Look{}.Background(t.accentHover))
		ink, hoverInk = agentOnAccent, agentOnAccent
	case agentButtonSecondary:
		button = button.PadX(9).Gap(5).Background(t.surface).Border(1, t.border).
			Hover(ui.Look{}.Background(t.surfaceHover).Border(t.borderStrong))
		ink, hoverInk = t.textPrimary, t.textPrimary
	default:
		button = button.PadX(8).Gap(4).Hover(ui.Look{}.Background(t.dangerSoft))
		ink, hoverInk = t.textSecondary, t.dangerText
		weight = gfx.WeightRegular
	}
	button.Children(func() {
		ui.Text(c, label).FontSize(size).Weight(weight).Color(ink).Ellipsis().Shrink(1).MinWidth(0).
			StateFrom(button).Hover(ui.Look{}.Color(hoverInk))
	})
	return button, button.Clicked()
}

// The prototype's count pill (.count-pill): a capsule at least as wide as it is high, holding a
// count in small monospaced digits.
const (
	agentCountPillHeight   float32 = 17
	agentCountPillPadX     float32 = 5
	agentCountPillFontSize float32 = 10
)

// agentCountPill declares a count pill showing text. A zero border or ink keeps the class's
// border and secondary text, as most places do; the attention cards give their own, as the
// prototype's inline styles do.
func (a *App) agentCountPill(c ui.C, text string, border, ink gfx.Color) {
	t := a.agentTokens()
	if border == (gfx.Color{}) {
		border = t.border
	}
	if ink == (gfx.Color{}) {
		ink = t.textSecondary
	}
	ui.Row(c).Height(agentCountPillHeight).MinWidth(agentCountPillHeight).PadX(agentCountPillPadX).
		Radius(agentCountPillHeight/2).Background(t.surface2).Border(1, border).Shrink(0).
		Items(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(agentCountPillFontSize).Weight(gfx.WeightSemibold).Mono().Color(ink)
	})
}

// agentPopover opens a popover with the prototype's shared .popover surface: the popover fill, a
// 1 pt line in the strong border color and the large radius. The caller's spec sets where the
// panel opens, its width and its padding; its Radius is replaced. Viva paints every popover with
// its medium shadow level (ui/popover_paint.go framePopover), so the prototype's --shadow-popover
// is not drawn: a Viva limit, not a Lithe value.
func (a *App) agentPopover(c ui.C, anchor ui.Box, open *bool, spec ui.PopoverSpec, body func()) bool {
	t := a.agentTokens()
	palette := c.Theme()
	fill, border := palette.Popover, palette.Border
	palette.Popover, palette.Border = t.popover, t.borderStrong
	defer func() { palette.Popover, palette.Border = fill, border }()
	spec.Radius = agentRadiusLG
	return ui.Popover(c, anchor, open, spec, body)
}
