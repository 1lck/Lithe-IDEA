package workbench

import (
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentTokens are the design tokens of the Agent conversation, copied value for value from the
// Agent UI prototype (its html[data-theme] blocks), so a part drawn with a token matches the
// prototype's part exactly. Only the conversation's own background is not here: it is the
// workbench's Panel in the tool window and Editor in a tab, so the Agent stays flush with the
// window around it, as the prototype's agent root is flush with its editor canvas.
type agentTokens struct {
	// sidebar is the inspector surface from prototype.html CSS lines 36 and 109.
	sidebar gfx.Color
	// elevated is a surface lifted a step off the canvas: a code block, a card's head, a dock.
	elevated gfx.Color
	// surface fills a card or a pill; surface2 a block raised inside one; surfaceHover and
	// surfaceActive a quiet control under the pointer and pressed.
	surface, surface2, surfaceHover, surfaceActive gfx.Color
	// popover fills a menu or popover opened over the conversation.
	popover gfx.Color
	// border rules a card; borderSubtle a divider and a header's bottom edge; borderStrong an
	// outline that must stand out, such as a focused field or a pill under the pointer.
	border, borderSubtle, borderStrong gfx.Color
	// textPrimary is body text, textSecondary a label or a description, textMuted the quietest
	// text: a time, a count, a hint.
	textPrimary, textSecondary, textMuted gfx.Color
	// accent fills a primary button and accentHover the same under the pointer; accentSoft tints
	// a selected or accented part, accentBorder outlines it, accentText is its text and icons.
	accent, accentHover, accentSoft, accentBorder, accentText gfx.Color
	// success, danger and warning each have a solid color, a text color, a soft tint and a
	// border, the same four roles the accent has.
	success, successText, successSoft, successBorder gfx.Color
	danger, dangerText, dangerSoft, dangerBorder     gfx.Color
	warning, warningText, warningSoft, warningBorder gfx.Color
	// purpleText and purpleSoft mark a skill or an MCP tool.
	purpleText, purpleSoft gfx.Color
	// diffAddBg and diffDelBg fill an added and a removed line of a diff, diffAddNum and
	// diffDelNum their line-number gutters, diffHunkBg a hunk's header.
	diffAddBg, diffAddNum, diffDelBg, diffDelNum, diffHunkBg gfx.Color
	// editorSelBg is selected code and editorGutterText a line number in a code block.
	editorSelBg, editorGutterText gfx.Color
	// tokKw, tokFn, tokStr, tokAnn, tokNum and tokCom color a keyword, a function, a string, an
	// annotation, a number and a comment in a code block.
	tokKw, tokFn, tokStr, tokAnn, tokNum, tokCom gfx.Color
	// scrollbarThumb is a scroll bar's thumb and scrollbarThumbHover the same under the pointer.
	scrollbarThumb, scrollbarThumbHover gfx.Color
	// shadowPopover is cast by a popover or a menu, shadowFloat by a floating card or button.
	shadowPopover, shadowFloat agentShadow
}

// agentShadow is one of the prototype's two-layer box shadows: a soft drop shadow of Color moved
// down by OffsetY and blurred over Blur, and a one-point ring of Ring hugging the edge.
type agentShadow struct {
	OffsetY, Blur float32
	Color, Ring   gfx.Color
}

// The prototype's corner radii, in points.
const (
	agentRadiusXS float32 = 4
	agentRadiusSM float32 = 6
	agentRadiusMD float32 = 8
	agentRadiusLG float32 = 11
	agentRadiusXL float32 = 14
)

// The prototype's two transition lengths, both on its ease-out curve, cubic-bezier(0.2, 0.8,
// 0.2, 1): a hover or a press, and a panel or a popover opening.
const (
	agentTransitionFast = 130 * time.Millisecond
	agentTransitionMid  = 210 * time.Millisecond
)

// The widths at which the prototype's Agent root changes layout (its container queries), in
// points. Below agentBreakpointMedium it is a narrow tool window; from agentBreakpointTab it lays
// out as an editor tab does; from agentBreakpointWide the plan and changes dock beside the
// conversation, or the overview floats when they are closed.
const (
	agentBreakpointMedium float32 = 500
	agentBreakpointTab    float32 = 740
	agentBreakpointWide   float32 = 1080
)

// agentLayout is the layout the Agent root takes at its width, as the prototype's container
// queries pick it. Each layout keeps what the narrower ones changed and changes more.
type agentLayout uint8

const (
	// agentLayoutNarrow is the root under agentBreakpointMedium wide: the tool window as it
	// opens, everything edge to edge.
	agentLayoutNarrow agentLayout = iota
	// agentLayoutMedium, from agentBreakpointMedium, pads the header, the stream and the dock
	// further in and shows what a narrow root leaves out for room.
	agentLayoutMedium
	// agentLayoutTab, from agentBreakpointTab, lays the root out as an editor tab: a taller
	// header, the stream and the dock centered at a readable width, diffs side by side.
	agentLayoutTab
	// agentLayoutWide, from agentBreakpointWide, docks the plan and changes beside the
	// conversation, or floats the overview over it while they are closed.
	agentLayoutWide
)

// agentLayoutAt is the layout of the Agent root around c, by the width of the nearest
// ui.Container, which must be the root's own frame: the layout is measured there once and
// passed down, never measured again by a part inside the root. The first paint of a frame
// cannot measure it and is narrow.
func agentLayoutAt(c ui.C) agentLayout {
	switch {
	case c.AtLeast(ui.Width(agentBreakpointWide)):
		return agentLayoutWide
	case c.AtLeast(ui.Width(agentBreakpointTab)):
		return agentLayoutTab
	case c.AtLeast(ui.Width(agentBreakpointMedium)):
		return agentLayoutMedium
	}
	return agentLayoutNarrow
}

// agentTokens resolves the conversation's design tokens for the look shown.
func (a *App) agentTokens() agentTokens {
	if a.colors.Dark {
		return agentTokens{
			sidebar:  gfx.RGB24(0x25272B),
			elevated: gfx.RGB24(0x25272C),
			surface:  gfx.RGB24(0x2B2E33), surface2: gfx.RGB24(0x31343B),
			surfaceHover: gfx.RGB24(0x363941), surfaceActive: gfx.RGB24(0x3F434D),
			popover: gfx.RGB24(0x2A2D33),
			border:  gfx.RGB24(0x393C44), borderSubtle: gfx.RGB24(0x2F3238), borderStrong: gfx.RGB24(0x4B4F5A),
			textPrimary: gfx.RGB24(0xE1E3E8), textSecondary: gfx.RGB24(0x9EA2AC), textMuted: gfx.RGB24(0x6F747F),
			accent: gfx.RGB24(0x3574F0), accentHover: gfx.RGB24(0x467FF2),
			accentSoft: gfx.RGBA(53, 116, 240, 0.15), accentBorder: gfx.RGBA(53, 116, 240, 0.42), accentText: gfx.RGB24(0x74A4FF),
			success: gfx.RGB24(0x4E9A5A), successText: gfx.RGB24(0x7AD085),
			successSoft: gfx.RGBA(78, 154, 90, 0.16), successBorder: gfx.RGBA(78, 154, 90, 0.36),
			danger: gfx.RGB24(0xDB5C5C), dangerText: gfx.RGB24(0xF28B8B),
			dangerSoft: gfx.RGBA(219, 92, 92, 0.15), dangerBorder: gfx.RGBA(219, 92, 92, 0.38),
			warning: gfx.RGB24(0xE0A23A), warningText: gfx.RGB24(0xF4BE61),
			warningSoft: gfx.RGBA(224, 162, 58, 0.15), warningBorder: gfx.RGBA(224, 162, 58, 0.38),
			purpleText: gfx.RGB24(0xC296FF), purpleSoft: gfx.RGBA(169, 112, 255, 0.15),
			diffAddBg: gfx.RGBA(67, 133, 74, 0.19), diffAddNum: gfx.RGBA(67, 133, 74, 0.30),
			diffDelBg: gfx.RGBA(219, 92, 92, 0.17), diffDelNum: gfx.RGBA(219, 92, 92, 0.27),
			diffHunkBg:  gfx.RGBA(53, 116, 240, 0.08),
			editorSelBg: gfx.RGBA(53, 116, 240, 0.24), editorGutterText: gfx.RGB24(0x4F535C),
			tokKw: gfx.RGB24(0xCF8E6D), tokFn: gfx.RGB24(0x56A8F5), tokStr: gfx.RGB24(0x6AAB73),
			tokAnn: gfx.RGB24(0xB3AE60), tokNum: gfx.RGB24(0x2AACB8), tokCom: gfx.RGB24(0x7A7E85),
			scrollbarThumb: gfx.RGBA(255, 255, 255, 0.14), scrollbarThumbHover: gfx.RGBA(255, 255, 255, 0.25),
			shadowPopover: agentShadow{OffsetY: 14, Blur: 36, Color: gfx.RGBA(0, 0, 0, 0.54), Ring: gfx.RGBA(255, 255, 255, 0.06)},
			shadowFloat:   agentShadow{OffsetY: 8, Blur: 24, Color: gfx.RGBA(0, 0, 0, 0.42), Ring: gfx.RGBA(255, 255, 255, 0.05)},
		}
	}
	return agentTokens{
		sidebar:  gfx.RGB24(0xF6F7F9),
		elevated: gfx.RGB24(0xF8F9FB),
		surface:  gfx.RGB24(0xF1F3F6), surface2: gfx.RGB24(0xECEFF4),
		surfaceHover: gfx.RGB24(0xE6EAF0), surfaceActive: gfx.RGB24(0xDDE3ED),
		popover: gfx.RGB24(0xFFFFFF),
		border:  gfx.RGB24(0xDFE2E8), borderSubtle: gfx.RGB24(0xEBEEF3), borderStrong: gfx.RGB24(0xC8CDD8),
		textPrimary: gfx.RGB24(0x181A1F), textSecondary: gfx.RGB24(0x585D6B), textMuted: gfx.RGB24(0x868B98),
		accent: gfx.RGB24(0x3574F0), accentHover: gfx.RGB24(0x2A63D4),
		accentSoft: gfx.RGBA(53, 116, 240, 0.10), accentBorder: gfx.RGBA(53, 116, 240, 0.34), accentText: gfx.RGB24(0x255AC8),
		success: gfx.RGB24(0x2C8540), successText: gfx.RGB24(0x216A31),
		successSoft: gfx.RGBA(44, 133, 64, 0.10), successBorder: gfx.RGBA(44, 133, 64, 0.28),
		danger: gfx.RGB24(0xD13B3B), dangerText: gfx.RGB24(0xB42929),
		dangerSoft: gfx.RGBA(209, 59, 59, 0.09), dangerBorder: gfx.RGBA(209, 59, 59, 0.28),
		warning: gfx.RGB24(0xC07D14), warningText: gfx.RGB24(0x976109),
		warningSoft: gfx.RGBA(192, 125, 20, 0.11), warningBorder: gfx.RGBA(192, 125, 20, 0.32),
		purpleText: gfx.RGB24(0x7A3EC9), purpleSoft: gfx.RGBA(122, 62, 201, 0.10),
		diffAddBg: gfx.RGBA(46, 160, 67, 0.11), diffAddNum: gfx.RGBA(46, 160, 67, 0.20),
		diffDelBg: gfx.RGBA(219, 76, 76, 0.10), diffDelNum: gfx.RGBA(219, 76, 76, 0.19),
		diffHunkBg:  gfx.RGBA(53, 116, 240, 0.06),
		editorSelBg: gfx.RGBA(53, 116, 240, 0.16), editorGutterText: gfx.RGB24(0xAEB3C2),
		tokKw: gfx.RGB24(0x0033B3), tokFn: gfx.RGB24(0x00627A), tokStr: gfx.RGB24(0x067D17),
		tokAnn: gfx.RGB24(0x9E880D), tokNum: gfx.RGB24(0x1750EB), tokCom: gfx.RGB24(0x8C8C8C),
		scrollbarThumb: gfx.RGBA(0, 0, 0, 0.16), scrollbarThumbHover: gfx.RGBA(0, 0, 0, 0.28),
		shadowPopover: agentShadow{OffsetY: 12, Blur: 32, Color: gfx.RGBA(15, 23, 42, 0.14), Ring: gfx.RGBA(15, 23, 42, 0.06)},
		shadowFloat:   agentShadow{OffsetY: 6, Blur: 20, Color: gfx.RGBA(15, 23, 42, 0.10), Ring: gfx.RGBA(15, 23, 42, 0.06)},
	}
}
