package theme

import (
	"testing"

	"github.com/vivaui/viva/gfx"

	"alma-herdr/core"
)

func TestFromHostTakesTheEditorsColors(t *testing.T) {
	p := FromHost(Host{
		Name: "Test", Dark: true, CodeFont: Font{Size: 14},
		Colors: map[string]string{
			"ui.editor": "#101112", "ui.panel": "#202122", "ui.text": "#E0E1E2", "ui.primary": "#3574F0",
			"ui.warning": "#E0A33B", "syntax.keyword": "#CF8E6D", "editor.scrollbar": "#868A9180",
			"terminal.background": "#010203", "terminal.foreground": "#F0F1F2", "terminal.ansi1": "#990001",
		},
	})
	for _, tc := range []struct {
		name string
		got  gfx.Color
		want gfx.Color
	}{
		{"canvas", p.Canvas, Hex("#101112")},
		{"sidebar", p.Sidebar, Hex("#202122")},
		{"text", p.Foreground, Hex("#e0e1e2")},
		{"primary", p.Primary, Hex("#3574f0")},
		{"needs input", p.StatusBlocked, Hex("#e0a33b")},
		{"keyword", p.Code.Keyword, Hex("#cf8e6d")},
		{"alpha", p.Scrollbar, gfx.RGBA(0x86, 0x8a, 0x91, 128.0/255)},
		{"terminal red", p.Terminal.ANSI[1], Hex("#990001")},
		{"a color the theme lacks", p.Code.String, Dark().Code.String},
	} {
		if !almostEqualColor(tc.got, tc.want) {
			t.Errorf("%s = %+v, want %+v", tc.name, tc.got, tc.want)
		}
	}
	if p.Terminal.FontSize != 14 {
		t.Errorf("terminal font size = %v", p.Terminal.FontSize)
	}
	want := core.TerminalColors{Foreground: core.EncodeCellRGB(0xf0, 0xf1, 0xf2), Background: core.EncodeCellRGB(1, 2, 3)}
	if got := p.Terminal.Colors(); got != want {
		t.Errorf("colors told to programs = %+v, want %+v", got, want)
	}
}

func TestFromHostIgnoresWhatIsNoColor(t *testing.T) {
	p := FromHost(Host{Colors: map[string]string{"ui.text": "red", "ui.editor": "#12", "ui.primary": "#1234567g"}})
	if own := Light(); p.Foreground != own.Foreground || p.Canvas != own.Canvas || p.Primary != own.Primary {
		t.Errorf("broken colors changed the look: %+v %+v %+v", p.Foreground, p.Canvas, p.Primary)
	}
}
