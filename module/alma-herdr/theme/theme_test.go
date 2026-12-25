package theme

import (
	"math"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"

	"alma-herdr/core"
)

func almostEqualColor(a, b gfx.Color) bool {
	const eps = 1e-4
	return math.Abs(float64(a.Red-b.Red)) < eps &&
		math.Abs(float64(a.Green-b.Green)) < eps &&
		math.Abs(float64(a.Blue-b.Blue)) < eps &&
		math.Abs(float64(a.Alpha-b.Alpha)) < eps
}

func TestHexParsing(t *testing.T) {
	if !almostEqualColor(Hex("#ffffff"), gfx.RGB(255, 255, 255)) {
		t.Fatalf("Hex(#ffffff) mismatch: %+v", Hex("#ffffff"))
	}
	if !almostEqualColor(Hex("#45474e"), gfx.RGB(0x45, 0x47, 0x4e)) {
		t.Fatalf("Hex(#45474e) mismatch: %+v", Hex("#45474e"))
	}
	if !almostEqualColor(Hex("#fff"), gfx.RGB(255, 255, 255)) {
		t.Fatalf("Hex(#fff) shorthand mismatch: %+v", Hex("#fff"))
	}
	if !almostEqualColor(HexAlpha("#b17d78", 0.15), gfx.RGBA(0xb1, 0x7d, 0x78, 0.15)) {
		t.Fatalf("HexAlpha(#b17d78, 0.15) mismatch: %+v", HexAlpha("#b17d78", 0.15))
	}
	if Hex("invalid") != (gfx.Color{}) {
		t.Fatalf("expected zero color for invalid hex")
	}
}

func TestLightPaletteExactTokens(t *testing.T) {
	p := Light()
	if p.Dark || p.Mode != ModeLight {
		t.Fatalf("expected ModeLight non-dark, got mode=%q dark=%v", p.Mode, p.Dark)
	}
	checks := []struct {
		name string
		got  gfx.Color
		want gfx.Color
	}{
		{"Canvas", p.Canvas, Hex("#ffffff")},
		{"Sidebar", p.Sidebar, Hex("#f4f4f6")},
		{"ChatUserBg", p.ChatUserBg, Hex("#f1f1f4")},
		{"Border", p.Border, Hex("#e3e3e8")},
		{"Primary", p.Primary, Hex("#45474e")},
		{"StatusBlocked", p.StatusBlocked, Hex("#bf927c")},
		{"StatusDone", p.StatusDone, Hex("#7ba791")},
		{"DiffDelBg", p.DiffDelBg, HexAlpha("#b17d78", 0.15)},
		{"DiffAddBg", p.DiffAddBg, HexAlpha("#87ae8d", 0.15)},
		{"Code.Keyword", p.Code.Keyword, Hex("#4f5394")},
		{"Code.String", p.Code.String, Hex("#3f6f45")},
		{"Code.Number", p.Code.Number, Hex("#83612a")},
	}
	for _, tc := range checks {
		if !almostEqualColor(tc.got, tc.want) {
			t.Errorf("%s = %+v, want %+v", tc.name, tc.got, tc.want)
		}
	}
}

func TestDarkAndSoftDarkPalettes(t *testing.T) {
	d := Dark()
	sd := SoftDark()
	if !d.Dark || !sd.Dark {
		t.Fatal("expected Dark and SoftDark to have Dark=true")
	}
	if !almostEqualColor(d.Canvas, Hex("#1a1a1e")) {
		t.Errorf("Dark.Canvas = %+v, want #1a1a1e", d.Canvas)
	}
	if !almostEqualColor(sd.Canvas, Hex("#222226")) {
		t.Errorf("SoftDark.Canvas = %+v, want #222226", sd.Canvas)
	}
	if sd.Canvas.Red <= d.Canvas.Red {
		t.Error("expected SoftDark canvas to be lighter than Dark canvas")
	}
	if !almostEqualColor(d.StatusBlocked, Hex("#bf927c")) || !almostEqualColor(sd.StatusDone, Hex("#7ba791")) {
		t.Error("expected Morandi status dots preserved across Dark and SoftDark")
	}
	if ParseMode("soft-dark") != ModeSoftDark || ModeLight.Next() != ModeDark || ModeDark.Next() != ModeSoftDark || ModeSoftDark.Next() != ModeLight {
		t.Error("unexpected Mode parse/cycle behavior")
	}
}

func TestVivaThemeAndMarkdownMapping(t *testing.T) {
	for _, mode := range AllModes() {
		p := ForMode(mode)
		vt := p.UITheme()
		if !almostEqualColor(vt.Background, p.Canvas) {
			t.Errorf("%s: vt.Background != Canvas", mode)
		}
		if !almostEqualColor(vt.Primary, p.Primary) {
			t.Errorf("%s: vt.Primary != Primary", mode)
		}
		if !almostEqualColor(vt.Warning, p.StatusBlocked) || !almostEqualColor(vt.Success, p.StatusDone) {
			t.Errorf("%s: status colors not mapped onto Warning/Success", mode)
		}
		if vt.Metrics.FontSizeS != FontMeta || vt.Metrics.FontSizeM != FontBody || vt.Metrics.FontSizeL != FontProse {
			t.Errorf("%s: unexpected Metrics font sizes: %+v", mode, vt.Metrics)
		}
		if vt.Metrics.RadiusControl != RadiusControl || vt.Metrics.RadiusSurface != RadiusCard {
			t.Errorf("%s: unexpected Metrics radii: %+v", mode, vt.Metrics)
		}

		sb := p.SidebarTheme()
		if !almostEqualColor(sb.Background, p.Sidebar) {
			t.Errorf("%s: SidebarTheme Background != Sidebar", mode)
		}

		ml := p.MarkdownLook()
		if !almostEqualColor(ml.Code[components.CodeKeyword], p.Code.Keyword) ||
			!almostEqualColor(ml.Code[components.CodeString], p.Code.String) ||
			!almostEqualColor(ml.Code[components.CodeNumber], p.Code.Number) ||
			!almostEqualColor(ml.Code[components.CodeComment], p.Code.Comment) {
			t.Errorf("%s: MarkdownLook code palette mismatch", mode)
		}
		ms := p.MarkdownStyle()
		if ms.Size != FontProse || ms.CodeSize != FontCode || ms.LineHeight < 25 {
			t.Errorf("%s: unexpected MarkdownStyle %+v", mode, ms)
		}

		for _, ag := range core.AllAgents() {
			bg, fg, border := p.AgentBadgeColors(ag)
			if bg.Alpha <= 0 || fg.Alpha <= 0 || border.Alpha <= 0 {
				t.Errorf("%s: empty badge colors for %s", mode, ag)
			}
		}
		for _, st := range []core.AgentStatus{core.StatusBlocked, core.StatusDone, core.StatusWorking, core.StatusIdle, core.StatusDisconnected} {
			if p.StatusColor(st).Alpha <= 0 {
				t.Errorf("%s: empty StatusColor for %s", mode, st)
			}
		}
	}
}

func TestTypographyAndRadiiConstants(t *testing.T) {
	if FontProse != 15 || FontBody != 13 || FontControl != 12.5 || FontMeta != 11 {
		t.Fatalf("unexpected typography scale: %v %v %v %v", FontProse, FontBody, FontControl, FontMeta)
	}
	if RadiusComposer != 14 || RadiusCard != 12 || RadiusRow != 7 || RadiusControl != 6 || RadiusCode != 4 {
		t.Fatalf("unexpected radii scale: %v %v %v %v %v", RadiusComposer, RadiusCard, RadiusRow, RadiusControl, RadiusCode)
	}
}
