package theme

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// Host is the theme of the editor the views are shown in. Its colors go by the
// editor's own names, such as "ui.text", as "#RRGGBB" or "#RRGGBBAA".
type Host struct {
	Name     string
	Dark     bool
	Colors   map[string]string
	CodeFont Font
}

// Font is a fixed-pitch font. Without a family it is the system's.
type Font struct {
	Family string
	Size   float32
}

// FromHost dresses the views in the editor's theme. What the theme leaves out
// keeps the look of the light or dark theme of the app.
func FromHost(h Host) Palette {
	p := Light()
	if h.Dark {
		p = Dark()
	}
	p.Mode = Mode("host:" + h.Name)

	find := func(ids ...string) (gfx.Color, bool) {
		for _, id := range ids {
			if c, ok := parseHost(h.Colors[id]); ok {
				return c, true
			}
		}
		return gfx.Color{}, false
	}
	// set gives the first color the theme has to every token.
	set := func(ids []string, tokens ...*gfx.Color) {
		if c, ok := find(ids...); ok {
			for _, token := range tokens {
				*token = c
			}
		}
	}
	id := func(ids ...string) []string { return ids }

	set(id("ui.editor", "ui.background"), &p.Canvas, &p.Card, &p.ComposerBg, &p.SidebarAccent)
	set(id("ui.background"), &p.Background)
	set(id("ui.panel", "ui.background"), &p.Sidebar)
	set(id("ui.popover", "ui.panel"), &p.Popover, &p.CardElevated)
	set(id("ui.text"), &p.Foreground, &p.ProseInk, &p.CardForeground, &p.PopoverForeground, &p.SecondaryForeground,
		&p.AccentForeground, &p.SidebarForeground, &p.SidebarAccentForeground, &p.ChatUserFg, &p.InlineCodeFg)
	set(id("ui.subtle"), &p.MutedForeground, &p.ControlForeground, &p.StatusWorking, &p.StatusIdle)
	set(id("ui.primary"), &p.Primary)
	set(id("ui.primaryForeground"), &p.PrimaryForeground)
	set(id("ui.hover"), &p.Hover, &p.Secondary, &p.Muted, &p.Accent, &p.ActiveOption, &p.ChatUserBg, &p.InlineCodeBg)
	set(id("ui.selection"), &p.Selected)
	set(id("ui.danger", "ui.deleted"), &p.Destructive, &p.StatusDisconnected)
	set(id("ui.border", "ui.line"), &p.Border, &p.CardEdge)
	set(id("ui.line"), &p.LineSoft, &p.SidebarBorder, &p.CodeBlockEdge)
	set(id("ui.input", "ui.border"), &p.Input)
	set(id("ui.ring", "ui.accent"), &p.Ring)
	set(id("editor.scrollbar"), &p.Scrollbar)
	set(id("ui.warning"), &p.StatusBlocked)
	set(id("ui.success"), &p.StatusDone)
	set(id("git.added", "ui.success"), &p.DiffAddFg, &p.Code.Added)
	set(id("ui.deleted", "ui.danger"), &p.DiffDelFg, &p.Code.Removed)
	set(id("editor.foreground", "ui.text"), &p.Code.Text)
	set(id("syntax.keyword"), &p.Code.Keyword)
	set(id("syntax.functionDeclaration", "syntax.keyword"), &p.Code.Function)
	set(id("syntax.string"), &p.Code.String)
	set(id("syntax.number"), &p.Code.Number)
	set(id("syntax.comment"), &p.Code.Comment)

	// Shades between two colors of the theme.
	p.ControlForeground = p.MutedForeground.Mix(p.Foreground, 0.4)
	p.StatusIdle = p.MutedForeground.Mix(p.Canvas, 0.4)
	p.CodeBlockBg = p.Canvas.Mix(p.Foreground, 0.03)
	p.DiffAddBg = p.DiffAddFg.WithAlpha(0.13)
	p.DiffDelBg = p.DiffDelFg.WithAlpha(0.13)

	t := &p.Terminal
	set(id("terminal.background", "ui.editor"), &t.Background)
	set(id("terminal.foreground", "ui.text"), &t.Foreground)
	set(id("terminal.cursor", "ui.accent"), &t.Cursor)
	for i := range t.ANSI {
		set(id("terminal.ansi"+strconv.Itoa(i)), &t.ANSI[i])
	}
	if h.CodeFont.Family != "" {
		t.Face = gfx.MonoFamily(h.CodeFont.Family)
	}
	if h.CodeFont.Size > 0 {
		t.FontSize = min(max(h.CodeFont.Size, 9), 24)
	}
	return p
}

// parseHost reads "#RRGGBB" or "#RRGGBBAA".
func parseHost(value string) (gfx.Color, bool) {
	h, ok := strings.CutPrefix(value, "#")
	if len(h) == 6 {
		h += "ff"
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if !ok || len(h) != 8 || err != nil {
		return gfx.Color{}, false
	}
	return gfx.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(uint8(v))/255), true
}
