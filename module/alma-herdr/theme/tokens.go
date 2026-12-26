// Package theme maps Alma Herdr / Magpie's zero-hue neutral design tokens
// (Light, Dark, SoftDark palettes, Morandi status/diff accents, 3-hue muted
// code palette, typography scale, and radii) onto Viva's gfx.Theme / ui.Theme
// and components.MarkdownLook.
package theme

import (
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
)

// Mode identifies the active appearance palette.
type Mode string

const (
	ModeLight    Mode = "light"
	ModeDark     Mode = "dark"
	ModeSoftDark Mode = "soft-dark"
)

// AllModes returns the three supported theme modes in cycle order.
func AllModes() []Mode {
	return []Mode{ModeLight, ModeDark, ModeSoftDark}
}

// ParseMode parses a theme flag/setting value, defaulting to ModeLight.
func ParseMode(raw string) Mode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "dark":
		return ModeDark
	case "soft-dark", "softdark", "soft_dark":
		return ModeSoftDark
	default:
		return ModeLight
	}
}

// Next cycles Light -> Dark -> SoftDark -> Light.
func (m Mode) Next() Mode {
	switch m {
	case ModeLight:
		return ModeDark
	case ModeDark:
		return ModeSoftDark
	default:
		return ModeLight
	}
}

// Label returns the human-readable name for theme switcher controls.
func (m Mode) Label() string {
	switch m {
	case ModeDark:
		return "Dark"
	case ModeSoftDark:
		return "Soft Dark"
	default:
		return "Light"
	}
}

// Typography scale (logical DIPs, aligned with Alma Magpie & Herdr prose).
const (
	FontProse      float32 = 15   // assistant prose article text
	ProseLineRatio float32 = 1.7  // 25.5px line height for 15px prose
	FontBody       float32 = 13   // body text, sidebar rows
	BodyLineRatio  float32 = 1.4  // 18.2px line height for 13px body
	FontControl    float32 = 12.5 // segmented controls, menu items, chips
	FontSub        float32 = 11.5 // secondary row subtitles
	FontMeta       float32 = 11   // section labels, tabular timestamps, badges
	FontCode       float32 = 13   // fenced code blocks & terminal text
	CodeLineRatio  float32 = 1.6  // 20.8px line height for code blocks
	FontInlineCode float32 = 13.2 // 15 * 0.88 inline code span
)

// Corner radii (14 / 12 / 7 / 6 / 4 scale plus 13px user bubbles & full pills).
const (
	RadiusComposer float32 = 14 // PromptBanner & unified composer
	RadiusBubble   float32 = 13 // right-aligned user chat bubble
	RadiusCard     float32 = 12 // cards, lists, dialogs
	RadiusPopup    float32 = 11 // menus & popovers
	RadiusRow      float32 = 7  // sidebar rows & icon buttons
	RadiusControl  float32 = 6  // compact controls & chips
	RadiusCode     float32 = 4  // inline code & micro-badges
	RadiusPill     float32 = gfx.RadiusFull
)

// Layout geometry constants shared by sidebar, header, chat stream, and composer.
const (
	SidebarWidth        float32 = 256
	HeaderHeight        float32 = 39
	RowHeight           float32 = 30
	ToolRowHeight       float32 = 26
	PromptOptionHeight  float32 = 34
	SendButtonSize      float32 = 22.75
	UserBubbleLeftInset float32 = 39
	IconButtonSize      float32 = 26
)

// CodePalette holds the calm 3-hue muted syntax palette (blue-violet keywords,
// muted green strings, muted amber numbers, neutral grey comments).
type CodePalette struct {
	Text     gfx.Color
	Keyword  gfx.Color
	Function gfx.Color
	String   gfx.Color
	Number   gfx.Color
	Comment  gfx.Color
	Added    gfx.Color
	Removed  gfx.Color
}

// Palette carries all Herdr/Magpie visual design tokens for one theme mode.
type Palette struct {
	Mode Mode
	Dark bool

	// Surfaces
	Canvas            gfx.Color // main conversation canvas (#ffffff in Light)
	Sidebar           gfx.Color // left attention sidebar (#f4f4f6 in Light)
	Background        gfx.Color // window chrome background
	Foreground        gfx.Color // primary ink
	ProseInk          gfx.Color // 86% foreground ink for calm long-form prose
	Card              gfx.Color
	CardForeground    gfx.Color
	CardElevated      gfx.Color
	Popover           gfx.Color
	PopoverForeground gfx.Color
	ComposerBg        gfx.Color

	// Actions & interactive fills
	Primary             gfx.Color
	PrimaryForeground   gfx.Color
	Secondary           gfx.Color
	SecondaryForeground gfx.Color
	Muted               gfx.Color
	MutedForeground     gfx.Color
	ControlForeground   gfx.Color // quiet control text (--ctl-fg)
	Accent              gfx.Color
	AccentForeground    gfx.Color
	Hover               gfx.Color
	Selected            gfx.Color // selected row wash (--sel)
	ActiveOption        gfx.Color // 4.5% fg highlight for active prompt option
	Destructive         gfx.Color

	// Hairlines & chrome
	Border                  gfx.Color
	LineSoft                gfx.Color // softer row divider (--line-2)
	Input                   gfx.Color
	Ring                    gfx.Color
	SidebarForeground       gfx.Color
	SidebarAccent           gfx.Color
	SidebarAccentForeground gfx.Color
	SidebarBorder           gfx.Color
	CardEdge                gfx.Color
	CardShadow              gfx.Color
	Scrollbar               gfx.Color

	// Chat & code surfaces
	ChatUserBg    gfx.Color
	ChatUserFg    gfx.Color
	CodeBlockBg   gfx.Color
	CodeBlockEdge gfx.Color
	InlineCodeBg  gfx.Color
	InlineCodeFg  gfx.Color

	// Morandi semantic status accents (the only hues on the neutral canvas)
	StatusBlocked      gfx.Color // #bf927c
	StatusDone         gfx.Color // #7ba791
	StatusWorking      gfx.Color
	StatusIdle         gfx.Color
	StatusDisconnected gfx.Color

	// Morandi diff tints (#b17d78 @ 15% del, #87ae8d @ 15% add)
	DiffDelBg gfx.Color
	DiffDelFg gfx.Color
	DiffAddBg gfx.Color
	DiffAddFg gfx.Color

	// 3-hue muted code syntax palette
	Code CodePalette

	Terminal TerminalPalette
}

// TerminalPalette is what the Terminal view is drawn in.
type TerminalPalette struct {
	Background, Foreground, Cursor gfx.Color
	ANSI                           [16]gfx.Color
	Face                           gfx.MonoFace
	FontSize                       float32
}

// Colors is the palette as the programs in the terminal learn of it.
func (t TerminalPalette) Colors() core.TerminalColors {
	pack := func(c gfx.Color) uint32 {
		channel := func(v float32) uint8 { return uint8(min(max(v, 0), 1)*255 + 0.5) }
		return core.EncodeCellRGB(channel(c.Red), channel(c.Green), channel(c.Blue))
	}
	return core.TerminalColors{Foreground: pack(t.Foreground), Background: pack(t.Background)}
}

// ownTerminal is the terminal of the app's own themes, all of which are drawn on
// a dark ground.
func ownTerminal(background, foreground string) TerminalPalette {
	t := TerminalPalette{
		Background: Hex(background), Foreground: Hex(foreground), Cursor: Hex("#bf927c"),
		Face: gfx.MonoClassic, FontSize: FontCode,
	}
	for i, c := range [16]string{
		"#24272e", "#cc3d3d", "#4db04f", "#cca633", "#4078d9", "#b059c7", "#3da8ba", "#cccccc",
		"#737373", "#f26666", "#73d973", "#f2d966", "#73a6fa", "#d980eb", "#66d9e6", "#ffffff",
	} {
		t.ANSI[i] = Hex(c)
	}
	return t
}

// Hex parses "#RRGGBB" or "#RGB" into an opaque Viva gfx.Color.
// Invalid inputs return transparent zero Color.
func Hex(s string) gfx.Color {
	return HexAlpha(s, 1)
}

// HexAlpha parses "#RRGGBB" or "#RGB" into a Viva gfx.Color with the given alpha [0,1].
func HexAlpha(s string, alpha float32) gfx.Color {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return gfx.Color{}
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return gfx.Color{}
	}
	return gfx.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), alpha)
}

// Light returns the Alma Herdr / Magpie zero-hue light palette:
// #ffffff canvas beside #f4f4f6 sidebar, #f1f1f4 user bubbles, #e3e3e8 hairlines,
// #45474e graphite primary, and Morandi status/diff accents.
func Light() Palette {
	fg := Hex("#1c1c21")
	return Palette{
		Mode: ModeLight,
		Dark: false,

		Canvas:            Hex("#ffffff"),
		Sidebar:           Hex("#f4f4f6"),
		Background:        Hex("#f4f4f6"),
		Foreground:        fg,
		ProseInk:          fg.WithAlpha(0.86),
		Card:              Hex("#ffffff"),
		CardForeground:    fg,
		CardElevated:      Hex("#ffffff"),
		Popover:           Hex("#ffffff"),
		PopoverForeground: fg,
		ComposerBg:        Hex("#ffffff"),

		Primary:             Hex("#45474e"),
		PrimaryForeground:   Hex("#ffffff"),
		Secondary:           Hex("#f1f1f4"),
		SecondaryForeground: Hex("#4b4b53"),
		Muted:               Hex("#f1f1f4"),
		MutedForeground:     Hex("#85858d"),
		ControlForeground:   Hex("#63636b"),
		Accent:              Hex("#e9e9ee"),
		AccentForeground:    fg,
		Hover:               Hex("#e9e9ee"),
		Selected:            Hex("#ececef"),
		ActiveOption:        fg.WithAlpha(0.045),
		Destructive:         Hex("#d64545"),

		Border:                  Hex("#e3e3e8"),
		LineSoft:                Hex("#ececf0"),
		Input:                   Hex("#e3e3e8"),
		Ring:                    Hex("#45474e"),
		SidebarForeground:       Hex("#4b4b53"),
		SidebarAccent:           Hex("#ffffff"),
		SidebarAccentForeground: fg,
		SidebarBorder:           Hex("#e3e3e8"),
		CardEdge:                Hex("#e3e3e8"),
		CardShadow:              gfx.RGBA(20, 22, 30, 0.16),
		Scrollbar:               Hex("#b9b9c2"),

		ChatUserBg:    Hex("#f1f1f4"),
		ChatUserFg:    fg,
		CodeBlockBg:   Hex("#f9f9fb"),
		CodeBlockEdge: Hex("#ececf0"),
		InlineCodeBg:  Hex("#f1f1f4"),
		InlineCodeFg:  fg.WithAlpha(0.90),

		StatusBlocked:      Hex("#bf927c"),
		StatusDone:         Hex("#7ba791"),
		StatusWorking:      Hex("#85858d"),
		StatusIdle:         Hex("#b9b9c2"),
		StatusDisconnected: Hex("#b17d78"),

		DiffDelBg: HexAlpha("#b17d78", 0.15),
		DiffDelFg: Hex("#8f5651"),
		DiffAddBg: HexAlpha("#87ae8d", 0.15),
		DiffAddFg: Hex("#3f6f45"),

		Code: CodePalette{
			Text:     Hex("#3a3a41"),
			Keyword:  Hex("#4f5394"),
			Function: Hex("#46698f"),
			String:   Hex("#3f6f45"),
			Number:   Hex("#83612a"),
			Comment:  Hex("#64646d"),
			Added:    Hex("#3f6f45"),
			Removed:  Hex("#8f5651"),
		},

		Terminal: ownTerminal("#1b1c20", "#e4e4ea"),
	}
}

// Dark returns the Alma Magpie dark palette (#1a1a1e base, #232327 cards/bubbles,
// #ededf1 foreground, #333339 hairlines, Morandi accents).
func Dark() Palette {
	fg := Hex("#ededf1")
	return Palette{
		Mode: ModeDark,
		Dark: true,

		Canvas:            Hex("#1a1a1e"),
		Sidebar:           Hex("#1a1a1e"),
		Background:        Hex("#1a1a1e"),
		Foreground:        fg,
		ProseInk:          fg.WithAlpha(0.86),
		Card:              Hex("#232327"),
		CardForeground:    fg,
		CardElevated:      Hex("#26262b"),
		Popover:           Hex("#26262b"),
		PopoverForeground: fg,
		ComposerBg:        Hex("#232327"),

		Primary:             Hex("#c6c8ce"),
		PrimaryForeground:   Hex("#17181b"),
		Secondary:           Hex("#2d2d33"),
		SecondaryForeground: Hex("#b9b9c1"),
		Muted:               Hex("#2d2d33"),
		MutedForeground:     Hex("#8b8b94"),
		ControlForeground:   Hex("#a1a1aa"),
		Accent:              Hex("#36363d"),
		AccentForeground:    fg,
		Hover:               Hex("#2d2d33"),
		Selected:            Hex("#2f3035"),
		ActiveOption:        fg.WithAlpha(0.045),
		Destructive:         Hex("#f28b82"),

		Border:                  Hex("#333339"),
		LineSoft:                Hex("#2c2c32"),
		Input:                   Hex("#333339"),
		Ring:                    Hex("#c6c8ce"),
		SidebarForeground:       Hex("#b9b9c1"),
		SidebarAccent:           Hex("#232327"),
		SidebarAccentForeground: fg,
		SidebarBorder:           Hex("#333339"),
		CardEdge:                Hex("#333339"),
		CardShadow:              gfx.RGBA(0, 0, 0, 0.55),
		Scrollbar:               Hex("#56565f"),

		ChatUserBg:    Hex("#232327"),
		ChatUserFg:    fg,
		CodeBlockBg:   Hex("#1f1f23"),
		CodeBlockEdge: Hex("#2c2c32"),
		InlineCodeBg:  Hex("#2d2d33"),
		InlineCodeFg:  fg.WithAlpha(0.90),

		StatusBlocked:      Hex("#bf927c"),
		StatusDone:         Hex("#7ba791"),
		StatusWorking:      Hex("#8b8b94"),
		StatusIdle:         Hex("#56565f"),
		StatusDisconnected: Hex("#c98f8a"),

		DiffDelBg: HexAlpha("#b17d78", 0.15),
		DiffDelFg: Hex("#d9a49f"),
		DiffAddBg: HexAlpha("#87ae8d", 0.15),
		DiffAddFg: Hex("#9dbf98"),

		Code: CodePalette{
			Text:     Hex("#d6d6dc"),
			Keyword:  Hex("#a7aade"),
			Function: Hex("#9db6d1"),
			String:   Hex("#9dbf98"),
			Number:   Hex("#cfae74"),
			Comment:  Hex("#96969f"),
			Added:    Hex("#9dbf98"),
			Removed:  Hex("#d9a49f"),
		},

		Terminal: ownTerminal("#1f1f23", "#d6d6dc"),
	}
}

// SoftDark returns Alma's lifted dark palette for long reading (#222226 base,
// #2a2a2f cards/bubbles, #e2e2e7 foreground, #3a3a41 hairlines).
func SoftDark() Palette {
	fg := Hex("#e2e2e7")
	return Palette{
		Mode: ModeSoftDark,
		Dark: true,

		Canvas:            Hex("#222226"),
		Sidebar:           Hex("#222226"),
		Background:        Hex("#222226"),
		Foreground:        fg,
		ProseInk:          fg.WithAlpha(0.86),
		Card:              Hex("#2a2a2f"),
		CardForeground:    fg,
		CardElevated:      Hex("#2d2d33"),
		Popover:           Hex("#2d2d33"),
		PopoverForeground: fg,
		ComposerBg:        Hex("#2a2a2f"),

		Primary:             Hex("#c6c8ce"),
		PrimaryForeground:   Hex("#17181b"),
		Secondary:           Hex("#34343a"),
		SecondaryForeground: Hex("#b9b9c1"),
		Muted:               Hex("#34343a"),
		MutedForeground:     Hex("#96969f"),
		ControlForeground:   Hex("#a1a1aa"),
		Accent:              Hex("#3c3c43"),
		AccentForeground:    fg,
		Hover:               Hex("#34343a"),
		Selected:            Hex("#37383e"),
		ActiveOption:        fg.WithAlpha(0.045),
		Destructive:         Hex("#f28b82"),

		Border:                  Hex("#3a3a41"),
		LineSoft:                Hex("#333339"),
		Input:                   Hex("#3a3a41"),
		Ring:                    Hex("#c6c8ce"),
		SidebarForeground:       Hex("#b9b9c1"),
		SidebarAccent:           Hex("#2a2a2f"),
		SidebarAccentForeground: fg,
		SidebarBorder:           Hex("#3a3a41"),
		CardEdge:                Hex("#3a3a41"),
		CardShadow:              gfx.RGBA(0, 0, 0, 0.55),
		Scrollbar:               Hex("#5c5c66"),

		ChatUserBg:    Hex("#2a2a2f"),
		ChatUserFg:    fg,
		CodeBlockBg:   Hex("#26262b"),
		CodeBlockEdge: Hex("#333339"),
		InlineCodeBg:  Hex("#34343a"),
		InlineCodeFg:  fg.WithAlpha(0.90),

		StatusBlocked:      Hex("#bf927c"),
		StatusDone:         Hex("#7ba791"),
		StatusWorking:      Hex("#96969f"),
		StatusIdle:         Hex("#5c5c66"),
		StatusDisconnected: Hex("#c98f8a"),

		DiffDelBg: HexAlpha("#b17d78", 0.15),
		DiffDelFg: Hex("#d9a49f"),
		DiffAddBg: HexAlpha("#87ae8d", 0.15),
		DiffAddFg: Hex("#9dbf98"),

		Code: CodePalette{
			Text:     Hex("#d6d6dc"),
			Keyword:  Hex("#a7aade"),
			Function: Hex("#9db6d1"),
			String:   Hex("#9dbf98"),
			Number:   Hex("#cfae74"),
			Comment:  Hex("#96969f"),
			Added:    Hex("#9dbf98"),
			Removed:  Hex("#d9a49f"),
		},

		Terminal: ownTerminal("#26262b", "#d6d6dc"),
	}
}

// ForMode returns the Palette for the requested Mode.
func ForMode(mode Mode) Palette {
	switch mode {
	case ModeDark:
		return Dark()
	case ModeSoftDark:
		return SoftDark()
	default:
		return Light()
	}
}

// Theme maps Palette onto Viva's gfx.Theme (main canvas as Background).
func (p Palette) Theme() gfx.Theme {
	var base gfx.Theme
	if p.Dark {
		base = gfx.DarkTheme()
	} else {
		base = gfx.LightTheme()
	}
	selBg := p.Primary.WithAlpha(0.18)
	if p.Dark {
		selBg = p.Primary.WithAlpha(0.24)
	}
	base.Background = p.Canvas
	base.Foreground = p.Foreground
	base.Card = p.Card
	base.CardForeground = p.CardForeground
	base.CardElevated = p.CardElevated
	base.Popover = p.Popover
	base.PopoverForeground = p.PopoverForeground
	base.Muted = p.Muted
	base.MutedForeground = p.MutedForeground
	base.Border = p.Border
	base.Hover = p.Hover
	base.Input = p.Input
	base.Primary = p.Primary
	base.PrimaryForeground = p.PrimaryForeground
	base.Selection = selBg
	base.SelectionForeground = p.Foreground
	base.Secondary = p.Secondary
	base.SecondaryForeground = p.SecondaryForeground
	base.Accent = p.Accent
	base.AccentForeground = p.AccentForeground
	base.Ring = p.Ring
	base.Success = p.StatusDone
	base.Danger = p.Destructive
	base.DangerForeground = p.PrimaryForeground
	base.Warning = p.StatusBlocked
	base.Info = p.Code.Keyword
	base.Chart = [5]gfx.Color{
		p.Primary,
		p.Code.Keyword,
		p.StatusDone,
		p.StatusBlocked,
		p.Code.Number,
	}
	base.Metrics = gfx.Metrics{
		ControlHeight: RowHeight,
		RadiusControl: RadiusControl,
		RadiusSurface: RadiusCard,
		FontSizeS:     FontMeta,
		FontSizeM:     FontBody,
		FontSizeL:     FontProse,
		PadControlX:   10,
		PadSurface:    14,
		GapItem:       6,
	}
	base.Tooltip = gfx.TooltipStyle{
		Radius:     RadiusControl,
		PadX:       9.75,
		PadY:       4.875,
		FontSize:   FontMeta,
		Background: p.Popover,
		Text:       p.PopoverForeground,
		Border:     p.Border,
		BorderSize: 1,
	}
	base.TooltipDelay = 450 * time.Millisecond
	return base
}

// UITheme returns the ui.Theme alias for p.Theme().
func (p Palette) UITheme() ui.Theme {
	return p.Theme()
}

// SidebarTheme returns a Viva gfx.Theme whose Background is the sidebar wash.
func (p Palette) SidebarTheme() gfx.Theme {
	t := p.Theme()
	t.Background = p.Sidebar
	return t
}

// MarkdownLook maps Palette onto Viva's components.MarkdownLook with calm prose
// ink and the 3-hue muted code syntax palette.
func (p Palette) MarkdownLook() components.MarkdownLook {
	var code [components.MarkdownCodeClasses]gfx.Color
	code[components.CodeComment] = p.Code.Comment
	code[components.CodeString] = p.Code.String
	code[components.CodeNumber] = p.Code.Number
	code[components.CodeKeyword] = p.Code.Keyword
	code[components.CodeFunction] = p.Code.Function
	code[components.CodeVariable] = p.Code.Text
	code[components.CodeFlag] = p.Code.Number
	code[components.CodeKey] = p.Code.Text
	code[components.CodeAdded] = p.Code.Added
	code[components.CodeRemoved] = p.Code.Removed

	sel := p.Primary.WithAlpha(0.18)
	if p.Dark {
		sel = p.Primary.WithAlpha(0.24)
	}
	return components.MarkdownLook{
		Text:           p.ProseInk,
		Muted:          p.MutedForeground,
		Link:           p.Primary,
		CodeFill:       p.CodeBlockBg,
		InlineCodeFill: p.InlineCodeBg,
		Line:           p.Border.WithAlpha(0.6),
		Code:           code,
		Selection:      sel,
		Radius:         RadiusControl,
	}
}

// MarkdownStyle returns Viva's components.MarkdownStyle for Herdr assistant prose
// (15px body at 1.7 line height = 25.5px, 13px code).
func (p Palette) MarkdownStyle() components.MarkdownStyle {
	return components.MarkdownStyle{
		Size:       FontProse,
		LineHeight: FontProse * ProseLineRatio,
		CodeSize:   FontCode,
		TabWidth:   4,
	}
}

// StatusColor returns the Morandi status dot color for a given AgentStatus.
func (p Palette) StatusColor(status core.AgentStatus) gfx.Color {
	switch status {
	case core.StatusBlocked:
		return p.StatusBlocked
	case core.StatusDone:
		return p.StatusDone
	case core.StatusWorking:
		return p.StatusWorking
	case core.StatusDisconnected:
		return p.StatusDisconnected
	default:
		return p.StatusIdle
	}
}

// AgentBadgeColors returns subtle low-chroma pill colors (bg, fg, border) for
// each of the 5 coding CLI agents while preserving the quiet neutral aesthetic.
func (p Palette) AgentBadgeColors(agent core.AgentKind) (bg, fg, border gfx.Color) {
	var tint gfx.Color
	switch agent {
	case core.AgentClaude:
		tint = p.StatusBlocked // warm muted clay
	case core.AgentCodex:
		tint = p.StatusDone // muted sage
	case core.AgentAgy:
		tint = p.Code.Keyword // muted blue-violet
	case core.AgentPi:
		tint = p.Code.Number // muted amber
	case core.AgentOmp:
		tint = p.DiffDelFg // muted rose-umber
	default:
		return p.Muted, p.SecondaryForeground, p.Border
	}
	bgAlpha := float32(0.11)
	borderAlpha := float32(0.24)
	if p.Dark {
		bgAlpha = 0.14
		borderAlpha = 0.28
	}
	return tint.WithAlpha(bgAlpha), p.Foreground.Mix(tint, 0.35), tint.WithAlpha(borderAlpha)
}
